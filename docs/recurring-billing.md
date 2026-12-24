# AlexHost31 recurring billing

Migration `003_recurring_billing.sql` extends the central PostgreSQL schema. The migration runner applies numbered SQL files in lexical order; run it only against the intended database after reviewing the target DSN.

## Additional devices

- The first five non-revoked devices are included.
- Devices 6–50 cost 20 RUB (2,000 kopecks) for the first month at activation.
- Each paid device has its own `billing_period_ends_at` and `billing_status`.
- At renewal, 20 RUB is charged from the account balance and the device period advances by one calendar month.
- If the balance is insufficient, the device becomes `past_due`; it remains listed but must not be provisioned by a regional VPN adapter until its status returns to `active`.
- Revoking a device stops future recurring charges. No automatic refund is issued for the already-paid period.
- A hard maximum of 50 non-revoked devices per account is enforced by the account API and PostgreSQL constraints. Devices 51+ are not eligible for activation or renewal.

## Subscription renewal

- Active, trial and past-due subscriptions with `auto_renew = TRUE` are checked when `ends_at` is due.
- The current plan's `monthly_price_kopecks` is charged from the account ledger.
- On successful payment, the subscription period advances by one month and status becomes `active`.
- If the balance is insufficient, status becomes `past_due`; the due date is not advanced. The next billing pass retries after the balance is topped up.
- `auto_renew = FALSE` prevents further automatic subscription charges.

## Transaction safety

The API serializes billing and device registration by locking the account row. Each successful charge and its period advancement are committed in the same PostgreSQL transaction. Ledger references are deterministic per subscription/device period and protected by the unique ledger constraint. Money is stored as integer kopecks.

## Worker

The Account API runs a billing pass immediately at startup and then every minute by default. Override the interval with `ALEXHOST31_BILLING_INTERVAL` (minimum 15 seconds). The worker is enabled only for the PostgreSQL store. It logs cycle totals and errors; it never logs payment secrets or bearer tokens.

## Important deployment boundary

This code does not deploy itself. Before enabling the updated API, apply migration 003 to a backup-tested staging database and verify the YooMoney top-up flow, subscription renewals and device billing there. Regional VPN provisioning must explicitly reject devices with `billing_status = 'past_due'` and accounts with subscription status `past_due`; that integration is a separate stage. No production VPS, DNS, or database was changed by this PR.
