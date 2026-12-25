# Server-authoritative traffic accounting and pay-as-you-go billing

## Status

Design contract only. This document does not enable traffic billing, add an ingestion endpoint, change a tariff, or alter any VPN server. The current clients expose local/session traffic statistics, but those values are not an authoritative billing source. The production region-agent command currently installs no verified per-device VPN adapter, so per-device server counters are not yet available through the regional provisioning contract.

The existing PostgreSQL schema does contain a legacy `traffic_usage` table keyed only by `(account_id, period_start)`, and `SummaryForToken` reads its monthly `bytes_used` value. In the reviewed repository paths, no trusted server-side writer or ingestion endpoint for that table was found. It therefore must not be treated as evidence that authoritative metering is already operational; it also cannot attribute usage to individual devices.

## Goals

- Meter bytes at the VPN server or trusted regional dataplane, not from a customer-controlled client.
- Attribute usage to an immutable account, device, configuration and region identity.
- Accept delayed and repeated reports without double-counting.
- Preserve exact byte totals across agent restarts and report retries.
- Support a disabled-by-default pay-as-you-go mode for customers without an active paid subscription.
- Charge the account balance proportionally to actual transferred bytes, using decimal GB: 1 GB = 1,000,000,000 bytes.
- Keep the rate and mode switch configurable by an authorized administrator.
- Stop billable customer data traffic when the balance cannot cover further usage; never let control-plane recovery and payment operations be blocked by the data-plane quota gate.

## Non-goals

- Treating Android/Windows UI counters, client logs, TUN counters or client-supplied values as billable evidence.
- Counting WireGuard handshakes, keepalives, agent control RPCs or unrelated host traffic as customer payload.
- Inferring per-device usage from a shared legacy WDTT account/password.
- Enabling a protocol mode before its adapter is implemented, verified against the exact upstream client, and tested in a non-production region.
- Retroactively charging traffic from before the metering feature was enabled.

## Trust boundary and authoritative source

The regional dataplane is the measurement authority. The current WDTT server already records server-observed byte counters per client credential: the data path records successful client-to-WireGuard and WireGuard-to-client datagram writes, aggregates them in the in-memory access runtime, flushes them into each credential's `DownBytes`/`UpBytes` and daily traffic buckets, and exposes those values through the local authenticated admin `list`/`details` responses. This is a useful existing measurement source; the earlier assumption that no server-side counters existed was too broad.

These counters are not yet a safe central billing feed. They are keyed by WDTT client password rather than central account/device/configuration IDs; the current regional agent provisions one deterministic legacy password per account, not one credential per central device; there is no authenticated central ingestion endpoint or report acknowledgement/replay protocol; the periodic local checkpoint is approximately 10 seconds; and `addTrafficLocked` declines to persist pending bytes if the password has become expired or deactivated before flush. A server crash before flush can also lose the in-memory pending delta. The counters count bytes at the tunnel datagram boundary (including tunnel/protocol overhead), not decrypted application payload bytes. These semantics must be explicitly adopted or changed before billing.

The next implementation should preserve and harden this source rather than trust client counters: define an immutable mapping from region + credential generation to central account/device/configuration; add durable server-side usage checkpoints/outbox records before acknowledging them; preserve final pending usage across expiry/deactivation and restart; expose monotonic generation/sequence snapshots; and forward them through authenticated, idempotent regional ingestion. If a single legacy credential is shared across devices, report only an explicitly account-scoped aggregate. Per-device billing requires distinct credentials or a trustworthy dataplane peer-to-device mapping; never infer device attribution from a shared password.

The central API authenticates each regional report using the region's existing authenticated control-plane identity, verifies the credential/configuration is assigned to that region and account/device tuple, and verifies the configuration/device is eligible for billable service. Customer apps never submit usage reports.

## Reporting contract

A report represents a cumulative counter snapshot for one immutable dataplane session:

