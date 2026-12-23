# Invoice-based renewal worker

## Billing mode isolation

Migration 011 adds `subscriptions.billing_mode`:

- `legacy` is the default for every existing subscription.
- `invoice` is used by new trial subscriptions and future subscription checkout.

The legacy `ProcessDueBilling` worker only selects legacy subscriptions. Its device-renewal query excludes accounts with an active invoice-managed subscription. The invoice worker only selects invoice-managed subscriptions. This separation prevents both workers from charging the same period.

## Invoice renewal

`cmd/invoice-billing-worker` runs one invoice-billing pass:

- Locks the account and due subscription rows.
- Calculates the plan amount plus active paid device slots from the subscription's immutable price/device snapshot.
- Creates one invoice per subscription period; a unique subscription/period index and deterministic idempotency key prevent duplicate invoices.
- Writes plan and add-on device lines.
- If balance is sufficient, records one `invoice_charge` ledger entry and advances the subscription in the same transaction.
- If balance is insufficient, keeps the invoice as `past_due`, marks the subscription past due, and retries the same invoice on the next pass.
- On successful renewal, adopts the current plan version for the next period. The current period remains priced from its saved snapshot.
- Auto-renewing trials convert through this invoice path. A plan that has become custom-priced or zero-priced is not silently converted; the trial expires and is audited.

## Additional device slots

For an invoice-managed subscription, a new paid device slot creates its own paid add-on invoice and ledger debit in the same device-registration transaction. The old per-device renewal worker does not process these devices. Future subscription renewal invoices include all currently active paid slots. Repeated registration of the same device within the same subscription period reuses the same idempotency key and does not debit twice.

Additional device activation is blocked while the invoice-managed subscription is past due; refreshing an already active device remains allowed.

## Operations

`cmd/invoice-billing-worker` is a one-shot command. It must be scheduled by an operator after deployment; this PR does not install a production timer or run the worker. Existing subscriptions remain on legacy billing until explicitly moved to invoice mode. No account is migrated to invoice mode by migration 011.

## Limits

- Existing balances and historical ledger entries are not rewritten.
- This stage implements invoice renewals and add-on device invoices, but not paid-plan checkout from a quote.
- Device add-on activation currently charges the full monthly slot fee for the remaining current subscription period; no partial-period proration is applied.
- Migrations 011 and earlier are not executed against any database by this PR.
