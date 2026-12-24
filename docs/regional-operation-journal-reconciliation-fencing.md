# Regional operation journal execution and reconciliation fencing

Status: design contract only. This document does not enable reconciliation, retries,
or production adapter execution.

## Problem

A journal row in `pending` means the request was durably reserved, but it does
not prove whether the external protocol side effect started, completed, or is
still running. A process can pause after sending a request and resume after a
lease expires. Therefore, a database lease by itself is not proof that the
previous executor is dead and is not sufficient authorization to repeat a
provisioning action.

The current journal deliberately rejects pending replays and blocks all later
operations for the same configuration. Keep that behavior until the complete
fencing contract below is implemented and tested.

## Required operation ownership

Before a delegate is invoked, the journal must persist an execution claim in
the same transaction that reserves the operation. The claim contains:

- a cryptographically random claim token (never a reusable worker name);
- a monotonically increasing fencing generation for the configuration;
- an expiry timestamp based on database time;
- an explicit claim purpose: `execute` or `reconcile`.

The reservation result returns the claim token and generation only to the
caller that created the claim. A matching operation ID that is already
pending does not receive the current token and cannot invoke the delegate.

A heartbeat renews the claim only when operation ID, token, generation,
purpose, pending state, and unexpired lease all match. Renewal after expiry
must fail even if no replacement claimant has appeared. An executor that loses
renewal must cancel its context and must not report success to the caller.

## Completion fencing

Completion is a compare-and-swap transition. It must update a pending row only
when the supplied token and generation still match the active execution claim
and the claim has not expired according to database time. A stale executor
must never be able to complete a row after a reconciler or newer claim takes
ownership.

A successful completion stores the validated adapter result, clears claim
fields, and changes the row to `completed` atomically. A completion affecting
zero rows is a lost-claim error, not success.

## Reconciliation claim

A reconciler may claim a pending operation only after the previous execution
claim has expired. Claim acquisition must be one atomic database operation
(e.g. `UPDATE ... WHERE state='pending' AND lease_expires_at <= now() RETURNING ...`)
that installs a fresh random token, increments the fencing generation, and
sets purpose to `reconcile`.

Only one reconciler may own the operation at a time. Renewal and release are
token-and-generation compare-and-swap operations. A stale reconciler cannot
renew, release, or finalize a claim it no longer owns.

A reconciliation claim does not itself authorize another external side effect.
It authorizes only an authoritative read/query of external state.

## External-system fencing requirement

Database fencing protects journal state, but it cannot stop an already-sent
network request from completing late. Before enabling automatic retry, the
concrete protocol adapter must demonstrate at least one of these guarantees:

1. the external system durably deduplicates the same `operation_id` (or a
   stable protocol-native idempotency key derived from it), including delayed
   requests; or
2. the external system enforces the monotonically increasing fencing
   generation and rejects requests from older generations.

A local mutex, process lifetime, timeout, lease expiry, or database CAS alone
does not satisfy this requirement.

## Reconciliation outcomes

The adapter's authoritative query returns exactly one outcome:

- **Applied** — external state proves the requested operation took effect.
  Persist a complete, verified result using the reconciliation token and
  generation; transition to `completed` atomically.
- **Not applied** — external state proves no side effect occurred. A retry is
  allowed only when the external-system fencing requirement above is met and
  the retry preserves the same durable idempotency key. The retry claim must
  be converted atomically into a new execution claim with a newer fencing
  generation.
- **Unknown** — query unavailable, inconclusive, unsupported, or inconsistent.
  Keep the operation pending. Release or allow the reconciliation lease to
  expire without changing the operation outcome; require a later query or
  operator intervention. Never infer `Not applied` from timeout, connection
  reset, missing local process, or expired lease.

If the adapter cannot query authoritative state, the outcome is always
`Unknown`. Do not delete the journal row, lower the configuration version,
or silently create a new operation ID to bypass the pending fence.

## Configuration-level serialization

The existing per-configuration version-row lock and pending-operation check
remain mandatory. Claim acquisition, claim renewal, completion, and
reconciliation finalization must preserve the rule that no later operation for
a configuration can overtake an unresolved pending operation.

Every transition must lock or conditionally update the same configuration
fence row so two operation IDs cannot independently become active for one
configuration.

## Required tests before implementation is considered safe

- concurrent reservation of the same operation ID yields one execution claim;
- concurrent different operation IDs for one configuration yield at most one
  active pending operation;
- only the exact claim token and generation can renew or complete;
- renewal and completion fail after expiry, even without a replacement owner;
- an expired executor cannot complete after a reconciler takes ownership;
- a stale reconciler cannot finalize after a newer claim is installed;
- a delayed original request cannot duplicate a retry (tested against the
  concrete adapter or a faithful protocol simulator);
- Applied, Not applied, and Unknown each follow the specified state transition;
- database outage, schema mismatch, and malformed adapter state fail closed;
- restart/reopen preserves claims, generations, and operation outcomes.

## Rollout boundary

This is a design document only. The production command currently installs no
verified per-device protocol adapter. Do not wire the journal wrapper into
startup, advertise capabilities, create credentials, deploy, or enable retries
until a concrete adapter satisfies the external-system fencing requirement and
the integration suite exercises its real idempotency/reconciliation behavior.
