# Invoice and quote foundation

This stage introduces immutable plan versions, subscription price snapshots, idempotent quotes and invoice storage. The API can calculate and persist a quote; it does not yet create a paid invoice or charge the account balance.

## Quote endpoint

`POST /api/v1/account/subscription/quote`

Requires an account Bearer session and an `Idempotency-Key` header (8-128 characters).

Request body:

```json
{"plan_id":"personal","period_count":3}
```

The server reads the current public plan version and active device count. It calculates:

- plan price × period count;
- additional device slots × plan add-on price × period count;
- total in integer RUB kopecks.

Supported period count is 1-12 months. No discounts are applied in this stage. Custom-price plans cannot be quoted through this endpoint. The quote expires after 15 minutes. Reusing an idempotency key with the same payload returns the original quote; using it with a different payload returns HTTP 409.

## Immutable price snapshots

- Every admin-created or admin-modified plan version is written in the same transaction as the plan change and audit event.
- Existing subscriptions are backfilled to a snapshot by migration 009 using the current plan values (historical purchase prices cannot be reconstructed from the current schema).
- A subscription continues to use its saved plan price and device policy until a successful renewal.
- On successful renewal, the current plan version becomes the snapshot for the next period.
- Device registration and renewal use the subscription's saved device limits and add-on price.

## Invoice schema

Migration 009 adds `billing_quotes`, `billing_invoices`, `billing_invoice_lines`, and `plan_versions`. It extends account ledger entry types for invoice charges/refunds. The existing separate subscription/device ledger worker remains active until a later stage switches it to a single invoice transaction. This PR does not issue invoices or perform any new balance debit.

## Safety

No production migration is executed. No active subscription, balance, device, payment or VPN access is changed by the quote endpoint.
