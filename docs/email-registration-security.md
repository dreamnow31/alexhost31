# Email delivery and registration security

## Current implementation boundary

`accountapi/registration_http.go` adds optional registration and verification endpoints. They are registered only when the service uses a store implementing the PostgreSQL pending-registration operations and a delivery cipher is supplied. The file-backed JSON store never exposes these routes. The service supplies the cipher only when PostgreSQL, complete SMTP settings, a valid public HTTPS origin, a stable worker ID, and the delivery key are all configured; the same gate starts the background outbox worker. Registration remains disabled by default.

The sender:
- requires all SMTP settings before it is considered configured;
- requires SMTP STARTTLS and TLS 1.2 or newer, with certificate and hostname verification;
- rejects non-HTTPS verification URLs, URL userinfo, malformed recipient addresses, and header injection;
- applies connection and session deadlines;
- does not log the verification URL, recipient, or SMTP credentials.

The delivery cipher:
- requires a base64-encoded 32-byte key;
- uses a fresh random nonce for every encryption;
- authenticates the registration ID and normalized recipient as associated data, preventing ciphertext from being moved to another row or address;
- returns generic authentication errors and never logs token material.

## SMTP environment

Set these values in the deployment secret manager or service environment, never in source control:

| Variable | Required | Meaning |
| --- | --- | --- |
| `ALEXHOST31_SMTP_HOST` | yes | SMTP server hostname (not a URL) |
| `ALEXHOST31_SMTP_PORT` | yes | STARTTLS port, normally 587 |
| `ALEXHOST31_SMTP_USERNAME` | yes | SMTP authentication username |
| `ALEXHOST31_SMTP_PASSWORD` | yes | SMTP authentication secret |
| `ALEXHOST31_SMTP_FROM` | yes | Sender email address |
| `ALEXHOST31_SMTP_FROM_NAME` | no | Display name |
| `ALEXHOST31_REGISTRATION_DELIVERY_KEY` | yes | Base64-encoded 32-byte random AES-256 key |
| `ALEXHOST31_PUBLIC_HTTPS_ORIGIN` | yes | HTTPS origin only, e.g. `https://accounts.example.com` |
| `ALEXHOST31_REGISTRATION_WORKER_ID` | yes | Stable, non-secret worker identifier |

Port 465 implicit-TLS mode is not supported by this sender. The connection must advertise STARTTLS; there is no plaintext fallback. Use a provider account authorized to send from the configured sender address.

Generate the delivery key in a trusted secret manager or secure operator environment, not in application logs or source control. Keep it stable across restarts and workers. Losing it makes queued ciphertext permanently undecryptable; rotating it requires a planned key-version migration and re-encryption process. Never reuse the SMTP password as the encryption key.

## Durable delivery design

Migration `015_registration_email_outbox.sql` now defines the durable outbox table. It references the pending registration (so the recipient is read from the pending row rather than duplicated in plaintext), stores only nonce-prefixed AES-GCM ciphertext, tracks key version/attempts/leases, and indexes due, expired-lease, and dead-letter work. The storage, transactional enqueue, claim/retry/complete operations, and background SMTP worker are implemented. Key-version rotation is not yet implemented. The flow is:
1. In one PostgreSQL transaction, create the pending registration and insert an outbox row containing only the encrypted token, registration ID, normalized recipient, attempt metadata, and timestamps.
2. Commit before contacting SMTP. A worker claims due rows with `FOR UPDATE SKIP LOCKED`, a bounded lease, and a stable operation ID.
3. Decrypt only after claiming the row. Build the verification URL from a separately validated HTTPS origin; never accept an origin from the request.
4. Send over mandatory STARTTLS. On success, mark the row complete and clear ciphertext. On failure, persist only a stable machine error code and schedule bounded exponential retry.
5. Reclaim expired leases after worker crashes. Cap attempts and move exhausted rows to a dead-letter state that can be inspected without exposing recipient/token content.
6. Resend must be a separate, rate-limited action that rotates the token and replaces its encrypted outbox payload atomically. Duplicate registration requests must not rotate a live token.

SMTP delivery is at-least-once: a process can crash after the SMTP server accepts a message but before the outbox completion is committed. Duplicate email delivery is therefore possible; token redemption remains single-use and idempotent from the user's perspective.

## Requirements before public registration can be enabled

