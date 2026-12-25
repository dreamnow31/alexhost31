-- Global, disabled-by-default traffic billing policy managed by billing administrators.
-- This migration only stores configuration; it does not charge accounts.

CREATE TABLE IF NOT EXISTS traffic_billing_settings (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    price_per_gb_kopecks BIGINT NOT NULL DEFAULT 0 CHECK (price_per_gb_kopecks >= 0),
    version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO traffic_billing_settings(id, enabled, price_per_gb_kopecks, version)
VALUES (1, FALSE, 0, 1)
ON CONFLICT (id) DO NOTHING;
