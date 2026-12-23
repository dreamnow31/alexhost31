# Automatic client configuration lifecycle foundation

## Scope

Migration `010_client_configuration_lifecycle.sql` adds the persistence model needed for AlexHost31 to generate a personal connection configuration automatically for an authenticated account and registered device.

This is a backend foundation, not a claim that the VK TURN Proxy modes are already provisioned end-to-end. No protocol is enabled by this migration. A region must remain unavailable for a mode until its adapter and regional-agent implementation have passed compatibility tests and an administrator explicitly enables the verified capability.

## Data model

- `region_protocol_capabilities` stores the protocol modes supported by each region, adapter version and verification timestamp. `is_enabled` defaults to false. A database constraint prevents enabling an unverified mode.
- `client_configurations` stores account/device/region/mode binding, lifecycle status, version, expiry, idempotency key and a durable provisioning operation ID.
- `encrypted_payload` is reserved for an envelope-encrypted client payload. The database never stores plaintext private keys, passwords, PSKs or import URIs. The application must supply a key version and use a managed encryption key outside PostgreSQL.
- `client_configuration_events` records metadata-only lifecycle events. It has no secret or payload columns.

## Required request lifecycle

1. Authenticate the customer session; derive account ID from the session, never from request JSON.
2. Verify the registered device belongs to that account, is active, and is within the effective subscription/trial device limit.
3. Verify account/subscription eligibility and that the region is healthy.
4. Verify `region_protocol_capabilities.is_enabled`, `verified_at` and adapter version for the requested mode.
5. Create a pending configuration and provisioning operation in a database transaction; use the account/device/idempotency tuple to prevent duplicate work.
6. Commit and dispatch the durable outbox operation. Never call a region agent while holding a database transaction.
7. Regional agent creates a unique per-device identity and confirms the provisioned result. The central service validates the protocol adapter payload.
8. Encrypt the payload using envelope encryption, persist ciphertext and key version, then mark the configuration active.
9. Return the compatible payload only to the same authenticated account/device over TLS. Use `Cache-Control: no-store`; never log the payload.
10. If provisioning or payload validation fails, mark the new record failed and preserve the previous working configuration. Reconcile uncertain regional outcomes before retrying.

## Important compatibility gap

The current regional agent provisions the existing WDTT account/password model. It does not yet expose per-device provisioning or verified VK TURN Proxy protocol adapters for Legacy, SRTP, SRTP-WRAP, SRTP-WRAP-A, SRTP-WRAP-S or csqtt. In particular, do not treat the current deterministic account password as a unique per-device VK TURN credential.

The next implementation slices must add:
- an explicit regional-agent protocol capability/handshake contract;
- unique per-device provisioning and idempotent activate/deactivate/revoke operations;
- tested serializers for each enabled import format, starting with SRTP-WRAP-A only if confirmed against the exact upstream iOS parser;
- central authenticated API handlers and device ownership checks;
- an outbox worker, reconciliation and encrypted payload delivery;
- Android/Windows client integration and the platform-supported iOS handoff/app integration.

If iOS is a separate application and Apple platform APIs/upstream client do not permit silent profile injection, AlexHost31 must generate the link automatically and offer a one-tap handoff. Do not promise invisible import or background activation in that case.

## Migration and deployment

This migration is additive and is not run automatically by this PR. Apply it only through the reviewed migration process after the application code is ready. No production database, region server, DNS or deployed client is modified by this change.
