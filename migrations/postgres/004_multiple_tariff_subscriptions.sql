-- Independent active subscriptions and prepaid tariff entitlements.
-- Apply after 003_recurring_billing.sql. Purchases debit the account balance;
-- external checkout can fund the balance separately through the existing payment flow.

ALTER TABLE subscriptions
    ADD COLUMN IF NOT EXISTS auto_renew BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS billing_price_kopecks BIGINT,
    ADD COLUMN IF NOT EXISTS plan_name_snapshot TEXT;

CREATE TABLE IF NOT EXISTS tariff_purchases (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    plan_id TEXT NOT NULL REFERENCES plans(id),
    idempotency_key TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending_activation', 'activated', 'cancelled')),
    price_kopecks BIGINT NOT NULL CHECK (price_kopecks >= 0),
    traffic_quota_bytes BIGINT CHECK (traffic_quota_bytes IS NULL OR traffic_quota_bytes >= 0),
    plan_name_snapshot TEXT NOT NULL,
    purchased_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    activated_at TIMESTAMPTZ,
    subscription_id UUID REFERENCES subscriptions(id),
    UNIQUE (account_id, idempotency_key),
    CHECK (
        (status = 'pending_activation' AND activated_at IS NULL AND subscription_id IS NULL)
        OR (status = 'activated' AND activated_at IS NOT NULL AND subscription_id IS NOT NULL)
        OR status = 'cancelled'
    )
);

CREATE INDEX IF NOT EXISTS tariff_purchases_account_queue_idx
    ON tariff_purchases(account_id, purchased_at, id)
    WHERE status = 'pending_activation';

CREATE INDEX IF NOT EXISTS subscriptions_account_active_idx
    ON subscriptions(account_id, starts_at, ends_at)
    WHERE status IN ('trial', 'active', 'past_due');

-- Preserve current tariff price/name for existing subscriptions.
UPDATE subscriptions s
SET billing_price_kopecks = p.monthly_price_kopecks,
    plan_name_snapshot = p.name
FROM plans p
WHERE p.id = s.plan_id
  AND (s.billing_price_kopecks IS NULL OR s.plan_name_snapshot IS NULL);

-- Keep the original activation intent bound to the idempotency key.
ALTER TABLE tariff_purchases
    ADD COLUMN IF NOT EXISTS activate_immediately BOOLEAN NOT NULL DEFAULT FALSE;
