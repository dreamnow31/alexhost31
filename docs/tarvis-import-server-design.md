# TARVIS import: server-side implementation design

## Status

This document describes the next implementation stage. It is not an implemented API contract and does not claim that imports currently create accounts or VPN access.

The Android TARVIS tab decrypts a selected backup on-device, validates its manifest and embedded files, and displays a sanitized list. An administrator can explicitly stage only allowlisted metadata to the Account API and later read the non-secret operation status. The encrypted backup, legacy passwords, VPN keys and temporary credentials are never uploaded. Staging does not create accounts or VPN access.

## Findings in the current code

- `accountapi` owns central accounts, subscriptions, balances, administrator sessions and audit events in PostgreSQL.
- `AdminStore.CreateAdminAccount` creates a central account and writes an audit event in one PostgreSQL transaction.
- `AdminStore.AssignAdminSubscription` assigns a tariff for a caller-supplied duration (1..3650 days) in a transaction and writes an audit event.
- The VPN daemon owns a separate `passwords.json` database. Its local admin socket is a Unix socket protected by peer credentials and the server's main password.
- Existing daemon commands can create a client and apply live WRAP-key/peer effects, but they are not exposed as an authenticated remote region-agent API.
- `server_local_provisioning_protocol.go` and `server_provisioning_journal.go` define bounded prepare/commit/abort/status envelopes and a durable local operation journal. They are groundwork only; the current daemon command dispatch does not wire them into a remote provisioning service.
- `regions` and `vpn_account_bindings` describe region metadata and bindings, but there is no complete region transport/credential lifecycle in the Account API yet.

Therefore a central account transaction alone is not proof that VPN access exists. The import must be implemented as a recoverable cross-system workflow.

## Import data policy

1. Never import or reuse the legacy client password, legacy WireGuard private/public keys, server main password, SSH credentials, or outbound profile secrets.
2. Generate a fresh AlexHost31 credential and fresh VPN peer for every imported client.
3. Transfer only allowlisted business data: sanitized label, access state, expiry, traffic counters/history, quota mode and values, speed limits, and optional source identity used for deduplication.
4. Make target account credentials write-only. Store only a password hash; show a temporary password once after successful provisioning and never place it in audit events or logs.
5. Keep the source backup and source records unchanged. Source deletion is a separate, explicit later operation and is not part of import.

## Proposed workflow

Use a durable PostgreSQL import operation and a region-agent provisioning protocol. Do not hold a PostgreSQL transaction open while making network calls.

1. **Validate request** — authenticate an administrator; enforce request size, schema version, client count, bounds, and a stable idempotency key. Revalidate every field on the server even if Android already showed a preview.
2. **Stage operation** — in one transaction, insert the import operation and per-client staging rows. Record the selected tariff, duration, target region, sanitized source fingerprint, and actor. A repeated idempotency key returns the existing operation only when the request digest matches; otherwise return a conflict.
3. **Create pending accounts** — create target accounts and subscriptions in a transaction with an explicit pending-provisioning state. Never mark them active merely because the database rows exist.
4. **Prepare region provisioning** — send only target account/device identifiers and a fresh generated peer request to the authenticated region agent. The agent persists the operation ID before preparing local VPN state.
5. **Commit and verify** — commit the prepared region operation, query its status, and verify that the expected target peer/account binding is present. The region agent must be idempotent for prepare, commit, abort and status.
6. **Finalize centrally** — transactionally mark the import item and account binding active, mark the operation complete, and append redacted audit events. Reveal generated temporary credentials once in the response.
7. **Recover failures** — persist each phase. On timeout, query operation status before retrying. If provisioning cannot be completed, abort/compensate the region operation and deactivate or remove only the newly staged target records. Never touch source records.

## Proposed operation states

- `received`
- `validated`
- `staged`
- `provisioning`
- `verifying`
- `completed`
- `compensation_required`
- `rolled_back`
- `failed`

State transitions must be monotonic and validated. A worker should resume incomplete operations after restart. A stable operation ID must be reused for every retry.

## API boundary

Implemented administrator routes:
- `GET /api/v1/admin/tarvis-import-regions` — list enabled, usable target regions.
- `POST /api/v1/admin/tarvis-imports` — persist sanitized staging metadata with server-derived canonical request digest and administrator-scoped idempotency.
- `GET /api/v1/admin/tarvis-imports/{operationID}` — read safe operation and per-client status.

