-- Central region registry and resumable account migration journal.
-- This is a target schema only; no live region or VPN node is contacted by this migration.

CREATE TABLE IF NOT EXISTS regions (
    id TEXT PRIMARY KEY,
    display_name TEXT NOT NULL,
    country_code CHAR(2) NOT NULL,
    api_base_url TEXT NOT NULL,
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS vpn_account_bindings (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    region_id TEXT NOT NULL REFERENCES regions(id),
    remote_account_ref TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'pending', 'disabled', 'error')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (region_id, remote_account_ref),
    UNIQUE (account_id, region_id)
);
CREATE INDEX IF NOT EXISTS vpn_account_bindings_account_status_idx
    ON vpn_account_bindings(account_id, status);

CREATE TABLE IF NOT EXISTS account_region_moves (
    operation_id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id),
    source_region_id TEXT NOT NULL REFERENCES regions(id),
    target_region_id TEXT NOT NULL REFERENCES regions(id),
    idempotency_key TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('requested', 'provisioning', 'verifying', 'committing', 'completed', 'rolling_back', 'rolled_back', 'failed')),
    source_remote_ref TEXT,
    target_remote_ref TEXT,
    failure_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ,
    UNIQUE (account_id, idempotency_key),
    CHECK (source_region_id <> target_region_id)
);
CREATE INDEX IF NOT EXISTS account_region_moves_recovery_idx
    ON account_region_moves(status, updated_at)
    WHERE status NOT IN ('completed', 'rolled_back', 'failed');
