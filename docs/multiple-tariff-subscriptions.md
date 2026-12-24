# Multiple tariff subscriptions

This feature is built on the account API, YooMoney balance top-up, and recurring billing branch.

## Account API

- `GET /api/v1/account/subscriptions` returns every subscription plus the `pending_activation` queue.
- `PATCH /api/v1/account/subscriptions/{subscriptionID}/auto-renew` changes auto-renew for exactly one owned subscription.
- `POST /api/v1/account/tariff-purchases` purchases a tariff from the account balance. Body: `plan_id`, `idempotency_key`, `activate_now`.
- `POST /api/v1/account/tariff-purchases/{purchaseID}/activate` activates a prepaid purchase.

A tariff purchase is debited from the account balance in the same PostgreSQL transaction that records the entitlement. The existing YooMoney flow tops up that balance; no external payment is assumed or simulated by these endpoints.

## Semantics

- Immediate purchases create a separate active subscription.
- Prepaid purchases are stored as `pending_activation` and do not start their validity period until the user activates them.
- Activation locks the account and purchase row, creates the subscription, and changes the purchase state in one transaction. Repeated/concurrent activation cannot create duplicate subscriptions.
- Purchase price and plan name are snapshotted. Automatic renewal uses the saved purchase-time price rather than a subsequently edited plan price. The renewal query also keeps working if the referenced plan is archived, because the subscription snapshot remains authoritative.
- Auto-renew is controlled per subscription. The legacy account-wide endpoint remains for compatibility and should not be used by new clients.
- Android and Windows should use the same response contract and present active subscriptions separately from prepaid purchases.

## Migration

Apply `004_multiple_tariff_subscriptions.sql` after `003_recurring_billing.sql`. It adds price snapshots and the prepaid entitlement table. It does not modify existing account balances or provision VPN access.

## Follow-up before production

- Extend invoice/payment history to display tariff purchase debits and refunds as distinct entries.
- Define refund/cancellation rules for active and pending entitlements.
- Connect subscription entitlements to region provisioning only after a separately reviewed, idempotent provisioning workflow exists.
- Add PostgreSQL integration tests for concurrent activation, insufficient balance, idempotency, and webhook retries.
- Confirm the plan-catalog migration chain before merging the catalog API work.

No production database, payment provider, VPN region, or live account is modified by this feature branch.
