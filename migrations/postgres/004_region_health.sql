-- Health and agent authentication metadata for centrally registered VPN regions.
-- Agent tokens are provisioned out-of-band; only SHA-256 hashes are stored here.

ALTER TABLE regions
    ADD COLUMN IF NOT EXISTS agent_token_hash BYTEA,
    ADD COLUMN IF NOT EXISTS load_percent SMALLINT NOT NULL DEFAULT 0
        CHECK (load_percent BETWEEN 0 AND 100),
    ADD COLUMN IF NOT EXISTS active_clients INTEGER NOT NULL DEFAULT 0
        CHECK (active_clients >= 0),
    ADD COLUMN IF NOT EXISTS capacity_clients INTEGER NOT NULL DEFAULT 0
        CHECK (capacity_clients >= 0),
    ADD COLUMN IF NOT EXISTS agent_version TEXT NOT NULL DEFAULT '';
    ADD COLUMN IF NOT EXISTS last_heartbeat_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS regions_enabled_health_idx
    ON regions (is_enabled, last_heartbeat_at DESC);
