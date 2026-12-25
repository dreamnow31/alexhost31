-- Store the bytes that are chargeable under the traffic-billing policy active
-- at collection time. Versioned rows preserve the price in effect for each sample.

CREATE TABLE IF NOT EXISTS account_traffic_billable_usage (
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    period_start DATE NOT NULL,
    settings_version BIGINT NOT NULL CHECK (settings_version > 0),
    price_per_gb_kopecks BIGINT NOT NULL CHECK (price_per_gb_kopecks > 0),
    bytes_used BIGINT NOT NULL DEFAULT 0 CHECK (bytes_used >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, period_start, settings_version)
);

CREATE INDEX IF NOT EXISTS account_traffic_billable_usage_pending_idx
    ON account_traffic_billable_usage(account_id, period_start)
    WHERE bytes_used > 0;
