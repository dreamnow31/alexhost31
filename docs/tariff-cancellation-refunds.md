# Tariff cancellation and refund policy proposal

Status: design proposal only. This document does not authorize or perform refunds, payment-provider calls, balance changes, or VPN access changes.

## Goals

- Make cancellation and refund outcomes deterministic across Android, Windows, the account API, and the admin panel.
- Preserve an append-only financial ledger.
- Make every state transition transactional, auditable, and idempotent.
- Prevent a refund racing with prepaid activation, subscription renewal, or another refund.

## Proposed customer-facing rules

### Prepaid purchase that has not been activated

- The customer may request cancellation while the purchase is in `pending_activation`.
- On approval, mark the entitlement `cancelled` and append one full refund ledger entry in the same database transaction.
- The original purchase debit remains unchanged.
- The refund amount cannot exceed the captured purchase amount less prior refunds.
- A cancelled entitlement cannot be activated.

### Activated subscription

- Disabling auto-renew stops future renewals; it does not cancel the current paid period.
- A cancellation request for an active subscription defaults to `cancel_at_period_end`: access remains until the paid-through date and no future renewal is attempted.
- No automatic prorated refund is proposed for a period that has started. Exceptional refunds require a separately authorized admin review and an explicit reason.
- An expired or already cancelled subscription cannot receive a second cancellation transition.

### Payment reversal / chargeback

- A provider-confirmed reversal is recorded as a separate financial event.
- Do not infer a provider reversal from a customer cancellation request.
- Provider event IDs and refund request IDs must be unique and idempotent.

## State model

| Resource | Allowed transitions |
|---|---|
| Pending purchase | `pending_activation -> cancelled` (refund transaction) |
| Pending purchase | `pending_activation -> activated` (existing FIFO activation transaction) |
| Active subscription | `active -> cancel_at_period_end` |
| Active subscription | `active -> cancelled` only for an explicitly authorized immediate revocation |
| Cancel-at-period-end subscription | `cancel_at_period_end -> expired` at paid-through time |
| Refund | `requested -> approved -> posted`, or `requested -> rejected` |

Terminal states must not transition back to pending or active. Re-purchase creates a new purchase ID and idempotency key.

## Transaction and concurrency invariants

1. Lock the account row first, then the purchase or subscription row. Use this same lock order in purchase, activation, cancellation, refund, and renewal flows.
2. Check ownership and current state after acquiring locks.
3. Insert the refund ledger entry and update the entitlement in one transaction.
4. Use a unique idempotency key for each refund operation; a retry returns the original result.
5. The sum of posted refunds for a purchase must never exceed its original debit.
6. Never update or delete the original debit. Record refunds as positive `refund` ledger entries with a reference to the original purchase.
7. Emit an audit event with actor, reason, amount, purchase/subscription IDs, and request ID.
8. Do not call an external payment provider while holding a database transaction. If a provider refund is required, use an outbox/workflow with idempotent delivery and reconciliation.
9. Do not revoke VPN peers as a side effect of a balance refund until a separately reviewed entitlement-to-provisioning workflow exists.

## API proposal

- `POST /api/v1/account/tariff-purchases/{purchaseID}/cancel`
  - customer cancellation for a pending prepaid purchase;
  - body: `idempotency_key`;
  - returns the cancelled purchase and posted refund amount.
- `POST /api/v1/account/subscriptions/{subscriptionID}/cancel`
  - defaults to cancellation at period end;
  - body: `idempotency_key`;
  - returns cancellation effective time and renewal state.
- Administrative exceptional refund endpoint must be separately authenticated, permission-checked, reason-required, and auditable.

All monetary values are integer kopecks. Android and Windows must share the same response and error contract.

## Required tests before implementation is considered complete

- Concurrent activation versus cancellation of the same prepaid purchase.
- Two concurrent cancellation requests with the same and different idempotency keys.
- Duplicate refund delivery and provider webhook retries.
- Partial and full refund bounds; reject over-refunds.
- Renewal racing with cancel-at-period-end.
- Ownership isolation and expired/revoked sessions.
- Transaction rollback if either ledger or entitlement update fails.
- Append-only ledger verification and audit event creation.

## Open product decisions

The defaults above are deliberately conservative. Before production activation, product owners must explicitly confirm:
- whether pending prepaid purchases are always fully refundable or have a time window;
- whether any active-period prorated refund is permitted;
- which admin roles can approve exceptions and above what amount;
- how consumed traffic or device charges affect an exceptional refund.

## Safety boundary

This is a proposal only. No live balances, payment provider, customer account, VPN peer, server, or production database is accessed or changed.
