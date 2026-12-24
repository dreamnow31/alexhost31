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

A pending row requires an explicit reconciliation procedure before it can be
completed or safely retried. The journal wrapper does not infer whether an
external side effect happened before a crash, and it does not claim exactly-once
execution on its own. A concrete protocol adapter must provide durable
operation-ID deduplication and a verified reconciliation path. Until that
adapter exists, the production command remains unconfigured and fail-closed.

### Required pending-operation reconciliation contract

A future concrete adapter may clear a pending operation only after querying
authoritative protocol state using the same durable `operation_id` (or a
protocol-native idempotency key derived from it). Reconciliation must return
one of three explicit outcomes:

- **Applied:** the external side effect is authoritatively confirmed. Persist
  the verified operation result and mark the journal row completed.
- **Not applied:** the external system authoritatively confirms that no side
  effect occurred. The adapter may retry only if it can atomically retain the
  same idempotency key so a concurrent or delayed original request cannot
  duplicate the effect.
- **Unknown:** state cannot be established, the protocol has no query facility,
  or the query is inconclusive. Keep the row pending and require operator
  intervention; never infer failure from a timeout or connection reset.

Reconciliation itself must be concurrency-safe: only one reconciler may own a
pending operation at a time, and stale reconcilers must not overwrite a newer
decision. The durable journal needs an explicit reconciliation lease or
compare-and-swap transition before this flow is implemented. No generic
"delete pending row and retry" path is permitted.
