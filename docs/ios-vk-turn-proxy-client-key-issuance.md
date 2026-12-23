# iOS VK TURN Proxy compatible client-key issuance and admin delivery

## Goal

Add a supported way to issue a client connection credential from the AlexHost31 customer card for the iOS app [anton48/vk-turn-proxy-ios](https://github.com/anton48/vk-turn-proxy-ios), using its documented connection-link import flow. An administrator must be able to open a customer's card, generate or retrieve an eligible client configuration, copy the delivery value, and send it to that customer.

This is an implementation task/specification. It does not modify the upstream iOS repository and does not imply that the current AlexHost31 backend already supports these protocols.

## Customer-card workflow

1. Admin opens **Customers → customer card → Connections / Keys**.
2. Admin selects **iOS · VK TURN Proxy** as the client type.
3. Admin selects a server/region and a protocol mode supported by that server.
4. Backend validates subscription, device allowance, account status, region health and mode capability.
5. Backend provisions a unique client identity/peer and prepares an import payload.
6. Admin presses **Copy connection link**. The UI displays the value only as long as needed for copying; it is not placed in ordinary customer lists, audit text, logs, analytics or browser URLs.
7. Admin securely delivers the copied link to the customer (outside AlexHost31 unless a separately approved messaging integration is added).
8. The customer opens the link on iOS or pastes it into **Settings → Import from connection link**. The iOS app shows its own import confirmation before applying the profile.
9. Admin can see issuance state, protocol, region, created/expiry/revocation timestamps and device binding, but not retrieve a previously revealed long-term secret.

Provide a separate **Revoke / regenerate** action. Reissue must revoke the prior credential/peer only after the replacement is provisioned successfully, unless the administrator explicitly revokes immediately.

## Compatibility contract

The reference iOS application documents six server modes: Legacy, SRTP, SRTP-WRAP, SRTP-WRAP-A (WDTT-compatible), SRTP-WRAP-S (FreeTurn-compatible), and csqtt. The server-side implementation must expose only modes actually supported by the selected AlexHost31 region/agent. Never present an unsupported mode as available.

- Default integration target: **SRTP-WRAP-A / WDTT-compatible**, because it matches the existing WDTT-derived server family and its server-managed WireGuard provisioning model.
- Additional modes may be enabled per region only after a compatibility test against the upstream iOS parser and a live non-production server.
- Preserve the upstream import contract and schemes where applicable: `vkturnproxy://`, `wdtt://`, `csqtt://`, and `freeturn://`. The actual scheme and payload must be selected by the protocol adapter; do not assume one payload works for all modes.
- Use the upstream app's connection-link import path and field semantics. For example, SRTP-style modes require a matching WireGuard peer/config; WDTT SRTP-WRAP-A uses the WDTT server's own provisioning model and device identity; csqtt has its own password/device binding and does not use WireGuard.
- The upstream project is GPL-3.0. Any copied or adapted code must receive a license review and comply with GPL-3.0; prefer implementing a clean server-side protocol adapter against the documented public link contract.

## Credential and link security

- Do not expose VPN1 managed-tunnel administrator/master keys through this feature. VPN1 remains a separate hidden service channel.
- Generate client credentials per account and device/profile; do not share one private key or password across customers.
- Prefer short-lived, single-use, device-bound claim links that resolve server-side to the iOS-compatible import payload. If a protocol requires a self-contained connection link, encrypt/sign it where the client protocol supports that; base64 alone is encoding, not encryption.
- If the upstream iOS format necessarily embeds reusable secrets in a URI, treat the URI as a bearer secret: show only on explicit admin action, use short TTL and one-time issuance where feasible, redact it from logs, avoid persistent browser storage, and revoke/rotate on exposure.
- Store server-side secrets encrypted at rest; return them only through the dedicated authorized issuance response. Never put private keys, passwords, PSKs, claim tokens or full connection links into audit payloads.
- Bind claims to customer, target device (when known), selected region, protocol and expiry. Reject replay, expired, revoked, mismatched-account and mismatched-device claims.
- Rate-limit issuance and failed claim attempts. Use TLS end-to-end.
- Admin copy/reveal is permission-gated and audited (actor, customer, credential ID, protocol, region, action, timestamp, outcome); the audit record must not contain the secret.
- Separate permissions: `client_credentials:issue`, `client_credentials:reveal`, `client_credentials:revoke`. Support-readonly must not reveal or issue credentials. Require elevated confirmation for reveal/revoke.

## API and data model work

Add an issuance record with at least:
- opaque credential ID;
- account ID and optional device ID;
- region ID and protocol/mode;
- server-side secret reference (encrypted secret material stored separately);
- status: pending, active, revealed, claimed, expired, revoked, failed;
- created_at, expires_at, revealed_at, claimed_at, revoked_at;
- idempotency key and provisioning operation ID;
- actor/admin audit reference.

Suggested endpoints (final route naming follows existing API conventions):
- Admin: `POST /api/v1/admin/accounts/{accountID}/client-credentials` — provision and issue a link.
- Admin: `POST /api/v1/admin/client-credentials/{credentialID}/reveal` — explicit short-lived reveal/copy response.
- Admin: `POST /api/v1/admin/client-credentials/{credentialID}/revoke`.
- Admin: `GET /api/v1/admin/accounts/{accountID}/client-credentials` — metadata only, never secrets.
- Public claim: `POST /api/v1/client-credentials/claim` — one-time claim exchange where the chosen iOS protocol adapter can support it.

Provisioning must use a durable outbox and idempotent regional-agent calls. Do not call a region agent inside a database transaction. If provisioning fails, do not mark the credential active and do not leave a partial peer. Reconcile uncertain outcomes before retrying.

## Admin UI

On the customer card add a **Connection keys** section:
- platform selector: iOS (VK TURN Proxy), Android, Windows (future adapters);
- region and protocol selectors filtered by real capabilities;
- device selector / new-device option;
- issue button and clear progress/error states;
- one-time copy panel with explicit warning that the link grants access;
- copy action, reveal expiry countdown, revoke/regenerate actions;
- credential history showing metadata only;
- no secret in page initial state, HTML attributes, telemetry or general account API.

## Acceptance criteria

- An authorized admin can open a customer card, issue a compatible iOS connection link and copy it for delivery.
- A read-only/support role cannot reveal, issue or revoke.
- The generated link imports successfully into a supported upstream iOS app build and creates the expected profile with the selected mode and region.
- The link is not treated as secure merely because it is base64 encoded.
- The generated peer/credential is unique, device/account-bound where supported, revocable and expiry-aware.
- Failed provisioning leaves no active credential and does not revoke the previous working credential.
- Repeated requests with the same idempotency key do not create duplicate peers.
- Secrets are absent from logs, audit records, metrics, errors and ordinary account/admin list responses.
- Automated tests cover each supported mode's link schema, expiry, replay, RBAC, revocation, retries and provisioning rollback.
- Compatibility tests are run against the exact upstream iOS parser contract; do not claim support for a mode until tested.

## Explicit non-goals

- No changes to the third-party `anton48/vk-turn-proxy-ios` repository.
- No production provisioning, live key rotation, migration or deployment in this specification slice.
- No exposing VPN1's hidden managed key through customer cards.
