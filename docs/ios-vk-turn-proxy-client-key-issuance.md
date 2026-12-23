# Automatic iOS VK TURN Proxy-compatible configuration generation

## Goal

AlexHost31 must automatically generate and provision a personal connection configuration for the user in the format accepted by the iOS client [anton48/vk-turn-proxy-ios](https://github.com/anton48/vk-turn-proxy-ios).

This is a user self-service flow. The customer must not ask an administrator to create a key, open the admin panel, copy a link from an admin, or receive a manually prepared configuration. The AlexHost31 client initiates configuration generation automatically after the user selects a supported connection mode/region (or taps Connect when defaults are configured).

The AlexHost31 backend performs authoritative account checks and server-side provisioning, then returns the generated client configuration in the exact compatible format. The AlexHost31 app applies/imports it automatically where the platform integration permits, without asking the user to edit IPs, keys, passwords or configuration text.

This document specifies the required behavior; it does not claim that the implementation already exists.

## User workflow

1. User signs in to AlexHost31. The app already knows the account and registered device.
2. The app loads available regions and protocol modes from the central API. It displays only modes actually supported by the selected region/agent.
3. User chooses a region and connection type, or uses the configured default and taps **Connect**.
4. AlexHost31 automatically requests a configuration for the authenticated account and this device. No admin action is involved.
5. The central backend validates account status, active subscription/trial, device allowance, region health, protocol capability and any applicable limits.
6. Backend creates a unique per-user/per-device identity and provisions it on the selected region through the durable regional-agent workflow.
7. After successful provisioning, backend generates the exact client configuration/link format required by the selected VK TURN Proxy mode and returns it over the authenticated TLS API to the requesting app.
8. The app validates the response, stores secrets in the platform secure storage, and applies/imports the profile automatically. The user sees connection progress and then connection status; they do not handle raw configuration text.
9. On later launches, the app reuses a still-valid device configuration and checks its version/status. It requests regeneration or rotation when missing, expired, revoked or outdated.
10. User can switch region/mode or reinstall/register a new device. AlexHost31 automatically provisions the replacement. The previous working credential is revoked only after the replacement has been provisioned and validated, unless the user/admin explicitly requests immediate revocation.

The admin panel is for policy, region capability, diagnostics and revocation/support only. It is not the normal configuration-generation path.

## Compatibility contract

The reference iOS application documents six server modes: Legacy, SRTP, SRTP-WRAP, SRTP-WRAP-A (WDTT-compatible), SRTP-WRAP-S (FreeTurn-compatible), and csqtt. The server-side implementation must expose only modes actually supported by the selected AlexHost31 region/agent. Never present an unsupported mode as available.

- Default integration target: **SRTP-WRAP-A / WDTT-compatible**, subject to compatibility tests against the exact upstream client parser and the deployed region agent.
- Additional modes may be enabled per region only after automated schema tests and a live non-production compatibility test.
- Preserve the exact upstream import contract and schemes where applicable: `vkturnproxy://`, `wdtt://`, `csqtt://`, and `freeturn://`. The protocol adapter selects the actual scheme and payload; do not assume one payload works for all modes.
- Use the upstream app's documented connection-link import field semantics. SRTP-style modes require a matching WireGuard peer/config; WDTT SRTP-WRAP-A uses the WDTT server's provisioning model and device identity; csqtt has its own password/device binding and does not use WireGuard.
- The upstream project is GPL-3.0. Any copied or adapted code requires license review and GPL-3.0 compliance. Prefer a clean server-side protocol adapter against the documented public link contract.
- Base64 is encoding, not encryption. A self-contained URI containing credentials is a bearer secret and must be treated as such.

## API and automatic provisioning

The app-facing API should be authenticated by the user's session and bound to the calling device. Suggested endpoints (final route naming follows existing API conventions):

- `GET /api/v1/client-config/capabilities` — list regions and modes supported for this account/device.
- `POST /api/v1/client-configs` — idempotently request or create a configuration for the authenticated account, device, region and mode.
- `GET /api/v1/client-configs/{configID}` — return non-secret status/version metadata.
- `POST /api/v1/client-configs/{configID}/refresh` — rotate/regenerate when required.
- `POST /api/v1/client-configs/{configID}/revoke` — revoke the current device configuration (subject to account/device authorization).

The create request must not accept an arbitrary account ID or caller-supplied server secret. Account identity comes from the authenticated session; device identity must be registered and authorized. Validate subscription/trial state, device limit, account status, region health, mode capability and abuse/rate limits before provisioning.

Use a durable outbox and idempotent regional-agent calls. Do not call a region agent inside a database transaction. Track provisioning operation IDs and reconcile uncertain outcomes before retrying. Do not return an active configuration until the region confirms successful provisioning and the generated payload passes server-side schema validation.

## Configuration lifecycle and security

- Generate unique client credentials/peer per account and device. Never reuse a private key/password across customers.
- Store server-side secrets encrypted at rest. Return only the minimum client payload needed by the authenticated device over TLS.
- Bind every configuration to account, device, region, mode, version and expiry. Reject cross-account/device access, replayed claim tokens, expired and revoked credentials.
- Keep secrets out of logs, audit records, metrics, traces, crash reports, analytics, URLs and ordinary account/list responses.
- Store client-side secrets only in Android Keystore / iOS Keychain / Windows protected credential storage as appropriate; never in plaintext preferences or logs.
- Prefer short-lived, device-bound claim exchanges when the upstream client format permits. If the upstream format requires a self-contained connection URI, return it only to the authenticated requesting app, do not persist it in browser history or telemetry, and revoke/rotate on exposure.
- Configuration creation and refresh must be idempotent. Repeated requests for the same device/region/mode and idempotency key must not create duplicate peers.
- On failed provisioning, do not activate the new configuration and do not revoke the previous working configuration. Clean up partial peer state through reconciliation.
- Revocation must invalidate the credential at the regional server, not merely hide it in the central database.
- Audit security-relevant events using metadata only: account/device/config IDs, actor (user/system/admin), mode, region, action, timestamp and outcome. Never include secrets.
- Admin permissions may inspect metadata and revoke credentials according to RBAC; support-readonly cannot reveal secrets. Admin manual reveal/copy is not part of the ordinary customer workflow.

## Client application behavior

- Add a connection type/mode and region selection UI using only server-advertised capabilities.
- On Connect, automatically obtain or refresh the configuration before starting the tunnel.
- Show clear progress states: checking account, preparing configuration, provisioning region, applying profile, connecting, connected/error.
- Do not ask the user to enter server IP, peer keys, PSK, password, tunnel address or paste a config link.
- Cache only the minimum metadata and protected secret material needed for reconnect. Revalidate configuration version/revocation status on app start, network restoration and before reconnect; use bounded refresh polling rather than tight loops.
- On region/mode switch, provision and validate the replacement first; only then disconnect/revoke the old profile, avoiding unnecessary loss of working connectivity.
- Respect platform VPN lifecycle and consent restrictions. Android and Windows must arbitrate one full-device VPN tunnel at a time; iOS behavior must follow the actual integration/extension capabilities of the upstream app and Apple platform APIs. Do not claim silent import or background activation if the platform requires user consent.
- If the upstream iOS client is a separate app and cannot be controlled/imported programmatically by AlexHost31, provide a one-tap secure handoff/import link only as the platform-supported fallback. The link is generated automatically by the backend and presented by AlexHost31; it is not created or copied by an administrator.

## Admin panel

The admin panel manages policy and support, not routine per-user issuance:
- configure which regions support which protocol modes;
- inspect configuration metadata, provisioning health and last error without viewing secrets;
- revoke a compromised configuration/credential;
- trigger a user-notified repair/regeneration only when needed;
- audit automatic generation, refresh and revocation events without secret material.

Do not add a required admin "issue key" step to the customer onboarding or connect flow.

## Acceptance criteria

- A normal eligible user can sign in, select a supported region/mode and connect without contacting an administrator.
- Tapping Connect automatically causes AlexHost31 to generate/provision a unique device-bound configuration in the exact format accepted by the selected VK TURN Proxy mode.
- The user never has to manually create, paste, edit or copy keys, IPs, passwords or configuration text.
- The app automatically applies the generated profile where platform APIs permit; any unavoidable external-app handoff is one-tap and initiated by the app.
- A generated profile imports successfully into the exact supported upstream iOS client build and produces the expected mode/region.
- Unsupported modes are never offered for a region.
- Failed provisioning leaves no active partial credential and preserves the previous working configuration.
- Idempotent retries do not create duplicate peers.
- Expired/revoked/device-mismatched credentials are rejected by both central API and regional server.
- Secrets are absent from logs, audit records, metrics, errors and ordinary account/admin list responses.
- Automated tests cover each supported mode's payload schema, device/account binding, expiry, replay, revocation, RBAC, retries and provisioning rollback.
- Compatibility tests are run against the exact upstream iOS parser contract; do not claim support for a mode until tested.

## Explicit non-goals

- No changes to the third-party `anton48/vk-turn-proxy-ios` repository.
- No exposing VPN1's hidden managed key through this feature.
- No production provisioning, live key rotation, migration or deployment in this specification slice.
