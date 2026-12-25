# Durable regional traffic snapshot outbox

## Status

Design contract for the next implementation stage. This document does not enable reporting, ingestion, billing, or network traffic to the central account API.

## Existing primitives and remaining gap

The WDTT data path already maintains per-credential cumulative byte counters and daily buckets. PR #153 preserves the final accepted delta when a credential expires or is deactivated before the periodic flush. PR #155 adds a counter generation that advances when an administrator resets traffic. PR #156 adds a random credential-lifecycle `traffic_session_id`, backfilled for legacy credentials and exposed in the authenticated local admin snapshot.

These values are necessary but not sufficient for crash-safe delivery. The current traffic checkpoint is periodic (about ten seconds); deltas still resident only in memory can be lost on process or host failure before the checkpoint. There is also no central ingestion acknowledgement protocol in this stage.

## Snapshot identity and payload

A report represents one credential lifecycle and one counter generation. Its stable identity is:

- `region_id`: centrally assigned region identifier, never inferred from a client-supplied label;
- `account_id`: centrally verified account binding for this region and credential;
- `traffic_session_id`: random immutable ID created for the local credential lifecycle;
- `counter_generation`: local reset generation;
- `sequence`: monotonically increasing unsigned sequence within the session and generation.

The payload contains cumulative non-negative integer byte counters, not floating-point GB values:

- `uploaded_bytes`: client-to-VPN dataplane bytes;
- `downloaded_bytes`: VPN-dataplane-to-client bytes;
- `observed_at`: UTC timestamp captured by the regional server.

The existing WDTT counters count successful WireGuard datagrams at the tunnel boundary, including tunnel/protocol overhead. They are not decrypted application-payload bytes. A shared legacy password represents account-level aggregate usage; it must not be presented as per-device usage.

The central service must reject malformed identifiers, negative counters, unknown or mismatched region/account bindings, and unauthenticated reports. A report must never be allowed to choose or rebind its own account. On first receipt, the central service binds `(region_id, traffic_session_id)` immutably to the account resolved from the server-owned `(region_id, remote_account_ref)` binding. Later reports for that session use the persisted mapping, even if the account has since moved or the region has been shut down; the region token must remain valid. A shut-down region cannot create new session associations.

## Durable write and replay contract

The local outbox must be part of the same atomic durable checkpoint as the cumulative counters and next sequence number. The central store should separate immutable session-to-account bindings from per-generation stream high-water rows and accepted snapshot digests, so delayed reports from multiple reset generations can be independently validated. Writing counters first and a separate spool file second (or vice versa) creates a crash window in which the two files disagree. Prefer one validated atomic database generation containing:

- credential session ID and counter generation;
- current cumulative counters;
- next sequence;
- pending cumulative snapshot(s) awaiting central acknowledgement.

At each successful traffic checkpoint:

1. Under the existing database lock, capture the cumulative counters for each eligible credential.
2. If the cumulative values changed since the last queued snapshot for that session/generation, allocate the next sequence and create a cumulative snapshot.
3. Persist counters, sequence and pending snapshot together through the existing atomic database persistence path.
4. Only after durable persistence succeeds may the checkpoint be treated as committed.
5. On restart, validate the database and resume delivery of every pending snapshot.

A cumulative snapshot is safe to retry because the central service applies it idempotently. To bound disk growth, the local outbox may coalesce multiple not-yet-acknowledged snapshots for the same `region_id/account_id/session_id/generation` to the highest sequence, but only if the replacement is durably persisted before the older record is removed. Never coalesce across sessions or generations.

Acknowledgement handling:

1. Send the exact persisted snapshot; do not rebuild it from current counters.
2. The central API validates authentication and the immutable region/account binding.
3. The central API stores the highest accepted sequence and cumulative counters in one transaction.
4. A duplicate with the same identity, sequence and payload returns the prior success result.
5. The same identity and sequence with a different payload is a conflict.
6. A lower sequence is stale and cannot roll back usage.
7. A higher sequence computes only the non-negative delta from the prior accepted cumulative counters.
8. The regional agent removes a pending snapshot only after receiving a verifiable acknowledgement for that exact identity, sequence and payload digest; acknowledgement removal is itself durable.

If the response is lost after central commit, retrying the same snapshot must return the same acknowledgement and must not charge the delta twice.

## Reset, deletion and recreation

- An administrator traffic reset increments `counter_generation` before counters are zeroed. The new generation starts with its own sequence space. The central service keeps an independent high-water sequence for every `(region_id, traffic_session_id, counter_generation)` tuple. This allows a delayed pending snapshot from an older generation to arrive after a newer generation without being mistaken for a rollback. A coalesced first report for a generation may have a sequence greater than one; do not require generation values to be consecutive if multiple resets occurred while offline.
- The previous generation's pending snapshots must remain deliverable until acknowledged; reset must not erase the old outbox.
- Deleting a credential must not erase pending reports for its old session. Retain the immutable session metadata until all pending snapshots are acknowledged or an explicit audited retention policy expires them.
- Recreating a credential creates a new `traffic_session_id`, even if the same visible password is reused.
- Password rename preserves the existing session ID.
- Client-state import must not overwrite the destination session ID or its delivery sequence.

