-- One trial grant per account and immutable device-limit snapshot per subscription.
-- This migration does not grant trials or change existing subscription rows.
ALTER TABLE subscriptions
    ADD COLUMN IF NOT EXISTS device_limit_snapshot SMALLINT;

ALTER TABLE subscriptions
    ADD CONSTRAINT subscriptions_device_limit_snapshot_check
    CHECK (device_limit_snapshot IS NULL OR device_limit_snapshot BETWEEN 1 AND 100);

CREATE TABLE IF NOT EXISTS trial_grants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL UNIQUE REFERENCES accounts(id) ON DELETE RESTRICT,
    subscription_id UUID NOT NULL UNIQUE REFERENCES subscriptions(id) ON DELETE RESTRICT,
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ends_at TIMESTAMPTZ NOT NULL,
    policy_version BIGINT NOT NULL CHECK (policy_version >= 1),
    device_limit SMALLINT NOT NULL CHECK (device_limit BETWEEN 1 AND 100),
    granted_by TEXT NOT NULL DEFAULT 'account' CHECK (granted_by IN ('account','admin','system')),
    CONSTRAINT trial_grants_expiry_check CHECK (ends_at > granted_at)
);

CREATE INDEX IF NOT EXISTS trial_grants_ends_at_idx
    ON trial_grants (ends_at);
