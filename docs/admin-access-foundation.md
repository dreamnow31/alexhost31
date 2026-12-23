# Administrator access foundation

## Scope

This stage adds PostgreSQL storage and an opt-in administrator authentication plane. It provides login/logout, an authenticated identity endpoint, role-permission middleware, and a one-time operator bootstrap CLI. It does not yet provide plan CRUD, trial management, or an audit viewer. No administrator is provisioned by migration.

## Roles and permissions

| Role | Intended permissions |
| --- | --- |
| **super_admin** | Manage administrator accounts and roles; read, edit, publish, unpublish and archive plans; manage billing policy; inspect audit history. |
| **billing_admin** | Read and edit plan metadata/prices and trial policy; publish/unpublish plans; read billing audit history. Cannot manage administrator accounts or grant super-admin access. |
| **support_readonly** | Read account and subscription support views and audit history. No writes, no plan publication, no credential or payment-secret access. |

The API implementation must use an explicit permission map in code. It must not infer permissions from role-name ordering or accept caller-supplied role claims.

## Storage

Migration **007_admin_access.sql** creates:

- **admin_users**: normalized unique email, bcrypt-compatible password hash, constrained role, active flag and login timestamps.
- **admin_sessions**: only SHA-256 token hashes are persisted; sessions have expiry and revocation timestamps and are invalid when the user is inactive.
- **admin_audit_events**: append-only event records with actor snapshot, action, resource and structured details.

Administrator deletion should be implemented as deactivation, not row deletion, so audit attribution remains stable. Session validation must join the active user and reject expired or revoked sessions.

## Authentication requirements for the API stage

- Separate admin login/logout endpoints (`/api/v1/admin/auth/login` and `/api/v1/admin/auth/logout`); never accept customer account tokens as admin credentials.\n- `GET /api/v1/admin/me` returns the authenticated administrator identity; role checks are performed server-side by permission middleware.
- Passwords are verified with bcrypt; login failures are rate-limited independently from customer login.
- Generate at least 256 bits of cryptographic randomness for bearer tokens; store only SHA-256 hashes.
- Use short-lived admin sessions (target 8 hours), revoke on logout, and support global revocation by deactivating an administrator.
- Do not trust forwarded IP headers unless the deployment has an explicit trusted-proxy configuration.
- Require TLS at the deployment boundary; do not enable admin endpoints on the public listener until TLS/proxy assumptions and bootstrap are configured.
- Do not put passwords, bearer tokens, payment secrets, or full payment payloads into audit details.
- Every successful mutation must write its audit event in the same PostgreSQL transaction as the mutation.
- Deny by default. Check permissions on every request, not only in the UI.

## Bootstrap and operations

No default password, seeded administrator, or public self-registration is created. The follow-up API/CLI stage must provide a one-time, operator-controlled bootstrap path that requires an explicit secret or secure interactive provisioning and refuses to replace an existing active super-admin. Bootstrap credentials must never be committed to the repository or logged.

## Follow-up implementation sequence

1. Add admin login/session validation, logout, role-based middleware and a secure one-time bootstrap command.
2. Add read-only admin catalog endpoints.
3. Add transactional plan and trial-policy updates with optimistic concurrency (the expected version must match; successful updates increment it).
4. Add publication/archive operations and transactional audit events.
5. Add integration tests for privilege escalation, expired/revoked sessions, inactive admins, stale versions and audit rollback.

## Runtime enablement\n\nThe admin routes are not registered by default. Enable them only with `ALEXHOST31_ADMIN_API_ENABLED=true`; the account API refuses this setting unless its listener address is a loopback IP. Keep the listener private and place it behind an explicitly configured TLS-terminating reverse proxy with strict access controls. The default listener remains `127.0.0.1:8090`. The feature flag is not a substitute for TLS or network isolation.\n\n## Migration safety

The migration is additive. It does not seed users, alter existing customer sessions, change plan prices, publish existing plans, or run itself. It must be reviewed and applied only through the normal controlled migration process.