## Central account binding and attribution

Before enabling an ingestion endpoint, define a server-owned mapping from region and local credential lifecycle to central account. The regional agent must obtain this mapping through an authenticated control-plane flow and must not accept account IDs from local client requests.

The current legacy regional adapter provisions one deterministic local password per account, not one per central device. Reports from that credential therefore represent account-level aggregate traffic. Per-device accounting requires distinct per-device credentials or an independently trusted peer-to-device mapping; do not derive it from a client-reported device ID.

## Retry, backoff and operational limits

- Retry transient network errors, timeouts, 429 and 5xx responses with bounded exponential backoff and jitter.
- Honor `Retry-After` when valid.
- Treat authentication failures, unknown bindings, payload conflicts and schema errors as visible non-retryable operational faults; do not silently discard the pending snapshot.
- Bound request size, pending queue size, retained history and retry concurrency. Queue saturation must stop creating unbounded files and raise an operational alert; it must not silently mark data delivered.
- Use TLS with certificate verification and authenticated regional credentials. Do not log bearer tokens or secret material.
- Expose pending count, oldest pending age, last successful acknowledgement, last error class and checkpoint age through safe diagnostics.

## Billing safety gates

This outbox is reporting infrastructure only. It must not debit balances or alter access eligibility.

Do not use client-side Android or Windows counters as authoritative billing input. Do not enable pay-as-you-go until central ingestion, binding validation, replay/conflict handling, durable acknowledgement, reset/deletion behavior, reconciliation, and the interaction with the existing `past_due` provisioning gate have all been implemented and tested.

The current `past_due` gate must not be weakened as a shortcut. If pay-as-you-go is later enabled, it needs an explicit feature-gated eligibility policy and a server-side balance/quota lease that prevents a remote agent from granting access based on stale authorization.

## Required tests before implementation is considered complete

### Local persistence
- Restart restores pending snapshots byte-for-byte, including sequence and payload digest.
- A failed atomic write leaves the prior database generation intact and does not advance the committed sequence.
- Acknowledgement removal is durable and cannot remove a newer pending snapshot.
- Coalescing keeps the highest sequence and never crosses session or generation boundaries.
- Credential rename preserves identity; deletion/recreation produces a new identity while old pending reports remain.
- Reset increments generation, zeroes the new counters, and preserves pending reports from the previous generation.
- Corrupt or symlinked outbox/database state fails closed without deleting pending data.

### Central ingestion
- Exact retry is idempotent.
- Same sequence with different payload conflicts.
- Lower sequence is rejected as stale.
- Higher cumulative sequence applies only the delta once.
- Unknown region/account/session binding is rejected.
- Concurrent duplicate requests cannot double-apply usage.
- Reset generation and recreated session are accepted as distinct counter streams.
- Integer overflow and negative values are rejected.

### End-to-end recovery
- Crash after durable enqueue but before send replays the same snapshot.
- Crash after central commit but before local acknowledgement replays safely.
- Temporary region/API outage retains pending data and resumes after recovery.
- Queue pressure and permanent authorization failures are observable and do not silently drop usage.

## Delivery order

1. Implement and test the local atomic snapshot/outbox state model.
2. Add authenticated central ingestion with immutable binding and transactional idempotency.
3. Add regional-agent retry and acknowledgement persistence.
4. Run fault-injection and multi-region integration tests with isolated test credentials.
5. Only then design a separately gated billing settlement flow.

No production server, central account, payment balance, or active subscription may be changed by these development steps.


## Reset and credential deletion journals

The local WDTT database must preserve the final cumulative totals when an administrator resets traffic or deletes a credential. For a reset, append the old generation's non-zero totals before zeroing the counters and incrementing `traffic_generation`. For credential deletion, move all pending generations and the current non-zero totals into a tombstone keyed by a one-way hash of the derived credential; do not retain the plaintext VPN password in the tombstone.

The region agent reads both active credential history and deleted-credential tombstones from one local admin snapshot. It reports each finalized generation through the same per-session/per-generation outbox stream. Only after central acceptance, exact duplicate acknowledgement, or a stale acknowledgement proving that a higher sequence is already stored may it invoke the session-bound local acknowledgement command. Acknowledgements for an older session must never prune a recreated credential's history.

The local reset journal is bounded to 24 unacknowledged generations per credential and 96 deleted-credential tombstones per region. If a bound is reached, reset/deletion fails closed instead of silently discarding unreported counters. The region agent's local admin response remains bounded for the 400-account deployment target.

The remaining durability boundary is the WDTT server's periodic in-memory traffic checkpoint. The reset/deletion journal protects all counters already present in the persisted database; bytes accumulated after the last checkpoint can still be lost if the server or host fails abruptly before that checkpoint.
