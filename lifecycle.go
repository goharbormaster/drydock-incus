package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	model "github.com/goharbormaster/harbormaster/pkg/plugins"
)

var errInstanceNotFound = errors.New("instance not found")

type instanceState struct {
	Status  string `json:"status"` // Running|Stopped|Frozen|...
	Network map[string]struct {
		Addresses []struct {
			Family  string `json:"family"`
			Address string `json:"address"`
			Scope   string `json:"scope"`
		} `json:"addresses"`
	} `json:"network"`
}

func (c *IncusClient) instancePath(name string) string {
	return "/1.0/instances/" + url.PathEscape(name)
}

// findInstance returns the instance state (may be stopped) or
// errInstanceNotFound.
func (c *IncusClient) findInstance(ctx context.Context, name string) (*instanceState, error) {
	raw, err := c.do(ctx, http.MethodGet, c.instancePath(name), nil)
	if err != nil {
		if strings.Contains(err.Error(), "HTTP 404") || strings.Contains(err.Error(), "not found") {
			return nil, errInstanceNotFound
		}
		return nil, err
	}
	var st instanceState
	// The instance record embeds state under "state" when fetched
	// individually with ?recursion=1; without recursion the plain
	// record has no network map — fetch the dedicated state endpoint.
	stateRaw, err := c.do(ctx, http.MethodGet, c.instancePath(name)+"/state", nil)
	if err == nil && len(stateRaw.Metadata) > 0 {
		_ = json.Unmarshal(stateRaw.Metadata, &st)
		return &st, nil
	}
	// Fall back to the record itself (status_code/metadata may
	// still carry a status string in some API versions).
	if len(raw.Metadata) > 0 {
		var rec struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(raw.Metadata, &rec) == nil {
			st.Status = rec.Status
			return &st, nil
		}
	}
	return &st, nil
}

func (c *IncusClient) CreateVM(cfg model.CreateVMArgs) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()

	existing, err := c.findInstance(ctx, cfg.Name)
	if err != nil && !errors.Is(err, errInstanceNotFound) {
		return fmt.Errorf("looking up instance %q: %w", cfg.Name, err)
	}
	if existing != nil {
		if !cfg.Force {
			slog.Info("instance already exists and force=false, resuming it", "cluster", cfg.ClusterName, "name", cfg.Name)
			return c.startInstance(ctx, cfg.Name)
		}
		if err := c.deleteInstance(ctx, cfg.Name); err != nil {
			return fmt.Errorf("deleting existing instance %q for recreate: %w", cfg.Name, err)
		}
	}

	image := strings.TrimSpace(cfg.Template)
	if image == "" {
		return fmt.Errorf("no image given: set the deploy template to an Incus image alias (e.g. images:ubuntu/24.04/cloud)")
	}
	profile := strings.TrimSpace(c.additional["profile"])
	if profile == "" {
		profile = "default"
	}
	defaultNetwork := strings.TrimSpace(c.additional["network"])
	if defaultNetwork == "" {
		defaultNetwork = "incusbr0"
	}
	defaultPool := strings.TrimSpace(c.additional["storagePool"])

	devices := map[string]any{}
	for i, net := range cfg.Networks {
		bridge := strings.TrimSpace(net.NetworkConfig["network"])
		if bridge == "" {
			bridge = defaultNetwork
		}
		devices[fmt.Sprintf("eth%d", i)] = map[string]any{
			"type": "nic", "network": bridge, "name": fmt.Sprintf("eth%d", i),
		}
	}
	if len(cfg.Networks) == 0 {
		devices["eth0"] = map[string]any{"type": "nic", "network": defaultNetwork, "name": "eth0"}
	}
	for i, disk := range cfg.Disks {
		pool := strings.TrimSpace(disk.DiskConfig["storage"])
		if pool == "" {
			pool = defaultPool
		}
		dev := map[string]any{"type": "disk", "path": "/"}
		if i > 0 {
			dev["device"] = fmt.Sprintf("data%d", i)
			dev["path"] = fmt.Sprintf("/mnt/data%d", i)
		}
		if pool != "" {
			dev["pool"] = pool
		}
		if disk.SizeGB > 0 {
			dev["size"] = fmt.Sprintf("%dGiB", disk.SizeGB)
		}
		devices[fmt.Sprintf("disk%d", i)] = dev
	}

	limits := map[string]string{}
	if cfg.CPU > 0 {
		limits["limits.cpu"] = fmt.Sprintf("%d", cfg.CPU)
	}
	if cfg.RAM > 0 {
		limits["limits.memory"] = fmt.Sprintf("%dMB", cfg.RAM)
	}
	body := map[string]any{
		"name":     cfg.Name,
		"source":   map[string]any{"type": "image", "alias": image},
		"profiles": []string{profile},
		"devices":  devices,
		"config":   limits,
	}
	slog.Info("creating Incus instance", "cluster", cfg.ClusterName, "name", cfg.Name, "image", image, "profile", profile)
	if err := c.doAndWait(ctx, http.MethodPost, "/1.0/instances", body); err != nil {
		return fmt.Errorf("create instance %q: %w", cfg.Name, err)
	}
	return c.startInstance(ctx, cfg.Name)
}

