-- Central administrator roles, account-level limits and additional service catalogue.
-- Existing accounts remain ordinary clients unless explicitly promoted by an operator.

ALTER TABLE accounts
    ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT 'client'
        CHECK (role IN ('client', 'admin')),
    ADD COLUMN IF NOT EXISTS traffic_quota_override_bytes BIGINT
        CHECK (traffic_quota_override_bytes IS NULL OR traffic_quota_override_bytes >= 0),
    ADD COLUMN IF NOT EXISTS max_client_mbps_override INTEGER
        CHECK (max_client_mbps_override IS NULL OR max_client_mbps_override >= 0),
    ADD COLUMN IF NOT EXISTS max_active_devices SMALLINT NOT NULL DEFAULT 50
        CHECK (max_active_devices BETWEEN 1 AND 50);

ALTER TABLE plans
    ADD COLUMN IF NOT EXISTS max_client_mbps INTEGER
        CHECK (max_client_mbps IS NULL OR max_client_mbps >= 0);

CREATE INDEX IF NOT EXISTS accounts_role_active_idx
    ON accounts(role, is_active);

CREATE TABLE IF NOT EXISTS addon_products (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    price_kopecks BIGINT NOT NULL CHECK (price_kopecks >= 0),
    billing_period_days INTEGER NOT NULL CHECK (billing_period_days BETWEEN 1 AND 3650),
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS account_addons (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id),
    addon_id TEXT NOT NULL REFERENCES addon_products(id),
    status TEXT NOT NULL CHECK (status IN ('active', 'revoked', 'expired')),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ,
    price_kopecks BIGINT NOT NULL CHECK (price_kopecks >= 0),
    product_name_snapshot TEXT NOT NULL,
    config_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    idempotency_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at IS NULL OR ends_at >= starts_at)
);

CREATE UNIQUE INDEX IF NOT EXISTS account_addons_idempotency_idx
    ON account_addons(account_id, idempotency_key);

ALTER TABLE account_ledger
    DROP CONSTRAINT IF EXISTS account_ledger_entry_type_check;

ALTER TABLE account_ledger
    ADD CONSTRAINT account_ledger_entry_type_check
    CHECK (entry_type IN ('top_up', 'subscription_charge', 'extra_device_charge', 'refund', 'adjustment', 'traffic_charge', 'addon_charge'));

CREATE INDEX IF NOT EXISTS account_addons_account_status_idx
    ON account_addons(account_id, status, starts_at, ends_at);

CREATE UNIQUE INDEX IF NOT EXISTS account_addons_one_active_product_idx
    ON account_addons(account_id, addon_id)
    WHERE status = 'active';

