# Android administrator console

## Goal

Add a role-gated administrator workspace to the Android application. It manages central AlexHost31 accounts and commercial entitlements through the central Account API. It complements, rather than replaces, the existing SSH-based VPN server administration screen.

The regular client experience remains unchanged. A client session must never gain administrator access by changing local preferences or by calling a hidden Android screen.

## Administrator capabilities

### Accounts and clients
- Search and page through accounts; inspect account state, balance, subscription history, traffic, devices and audit history.
- Create accounts, edit allowed account fields, deactivate/reactivate accounts, and perform a deliberate soft-delete/deactivation flow.
- Reset a client's password (never read or return an existing password); revoke active sessions after a reset when requested.
- Set and edit account traffic quota, connection speed policy and device allowance, with validation and an audit record.
- Assign an active tariff from the tariff catalogue, change an existing subscription, and inspect its billing snapshot and status.
- Revoke a registered device and review the account's device count.

### Tariffs
- List active and archived tariffs.
- Create, edit, activate/deactivate and archive tariffs.
- Configure name, monthly price, traffic quota, speed policy and supported device policy.
- Preserve the tariff name and price snapshot on already-created subscriptions when a catalogue tariff is edited.

The existing commercial device policy remains the default: five included devices, a maximum of fifty devices, and 2,000 kopecks per additional device-month. Changing those fixed product rules requires a separate reviewed billing migration; the UI must not silently override them.

### Additional services
- Create, edit, activate/deactivate and archive add-on products.
- Configure a display name, description, price, billing period and service-specific configuration.
- Assign and revoke an add-on for an account; show its status and effective dates.
- Record every assignment/revocation in the audit log. Add-ons must not directly mutate a live VPN peer unless a separate provisioning operation has been prepared and committed successfully.

### Connection keys
- Keep all existing WDTT connection links, QR codes and transfer files working.
- Add a second qwdtt://connect?... shareable key format. It carries the same validated v1 connection payload as wdtt://connect?...; it is an additional URI format, not a new cryptographic protocol or a replacement for existing keys.
- Show both formats after a client is created or its password is reset, with separate copy/share/QR/file actions.
- The same key-generation and validation path must be available to an administrator's own client profile.
- Never store the plaintext connection password or a full shareable key in audit events or analytics.

## Security model

- Add a persistent server-side account role (client or admin); default all existing and newly registered accounts to client.
- Protect every /api/v1/admin/* endpoint by validating the bearer session against the database and checking the role on every request.
- Do not trust a role, flag, hidden route, or account ID supplied by the Android client.
- Use parameterized SQL and database transactions for multi-row account, subscription, payment-ledger and add-on changes.
- Passwords are write-only inputs and are stored only as bcrypt hashes.
- Deactivation revokes active sessions. The last active administrator cannot be demoted or deactivated through ordinary account-management operations.
- Add an immutable audit record for each administrative mutation: actor, target, action, timestamp and redacted before/after fields.
- Return only public account metadata. Never expose password hashes, bearer-token hashes, SSH credentials, node URLs, server private keys or WireGuard private keys.
- Destructive operations require a confirmation step in the Android UI and are soft-deletes where historical billing references exist.

## API surface (planned)

All routes below require a valid administrator bearer session.

- GET/POST /api/v1/admin/accounts
- GET/PATCH/DELETE /api/v1/admin/accounts/{accountID}
- PUT /api/v1/admin/accounts/{accountID}/password
- GET/POST /api/v1/admin/plans
- PATCH/DELETE /api/v1/admin/plans/{planID}
- POST /api/v1/admin/accounts/{accountID}/subscriptions
- PATCH /api/v1/admin/subscriptions/{subscriptionID}
- GET/POST /api/v1/admin/addons
- PATCH/DELETE /api/v1/admin/addons/{addonID}
- POST/DELETE /api/v1/admin/accounts/{accountID}/addons/{addonID}
- GET /api/v1/admin/audit

The Android client must use the existing central API base domain and its session token. It must not connect directly to PostgreSQL or use the VPN node's SSH credentials for account billing operations.

## Delivery sequence

1. Preserve and test WDTT compatibility while adding QWDTT generation, import and Android deep-link registration.
2. Add database roles, safe administrator bootstrap, account and tariff management API, and audit events.
3. Add add-on catalogue and per-account add-on assignment with transactional billing semantics.
4. Add Android repository/view-model and administrator navigation; show the workspace only after server-side role confirmation.
5. Connect existing VPN client operations to central account IDs through the durable provisioning journal. A tariff or add-on assignment must not be reported as provisioned until the region agent and local VPN daemon confirm it.
6. Run Go tests, Android unit tests and debug build; test account role boundaries, audit redaction, billing rollback and provisioning compensation.

## Current implementation boundary

The QWDTT URI codec, import normalization and Android scheme registration are being added in this branch. The administrator workspace, role migration, central account CRUD, tariff/add-on endpoints and end-to-end provisioning are follow-up implementation stages; this document does not claim they are already implemented.
