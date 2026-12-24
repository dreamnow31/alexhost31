# AlexHost31 Account API — staging notes

This service is an isolated backend slice for the Android cabinet. PostgreSQL runtime storage and migrations are implemented, but the service is not connected to the VPN daemon, production billing, YooMoney, or the Windows client yet.

## Implemented routes

- `GET /healthz` — liveness check.
- `POST /api/v1/auth/login` — accepts `username` and `password`, returns an opaque Bearer access token.
- `GET /api/v1/account/summary` — returns the cabinet fields used by Android: `balance_rub`, `subscription_status`, `remaining_days`, `traffic_used_bytes`, `traffic_quota_bytes`, `ping_ms`, `device_count`, `plan_name`.
- `POST /api/v1/auth/logout` — revokes the current token.

The session lifetime is 30 days. Only SHA-256 token hashes are persisted. Passwords are stored as bcrypt hashes (cost 12), never as plaintext. Login requests are limited to five failed attempts per source IP per 15-minute window. Request bodies are limited to 16 KiB, unknown JSON fields are rejected, and responses set `Cache-Control: no-store`.

## Start locally

For local file-backed development, use a private persistent directory and keep the service bound to loopback:

```sh
install -d -m 0700 /var/lib/alexhost31
export ALEXHOST31_ACCOUNT_DB=/var/lib/alexhost31/accounts.json
export ALEXHOST31_ACCOUNT_API_ADDR=127.0.0.1:8090
go run ./cmd/account-api
```

To use PostgreSQL, set `ALEXHOST31_DATABASE_URL` in the protected service environment and apply migrations first:

```sh
go run ./cmd/account-migrate
ALEXHOST31_NEW_USER_PASSWORD="$(secret-manager read alexhost31/new-user-password)" go run ./cmd/account-user example.user
go run ./cmd/account-api
```

The service and provisioning CLI select PostgreSQL automatically when `ALEXHOST31_DATABASE_URL` is set. Do not paste a real connection string or password into source control or chat.

The account provisioning command requires a password of 12–72 bytes and a username of 3–64 permitted characters. It stores only the bcrypt hash. If `ALEXHOST31_DATABASE_URL` is absent, it falls back to the file store and requires `ALEXHOST31_ACCOUNT_DB`.

## Current storage boundary

The PostgreSQL store is selected when `ALEXHOST31_DATABASE_URL` is set. It stores password hashes, token hashes and account summary data in PostgreSQL. Run `go run ./cmd/account-migrate` with that variable configured before starting the API. The JSON file store is a local development fallback only: it uses atomic replacement and mode 0600 but is single-process and not safe for multiple replicas or concurrent writers. The current service must not be deployed to the production VPN host as part of this change.

New accounts initially have no subscription, traffic quota, or plan. The PostgreSQL summary is derived from the account ledger, subscription, traffic usage, and active-device tables; values remain absent until those billing and VPN integrations populate the records. The current API does not expose a public summary-write route.

## Deployment and security requirements still outstanding

- Put the API behind HTTPS at the account domain using a separately managed reverse proxy; the Go service itself listens on loopback by default and does not terminate TLS.
- Configure a trusted proxy to overwrite `X-Real-IP`; the service trusts that header only when the TCP peer is loopback.
- Use PostgreSQL (not the JSON fallback) for production, multi-instance, or multi-region operation; configure managed backups, point-in-time recovery and restore drills.
- Add refresh-token rotation, email/phone recovery, account lockout and audit trail.
- Connect the central subscription, device, and traffic ledgers. Do not copy VPN peer passwords or protocol credentials into the account store.
- Add admin authorization and audit before adding any user-facing account, device, payment, or tariff mutation endpoints.
- Implement YooMoney hosted checkout and cryptographically verified, idempotent server notifications. Browser redirects are not proof of payment.
- Add integration tests against the production-like database and reverse-proxy configuration.

No production server, DNS, payment provider, APK release, or Windows release is changed by this branch.

## PostgreSQL target schema

