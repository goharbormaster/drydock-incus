# Incus Drydock

<a href="#contributors"><img src="https://img.shields.io/badge/all_contributors-0-orange.svg?style=flat-square" alt="All Contributors"></a>

Provisions Kubernetes nodes as Incus (LXD) instances via the Incus REST API — system containers by default, or VMs when the image alias is a VM image.

The deploy form's **template** is the image alias (e.g. `images:ubuntu/24.04/cloud`). CPU/RAM map to `limits.cpu`/`limits.memory`; networks map to NIC devices; disks map to root/extra disk devices on a storage pool.

## Installation via HarborMaster CLI

Install this drydock into HarborMaster from its GitHub release
(SHA-256-verified) with one command:

```bash
harbormaster drydock install goharbormaster/drydock-incus
# or by bare name via the plugin index (latest release):
harbormaster drydock install incus
```

Requires the `drydocks:manage` permission on the HarborMaster server.
Afterwards the plugin appears in the Drydocks view with its connection
settings. Building from source is covered below.

## Prerequisites

1. An Incus server (local or remote) with:
   - a profile for the nodes (default `default` works; the profile provides the root disk device and outbound networking as needed),
   - a bridge network (default `incusbr0`) or the network named in the fields below,
   - (for HTTPS) a client certificate trusted by the server (`incus config trust add`).
2. The image must boot with SSH for the configured provision user (cloud images include cloud-init; system containers need an sshd in the image).

## Connection fields

| Field | Required | Description |
|---|---|---|
| `baseURL` | yes | `https://<host>:8443` or `unix:///var/lib/incus/unix.socket` (local socket, no certs needed) |
| `clientCert` | with key | Client certificate PEM for HTTPS auth (`\n` escapes accepted) |
| `clientKey` | with cert | Client key PEM (`\n` escapes accepted) |
| `insecureSkipVerify` | no | `true` to skip server certificate verification (self-signed homelab setups) |

## Additional fields

| Field | Default | Description |
|---|---|---|
| `profile` | `default` | Incus profile applied to created instances |
| `network` | `incusbr0` | Default bridge for NIC devices |
| `storagePool` | profile default | Storage pool for root/additional disks |
| `maxConcurrentVMOperations` | `1` | Host-level cap on parallel VM operations |

Per-node fields: `network` (per-NIC bridge override) and `storage` (per-disk pool override).

## Plugin settings (Settings → Drydocks)

`operationTimeoutSeconds` (300), `ipLookupTimeoutSeconds` (120), `ipPollIntervalSeconds` (3).

## Behavior & limitations

- **CreateVM** creates the instance from the image alias, applies limits/devices, waits for the create operation, and starts it. Re-running without `force` resumes (starts) the existing instance; `force` deletes and recreates.
- **GetVMIP** polls instance state for the first global IPv4 address (eth0 preferred).
- **Disks:** the first disk sizes the root device; further disks become additional disk devices mounted at `/mnt/data<N>` — guest-side disk preparation treats them like any extra block device.
- **VIP:** handled by kube-vip inside the cluster, as with other drydocks.
- Instance names must be valid Incus names (HarborMaster node names already are).

## Build & install

Built by `cmd/tools/buildplugins` into `plugins/drydocks/<os>/<arch>/incus.hdp` (+ this README as `incus.md`) like every plugin, or upload the binary in the Drydocks view / `harbormaster drydock install`. Note the plugin process must be able to reach the Incus API (socket permissions / network route).


## Contributors

<!-- ALL-CONTRIBUTORS-LIST:START - Do not remove or modify this section -->
<!-- prettier-ignore-start -->
<!-- markdownlint-disable -->
<!-- markdownlint-restore -->
<!-- prettier-ignore-end -->

<!-- ALL-CONTRIBUTORS-LIST:END -->

This project follows the [all-contributors](https://github.com/all-contributors/all-contributors) specification. Contributions of any kind welcome!
