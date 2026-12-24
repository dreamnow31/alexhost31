# Regional agent operation journal contract

This document defines the durable state required before a regional agent may advertise a verified per-device configuration adapter. It is a storage and adapter conformance contract, not an implementation or activation switch.

## Required invariants

The journal is scoped to one region and must survive process restart, machine restart, and an interrupted request. An adapter must fail closed if its journal cannot be opened, read, or durably updated. A volatile map, process mutex, or HTTP worker lease is not a substitute for this journal.

### 1. Operation identity and replay

For every accepted request, persist at least:

- `operation_id` (globally unique UUID);
- `configuration_id`;
- operation name (`prepare`, `validate`, `activate`, `deactivate`, `revoke`, or `status`);
- `config_version`;
- a SHA-256 request fingerprint;
- state (`pending` or `completed`);
- the completed result needed to reproduce the original HTTP response;
- creation and update timestamps.

The fingerprint must cover the operation name and the complete validated request, including account, device, region, protocol mode, config version, and normalized metadata. Canonicalize JSON metadata before hashing so key order and insignificant whitespace do not change identity. Do not include credentials or generated secrets in logs or diagnostic output.

For a previously seen `operation_id`:

- same fingerprint + completed: return the stored result without repeating side effects;
- same fingerprint + pending: resume/reconcile the same operation using the same idempotency key; never create a second logical operation;
- different fingerprint: reject with a conflict and do not call the protocol adapter.

Persist the pending record before any external side effect. Persist the completed result only after the adapter has confirmed the operation. If the process crashes after the side effect but before completion is persisted, replay may call the adapter again; therefore the underlying protocol adapter must itself durably deduplicate by `operation_id`. The journal and protocol adapter must share the same operation identity.

### 2. Monotonic configuration versions

Maintain a durable high-water mark per `configuration_id`, independent of operation ID.

- A request with a lower `config_version` than the high-water mark is stale and must be rejected before protocol side effects.
- A higher version advances the high-water mark atomically with creation of its pending operation.
- Multiple lifecycle operations (`prepare`, `validate`, `activate`, and cleanup/status operations) may use the same version when they refer to the same immutable configuration revision.
- Reusing the same version with a different configuration fingerprint is a conflict. The fingerprint for this comparison excludes the lifecycle operation name and operation ID, but includes all configuration-defining fields and normalized metadata.
- A retry of an already journaled operation is checked against its stored identity and remains safe; it must never lower the high-water mark.

The version check, operation reservation, and high-water update must be one atomic durable transaction. Concurrent requests for one configuration must be serialized by the storage layer, not merely by an in-process mutex.

### 3. Crash recovery and storage guarantees

The implementation must provide:

- atomic reservation and version advancement;
- durable commit semantics (including the storage engine's required flush/fsync behavior);
- uniqueness for `operation_id`;
- serialization of concurrent operations for one `configuration_id`;
- recovery of pending operations after restart;
- bounded retention/compaction that never deletes the active version high-water mark or an operation still eligible for retry/reconciliation;
- explicit storage health checks before advertising verified capabilities.

A storage error is a hard failure. Do not fall back to in-memory state, skip the version check, or advertise the adapter as verified.

## Required conformance tests

Every concrete adapter/journal implementation must demonstrate:

1. Same operation ID and same request returns the exact prior result and does not repeat the side effect.
2. Same operation ID with changed operation, account/device, protocol, metadata, or config version is rejected.
3. A lower version is rejected after a higher version has been reserved, including after process restart.
4. Lifecycle operations at the same immutable configuration version are accepted in valid order.
5. A changed configuration fingerprint at the same version is rejected.
6. Two concurrent requests cannot both reserve conflicting revisions for one configuration.
7. A crash/restart with a pending operation reconciles using the original operation ID.
8. A completed operation remains replayable after process restart.
9. Journal read/write/flush failures fail closed and never invoke the protocol adapter.
10. Retention does not remove high-water marks or unresolved operations.

## Current repository status

The `ClientConfigurationAdapter` interface documents the idempotency and monotonic-version obligation, but the production `cmd/region-agent` currently injects no adapter. The endpoint therefore returns HTTP 501 and capabilities remain empty. This is intentional fail-closed behavior.

This document does not implement a journal, enable a protocol, create credentials, or change any deployed region. A concrete storage backend and adapter must be implemented and pass the conformance tests before a capability can be marked verified.


## Implementation status
The PostgreSQL journal, fail-closed pending replay, renewable execution claims and reconciliation claim fencing are now implemented in the stacked feature chain. These mechanisms do not authorize automatic retry: an `Unknown` external outcome remains pending until a concrete protocol adapter can prove the result or safely deduplicate the original operation ID.