A first PostgreSQL schema draft is in `migrations/postgres/001_account_core.sql`. It defines accounts, hashed sessions, plans, subscriptions, devices, an append-only money ledger, payments, idempotent webhook events, traffic usage, and audit events. Money is stored in integer kopecks. The agreed device policy is encoded as 5 included devices, 50 maximum, and 2,000 kopecks (20 ₽) per additional device per month.

The migrations are now executable through `cmd/account-migrate` and the account API can use PostgreSQL for authentication, sessions and summary reads. However, the current billing/device/region tables are not yet wired to payment processing or VPN nodes. Do not apply them to a live production database until backups, restore drills, operational monitoring and production configuration are reviewed.

## Multi-region VPN identity boundary

The regional WDTT server database contains VPN-specific credentials and peer material (including VPN passwords and WireGuard private keys). Those values must remain on the VPN node and must never be copied into the central account database, Android app, Windows app, or public repository.

The target migration `migrations/postgres/002_regions_and_account_moves.sql` introduces a region registry, a mapping from a central account UUID to a non-secret remote account reference, and a durable account-move operation journal. The journal supports idempotent retries and explicit rollback states. A transfer implementation must provision and verify the target region first, then switch the central binding, and only then disable the old binding. If verification fails, the old access remains active.

The customer location listing and migration endpoints are described in the opt-in section below. Region-binding and transfer-journal tables are used only when the explicit migration feature flag is enabled. No regional server is modified by default.


## Regional account migration (opt-in)

The customer migration API and restart recovery worker are available only when the process is explicitly started with `ALEXHOST31_REGION_MOVE_ENABLED=true` and PostgreSQL storage is configured. The flag is off by default. When enabled, the API exposes:

- `POST /api/v1/account/region/move` — authenticated customer request with `target_region_id` and a 16–128 character `idempotency_key`. It only writes the durable request and returns HTTP 202; remote provisioning runs in the background worker.
- `GET /api/v1/account/region/move` — authenticated status of the customer's latest move.

Each registered region must have a separate agent secret in the protected process environment named `ALEXHOST31_REGION_AGENT_TOKEN_<REGION_ID>`, where the region ID is uppercased and hyphens become underscores (for example, `de-frankfurt` becomes `ALEXHOST31_REGION_AGENT_TOKEN_DE_FRANKFURT`). Secrets are read at request time and are not written to PostgreSQL or returned to customers. The region API endpoint must be HTTPS and the agent must be reachable from the account API host.

The recovery worker starts automatically only when the opt-in flag is enabled. It processes queued and interrupted journal entries at startup and every 30 seconds. Customers poll the GET status endpoint; the HTTP request does not wait for remote agent calls. Do not enable this flag until region endpoints, tokens, agent TLS, backups and recovery procedures have been validated in a non-production environment.

Subscription expiry is snapshotted in the migration journal when the request is accepted. A finite subscription keeps its exact expiry; `ends_at IS NULL` is marked explicitly as perpetual and is provisioned with the regional agent's zero-expiry value. The journal stores a separate perpetual marker so missing legacy expiry data cannot accidentally become permanent access. Recovery uses the snapshot rather than recalculating expiry from a later subscription row. The route has not been enabled on any production service, and no real regional agents have been contacted by CI.


### Concurrency and capacity safeguards

- Region-move execution obtains a PostgreSQL session-level advisory lock keyed by account UUID. The lock is held across remote agent calls and central commit, so customer requests and recovery workers on separate API instances cannot run the same account migration concurrently.
- If the lock cannot be released cleanly, the database connection is discarded rather than returned to the pool with a potentially-held session lock.
- Destination capacity checks include unfinished migration journal entries as reservations. The target region row is locked while the reservation check and journal insert run, preventing concurrent requests from overbooking the same region.
- A move is refused if the account has zero or multiple active central VPN bindings. Ambiguous existing assignments require manual reconciliation instead of guessing which source should be disabled.
- If a database connection fails during central commit, the coordinator reads the durable journal before attempting remote compensation. If the commit outcome cannot be verified, it leaves the operation recoverable rather than risking rollback of an already-completed migration.
