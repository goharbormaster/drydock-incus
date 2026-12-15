package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	model "github.com/goharbormaster/harbormaster/pkg/plugins"
)

// fakeIncus is a minimal in-memory Incus REST API.
type fakeIncus struct {
	mu        sync.Mutex
	instances map[string]*fakeInstance
	created   map[string]any
	ipCounter int
}

type fakeInstance struct {
	name   string
	status string
	ip     string
}

func newFakeIncus() *fakeIncus {
	return &fakeIncus{instances: map[string]*fakeInstance{}, ipCounter: 10}
}

func writeSync(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "sync", "status": "Success", "status_code": 200, "metadata": data,
	})
}

func (f *fakeIncus) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		path := r.URL.Path
		switch {
		case path == "/1.0/instances" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.created = body
			name, _ := body["name"].(string)
			ip := fmt.Sprintf("10.0.0.%d", f.ipCounter)
			f.ipCounter++
			f.instances[name] = &fakeInstance{name: name, status: "Stopped", ip: ip}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"type": "async", "status": "Operation created", "status_code": 202,
				"operation": "/1.0/operations/op-create-1",
			})
		case strings.HasPrefix(path, "/1.0/operations/"):
			writeSync(w, map[string]any{"status": "Success", "err": ""})
		case strings.HasSuffix(path, "/state") && r.Method == http.MethodPut:
			name := strings.TrimSuffix(strings.TrimPrefix(path, "/1.0/instances/"), "/state")
			var body struct {
				Action string `json:"action"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			inst := f.instances[name]
			if inst == nil {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"type":"error","error":"Instance not found","status_code":404}`))
				return
			}
			if body.Action == "start" {
				inst.status = "Running"
			} else if body.Action == "stop" {
				inst.status = "Stopped"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"type": "async", "status": "Operation created", "status_code": 202,
				"operation": "/1.0/operations/op-state-1",
			})
		case strings.HasSuffix(path, "/state") && r.Method == http.MethodGet:
			name := strings.TrimSuffix(strings.TrimPrefix(path, "/1.0/instances/"), "/state")
			inst := f.instances[name]
			if inst == nil {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"type":"error","error":"Instance not found","status_code":404}`))
				return
			}
			writeSync(w, map[string]any{
				"status": inst.status,
				"network": map[string]any{
					"eth0": map[string]any{"addresses": []map[string]any{
						{"family": "inet", "address": inst.ip, "scope": "global"},
						{"family": "inet6", "address": "fd42::1", "scope": "global"},
					}},
				},
			})
		case strings.HasPrefix(path, "/1.0/instances/"):
			name := strings.TrimPrefix(path, "/1.0/instances/")
			inst := f.instances[name]
			if inst == nil {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"type":"error","error":"Instance not found","status_code":404}`))
				return
			}
			if r.Method == http.MethodDelete {
				delete(f.instances, name)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"type": "async", "status": "Operation created", "status_code": 202,
					"operation": "/1.0/operations/op-delete-1",
				})
				return
			}
			writeSync(w, map[string]any{"name": inst.name, "status": inst.status})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"type":"error","error":"not implemented","status_code":404}`))
		}
	})
}

func TestIncusCreateIPPowerDelete(t *testing.T) {
	fake := newFakeIncus()
	ts := httptest.NewServer(fake.handler())
	defer ts.Close()

	c := &IncusClient{}
	if err := c.Init(model.PluginConfig{Conn: map[string]string{"baseURL": ts.URL}}); err != nil {
		t.Fatal(err)
	}
	c.ipPollInterval = time.Millisecond

	create := model.CreateVMArgs{
		VMArgs:   model.VMArgs{ClusterName: "demo", Name: "demo-worker-01"},
		CPU:      2,
		RAM:      4096,
		Template: "images:ubuntu/24.04/cloud",
		Networks: []model.Network{{NetworkConfig: map[string]string{"network": "prodbr0"}}},
	}
	if err := c.CreateVM(create); err != nil {
		t.Fatal(err)
	}
	if fake.created["name"] != "demo-worker-01" {
		t.Fatalf("create body = %v", fake.created)
	}
	cfg, _ := fake.created["config"].(map[string]any)
	if cfg["limits.cpu"] != "2" || cfg["limits.memory"] != "4096MB" {
		t.Fatalf("limits = %v", cfg)
	}
	devices, _ := fake.created["devices"].(map[string]any)
	eth0, _ := devices["eth0"].(map[string]any)
	if eth0["network"] != "prodbr0" {
		t.Fatalf("eth0 device = %v, want prodbr0", eth0)
	}

	ip, err := c.GetVMIP(create.VMArgs)
	if err != nil || ip != "10.0.0.10" {
		t.Fatalf("GetVMIP = %q, %v", ip, err)
	}
	if st, _ := c.GetVMPowerState(create.VMArgs); st != model.PowerStateOn {
		t.Fatalf("power = %q, want on", st)
	}
	if err := c.StopVM(create.VMArgs); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.GetVMPowerState(create.VMArgs); st != model.PowerStateOff {
		t.Fatalf("after stop power = %q, want off", st)
	}
	if err := c.StartVM(create.VMArgs); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteVM(model.DeleteVMArgs{VMArgs: create.VMArgs}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetVMIP(create.VMArgs); err == nil {
		t.Fatal("GetVMIP after delete must fail")
	}
}
