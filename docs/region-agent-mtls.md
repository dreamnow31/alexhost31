# Private region-agent mTLS channel

Status: Draft implementation. The region-agent binary and central mTLS client are optional build targets; the installer does not install or enable the agent service.

## Trust model

- The central Account API connects to a region-agent HTTPS endpoint over a private network.
- TLS 1.3 or newer is required. The central client presents a region-control client certificate; the agent requires and verifies that certificate against its configured CA bundle.
- The agent additionally checks the exact central SPIFFE URI SAN (default: `spiffe://alexhost31/control-plane`). A certificate from the trusted CA with a different URI is rejected.
- The central client validates the region server certificate against its configured root CA and DNS server name, and also requires the exact region SPIFFE URI SAN `spiffe://alexhost31/region/{region-id}`. A trusted certificate for a different region is rejected. It disables environment proxies and does not follow redirects.
- Every request includes the immutable region ID, operation ID, account ID, device ID and one of the explicit actions. The agent checks that the requested region matches its own configured region before calling the local daemon.
- The agent uses only the configured local Unix socket path. Requests cannot supply a socket path, URL, shell command or filesystem path.

## Build and configuration

Build with:

```sh
go build -o region-agent ./cmd/region-agent
```

The service requires explicit values for:
- `-listen`: private or loopback IP and port; wildcard and public addresses are rejected.
- `-region-id`: the exact region identifier registered centrally.
- `-socket`: local daemon socket (default `/run/wdtt/provisioning.sock`).
- `-tls-cert` and `-tls-key`: the region server certificate and private key. The certificate must contain the region SPIFFE URI SAN `spiffe://alexhost31/region/{region-id}`; the key must be a regular, non-symlink file with mode 0600 or stricter.
- `-client-ca`: CA bundle used to verify central client certificates.
- `-client-spiffe-id`: exact URI SAN expected on the central client certificate.

The agent must run under the same effective UID as the VPN daemon while the local socket is mode 0600. The current canonical installer runs the daemon as root; do not weaken the socket permissions to make a differently privileged agent work. Align service identities explicitly before deployment.

## Implemented routes

- `POST /v1/provisioning/prepare`
- `POST /v1/provisioning/status`
- `POST /v1/provisioning/abort`
- `POST /v1/provisioning/commit`

All routes require mTLS and strict bounded JSON. `prepare`, `status` and `abort` map to the daemon's local protocol. `commit` is forwarded but the daemon currently rejects it with `provisioning_action_not_enabled`; no active access or WireGuard peer is created by this agent.

Responses contain only state, safe error codes, reserved IP and public key. Private keys, access passwords, TLS credentials and full VPN profiles are never returned by generic status.

## Central region registry and credentials

Migration `011_region_agent_mtls_config.sql` adds `agent_base_url`,
`agent_tls_server_name` and `agent_enabled` to the central `regions` table.
The enable flag defaults to false. The Account API fails closed when the region
is disabled, unavailable, offline or under maintenance.

The central credential directory is configured by the caller and uses this
layout:

```text
/etc/alexhost31/region-agents/
  de-1/                 # directory mode 0700
    client.crt
    client.key          # regular file, mode 0600 or stricter
    ca.pem
```

The central router resolves the endpoint and reads the region-scoped identity
on each call so certificate rotation takes effect without a process restart.
Credential directories must be private, and files must be regular non-symlink
files within the size limit. The mTLS router is an internal library component;
no public account route invokes it yet.

## Not enabled by this Draft

- The installer does not add a systemd unit or open a firewall port.
- The central Account API does not yet invoke the mTLS router from a user-facing provisioning flow.
- Certificate issuance, rotation, revocation and secret-file deployment must be configured by the operator before any non-production integration test.
- No production region or VPN server is contacted by CI.
