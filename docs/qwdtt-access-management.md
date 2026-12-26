# QWDTТ access management

## Goal

Add QWDTТ as an additional access type in AlexHost31. Keep the existing AlexHost31 access and its lifecycle unchanged. This document scopes the management/editing contract; it does not claim that a compatible QWDTТ issuer or regional adapter is already deployed.

## Editable fields

An authorized administrator can edit an existing QWDTТ access record:

- display name / label;
- access password (rotate or keep current; never return the stored secret in list responses);
- expiration date or duration;
- assigned AlexHost31 tariff;
- maximum device count;
- enabled / suspended state.

The customer cabinet may show safe metadata and allow only explicitly delegated self-service changes. Secret rotation and tariff/device-limit changes remain administrator-controlled unless policy later enables them.

## Identity and ownership

Every QWDTТ access record is linked to exactly one AlexHost31 account ID. The AlexHost31 account remains the source of truth for tariff, subscription status, expiry, billing and device policy. A QWDTТ record must not become a separate wallet or subscription ledger.

Keep the access types separate:
- AlexHost31's existing credentials and profiles;
- QWDTТ application access password / profile URI;
- per-device WireGuard keypair (private key stays on the client; only public key is registered);
- short-lived VK TURN credentials.

A `wdtt://` or `qwdtt://` URI is a connection profile, not a WireGuard public key. Do not expose TURN session credentials as a durable access key.

## Edit semantics and safety

1. Require an authenticated admin session and explicit permission for QWDTТ access management.
2. Load the record by immutable access ID and verify its account ownership.
3. Validate tariff, expiry, device limit and state against the AlexHost31 account's current policy.
4. Apply changes through a versioned update with optimistic concurrency; reject stale edits rather than overwriting newer state.
5. Persist an audit event containing actor, access ID, changed field names, timestamp and result. Never write passwords, profile URIs, tokens or private keys to audit logs.
6. If password rotation is requested, generate or accept the new secret only through a protected form, store only the verifier/hash required by the compatible WDTT backend, and return the new profile/secret once over TLS. Never include it in ordinary list/detail responses.
7. Do not revoke the previous working credential until the replacement has been provisioned and validated. If the regional QWDTТ adapter cannot confirm the update, keep the old access active and report a retryable failure.
8. Suspension/expiry must disable only the linked QWDTТ access; it must not delete or revoke the user's existing AlexHost31 access.
9. Changes to tariff, expiry or device limit must reconcile with the AlexHost31 account policy and propagate to the QWDTТ backend. Fail closed if backend synchronization cannot be confirmed; do not claim the edit succeeded.

## API contract to implement

Proposed administrator endpoints (names are provisional and must follow existing router conventions):

- `GET /api/v1/admin/qwdtt-accesses/{access_id}` — safe metadata only.
- `PATCH /api/v1/admin/qwdtt-accesses/{access_id}` — update label, expiry, tariff, device limit or state.
- `POST /api/v1/admin/qwdtt-accesses/{access_id}/rotate-password` — rotate the QWDTТ password and return the new profile once.
- `POST /api/v1/admin/qwdtt-accesses/{access_id}/suspend` and `/resume` — explicit lifecycle actions.

The implementation must use the existing admin authentication/role middleware, request-size limits, rate limits, CSRF protections for browser forms, and audit facilities where applicable. Do not expose these endpoints when admin API is disabled.

## UI

Add a QWDTТ access section to the existing administrator client/account view:
- show status, label, expiry, tariff, device limit and last synchronization result;
- provide an Edit action for safe metadata;
- provide a separate Rotate password action with a confirmation step;
- show provisioning/synchronization progress and errors;
- never display a password in a table or reveal it again after the one-time rotation response.

The customer cabinet should show that QWDTТ access exists and its status, without exposing admin-only editing controls.

## Required tests

- account ownership and role authorization;
- allowed-field validation and invalid tariff/expiry/device-limit rejection;
- optimistic concurrency / stale version rejection;
- secret redaction from list, detail, errors and audit logs;
- password rotation success, backend failure and rollback behavior;
- no revocation of the previous credential before replacement validation;
- expiry/suspension affects QWDTТ only and leaves AlexHost31 access intact;
- retry/reconciliation after regional adapter outage;
- disabled admin API does not register or serve these routes.

## Current integration prerequisite

Before implementing writes or exposing controls, verify that AlexHost31 has a compatible QWDTТ/WDTT regional adapter capable of create, update, password rotation, suspend/resume and status verification. Existing WDTT import code is an import path; it is not proof of an end-to-end QWDTТ access issuer. Until the adapter contract and tests exist, UI actions must not simulate success or mutate production credentials.
