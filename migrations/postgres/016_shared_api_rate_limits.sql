-- Shared, privacy-preserving rate-limit counters for multi-instance API deployments.
CREATE TABLE IF NOT EXISTS api_rate_limits (
    scope TEXT NOT NULL CHECK (length(scope) BETWEEN 1 AND 48),
    subject_hash BYTEA NOT NULL CHECK (octet_length(subject_hash) = 32),
    window_started_at TIMESTAMPTZ NOT NULL,
    attempt_count INTEGER NOT NULL CHECK (attempt_count >= 0),
    blocked_until TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, subject_hash),
    CHECK (expires_at > window_started_at)
);
CREATE INDEX IF NOT EXISTS api_rate_limits_expiry_idx ON api_rate_limits (expires_at);
