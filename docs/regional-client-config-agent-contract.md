# Regional per-device client configuration agent contract

## Status and scope

This document defines the target regional-agent contract for automatic per-account/per-device VK TURN Proxy-compatible provisioning. The currently implemented HTTP boundary is contract version 2, but it is only a metadata-only dispatch shell: the production command installs no per-device adapter, does not return VPN configuration secrets, and cannot provision a usable client profile.

The current `regionagent` provisions a legacy WDTT account/password. That credential is not a per-device VK TURN Proxy credential and MUST NOT be returned as if it were one. No protocol mode is enabled until its adapter is implemented and verified against the exact upstream client contract.

## Trust boundaries

- The central API is authoritative for account identity, subscription/trial eligibility, device ownership, device limits, region selection and requested mode.
- The regional agent is authoritative for regional resource creation, activation, deactivation and revocation.
- The regional agent MUST accept requests only from the central control plane over authenticated TLS (prefer mTLS; otherwise use a rotated, high-entropy region token with constant-time verification).
- Each request is bound to a UUID operation ID, region ID, account ID, device ID, configuration ID, protocol mode and configuration version.
- Never put private keys, passwords, PSKs, connection URIs or other bearer secrets in URLs, process arguments, logs, metrics, errors or audit metadata.
- Secret-bearing payloads are returned only over the authenticated control-plane channel and encrypted before central persistence. Prefer envelope encryption with a KMS-managed data-encryption key; the regional agent must not persist plaintext secret material in diagnostic output.
- Requests from clients never reach the regional agent directly.

## Versioned API

Contract version 2 reports `contract_version: "2"` from `GET /v1/capabilities`. The implemented operation route is `POST /v1/configurations/{configuration_id}/{operation}`, where `operation` is one of `prepare`, `validate`, `activate`, `deactivate`, `revoke` or `status`. Every operation requires:
- `operation_id`: stable UUID, reused for retries of the same logical operation;
- `configuration_id`: central UUID;
- `account_id`, `device_id`: central UUIDs;
- `config_version`: positive monotonically increasing integer;
- `protocol_mode`: one of the explicitly supported values;
- `adapter_contract_version`: versioned contract string.

The implemented handler rejects unknown fields, oversized bodies, malformed identifiers and unsupported operations. Its success response contains operation/configuration/version/status/adapter metadata only. Error responses are deliberately non-secret. Adapter-specific contract negotiation and secret-bearing profile delivery remain future work.

### Capability handshake

`GET /v1/capabilities`

Returns agent build/version, contract version, region ID and the list of locally installed adapters with their versions and verification metadata. Capability is informational until the central control plane verifies it and an administrator enables the corresponding region/mode row. A capability response alone MUST NOT publish a mode to customers.

Example response (metadata only):

```json
{
  "region_id": "eu-central-1",
  "agent_version": "1.0.0",
  "contract_version": "1",
  "protocols": [
    {
      "mode": "srtp-wrap-a",
      "adapter_version": "0.1.0",
      "verified": false
    }
  ]
}
```

### Prepare / provision

`POST /v1/configurations/{configuration_id}/prepare`

Creates or retrieves an idempotent, inactive regional resource for the exact account/device/configuration tuple. The adapter generates a unique device-bound identity; it MUST NOT derive/reuse the legacy WDTT account password or share credentials across devices.

The request contains identity metadata and the adapter-specific non-secret settings only. Any secret-generation result is returned in a protected response field over the authenticated channel; it is never logged. The operation must be idempotent: the same operation ID and identical immutable request returns the same resource/result; reuse with different immutable fields returns `409 operation_conflict`.

Response states: `prepared`, `already_prepared`, `pending`. A prepared resource is not yet customer-active.

### Validate

`POST /v1/configurations/{configuration_id}/validate`

Validates that the prepared regional resource exists, is bound to the exact account/device/configuration/version, is not expired or revoked, and can be activated. The protocol adapter must validate its own serialization and required fields. The central service additionally validates the final upstream-compatible payload against a mode-specific schema before activation.

### Activate

`POST /v1/configurations/{configuration_id}/activate`

Activates only a previously prepared and validated resource. Requires the same identity tuple and version. An older version must never overwrite a newer active version. Repeated activation is idempotent. Return metadata and a success state; do not return secret material again unless the central service explicitly requests a one-time result for the original idempotent operation.

### Deactivate / revoke

`POST /v1/configurations/{configuration_id}/deactivate` stops use temporarily but retains the resource for a safe handover where supported.

