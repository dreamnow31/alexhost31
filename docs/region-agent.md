# AlexHost31 regional agent

The regional agent is a small local HTTP service that exposes a narrowly scoped account-provisioning API over the existing WDTT admin socket. It does not expose the WDTT admin socket itself and never accepts arbitrary admin commands.

## Operations

- `GET /healthz`: process health only; no secrets or server details.
- `GET /v1/capabilities`: authenticated, metadata-only capability handshake. Reports agent/contract versions and an empty protocol list until adapters are implemented and verified.
- `POST /v1/accounts/provision`: idempotently creates or renews a region-local client and returns its connection credential, ports and public IP. `expires_at: 0` explicitly means a perpetual account; positive Unix timestamps are finite expiries.
- `GET /v1/accounts/{accountRef}/connection`: returns the same connection details for an existing account.
- `POST /v1/accounts/deactivate` and `POST /v1/accounts/activate`: change the region-local client's access state.
- `POST /v1/accounts/{accountRef}/speed-limit`: optionally apply an account-wide speed limit through the daemon-owned local provisioning socket. The JSON body contains a UUID `operation_id`, UUID `device_id`, and `speed_mbps`; retries must reuse the same operation ID and identical values. The response reports the durable operation state. A fresh commit response also includes the number of affected VPN entries; an idempotent retry of an already committed operation may omit that count.

All operations except `/healthz` require the region Bearer token. The listener is restricted to a loopback IP; expose it remotely only through a TLS reverse proxy. The service has no arbitrary shell/command endpoint.

## Stable per-region credentials

The agent derives the 16-character WDTT client password deterministically from the account UUID using HMAC-SHA256 and a per-region account derivation key. This makes provisioning idempotent and avoids storing a plaintext VPN password in the central account database. Keep `ALEXHOST31_REGION_ACCOUNT_KEY_BASE64` stable for the lifetime of the region; rotating it requires a controlled credential migration.

The separate `ALEXHOST31_REGION_AGENT_TOKEN` authenticates central heartbeat requests and incoming regional API calls. The central registry stores only its SHA-256 hash in `regions.agent_token_hash`. Use a unique random token for each region.

## Required environment

- `ALEXHOST31_REGION_AGENT_TOKEN`: random 32–256 character token.
- `ALEXHOST31_REGION_ACCOUNT_KEY_BASE64`: base64-encoded random key, at least 32 bytes.
- `ALEXHOST31_WDTT_CONFIG_DIR`: defaults to `/etc/wdtt`.
- `ALEXHOST31_WDTT_ADMIN_BINARY`: defaults to `/usr/local/bin/wdtt-server`.
- `ALEXHOST31_LOCAL_PROVISIONING_SOCKET`: optional absolute path to the daemon's local speed-policy socket; unset by default (feature disabled).
- `ALEXHOST31_REGION_AGENT_LISTEN`: defaults to `127.0.0.1:8787`; non-loopback binds are rejected.
- `ALEXHOST31_CENTRAL_API_URL`: HTTPS URL of the central Account API.
- `ALEXHOST31_REGION_ID`: ID matching the central `regions` row.

The agent reads the existing main admin password from `passwords.json` only after verifying that the config directory and file are private, regular, non-symlink paths. It passes the password to the local WDTT admin command over stdin, never in process arguments or logs. Run the service with the permissions required to access the protected config and WDTT admin socket.

## Local account speed policy

The speed-policy endpoint is disabled unless `ALEXHOST31_LOCAL_PROVISIONING_SOCKET` is configured. The value must be the canonical absolute path of the WDTT daemon's `provisioning.sock`. The daemon socket is opt-in (`--enable-local-provisioning`), mode `0600`, and located in a private parent directory. The agent must run with the same effective UID authorized by the daemon's Unix peer-credential check. Do not expose this socket over TCP or mount it into untrusted containers.

The agent performs `prepare` followed by `commit` using the caller's stable operation UUID. If a commit is interrupted, retry the same HTTP request with the same operation ID; the durable daemon journal resumes the idempotent operation. The endpoint changes speed policy only: it does not create WireGuard peers, allocate addresses, or migrate an account. A successful response means the daemon committed the speed policy, not that VPN location migration is complete.

## Enabling the daemon socket on a disposable staging region

The WDTT installer keeps the local provisioning socket disabled by default. To
opt in on a disposable staging host, pass `--enable-local-provisioning` to the
standalone `install` or `adopt-android` operation. The installer then adds
`-enable-local-provisioning` to the generated `wdtt.service` command line.
Without that explicit option, the generated unit does not start the socket.

For the standard `/etc/wdtt` configuration directory, the socket path is
`/run/wdtt/provisioning.sock`. Set
`ALEXHOST31_LOCAL_PROVISIONING_SOCKET=/run/wdtt/provisioning.sock` in the
region-agent environment file. The supplied
`deploy/systemd/alexhost31-region-agent.service` runs as `root`; the
installer-generated `wdtt.service` omits `User=` and therefore also runs as
root under systemd's default. Verify the effective UID and socket ownership on
the actual staging host before enabling the agent endpoint.

Do not enable this on production as part of installation or upgrade unless the
agent service identity, socket path, rollback plan and disposable staging
verification have already been confirmed. This option only opens the local
mode-0600 Unix socket; it does not expose a TCP listener or provision peers.

## Capability handshake

`GET /v1/capabilities` requires the region Bearer token and returns the configured `ALEXHOST31_REGION_ID`, agent version, contract version and installed/verified protocol adapters. The current implementation uses contract version 2 for the explicit perpetual-expiry value, returns an empty `protocols` array until a per-device configuration adapter is verified, and includes `speed_policy: true` only when the opt-in local speed-policy socket is configured: the legacy WDTT account/password implementation is not a VK TURN Proxy per-device adapter, so it must not be advertised as one. A mode may be listed only after its adapter is implemented and its upstream and non-production regional integration tests pass.

## Heartbeats

When central URL and region ID are configured, the agent sends an authenticated heartbeat immediately and every 30 seconds. It reports server load, active password count, configured capacity and agent version. The central API marks a region offline when heartbeats are older than 120 seconds.

## Build

```bash
go build -o region-agent ./cmd/region-agent
go test ./regionagent ./cmd/region-agent
```

This PR adds the agent binary and API contract, but does not install or start it on any VPS. The central Account API now has an opt-in durable move queue, coordinator and recovery worker; the feature flag remains off by default. Before use, deploy the agent to a disposable staging region, configure a unique token and derivation key, put it behind HTTPS, and verify create/renew/disable/enable, expiry semantics and heartbeat behavior. The configured WDTT admin executor must be tested against the actual installed WDTT binary; fake-executor unit tests do not establish live compatibility.


## Subscription expiry contract

The central account database treats a subscription with `ends_at IS NULL` as perpetual. The migration journal snapshots this value: finite expiries remain fixed for the duration of a move, while a perpetual subscription is sent to the agent as `expires_at: 0`. The WDTT account representation uses zero expiry for a non-expiring credential; the agent passes `--expires-at=0` to its configured admin executor and verifies that the returned account still has zero expiry. Negative timestamps and expired finite timestamps are rejected.

Before staging activation, verify that the installed WDTT admin executor supports setting an existing account's expiry to zero and creating a new account with zero expiry. The automated agent tests validate the command contract using a fake executor; they do not prove compatibility with a live WDTT binary.