The stage request includes the target region and source format version. It accepts only sanitized labels, status/expiry, traffic counters, quota shape and speed limits; it does not accept a tariff, duration, target password, VPN private key or backup bytes. Those account-creation decisions belong to the later explicit import operation.

The region agent still needs a separate authenticated interface (prefer mutual TLS with per-region identity and rotation). It must not expose the daemon's Unix admin socket or accept arbitrary shell commands. Its narrow protocol should support prepare, commit, abort and status with strict JSON decoding, bounded bodies, request digests, and durable operation IDs. These remain future implementation work, not live server behavior.

## Required tests before enabling import

- Duplicate idempotency key with same digest returns the same operation; conflicting digest is rejected.
- Administrator role is checked on every request.
- No legacy credential, key material, backup main password or secret profile value appears in API responses, logs, audit data or target database rows.
- Per-client tariff, duration, quota, speed and expiry are validated and snapshotted.
- PostgreSQL transaction rollback leaves no charged balance or partially active subscription.
- Region prepare/commit retries are idempotent across daemon restart.
- A lost response is resolved by status lookup, not by creating a second peer.
- Provisioning failure triggers compensation of target-side state only.
- Source records and backup bytes remain untouched in every success and failure path.
- Temporary credentials are returned once and cannot be fetched again from operation status.

## Implemented foundation in the current Draft branch

Migration `007_tarvis_import_staging.sql` now adds durable, non-secret PostgreSQL staging tables:

- `tarvis_import_operations` records the administrator actor, target region, request SHA-256, source format version, idempotency key, bounded client count, workflow state and safe failure code.
- `tarvis_import_clients` records an ordered client slot, source-record digest, sanitized label, allowlisted status/expiry/traffic/quota metadata, per-direction traffic and speed limits, staging state and optional target account/binding references. Migration `010_tarvis_import_labels_directional_speed.sql` preserves the legacy download/upload Kbit/s values without flattening them into one rate.
- Database constraints enforce administrator-scoped idempotency, digest lengths, supported states, format versions, client-count bounds and non-negative counters. Migration `008_tarvis_import_invariants.sql` additionally enforces non-zero request digests, the exact idempotency/failure-code alphabets, positive bounded import sizes, speed-limit bounds, and consistency between terminal states and completion timestamps. Failure codes are also database-restricted to compensation/rollback/failure states, preventing stale error metadata on an otherwise active operation. These checks protect direct database paths as well as service validation.
- Recovery indexes cover non-terminal operations. No backup bytes, passwords, private keys, WireGuard profiles, temporary credentials or raw source client identifiers are stored.

A PostgreSQL integration test applies the relevant migrations in an isolated schema and verifies successful staging, duplicate idempotency rejection, digest-length validation and non-negative traffic constraints. The Account API package also now contains a pure, unit-tested monotonic operation-state transition graph; same-state retries are idempotent and terminal states cannot be reopened. The PostgreSQL store now exposes an internal staging method that revalidates bounded allowlisted metadata, requires a live administrator session, checks that the target region is enabled, and atomically inserts the operation, per-client rows and redacted audit event. Same-key/same-digest retries return the existing operation; a changed digest conflicts. Concurrent first submissions are handled with `INSERT ... ON CONFLICT DO NOTHING RETURNING`; a losing transaction reads and locks the committed winner, compares the digest in constant time, and returns that same operation or a conflict. Idempotency keys are restricted to a bounded ASCII identifier alphabet, and persisted failure codes accept only lowercase machine-readable identifiers (no free-form remote error text). The PostgreSQL integration test launches eight simultaneous first submissions with the same key and digest and asserts that all callers converge on one operation ID. The CI job supplies a PostgreSQL 16 service and `ALEXHOST31_TEST_POSTGRES_DSN`, so this integration test is exercised rather than skipped in that workflow. A row-locked transition method applies the state graph and audit record transactionally. Administrator-only staging and status routes expose the operation state and safe per-client status without returning source fingerprints or secret material. A PostgreSQL integration test covers staging replay/conflict, guarded state transitions, and status reads when `ALEXHOST31_TEST_POSTGRES_DSN` is configured.

**This is still staging only.** The current Draft adds authenticated staging/region/status routes and an Android control for staging sanitized metadata. No account creation, subscription assignment, region-agent call, peer allocation or temporary-password delivery is implemented. Those remain blocked on the authenticated provisioning transport and the complete transaction/recovery workflow described above.
