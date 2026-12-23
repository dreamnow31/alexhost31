-- AlexHost31 central account schema (PostgreSQL).
-- Apply only after the PostgreSQL repository adapter and migration runner are added.
-- Money is stored as integer kopecks to avoid floating-point rounding.

CREATE TABLE IF NOT EXISTS accounts (
    id UUID PRIMARY KEY,
    username TEXT NOT NULL,
    username_normalized TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS account_sessions (
    token_hash BYTEA PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS account_sessions_account_idx ON account_sessions(account_id);
CREATE INDEX IF NOT EXISTS account_sessions_expiry_idx ON account_sessions(expires_at);

CREATE TABLE IF NOT EXISTS plans (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    monthly_price_kopecks BIGINT NOT NULL CHECK (monthly_price_kopecks >= 0),
    included_devices SMALLINT NOT NULL DEFAULT 5 CHECK (included_devices = 5),
    max_devices SMALLINT NOT NULL DEFAULT 50 CHECK (max_devices = 50),
    extra_device_monthly_kopecks BIGINT NOT NULL DEFAULT 2000 CHECK (extra_device_monthly_kopecks = 2000),
    traffic_quota_bytes BIGINT CHECK (traffic_quota_bytes IS NULL OR traffic_quota_bytes >= 0),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS subscriptions (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id),
    plan_id TEXT NOT NULL REFERENCES plans(id),
    status TEXT NOT NULL CHECK (status IN ('trial', 'active', 'past_due', 'expired', 'cancelled')),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ,
    traffic_quota_bytes BIGINT CHECK (traffic_quota_bytes IS NULL OR traffic_quota_bytes >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at IS NULL OR ends_at >= starts_at)
);
CREATE INDEX IF NOT EXISTS subscriptions_account_status_idx ON subscriptions(account_id, status);

CREATE TABLE IF NOT EXISTS account_devices (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    device_key_hash BYTEA NOT NULL,
    display_name TEXT NOT NULL,
    platform TEXT NOT NULL CHECK (platform IN ('android', 'windows', 'ios', 'other')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    UNIQUE (account_id, device_key_hash)
);
CREATE INDEX IF NOT EXISTS account_devices_active_idx ON account_devices(account_id) WHERE revoked_at IS NULL;

CREATE TABLE IF NOT EXISTS account_ledger (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id),
    entry_type TEXT NOT NULL CHECK (entry_type IN ('top_up', 'subscription_charge', 'extra_device_charge', 'refund', 'adjustment', 'traffic_charge')),
    amount_kopecks BIGINT NOT NULL,
    currency CHAR(3) NOT NULL DEFAULT 'RUB' CHECK (currency = 'RUB'),
    reference_type TEXT NOT NULL,
    reference_id TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (reference_type, reference_id, entry_type)
);
CREATE INDEX IF NOT EXISTS account_ledger_account_created_idx ON account_ledger(account_id, created_at DESC);

CREATE TABLE IF NOT EXISTS payments (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id),
    provider TEXT NOT NULL CHECK (provider IN ('yoomoney', 'manual')),
    provider_payment_id TEXT,
    idempotency_key TEXT NOT NULL,
    amount_kopecks BIGINT NOT NULL CHECK (amount_kopecks > 0),
    currency CHAR(3) NOT NULL DEFAULT 'RUB' CHECK (currency = 'RUB'),
    status TEXT NOT NULL CHECK (status IN ('pending', 'manual_review', 'confirmed', 'failed', 'cancelled', 'refunded')),
    operation_reference TEXT,
    checkout_url TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    confirmed_at TIMESTAMPTZ,
    UNIQUE (account_id, idempotency_key)
);
CREATE UNIQUE INDEX IF NOT EXISTS payments_provider_payment_unique
    ON payments(provider, provider_payment_id) WHERE provider_payment_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS payments_account_created_idx ON payments(account_id, created_at DESC);

CREATE TABLE IF NOT EXISTS payment_webhook_events (
    id UUID PRIMARY KEY,
    provider TEXT NOT NULL,
    provider_event_id TEXT NOT NULL,
    payload_sha256 BYTEA NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at TIMESTAMPTZ,
    processing_status TEXT NOT NULL CHECK (processing_status IN ('received', 'processed', 'rejected', 'failed')),
    UNIQUE (provider, provider_event_id)
);

CREATE TABLE IF NOT EXISTS traffic_usage (
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    period_start DATE NOT NULL,
    bytes_used BIGINT NOT NULL DEFAULT 0 CHECK (bytes_used >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, period_start)
);

CREATE TABLE IF NOT EXISTS account_audit_events (
    id UUID PRIMARY KEY,
    account_id UUID REFERENCES accounts(id),
    actor_type TEXT NOT NULL CHECK (actor_type IN ('account', 'admin', 'system', 'payment_provider')),
    actor_id TEXT,
    event_type TEXT NOT NULL,
    event_data JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS account_audit_account_created_idx ON account_audit_events(account_id, created_at DESC);
