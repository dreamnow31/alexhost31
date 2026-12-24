-- Durable per-region idempotency journal for per-device configuration operations.
-- The agent must fail closed if this schema is unavailable.
CREATE TABLE IF NOT EXISTS region_agent_config_versions (
    configuration_id UUID PRIMARY KEY,
    config_version BIGINT NOT NULL CHECK (config_version >= 1),
    config_fingerprint BYTEA NOT NULL CHECK (octet_length(config_fingerprint) = 32),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS region_agent_operations (
    operation_id UUID PRIMARY KEY,
    configuration_id UUID NOT NULL,
    operation TEXT NOT NULL CHECK (operation IN ('prepare','validate','activate','deactivate','revoke','status')),
    config_version BIGINT NOT NULL CHECK (config_version >= 1),
    request_fingerprint BYTEA NOT NULL CHECK (octet_length(request_fingerprint) = 32),
    state TEXT NOT NULL CHECK (state IN ('pending','completed')),
    result JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT region_agent_operations_result_state_check
        CHECK ((state = 'pending' AND result IS NULL) OR
               (state = 'completed' AND result IS NOT NULL))
);

CREATE INDEX IF NOT EXISTS region_agent_operations_configuration_created_idx
    ON region_agent_operations (configuration_id, created_at);

COMMENT ON TABLE region_agent_config_versions IS
    'Monotonic config_version high-water marks and never delete while a configuration may be replayed.';
COMMENT ON TABLE region_agent_operations IS
    'Durable regional operation IDs, request fingerprints, and replayable results. Pending rows require adapter reconciliation.';
