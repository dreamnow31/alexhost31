# AlexHost31 regional agent

The regional agent is a small local HTTP service that exposes a narrowly scoped account-provisioning API over the existing WDTT admin socket. It does not expose the WDTT admin socket itself and never accepts arbitrary admin commands.

## Operations

- `GET /healthz`: process health only; no secrets or server details.
- `GET /v1/capabilities`: authenticated, metadata-only capability handshake. Reports agent/contract versions and an empty protocol list until adapters are implemented and verified.
- `POST /v1/accounts/provision`: idempotently creates or renews a region-local client and returns its connection credential, ports and public IP. `expires_at: 0` explicitly means a perpetual account; positive Unix timestamps are finite expiries.
- `GET /v1/accounts/{accountRef}/connection`: returns the same connection details for an existing account.
- `POST /v1/accounts/deactivate` and `POST /v1/accounts/activate`: change the region-local client's access state.

All operations except `/healthz` require the region Bearer token. The listener is restricted to a loopback IP; expose it remotely only through a TLS reverse proxy. The service has no arbitrary shell/command endpoint.

## Stable per-region credentials

The agent derives the 16-character WDTT client password deterministically from the account UUID using HMAC-SHA256 and a per-region account derivation key. This makes provisioning idempotent and avoids storing a plaintext VPN password in the central account database. Keep `ALEXHOST31_REGION_ACCOUNT_KEY_BASE64` stable for the lifetime of the region; rotating it requires a controlled credential migration.

The separate `ALEXHOST31_REGION_AGENT_TOKEN` authenticates central heartbeat requests and incoming regional API calls. The central registry stores only its SHA-256 hash in `regions.agent_token_hash`. Use a unique random token for each region.

## Required environment

- `ALEXHOST31_REGION_AGENT_TOKEN`: random 32–256 character token.
- `ALEXHOST31_REGION_ACCOUNT_KEY_BASE64`: base64-encoded random key, at least 32 bytes.
- `ALEXHOST31_WDTT_CONFIG_DIR`: defaults to `/etc/wdtt`.
- `ALEXHOST31_WDTT_ADMIN_BINARY`: defaults to `/usr/local/bin/wdtt-server`.
- `ALEXHOST31_REGION_AGENT_LISTEN`: defaults to `127.0.0.1:8787`; non-loopback binds are rejected.
- `ALEXHOST31_CENTRAL_API_URL`: HTTPS URL of the central Account API.
- `ALEXHOST31_REGION_ID`: ID matching the central `regions` row.

The agent reads the existing main admin password from `passwords.json` only after verifying that the config directory and file are private, regular, non-symlink paths. It passes the password to the local WDTT admin command over stdin, never in process arguments or logs. Run the service with the permissions required to access the protected config and WDTT admin socket.

## Capability handshake

`GET /v1/capabilities` requires the region Bearer token and returns the configured `ALEXHOST31_REGION_ID`, agent version, contract version and installed/verified protocol adapters. The current implementation uses contract version 2 for the explicit perpetual-expiry value and deliberately returns an empty `protocols` array: the legacy WDTT account/password implementation is not a VK TURN Proxy per-device adapter, so it must not be advertised as one. A mode may be listed only after its adapter is implemented and its upstream and non-production regional integration tests pass.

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


## Server-authoritative traffic reporting

When `ALEXHOST31_CENTRAL_API_URL` and `ALEXHOST31_REGION_ID` are configured, the agent periodically:
1. fetches the region's server-owned account binding references from the authenticated central API;
2. runs one read-only WDTT admin `list` operation and selects only credentials derived from those account references;
3. records cumulative tunnel counters with the credential's stable `traffic_session_id` and `traffic_generation`;
4. persists the newest cumulative snapshot in a private local outbox before attempting delivery;
5. retries pending snapshots until the central API acknowledges the exact sequence, an idempotent duplicate, or a superseded stale sequence.

The outbox is stored at `ALEXHOST31_REGION_AGENT_STATE_DIR/traffic-outbox.json`; the default is `/var/lib/alexhost31-region-agent/traffic-outbox.json`. The systemd unit provisions this as a private `StateDirectory` (mode 0700), and the outbox file is mode 0600. Set `ALEXHOST31_REGION_AGENT_STATE_DIR` only when using a different persistent, private directory. Do not place it on ephemeral storage.

Outbox snapshots are cumulative and coalesced only within the same account, credential session and counter generation. Acknowledgements remove only the exact pending snapshot; an acknowledgement for an older in-flight sequence cannot erase a newer coalesced snapshot. Pending reports from earlier reset generations and recreated credentials remain separate until acknowledged. WDTT now journals each non-empty generation when an administrator resets traffic; the agent reports those finalized generations and calls the session-bound `ack-traffic-generation` admin command only after central acknowledgement. If local cleanup fails after the outbox acknowledgement, the agent recognizes the already-acknowledged counters on the next poll and retries cleanup. WDTT refuses a further reset when 24 finalized generations remain unacknowledged, rather than silently discarding their counters. Deleting a credential moves its pending generations and current non-zero totals into a tombstone keyed by a one-way hash of the derived credential; the agent can still report and acknowledge those generations after the active credential has been removed. Automatic expiry/retention purge uses the same tombstone path and leaves the credential in place if the bounded journal cannot accept its final counters. To keep the local admin response bounded for 400-account regions, at most 96 deleted-credential tombstones are retained; deletion fails closed when that journal is full.

The reporting path uses server-side WDTT counters. `uploaded_bytes` maps to client-to-VPN bytes (`UpBytes`); `downloaded_bytes` maps to VPN-to-client bytes (`DownBytes`). These counters include WireGuard/tunnel overhead and are account-level aggregates when the legacy region adapter shares one credential per account. They are not per-device application payload.

Regional reporting also aggregates accepted cumulative deltas into the account's monthly `traffic_usage` total in the same PostgreSQL transaction as the stream high-water mark. It does not change subscription state, access eligibility, balances, or billing. WDTT checkpoints dirty traffic counters independently of the 10-second statistics log, at a 1-second interval, using its atomic database persistence. This reduces—but does not eliminate—the abrupt-failure window: traffic still resident only in memory between checkpoints can be lost. The regional outbox protects snapshots after the agent observes and durably records them.


**Binding-retention requirement:** keep the server-owned region/account binding row until the first traffic snapshot for each credential session has been accepted centrally. That first accepted snapshot creates the immutable session-to-account mapping. After that association exists, the region binding may be disabled or removed; the central binding-discovery endpoint continues returning the historical session reference so the agent can flush final counters.
