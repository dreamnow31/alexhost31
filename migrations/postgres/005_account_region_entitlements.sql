-- Per-account location visibility and safe public health metadata.
-- No VPN node is contacted and no existing account binding is changed.

ALTER TABLE regions
    ADD COLUMN IF NOT EXISTS city TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'available'
        CHECK (status IN ('available', 'busy', 'maintenance', 'offline')),
    ADD COLUMN IF NOT EXISTS load_percent SMALLINT
        CHECK (load_percent IS NULL OR load_percent BETWEEN 0 AND 100),
    ADD COLUMN IF NOT EXISTS maintenance BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS account_region_entitlements (
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE CASCADE,
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, region_id)
);

CREATE INDEX IF NOT EXISTS account_region_entitlements_enabled_idx
    ON account_region_entitlements(account_id, region_id)
    WHERE is_enabled = TRUE;
