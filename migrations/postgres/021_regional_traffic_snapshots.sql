-- Authenticated, idempotent regional cumulative traffic snapshots.
-- This stores raw trusted snapshots. The application aggregates accepted deltas into traffic_usage
-- in the same transaction; this schema does not debit balances or alter subscription state.

CREATE TABLE IF NOT EXISTS regional_traffic_sessions (
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE RESTRICT,
    traffic_session_id TEXT NOT NULL,
    remote_account_ref TEXT NOT NULL,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (region_id, traffic_session_id),
    UNIQUE (region_id, remote_account_ref, traffic_session_id),
    CHECK (length(remote_account_ref) BETWEEN 1 AND 160),
    CHECK (length(traffic_session_id) BETWEEN 20 AND 64)
);

CREATE TABLE IF NOT EXISTS regional_traffic_streams (
    region_id TEXT NOT NULL,
    traffic_session_id TEXT NOT NULL,
    counter_generation BIGINT NOT NULL CHECK (counter_generation >= 0),
    sequence BIGINT NOT NULL CHECK (sequence >= 0),
    uploaded_bytes BIGINT NOT NULL CHECK (uploaded_bytes >= 0),
    downloaded_bytes BIGINT NOT NULL CHECK (downloaded_bytes >= 0),
    observed_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (region_id, traffic_session_id, counter_generation),
    FOREIGN KEY (region_id, traffic_session_id)
        REFERENCES regional_traffic_sessions(region_id, traffic_session_id)
        ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS regional_traffic_snapshots (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    region_id TEXT NOT NULL,
    traffic_session_id TEXT NOT NULL,
    remote_account_ref TEXT NOT NULL,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    counter_generation BIGINT NOT NULL CHECK (counter_generation >= 0),
    sequence BIGINT NOT NULL CHECK (sequence >= 1),
    uploaded_bytes BIGINT NOT NULL CHECK (uploaded_bytes >= 0),
    downloaded_bytes BIGINT NOT NULL CHECK (downloaded_bytes >= 0),
    observed_at TIMESTAMPTZ NOT NULL,
    payload_sha256 BYTEA NOT NULL CHECK (octet_length(payload_sha256) = 32),
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (region_id, traffic_session_id, counter_generation, sequence),
    FOREIGN KEY (region_id, traffic_session_id)
        REFERENCES regional_traffic_sessions(region_id, traffic_session_id)
        ON DELETE RESTRICT,
    FOREIGN KEY (region_id, traffic_session_id, counter_generation)
        REFERENCES regional_traffic_streams(region_id, traffic_session_id, counter_generation)
        ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS regional_traffic_snapshots_account_received_idx
    ON regional_traffic_snapshots(account_id, received_at DESC);
