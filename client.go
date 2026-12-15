package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	model "github.com/goharbormaster/harbormaster/pkg/plugins"
)

// IncusClient is an Incus/LXD (REST API) drydock. Instances are
// system containers (or VMs when the image is a VM image) created
// from an image alias. The API is reached over HTTPS with client
// certificates, plain HTTP, or the local unix socket.
type IncusClient struct {
	baseURL          string // https://host:port or unix:///path (transport rewritten to http://unix)
	unixSocket       string
	httpClient       *http.Client
	additional       map[string]string
	operationTimeout time.Duration
	ipLookupTimeout  time.Duration
	ipPollInterval   time.Duration
}

func unescapePEM(s string) string {
	if strings.Contains(s, "\\n") {
		return strings.ReplaceAll(s, "\\n", "\n")
	}
	return s
}

func (c *IncusClient) Init(config model.PluginConfig) error {
	rawURL := strings.TrimSpace(config.Conn["baseURL"])
	if rawURL == "" {
		rawURL = defaultAPIBaseURL
	}
	c.additional = config.Additional
	c.operationTimeout = secondsSetting(config.Settings, "operationTimeoutSeconds", defaultOperationTimeout)
	c.ipLookupTimeout = secondsSetting(config.Settings, "ipLookupTimeoutSeconds", defaultIPLookupTimeout)
	c.ipPollInterval = secondsSetting(config.Settings, "ipPollIntervalSeconds", defaultIPPollInterval)

	transport := &http.Transport{}
	if strings.HasPrefix(rawURL, "unix://") {
		socketPath := strings.TrimPrefix(rawURL, "unix://")
		c.unixSocket = socketPath
		c.baseURL = "http://unix"
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		}
	} else {
		parsed, err := url.ParseRequestURI(rawURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("invalid 'baseURL' %q: must be http(s) URL or unix:///path", rawURL)
		}
		c.baseURL = strings.TrimRight(rawURL, "/")
		tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
		if strings.EqualFold(strings.TrimSpace(config.Conn["insecureSkipVerify"]), "true") {
			tlsConfig.InsecureSkipVerify = true
		}
		certPEM := unescapePEM(strings.TrimSpace(config.Conn["clientCert"]))
		keyPEM := unescapePEM(config.Conn["clientKey"])
		if certPEM != "" && keyPEM != "" {
			cert, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
			if err != nil {
				return fmt.Errorf("parse client certificate/key: %w", err)
			}
			tlsConfig.Certificates = []tls.Certificate{cert}
		} else if certPEM != "" || keyPEM != "" {
			return fmt.Errorf("clientCert and clientKey must be set together")
		}
		transport.TLSClientConfig = tlsConfig
	}
	c.httpClient = &http.Client{Timeout: c.operationTimeout, Transport: transport}
	return nil
}

// secondsSetting parses an integer-seconds plugin setting, falling
// back (with a warning) when unset, non-numeric, or non-positive.
func secondsSetting(settings map[string]string, key string, fallback time.Duration) time.Duration {
	raw, ok := settings[key]
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	secs, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || secs <= 0 {
		slog.Warn("ignoring invalid plugin setting value, using default",
			"key", key, "value", raw, "default", fallback.String())
		return fallback
	}
	return time.Duration(secs) * time.Second
}

func (c *IncusClient) opTimeout() time.Duration {
	if c.operationTimeout > 0 {
		return c.operationTimeout
	}
	return defaultOperationTimeout
}

func (c *IncusClient) ipTimeout() time.Duration {
	if c.ipLookupTimeout > 0 {
		return c.ipLookupTimeout
	}
	return defaultIPLookupTimeout
}

func (c *IncusClient) pollInterval() time.Duration {
	if c.ipPollInterval > 0 {
		return c.ipPollInterval
	}
	return defaultIPPollInterval
}

// apiResponse is the Incus/LXD envelope.
type apiResponse struct {
	Type       string          `json:"type"` // sync|async|error
	Status     string          `json:"status"`
	StatusCode int             `json:"status_code"`
	Operation  string          `json:"operation"`
	Error      string          `json:"error"`
	Metadata   json.RawMessage `json:"metadata"`
}

func (c *IncusClient) do(ctx context.Context, method, path string, body any) (*apiResponse, error) {
	raw, err := c.doRaw(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if raw.Type == "error" {
		return nil, fmt.Errorf("%s %s: %s (HTTP %d)", method, path, raw.Error, raw.StatusCode)
	}
	return raw, nil
}

func (c *IncusClient) doRaw(ctx context.Context, method, path string, body any) (*apiResponse, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal request: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var envelope apiResponse
	if err := json.Unmarshal(respBody, &envelope); err != nil {
		return nil, fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if envelope.Type == "error" {
		return nil, fmt.Errorf("%s %s: %s (HTTP %d)", method, path, envelope.Error, envelope.StatusCode)
	}
	return &envelope, nil
}

// waitOperation polls an async operation URL until it finishes.
func (c *IncusClient) waitOperation(ctx context.Context, operation string) error {
	if operation == "" {
		return nil
	}
	for {
		raw, err := c.doRaw(ctx, http.MethodGet, operation, nil)
		if err != nil {
			return err
		}
		var st struct {
			Status string `json:"status"`
			Err    string `json:"err"`
		}
		if len(raw.Metadata) > 0 {
			_ = json.Unmarshal(raw.Metadata, &st)
		}
		switch st.Status {
		case "Success":
			return nil
		case "Failure", "Cancelled":
			return fmt.Errorf("operation %s: %s", operation, st.Err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// doAndWait runs a mutating call and waits for its async operation.
func (c *IncusClient) doAndWait(ctx context.Context, method, path string, body any) error {
	raw, err := c.do(ctx, method, path, body)
	if err != nil {
		return err
	}
	if raw.Type == "async" {
		return c.waitOperation(ctx, raw.Operation)
	}
	return nil
}