`POST /v1/configurations/{configuration_id}/revoke` permanently invalidates the credential at the regional service. Revocation is idempotent and monotonic: a revoked configuration cannot be reactivated. A new configuration requires a new configuration ID and credential.

### Status

`POST /v1/configurations/{configuration_id}/status` returns metadata only: status, tuple identifiers, mode, version, adapter version, expiry and last outcome code. Never return private material from status/list endpoints.

## Lifecycle and failure rules

1. Central transaction creates a pending configuration and durable outbox event. No network call occurs inside the transaction.
2. Outbox worker calls prepare with a stable operation ID.
3. Worker validates the returned resource and mode-specific payload; secrets are encrypted before persistence.
4. Central service marks the candidate prepared/validated, then asks the agent to activate.
5. Only after confirmed activation does central mark the new configuration active and deliver its payload to the same authenticated account/device.
6. The previous working configuration remains active until the replacement is confirmed usable. Then central schedules old-resource deactivation/revocation according to the handover policy.
7. If the result is uncertain (timeout after remote success), reconcile by operation ID/status before retrying. Never create a second credential merely because the response was lost.
8. If preparation or validation fails, mark the candidate failed, clean up partial state through a compensating operation, and preserve the previous active configuration.
9. If the central service cannot reach the region, do not claim success or deliver an active payload. Keep the operation retryable and expose a non-secret pending/error state.
10. Revocation is terminal and takes precedence over stale activation retries. Agent and central versions must reject stale commands.

## Protocol adapter rules

Supported mode identifiers are `legacy`, `srtp`, `srtp-wrap`, `srtp-wrap-a`, `srtp-wrap-s` and `csqtt`. The identifiers do not imply that any adapter is implemented.

- Each adapter owns its exact upstream serialization and provisioning semantics.
- Do not use the legacy WDTT account/password command path as a substitute for a device-bound adapter.
- WireGuard-backed modes must create a unique peer/keypair per device and apply server-side peer limits/revocation.
- WDTT SRTP-WRAP-A must use the tested WDTT-compatible server provisioning interface and unique device identity.
- csqtt must use its own tested credential semantics; do not assume it is a WireGuard peer.
- The first mode may be enabled only after contract tests against the exact upstream iOS parser and a non-production integration test against the target region service.
- Store adapter version and verification timestamp. Any adapter upgrade invalidates the old verification until tests pass again.

## Security and operations

- Apply strict request/response size limits, timeouts, rate limits and bounded retries.
- Use allowlisted protocol modes and strict request schemas.
- Do not include secret-bearing fields in structured logs. Redact request/response bodies by default.
- Keep audit events metadata-only: operation/config/account/device IDs, actor, mode, region, version, action, timestamp and outcome code.
- Enforce per-account/device resource ownership in both central service and agent.
- Enforce region-level speed limits and quotas server-side where the selected protocol requires them.
- Agent health and capability endpoints must not expose customer data.
- Support key rotation for agent-to-control-plane authentication and immediate revocation of compromised agent credentials.
- No agent endpoint may accept a customer-supplied arbitrary shell command or WDTT admin argument list.

## Required tests before enabling any mode

- authentication, authorization, malformed IDs, unknown fields, request-size limits and timeout behavior;
- idempotent prepare/activate/revoke and conflicting operation-ID reuse;
- duplicate requests and lost-response reconciliation;
- per-device credential uniqueness and cross-account/device isolation;
- monotonic version ordering and stale activation rejection;
- terminal revocation and rejection of reactivation;
- partial provisioning cleanup while preserving the previous active configuration;
- no secret leakage in logs, errors, status responses or audit events;
- adapter serialization tests against the exact upstream parser/build;
- non-production integration test proving server-side activation, traffic path and revocation.

## Rollout boundary

This contract does not enable any mode, change the existing WDTT account agent behavior, run migrations, or deploy to a region. Implementation must be added behind disabled-by-default region capabilities. No production VPS, DNS, customer account or deployed client is modified by this specification.


## Contract version 2 implementation boundary

The current Go implementation uses the route and metadata envelope described above. It deliberately requires an injected `ClientConfigurationAdapter`; without one, the production `cmd/region-agent` advertises an empty `protocols` array and returns HTTP 501 for configuration operations. A configured adapter must advertise the requested mode as verified and return the same adapter version in its operation result.

The current adapter result type contains only `status` and `adapter_version`. It cannot deliver a VPN profile or private material. The future lifecycle described above therefore remains a target specification, not an available feature. In particular, do not enable account transfer, endpoint switching, or customer profile delivery until the adapter contract supports protected one-time secret delivery, encrypted central persistence, exact upstream conformance tests, and isolated end-to-end provisioning/revocation tests.
