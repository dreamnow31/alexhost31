# Email delivery and registration security

## Current implementation boundary

`accountapi/email.go` provides a reusable SMTP sender. It is not wired into the HTTP API and does not create accounts. There is deliberately no public registration or email-verification endpoint yet. Do not treat setting SMTP variables as enabling registration.

The sender:
- requires all SMTP settings before it is considered configured;
- requires SMTP STARTTLS and TLS 1.2 or newer, with certificate and hostname verification;
- rejects non-HTTPS verification URLs, URL userinfo, malformed recipient addresses, and header injection;
- applies connection and session deadlines;
- does not log the verification URL, recipient, or SMTP credentials.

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

Port 465 implicit-TLS mode is not supported by this sender. The connection must advertise STARTTLS; there is no plaintext fallback. Use a provider account authorized to send from the configured sender address.

## Requirements before public registration can be enabled

1. Add a dedicated pending-registration record; do not create an active account before address verification.
2. Normalize email addresses and enforce uniqueness in PostgreSQL with a database constraint.
3. Generate high-entropy, short-lived, single-use verification tokens. Store only a cryptographic hash, never the raw token.
4. Consume token and create/activate the account atomically in one transaction with row locks. Replays, expiry, and concurrent redemption must fail closed.
5. Apply resend cooldowns and rate limits by both source IP and normalized address. Keep responses neutral so callers cannot enumerate existing accounts.
6. Do not issue a paid subscription, trial, balance, device entitlement, or VPN configuration as a side effect of registration. Any trial must use the existing explicit trial policy and its one-time grant rules.
7. Do not trust a caller-supplied verification origin. Build HTTPS links from a separately validated public application base URL.
8. Keep registration disabled unless the complete mail configuration and public HTTPS origin are valid. SMTP delivery failure must not activate an account.
9. Add tests for duplicate addresses, enumeration resistance, token expiry/replay, concurrent redemption, rate limits, mail failure, disabled configuration, and transaction rollback.
10. Verify delivery, link handling, TLS, and abuse controls in a non-production environment before considering production enablement.

## Operational safety

- Never commit SMTP usernames, passwords, API keys, or live verification links.
- Never put raw verification tokens in logs, analytics, or database columns.
- Keep registration closed until the complete verification flow is implemented and tested.
- This document and the sender foundation do not authorize deployment, production configuration changes, or public registration enablement.
