-- Persist the last accepted reset-proof traffic counters per VPN account binding.
-- The central collector uses counter deltas to update monthly account usage.
-- No balance charges are created by this migration.

CREATE TABLE IF NOT EXISTS account_region_traffic_counters (
    binding_id UUID PRIMARY KEY REFERENCES vpn_account_bindings(id) ON DELETE CASCADE,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    region_id TEXT NOT NULL REFERENCES regions(id),
    remote_account_ref TEXT NOT NULL,
    billing_down_bytes BIGINT NOT NULL DEFAULT 0 CHECK (billing_down_bytes >= 0),
    billing_up_bytes BIGINT NOT NULL DEFAULT 0 CHECK (billing_up_bytes >= 0),
    observed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (binding_id, account_id, region_id)
);

CREATE INDEX IF NOT EXISTS account_region_traffic_account_observed_idx
    ON account_region_traffic_counters(account_id, observed_at DESC);

-- Establish a zero baseline at rollout for existing active bindings. New usage
-- is counted from this migration forward, never retroactively from old stats.
INSERT INTO account_region_traffic_counters
    (binding_id, account_id, region_id, remote_account_ref, billing_down_bytes, billing_up_bytes, observed_at)
SELECT id, account_id, region_id, remote_account_ref, 0, 0, now()
FROM vpn_account_bindings
WHERE status = 'active'
ON CONFLICT (binding_id) DO NOTHING;