func (c *IncusClient) startInstance(ctx context.Context, name string) error {
	st, err := c.findInstance(ctx, name)
	if err != nil {
		return err
	}
	if st.Status == "Running" {
		return nil
	}
	return c.doAndWait(ctx, http.MethodPut, c.instancePath(name)+"/state", map[string]any{"action": "start"})
}

func (c *IncusClient) deleteInstance(ctx context.Context, name string) error {
	_, err := c.findInstance(ctx, name)
	if err != nil {
		if errors.Is(err, errInstanceNotFound) {
			return nil
		}
		return err
	}
	// Stop first so the delete does not stall on a running instance.
	_ = c.doAndWait(ctx, http.MethodPut, c.instancePath(name)+"/state",
		map[string]any{"action": "stop", "timeout": 60, "force": true})
	return c.doAndWait(ctx, http.MethodDelete, c.instancePath(name), nil)
}

func (c *IncusClient) DeleteVM(cfg model.DeleteVMArgs) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()
	if err := c.deleteInstance(ctx, cfg.Name); err != nil {
		return fmt.Errorf("deleting instance %q: %w", cfg.Name, err)
	}
	slog.Info("deleted instance", "cluster", cfg.ClusterName, "name", cfg.Name)
	return nil
}

func (c *IncusClient) GetVMIP(cfg model.VMArgs) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), c.ipTimeout())
	defer cancel()
	for {
		st, err := c.findInstance(ctx, cfg.Name)
		if err != nil {
			return "", err
		}
		// Prefer eth0, then any interface; IPv4 with global scope.
		ifaces := make([]string, 0, len(st.Network))
		for name := range st.Network {
			ifaces = append(ifaces, name)
		}
		sort.Strings(ifaces)
		sort.Strings(ifaces)
		ordered := append([]string{"eth0"}, ifaces...)
		seen := map[string]bool{}
		for _, ifName := range ordered {
			if seen[ifName] {
				continue
			}
			seen[ifName] = true
			iface, ok := st.Network[ifName]
			if !ok {
				continue
			}
			for _, addr := range iface.Addresses {
				if addr.Family == "inet" && addr.Address != "" && addr.Address != "127.0.0.1" {
					return addr.Address, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("timed out waiting for an IP for instance %q", cfg.Name)
		case <-time.After(c.pollInterval()):
		}
	}
}

func (c *IncusClient) StartVM(cfg model.VMArgs) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()
	return c.startInstance(ctx, cfg.Name)
}

func (c *IncusClient) StopVM(cfg model.VMArgs) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()
	st, err := c.findInstance(ctx, cfg.Name)
	if err != nil {
		return err
	}
	if st.Status == "Stopped" {
		return nil
	}
	if err := c.doAndWait(ctx, http.MethodPut, c.instancePath(cfg.Name)+"/state",
		map[string]any{"action": "stop", "timeout": 60}); err != nil {
		slog.Warn("graceful stop failed, forcing", "instance", cfg.Name, "error", err)
		return c.doAndWait(ctx, http.MethodPut, c.instancePath(cfg.Name)+"/state",
			map[string]any{"action": "stop", "timeout": 60, "force": true})
	}
	return nil
}

func (c *IncusClient) GetVMPowerState(cfg model.VMArgs) (model.PowerState, error) {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()
	st, err := c.findInstance(ctx, cfg.Name)
	if err != nil {
		return model.PowerStateUnknown, err
	}
	switch st.Status {
	case "Running":
		return model.PowerStateOn, nil
	case "Stopped":
		return model.PowerStateOff, nil
	default:
		return model.PowerStateUnknown, nil
	}
}
