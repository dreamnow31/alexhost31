# Subscription checkout

## Endpoint

`POST /api/v1/account/subscription/checkout`

Requires an account Bearer session and an `Idempotency-Key` header (8-128 characters).

Request:

```json
{"quote_id":"123e4567-e89b-12d3-a456-426614174000","auto_renew":false}
```

The quote must belong to the account, be unexpired and unused. Checkout rechecks the active device count, immutable plan version, device limits and all quote totals before proceeding.

## Balance payment

Checkout pays from the internal account balance. If the balance is insufficient, the API returns HTTP 402 with `required_kopecks` and `available_kopecks`; no invoice, subscription, ledger debit or quote consumption is committed. The user can top up and retry while the quote remains valid.

On success, one PostgreSQL transaction:

1. Creates an invoice and plan/add-on lines.
2. Creates an invoice-managed subscription with immutable price/device snapshots.
3. Debits the balance once using `invoice_charge`.
4. Marks the quote consumed.
5. Closes an existing trial (if present) and records its upgrade.
6. Writes the subscription purchase audit event.

The subscription's first paid period is 1-12 months as specified by the quote. Auto-renew is false unless explicitly requested. Later renewals use the invoice worker.

## Idempotency and restrictions

- Replaying the same key and quote returns the existing paid invoice and subscription.
- Reusing the key with a different quote returns HTTP 409.
- A quote can be consumed only once, even with a different key.
- The current device count must still match the quote; otherwise a new quote is required.
- An existing paid/past-due subscription blocks a second purchase. An active trial can be upgraded to a paid plan.
- A custom-price plan cannot be purchased from a standard quote.

## Operations

This stage does not call YooMoney directly; it spends the internal balance funded by top-ups. No database migration or production deployment is performed by this PR.
