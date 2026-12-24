# Regional per-device configuration operation API

The current regional agent advertises contract version `2`. The central HTTP
client defaults to requiring version `2`; deployments using another contract
must opt in explicitly through `RegionalAgentHTTPClient.ContractVersion`.
A contract mismatch is a hard failure and no provisioning request is sent.

The authenticated regional agent now exposes
`POST /v1/configurations/{configurationID}/{operation}` for the
`prepare`, `validate`, `activate`, `deactivate`, `revoke`, and
`status` operations.

The request carries operation/configuration/account/device/region identifiers,
protocol mode, monotonic configuration version, and a bounded metadata object.
Only the existing metadata allowlist (`requested_by`, `reason`,
`correlation_id`) is accepted. Credentials and protocol secrets are not part
of this request contract.

## Adapter boundary

The handler delegates to an injected `ClientConfigurationAdapter`.
An adapter must provide explicit capabilities and durably enforce idempotency
for `operation_id` plus monotonic `config_version` per configuration. The
handler advertises only the adapter capabilities returned by that injected
implementation and dispatches only a matching capability marked verified with
a non-empty adapter version.

If no adapter is installed, operation endpoints return HTTP 501 and the
capability list remains empty. If a mode is not verified, the request returns
HTTP 409 without invoking the adapter.

The production `region-agent` command currently installs no
`ClientConfigurationAdapter`. Therefore this change adds the contract and
testable dispatch boundary, not a real VPN/VK TURN protocol implementation.
No mode is enabled, and no credentials are created or returned.

## Durable journal replay behavior

The PostgreSQL journal wrapper returns the stored result for a completed
operation. Reusing an operation ID with different request data is rejected.
An operation that already has a `pending` journal row is rejected with
`ErrJournalOperationPending`; the wrapper does not invoke the delegate again.
A different operation for the same configuration is also blocked while any
operation remains pending, even if it requests a newer configuration version.
The configuration-version row lock serializes this check with new reservations,
so later operations cannot overtake an unresolved side effect. This fail-closed
rule prevents a concurrent retry or process restart from blindly repeating an
external provisioning side effect whose outcome is unknown.

A pending row is never automatically retried. The journal does not infer
whether an external side effect happened before a crash, and it does not claim
exactly-once execution on its own. A concrete protocol adapter must provide
durable operation-ID deduplication and a verified authoritative read path.
Until that adapter exists, the production command remains unconfigured and
fail-closed.

## Fenced reconciliation primitives

The journal exposes database primitives for a future read-only reconciliation
worker; they are not currently wired into production startup or an external
protocol adapter.

A reconciliation claim is eligible only for a pending operation that already
has an execution claim whose lease has expired. Legacy pending rows without an
execution token are deliberately not adopted. Claim acquisition locks the
configuration row, advances its monotonic fencing generation, and installs a
fresh token with purpose `reconcile`. Renewal and completion require the exact
operation ID, token, generation, purpose, and an unexpired lease. This prevents
an older execution owner from completing after reconciliation has taken over.

The reconciler must perform an authoritative read-only query. It must not
repeat `prepare`, `activate`, `deactivate`, `revoke`, or any other
side-effecting protocol request. The result is one of three explicit outcomes:

- **Applied:** only this outcome completes the journal row and stores the
  verified result, using the active reconciliation claim.
- **Not applied:** the row remains pending; no provisioning retry is triggered.
- **Unknown:** the row remains pending; no provisioning retry is triggered.

Both `Not applied` and `Unknown` leave the active claim and pending state
intact until the lease expires, after which an eligible read-only
reconciliation may be attempted again. Invalid outcomes are rejected. An
expired lease is not proof that a remote request did not complete, and a
timeout, reset, or missing response must never be treated as `Not applied`.

Database fencing prevents stale journal writes, but it cannot stop a delayed
network request already sent by an old executor from completing remotely.
Automatic side-effect retry therefore remains forbidden until the concrete
external protocol provides durable deduplication for the same operation ID or
enforces an equivalent fencing token. No generic "delete pending row and
retry" path is permitted.


## Persisted reconciliation request context

Migration `024_region_agent_reconciliation_context.sql` stores only the
non-secret request descriptor required to construct an authoritative read-only
query: account ID, device ID, region ID, protocol mode, and allowlisted
metadata. It does not store credentials, private keys, or protocol secrets.
The journal continues to store the request fingerprint for idempotency.

A reconciliation claim now returns this original descriptor alongside the
operation ID, configuration ID, operation, and configuration version. Claim
acquisition requires every descriptor field to be present. Rows created before
this migration, or rows whose descriptor is incomplete, remain pending and
ineligible for automatic reconciliation; they must not be guessed from current
account state or reconstructed from a fingerprint.


## Read-only reconciliation adapter boundary

The code now defines a separate `ClientConfigurationReconciliationAdapter`
interface. It exposes a `Query` method that receives the fenced claim and
persisted request descriptor; its contract is strictly authoritative and
read-only. It is not interchangeable with the side-effecting
`ClientConfigurationAdapter`.

`JournalReconciler` provides one explicit reconciliation attempt: claim an
expired operation, verify the adapter capability for the stored protocol mode,
run the query with lease heartbeats, and resolve the outcome. An Applied result
must include a non-empty status and the exact verified adapter version.
NotApplied, Unknown, query errors, invalid outcomes, and incomplete or
mismatched Applied results never complete the journal row and never trigger a
provisioning retry.

This is an isolated library boundary and integration-test surface only. It is
not constructed by production startup, has no HTTP endpoint, and is not
scheduled or automatically invoked. The interface contract cannot by itself
prove that a third-party implementation is read-only; any concrete adapter
requires independent protocol review and conformance testing before use.
