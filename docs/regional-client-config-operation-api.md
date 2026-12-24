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
