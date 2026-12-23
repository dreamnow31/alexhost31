# AlexHost31 Account API — staging notes

This service is an isolated first backend slice for the Android cabinet. It is not connected to the VPN daemon, production billing, YooMoney, or the Windows client yet.

## Implemented routes

- `GET /healthz` — liveness check.
- `POST /api/v1/auth/login` — accepts `username` and `password`, returns an opaque Bearer access token.
- `GET /api/v1/account/summary` — returns the cabinet fields used by Android: `balance_rub`, `subscription_status`, `remaining_days`, `traffic_used_bytes`, `traffic_quota_bytes`, `ping_ms`, `device_count`, `plan_name`.
- `POST /api/v1/auth/logout` — revokes the current token.

The session lifetime is 30 days. Only SHA-256 token hashes are persisted. Passwords are stored as bcrypt hashes (cost 12), never as plaintext. Login requests are limited to five failed attempts per source IP per 15-minute window. Request bodies are limited to 16 KiB, unknown JSON fields are rejected, and responses set `Cache-Control: no-store`.

## Start locally

Use a private persistent directory and keep the service bound to loopback:

```sh
install -d -m 0700 /var/lib/alexhost31
export ALEXHOST31_ACCOUNT_DB=/var/lib/alexhost31/accounts.json
export ALEXHOST31_ACCOUNT_API_ADDR=127.0.0.1:8090
go run ./cmd/account-api
```

Create a user from a protected secret source (do not put the password in shell history or source control):

```sh
ALEXHOST31_ACCOUNT_DB=/var/lib/alexhost31/accounts.json \
ALEXHOST31_NEW_USER_PASSWORD="$(secret-manager read alexhost31/new-user-password)" \
go run ./cmd/account-user example.user
```

The account provisioning command requires a password of 12–72 bytes and a username of 3–64 permitted characters. It stores only the bcrypt hash.

## Current storage boundary

The current store is a private JSON file with atomic replacement, mode 0600, and a process-local mutex. It is intended for local development and a single-process staging test only. It is **not safe for multiple service replicas or concurrent writers from separate processes**. Before production or multi-region use, replace this adapter with PostgreSQL transactions, migrations, backups, and tested restore procedures. The current service must not be deployed to the production VPN host as part of this change.

The initial account records have no billing or traffic values, so the dashboard correctly shows dashes until trusted backend code calls `Store.UpdateSummary`. The current API does not expose a public summary-write route.

## Deployment and security requirements still outstanding

- Put the API behind HTTPS at the account domain using a separately managed reverse proxy; the Go service itself listens on loopback by default and does not terminate TLS.
- Configure a trusted proxy to overwrite `X-Real-IP`; the service trusts that header only when the TCP peer is loopback.
- Migrate the store to PostgreSQL before production, multi-instance, or multi-region use.
- Add refresh-token rotation, email/phone recovery, account lockout and audit trail.
- Connect the central subscription, device, and traffic ledgers. Do not copy VPN peer passwords or protocol credentials into the account store.
- Add admin authorization and audit before adding any user-facing account, device, payment, or tariff mutation endpoints.
- Implement YooMoney hosted checkout and cryptographically verified, idempotent server notifications. Browser redirects are not proof of payment.
- Add integration tests against the production-like database and reverse-proxy configuration.

No production server, DNS, payment provider, APK release, or Windows release is changed by this branch.

## PostgreSQL target schema

A first PostgreSQL schema draft is in `migrations/postgres/001_account_core.sql`. It defines accounts, hashed sessions, plans, subscriptions, devices, an append-only money ledger, payments, idempotent webhook events, traffic usage, and audit events. Money is stored in integer kopecks. The agreed device policy is encoded as 5 included devices, 50 maximum, and 2,000 kopecks (20 ₽) per additional device per month.

This migration is a design artifact only: the current service does not yet execute it and does not connect to PostgreSQL. Do not apply it to a live database until the PostgreSQL repository adapter, migration runner, transactional billing operations, and integration tests are ready.

## Multi-region VPN identity boundary

The regional WDTT server database contains VPN-specific credentials and peer material (including VPN passwords and WireGuard private keys). Those values must remain on the VPN node and must never be copied into the central account database, Android app, Windows app, or public repository.

The target migration `migrations/postgres/002_regions_and_account_moves.sql` introduces a region registry, a mapping from a central account UUID to a non-secret remote account reference, and a durable account-move operation journal. The journal supports idempotent retries and explicit rollback states. A transfer implementation must provision and verify the target region first, then switch the central binding, and only then disable the old binding. If verification fails, the old access remains active.

The current API does not yet expose location listing or migration routes, and the schema is not connected to the running JSON store. No regional server has been modified.
