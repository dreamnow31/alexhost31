-- One trial grant per account; no trial grants are seeded by migration.
CREATE TABLE IF NOT EXISTS trial_grants (
    account_id UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE RESTRICT,
    subscription_id UUID NOT NULL UNIQUE REFERENCES subscriptions(id) ON DELETE RESTRICT,
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ends_at TIMESTAMPTZ NOT NULL,
    policy_version BIGINT NOT NULL CHECK (policy_version >= 1),
    granted_by TEXT NOT NULL DEFAULT 'account',
    expired_at TIMESTAMPTZ,
    CHECK (ends_at > granted_at)
);

CREATE INDEX IF NOT EXISTS trial_grants_expiry_idx
    ON trial_grants (ends_at)
    WHERE expired_at IS NULL;

-- Do not advertise or grant a trial until an operator selects its plan.
UPDATE billing_settings
SET value = jsonb_set(value, '{enabled}', 'false'::jsonb, TRUE), updated_at = now()
WHERE key = 'trial_policy' AND COALESCE(value->>'plan_id', '') = '';
