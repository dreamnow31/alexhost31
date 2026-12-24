-- Public plan catalog metadata and centrally configurable trial policy.
-- Existing plans remain unpublished until an administrator explicitly publishes them.
-- This migration does not insert example prices or alter active subscriptions.

ALTER TABLE plans
    ADD COLUMN IF NOT EXISTS category TEXT NOT NULL DEFAULT 'personal',
    ADD COLUMN IF NOT EXISTS billing_interval TEXT NOT NULL DEFAULT 'month',
    ADD COLUMN IF NOT EXISTS sort_order INTEGER NOT NULL DEFAULT 100,
    ADD COLUMN IF NOT EXISTS is_public BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS features JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS max_members SMALLINT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS version INTEGER NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS price_on_request BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE plans
    ADD CONSTRAINT plans_category_check
        CHECK (category IN ('personal', 'family', 'team', 'business')),
    ADD CONSTRAINT plans_billing_interval_check
        CHECK (billing_interval = 'month'),
    ADD CONSTRAINT plans_max_members_check
        CHECK (max_members BETWEEN 1 AND 100),
    ADD CONSTRAINT plans_version_check
        CHECK (version >= 1),
    ADD CONSTRAINT plans_features_object_check
        CHECK (jsonb_typeof(features) = 'object');

CREATE INDEX IF NOT EXISTS plans_public_catalog_idx
    ON plans (sort_order, category, id)
    WHERE is_public = TRUE AND is_active = TRUE AND archived_at IS NULL;

CREATE TABLE IF NOT EXISTS billing_settings (
    key TEXT PRIMARY KEY,
    value JSONB NOT NULL,
    updated_by TEXT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (jsonb_typeof(value) = 'object')
);

INSERT INTO billing_settings(key, value)
VALUES (
    'trial_policy',
    '{"enabled":true,"duration_days":7,"device_limit":1,"auto_renew":false}'::jsonb
)
ON CONFLICT (key) DO NOTHING;