1. Keep the pending-registration record separate; do not create an active account before address verification.
2. Normalize email addresses and enforce uniqueness in PostgreSQL with a database constraint.
3. Generate high-entropy, short-lived, single-use verification tokens. Store only a cryptographic hash in registration state; keep any delivery copy encrypted with the dedicated key.
4. Consume token and create/activate the account atomically in one transaction with row locks. Replays, expiry, and concurrent redemption must fail closed.
5. Keep responses neutral so callers cannot enumerate existing accounts. Per-process IP rate limits exist; add shared/distributed limits and address-based resend cooldowns before offering resend.
6. Do not issue a paid subscription, trial, balance, device entitlement, or VPN configuration as a side effect of registration. Any trial must use the existing explicit trial policy and its one-time grant rules.
7. Do not trust a caller-supplied verification origin. Build HTTPS links from a separately validated public application base URL.
8. Keep registration disabled unless PostgreSQL, the complete mail configuration, the delivery key, and public HTTPS origin are valid. SMTP delivery failure must not activate an account.
9. Extend integration tests for duplicate addresses, token expiry/replay, concurrent redemption, distributed rate limits, SMTP failure/retry, and transaction rollback. Current HTTP tests cover route gating, neutral responses, token replay, and fragment handling.
10. Verify delivery, link handling, TLS, and abuse controls in a non-production environment before considering production enablement.

## Operational safety

- Never commit SMTP usernames, passwords, encryption keys, API keys, or live verification links.
- Never put raw verification tokens in logs, analytics, or database columns.
- Keep registration closed until the complete verification flow is implemented and tested.
- This document and the sender/cipher foundations do not authorize deployment, production configuration changes, or public registration enablement.

## Resend design — not implemented

There is intentionally no public resend endpoint yet. A repeated registration request returns the same neutral response and does not rotate a live token. Do not add a resend handler by simply calling the registration creation method again.

Before exposing resend, implement all of the following together:
- Require a normalized email address and a generic response that does not reveal whether a pending or active account exists.
- Apply a shared/distributed cooldown keyed by a keyed hash of the normalized email, plus per-IP and global abuse limits. Do not store raw email addresses in rate-limit keys or logs.
- Serialize resend against registration and other resend attempts for the same address using the existing database transaction/advisory-lock pattern.
- Rotate the token hash and replace the encrypted outbox payload in one transaction. Invalidate the previous token in that same transaction; never leave two valid tokens for one pending registration.
- Preserve the original pending-registration expiry policy; a resend must not extend expiry indefinitely. Enforce a maximum resend count and cooldown.
- Ensure stale queued/sending deliveries cannot send a superseded token. Use a generation/version identifier in the outbox claim and completion path, or cancel older rows transactionally with lease-safe semantics.
- Do not reset the password or username from resend input. Resend must only deliver a new verification token for the existing pending registration.
- Test concurrent resends, registration-vs-resend races, old-token invalidation, outbox lease races, cooldown across multiple API instances, neutral responses, and SMTP retry behavior.

Until these conditions and tests exist, users whose verification email was not delivered must use the support/recovery process; do not weaken duplicate-registration protections to work around delivery failures.

## Shared rate limiting — implementation plan

The current login, administrator-login, registration, and email-verification limiters are process-local. They are bounded in memory, but their counters are not shared across API replicas. Do not expose a multi-replica deployment relying on these counters alone.

The PostgreSQL-backed design should be implemented as follows before public exposure:
- Add a dedicated migration for a compact rate-limit counter table. Store only a keyed digest of the normalized subject (IP address or email), a scope name, a fixed window start, count, and expiry/block timestamps. Never store raw IPs or email addresses in this table.
- Derive subject digests with HMAC-SHA-256 using a dedicated secret named ALEXHOST31_RATE_LIMIT_HMAC_KEY, not the registration-delivery key. Require a random key of at least 32 bytes, keep it stable across replicas, and fail closed for protected endpoints if PostgreSQL mode is configured without it.
- Use one atomic PostgreSQL statement/transaction to increment a subject+scope+window counter and return the resulting count and retry duration. Concurrent requests across replicas must not lose increments. Define and test window boundaries and expiry cleanup.
- Apply independent scopes for customer login, administrator login, registration IP, email verification IP, and (before resend exists) future resend IP/email/global limits. Do not share a success reset across unrelated scopes.
- Keep the existing in-memory limiter only for file-backed development/test mode. PostgreSQL-backed production mode must not silently fall back to per-process counters when the database limiter fails.
- Use the same trusted client-IP extraction policy for customer and administrator endpoints. Only honor forwarded client IP headers when the immediate peer is a configured trusted reverse proxy; otherwise use RemoteAddr. Do not trust arbitrary X-Real-IP or X-Forwarded-For values.
- Bound table growth with indexed expiry and periodic opportunistic cleanup; cleanup must be batched and must not run a full-table delete on every request.
- Preserve neutral registration responses. A database outage must not reveal account existence or permit unthrottled retries; protected auth/registration endpoints should return a generic temporary-unavailable response when their shared limiter cannot be consulted.
- Add PostgreSQL integration tests using two independent store/handler instances against the same database. Verify shared counts, concurrent increments, expiry, separate scopes, HMAC-key mismatch behavior, and fail-closed behavior.

Do not implement resend until the shared limiter and the lease-safe outbox token-generation design are in place.
