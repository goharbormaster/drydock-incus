package main

import (
	"time"

	model "github.com/goharbormaster/harbormaster/pkg/plugins"
)

// Fallback defaults for the operator-editable plugin settings below
// (Settings → Drydocks). Values come from PluginConfig.Settings at
// Init; these constants apply when a setting is unset or invalid.
const (
	defaultAPIBaseURL       = "https://127.0.0.1:8443"
	defaultOperationTimeout = 5 * time.Minute
	defaultIPLookupTimeout  = 2 * time.Minute
	defaultIPPollInterval   = 3 * time.Second
)

var ConnectionSchema = []model.ConnFieldSchema{
	{
		Key:         "baseURL",
		Hint:        "Incus/LXD server URL, e.g. https://127.0.0.1:8443.",
		Label:       "Incus API URL",
		Labels:      map[string]string{"en": "Incus API URL"},
		Type:        "text",
		Placeholder: defaultAPIBaseURL + " or unix:///var/lib/incus/unix.socket",
		Default:     defaultAPIBaseURL,
		Required:    true,
	},
	{
		Key:         "clientCert",
		Hint:        "PEM client certificate for mTLS authentication to the Incus server (pair with the client key).",
		Label:       "Client certificate (PEM, \\n escapes ok)",
		Labels:      map[string]string{"en": "Client certificate (PEM, \\n escapes ok)"},
		Type:        "text",
		Placeholder: "-----BEGIN CERTIFICATE-----\\n...",
	},
	{
		Key:         "clientKey",
		Hint:        "PEM client private key matching the client certificate.",
		Label:       "Client key (PEM, \\n escapes ok)",
		Labels:      map[string]string{"en": "Client key (PEM, \\n escapes ok)"},
		Type:        "password",
		Placeholder: "-----BEGIN PRIVATE KEY-----\\n...",
	},
	{
		Key:         "insecureSkipVerify",
		Hint:        "Skip TLS certificate verification for the endpoint (lab only \u2014 prefer a trusted certificate).",
		Label:       "Skip server cert verification",
		Labels:      map[string]string{"en": "Skip server cert verification"},
		Type:        "text",
		Placeholder: "false (true for self-signed homelab setups)",
	},
}

// SettingsSchema declares plugin settings editable in
// Settings → Drydocks (delivered via PluginConfig.Settings at Init).
var SettingsSchema = []model.SettingsFieldSchema{
	{
		Key:          "operationTimeoutSeconds",
		Hint:         "Per-operation API timeout in seconds (create/start/stop/delete and status polling). Raise it on slow networks.",
		Label:        "Operation timeout (seconds)",
		Labels:       map[string]string{"en": "Operation timeout (seconds)"},
		Type:         "number",
		Placeholder:  "300",
		Default:      "300",
		Description:  "Per-operation Incus API timeout (create/start/stop/delete, operation polling).",
		Descriptions: map[string]string{"en": "Per-operation Incus API timeout (create/start/stop/delete, operation polling)."},
	},
	{
		Key:          "ipLookupTimeoutSeconds",
		Hint:         "How long to wait for the VM IP address to appear after boot, in seconds.",
		Label:        "IP lookup timeout (seconds)",
		Labels:       map[string]string{"en": "IP lookup timeout (seconds)"},
		Type:         "number",
		Placeholder:  "120",
		Default:      "120",
		Description:  "Overall budget for GetVMIP while waiting for the instance to report an address.",
		Descriptions: map[string]string{"en": "Overall budget for GetVMIP while waiting for the instance to report an address."},
	},
	{
		Key:          "ipPollIntervalSeconds",
		Hint:         "Delay between IP address polls while waiting for the VM to report an address, in seconds.",
		Label:        "IP poll interval (seconds)",
		Labels:       map[string]string{"en": "IP poll interval (seconds)"},
		Type:         "number",
		Placeholder:  "3",
		Default:      "3",
		Description:  "Delay between instance-state polls during IP lookup.",
		Descriptions: map[string]string{"en": "Delay between instance-state polls during IP lookup."},
	},
}

// AdditionalSchema declares deployment-wide additional fields.
var AdditionalSchema = []model.AdditionalFieldSchema{
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "profile",
			Hint:        "Incus profile applied to instances (must exist on the server).",
			Label:       "Profile",
			Labels:      map[string]string{"en": "Profile"},
			Type:        "text",
			Placeholder: "default",
			Default:     "default",
		},
	},
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "network",
			Hint:        "Incus network to attach instances to (must exist on the server).",
			Label:       "Network",
			Labels:      map[string]string{"en": "Network"},
			Type:        "text",
			Placeholder: "incusbr0 (bridge for eth0)",
		},
	},
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "storagePool",
			Hint:        "Incus storage pool for instance root disks (must exist on the server).",
			Label:       "Storage pool",
			Labels:      map[string]string{"en": "Storage pool"},
			Type:        "text",
			Placeholder: "default (empty = profile default)",
		},
	},
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "maxConcurrentVMOperations",
			Hint:        "How many VM operations this drydock may run in parallel (1 = sequential, safest on small hosts).",
			Label:       "Max concurrent VM operations",
			Labels:      map[string]string{"en": "Max concurrent VM operations"},
			Type:        "number",
			Placeholder: "1",
			Default:     "1",
		},
	},
}

// PerNodeSchema declares per-network/per-disk fields.
var PerNodeSchema = []model.PerNodeFieldSchema{
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "network",
			Hint:        "Incus network to attach instances to (must exist on the server).",
			Label:       "Network",
			Labels:      map[string]string{"en": "Network"},
			Type:        "text",
			Placeholder: "Bridge for this interface (overrides deployment network)",
		},
		Target: model.PerNodeTargetNetwork,
	},
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "storage",
			Hint:        "Storage pool for this disk (overrides the deployment storage pool).",
			Label:       "Storage pool",
			Labels:      map[string]string{"en": "Storage pool"},
			Type:        "text",
			Placeholder: "Pool for this disk (overrides deployment storage pool)",
		},
		Target: model.PerNodeTargetDisk,
	},
}
