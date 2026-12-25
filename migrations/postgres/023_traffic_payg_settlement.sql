-- Durable per-account PAYG settlement state and regional access reconciliation.
-- Existing traffic usage and balances are not charged by this migration.

ALTER TABLE vpn_account_bindings
    ADD COLUMN IF NOT EXISTS remote_access_active BOOLEAN NOT NULL DEFAULT TRUE;

CREATE TABLE IF NOT EXISTS traffic_payg_account_state (
    account_id UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    fractional_kopecks_numerator BIGINT NOT NULL DEFAULT 0
        CHECK (fractional_kopecks_numerator >= 0 AND fractional_kopecks_numerator < 1000000000),
    outstanding_kopecks BIGINT NOT NULL DEFAULT 0
        CHECK (outstanding_kopecks >= 0),
    access_blocked BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS traffic_payg_access_outbox (
    binding_id UUID PRIMARY KEY REFERENCES vpn_account_bindings(id) ON DELETE CASCADE,
    desired_active BOOLEAN NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'in_progress', 'completed')),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    last_error_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (status = 'in_progress' AND lease_owner IS NOT NULL AND lease_expires_at IS NOT NULL)
        OR (status <> 'in_progress' AND lease_owner IS NULL AND lease_expires_at IS NULL)
    )
);

CREATE INDEX IF NOT EXISTS traffic_payg_access_outbox_due_idx
    ON traffic_payg_access_outbox (available_at, created_at)
    WHERE status IN ('pending', 'in_progress');

CREATE INDEX IF NOT EXISTS traffic_payg_account_state_blocked_idx
    ON traffic_payg_account_state (updated_at)
    WHERE access_blocked = TRUE;
