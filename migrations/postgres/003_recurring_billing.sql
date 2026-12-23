-- AlexHost31 recurring subscription and per-device billing.
-- Apply after 001_account_core.sql. No historical balance is charged by this migration.

ALTER TABLE subscriptions
    ADD COLUMN IF NOT EXISTS auto_renew BOOLEAN NOT NULL DEFAULT TRUE;

ALTER TABLE account_devices
    ADD COLUMN IF NOT EXISTS billing_period_ends_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS billing_status TEXT NOT NULL DEFAULT 'active'
        CHECK (billing_status IN ('active', 'past_due'));

-- Existing devices beyond the five included slots start their first paid
-- period from migration time; no retroactive charge is created.
WITH ranked AS (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY account_id ORDER BY created_at, id) AS position
    FROM account_devices
    WHERE revoked_at IS NULL
)
UPDATE account_devices d
SET billing_period_ends_at = now() + interval '1 month'
FROM ranked r
WHERE d.id = r.id AND r.position > 5 AND d.billing_period_ends_at IS NULL;

CREATE INDEX IF NOT EXISTS account_devices_billing_due_idx
    ON account_devices (billing_period_ends_at, account_id)
    WHERE revoked_at IS NULL AND billing_period_ends_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS subscriptions_renewal_due_idx
    ON subscriptions (ends_at, account_id)
    WHERE auto_renew = TRUE AND status IN ('trial', 'active', 'past_due');