- `region_id`
- `configuration_id`
- `account_id`
- `device_id`
- `adapter_id` and `adapter_version`
- `session_id`: a fresh unpredictable identifier for each credential/peer lifecycle; it changes when the underlying credential or peer is recreated
- `counter_generation`: persisted reset generation for the credential. The current WDTT follow-up [PR #155](https://github.com/dreamnow31/alexhost31/pull/155) adds a `traffic_generation` field that increments on an explicit traffic-counter reset and is exposed by admin snapshots. A generation change is a new counter epoch, not a negative delta.
- `sequence`: positive, strictly increasing within a session and counter generation
- `observed_at`: UTC timestamp from the regional agent
- `uploaded_bytes` and `downloaded_bytes`: non-negative cumulative counters measured at a declared dataplane boundary. The adapter reports the boundary and whether protocol/tunnel overhead is included; it must not label tunnel-datagram bytes as application payload.
- `counter_epoch` or source generation, if the dataplane provides one

The report must be authenticated and integrity-protected in transit. The central API must not trust the agent's wall clock for ordering; ordering is based on session identity and sequence. A replay of the same (region, configuration, session, counter_generation, sequence) with identical counters is a no-op. Reuse of that key with different values is a conflict and must be rejected and audited. A lower sequence is stale and must not reduce totals. A new session is accepted only through an authenticated configuration/peer lifecycle event; a new counter generation is accepted only as an explicit reset boundary and must never erase previously accumulated usage. A deleted-and-recreated credential must receive a new session identity even if its visible account reference is unchanged.

The agent should report frequently enough to bound unpaid exposure, but batching and retry intervals must be configurable. The system must retain the latest accepted snapshot durably at the region, retry until acknowledged, and reconcile after reconnect before generating a new session. Central ingestion returns the accepted sequence and a stable result code; it never asks the agent to resend secrets.

## Counter semantics and aggregation

Use integer bytes end-to-end. Define direction once and keep it consistent: `uploaded_bytes` means bytes sent by the client into the VPN dataplane; `downloaded_bytes` means bytes delivered by the VPN dataplane to the client. The current WDTT counters observe successful WireGuard datagrams at the server boundary, so they include tunnel/protocol overhead and are not decrypted application-payload measurements. Declare this as the counter scope and retain it consistently for a configuration generation. If a selected dataplane reports the opposite perspective, its adapter must normalize before reporting. Unless an administrator explicitly configures a different policy, billable bytes are the checked sum of upload and download deltas.

For each session, central ingestion computes deltas from the previous accepted cumulative snapshot. Deltas must be non-negative and checked for integer overflow. Session totals are accumulated into immutable usage entries keyed by the report identity; no floating-point arithmetic is used for bytes or money.

Traffic usage must be queryable by account, device, configuration, region and billing period. The account-level total is the sum of accepted per-device deltas. The UI may display rounded MB/GB, but billing uses raw integer bytes. Monthly usage windows use UTC and an explicit period boundary; late reports are assigned according to their observed/ingestion policy, which must be fixed and documented before rollout.

## Pay-as-you-go charge model

The feature is off by default. Configuration is stored centrally and changed only by an authorized administrator:

- `enabled`: boolean
- `price_per_gb_kopecks`: non-negative integer rate
- `billing_unit_bytes`: fixed at 1,000,000,000 (decimal GB)
- `effective_at`: UTC timestamp for auditable rate changes
- `version`: monotonic settings version

For an eligible account without an active paid/trial subscription, calculate the charge using exact integer arithmetic. For a billing interval with `delta_bytes` and rate `price_per_gb_kopecks`, the unrounded amount is:

`delta_bytes * price_per_gb_kopecks / 1,000,000,000`

Do not round each report independently: doing so can overcharge or undercharge due to frequent small reports. Maintain a per-account/device byte remainder (or a numerator remainder in byte-kopek units) across reports and charge only whole kopecks when the accumulated amount crosses a kopeck boundary. Use checked integer arithmetic (or a sufficiently wide numeric type in PostgreSQL) and define overflow limits.

Every charge must be atomic with:
1. the accepted usage delta and its idempotency key;
2. the account balance/ledger debit;
3. the remainder update;
4. the billing period attribution.

Use a unique ledger reference derived from the usage batch/settlement period so retries cannot charge twice. If the balance is insufficient, do not record a partial debit that leaves accounting ambiguous. Atomically mark the account/device quota as blocked and retain the uncharged usage/debt state for reconciliation. The policy for top-up recovery must be explicit: after a successful top-up, settle outstanding usage according to the configured policy before reopening traffic. Never silently discard accrued usage.

When the feature is disabled, reports may continue to be retained for operational diagnostics only if explicitly configured, but they must not create charges. Turning the feature off must not erase already accepted usage, ledger entries, or outstanding debt. Rate changes apply prospectively at a clearly recorded effective boundary; never reprice previously accepted bytes.

## Eligibility and enforcement

The central billing state is authoritative for account subscription, device status, available balance and feature settings. The regional data plane must enforce a short-lived signed or online authorization lease for each device/configuration. A central outbox claim-time check alone is insufficient because billing may change after the worker claims an operation but before the region applies it.

The lease must bind account, device, configuration, region, protocol mode, configuration version, eligibility state, quota state, issued-at and expiry. The region must fail closed for customer payload when the lease expires or a newer revocation/blocked state is received. Control-plane endpoints required for status, reconciliation, payment recovery and revocation must remain reachable while customer payload is blocked.

A billing status change, device revocation, subscription expiry, insufficient balance, or administrator disable must trigger a durable region update. A lost response is reconciled by stable operation ID and current region status. Stale activation must never override a newer block or revocation.

## Required tests

### Ingestion
- Authenticated report accepted for the exact active region/configuration/account/device tuple.
- Invalid token, wrong region, cross-account/device/configuration mismatch and unknown adapter rejected.
- Duplicate identical report is a no-op; duplicate key with different counters is rejected.
- Out-of-order sequence, decreasing counters, negative values, overflow and malformed timestamps rejected.
- New session requires an authorized reset boundary.
- Agent restart and retry do not lose or double-count cumulative deltas.

### Billing
- Decimal GB unit is exactly 1,000,000,000 bytes.
- Many small reports produce the same total charge as one combined report.
- Remainder survives restarts and rate boundaries.
- Duplicate ingestion and settlement cannot create duplicate ledger debits.
- Insufficient balance blocks payload without blocking payment/recovery control traffic.
- Top-up recovery settles outstanding usage according to policy before unblocking.
- Disabled mode creates no charges; re-enabling does not reprice old usage.
- Rate changes are prospective and auditable.

### Regional enforcement
- Expired authorization lease fails closed for customer payload.
- Stale activation cannot override blocked, revoked or newer configuration state.
- Lost response is reconciled by operation ID without duplicate resources.
- Shared legacy credentials cannot be mistaken for per-device counters.

## Rollout gates

1. Implement and verify one per-device dataplane adapter in a disposable staging region.
2. Prove counter semantics against the actual VPN server, including restart/reset and peer replacement.
3. Implement authenticated central ingestion, idempotent storage and reconciliation tests.
4. Implement exact arithmetic, ledger settlement and administrator settings with feature flag disabled by default.
5. Implement regional short-lived eligibility/quota leases and prove fail-closed behavior.
6. Run staging load, outage, retry, top-up and revocation tests.
7. Only then consider an explicitly approved production rollout. No production service, database, DNS, client release or customer balance is changed by this design.
