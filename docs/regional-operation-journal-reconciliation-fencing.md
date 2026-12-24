# Regional operation journal execution and reconciliation fencing

Status: execution claims and database primitives for read-only reconciliation claims are implemented in this development branch. No concrete reconciler adapter or worker is wired; automatic retries remain disabled.

## Execution claims implemented

A newly reserved operation receives a cryptographically random UUIDv4 execution token, a monotonically increasing per-configuration fencing generation (reserved under the configuration version row lock), an expiry based on PostgreSQL `now()`, and purpose `execute`. Only the transaction that creates the pending row receives the token. Matching pending replays return no execution authority and fail closed.

The executor renews its claim every one-third of the 30-second lease. Renewal is accepted only when operation ID, token, generation, purpose, pending state, and unexpired lease all match. A failed renewal cancels the delegate context and is surfaced as `ErrJournalLeaseLost`.

Completion is a compare-and-swap transition requiring the same token and generation and an unexpired lease. Successful completion stores the result and clears token, lease, and purpose atomically. Stale or expired executors cannot complete the journal row.

Migration `022_region_agent_execution_claims.sql` adds nullable claim fields. Existing pending rows remain unclaimed and pending; they are not automatically adopted or replayed. The journal's capability health check requires the new columns, preserving fail-closed behavior until the migration is applied.

## Important external-side-effect limitation

Database fencing protects journal ownership and completion, but cannot stop an already-sent network request from completing late. Lease expiry does not prove that the old executor stopped. Therefore this change does not add reconciliation, retries, or recovery of pending rows.

Before automatic retry can be enabled, a concrete protocol adapter must prove at least one of:
1. durable deduplication of the same `operation_id` (or stable protocol-native idempotency key), including delayed requests; or
2. external enforcement of the monotonically increasing fencing generation.

A local mutex, process lifetime, timeout, lease expiry, or database compare-and-swap alone is insufficient.

## Read-only reconciliation claim primitives

`ClaimExpiredForReconciliation` locks the configuration fencing row before the operation row, and claims only a pending operation with an existing execute/reconcile token whose lease has expired according to PostgreSQL time. It installs a fresh random token, increments the per-configuration generation, and changes purpose to `reconcile` atomically. Reconciliation leases can be renewed and an Applied result can be completed only with the exact active reconciliation token and generation. An execution token cannot complete a reconciliation claim, and a stale execution token cannot complete after claim replacement.

Legacy pending rows with no execution token are deliberately not adopted: their execution state is unknown. They remain pending for explicit operator review or a future safe migration path. The current code exposes claim/renew/resolve primitives only. `Applied` may complete the journal record with a verified operation result. `NotApplied` and `Unknown` return explicit errors and leave the operation pending under its current reconciliation lease; after expiry it can be queried again. Invalid outcomes are rejected. No external state-query adapter is invoked and no background reconciler is wired.

## Reconciliation outcome contract

A reconciler may claim a pending operation only after expiry, using an atomic compare-and-swap that installs a fresh random token, increments the generation, and sets purpose `reconcile`. A reconciliation claim authorizes only an authoritative external-state query, not a side-effect retry.

The authoritative outcomes are:
- **Applied** — persist a complete verified result and atomically complete under the reconciliation claim.
- **Not applied** — remain pending unless the external-system idempotency/fencing requirement is proven. This branch does not implement side-effect retry.
- **Unknown** — leave pending. Never infer absence of side effects from a timeout, connection reset, process disappearance, or expired lease.

If the adapter cannot query authoritative state, the outcome is always Unknown.

## Configuration-level serialization

The per-configuration version-row lock and pending-operation fence remain mandatory. No later operation for a configuration may overtake an unresolved pending operation.

## Required tests before rollout

- concurrent reservation yields one execution token;
- each subsequent operation for the same configuration receives a strictly higher fencing generation;
- pending replay receives no token and cannot invoke the delegate;
- only exact token, generation, and claim purpose can renew or complete;
- reconciliation claims are available only after expiry and never authorize side-effect calls;
- legacy unclaimed pending rows are not automatically adopted;
- renewal and completion fail after expiry without replacement owner;
- stale executor cannot complete after claim replacement;
- delayed original requests cannot duplicate retries, verified against the concrete adapter or faithful protocol simulator;
- Applied, Not applied, and Unknown transitions;
- database outage, schema mismatch, restart, and malformed adapter state fail closed.

## Rollout boundary

The production command currently installs no verified per-device protocol adapter. Do not wire the journal wrapper into startup, advertise capabilities, create credentials, deploy, or enable retries until a concrete adapter satisfies the external-system fencing requirement and integration tests verify its behavior.
