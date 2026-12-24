-- Execution fencing for durable regional client-configuration operations.
-- Existing pending rows intentionally remain unclaimed and cannot be replayed automatically.
ALTER TABLE region_agent_config_versions
    ADD COLUMN IF NOT EXISTS execution_generation BIGINT NOT NULL DEFAULT 0 CHECK (execution_generation >= 0);

ALTER TABLE region_agent_config_versions
    ADD COLUMN IF NOT EXISTS fencing_generation BIGINT NOT NULL DEFAULT 0
    CHECK (fencing_generation >= 0);

ALTER TABLE region_agent_operations
    ADD COLUMN IF NOT EXISTS execution_token UUID,
    ADD COLUMN IF NOT EXISTS execution_generation BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS execution_lease_expires_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS execution_purpose TEXT;

ALTER TABLE region_agent_operations
    ADD CONSTRAINT region_agent_operations_execution_claim_check
    CHECK (
        (execution_token IS NULL AND execution_lease_expires_at IS NULL AND execution_purpose IS NULL)
        OR
        (execution_token IS NOT NULL AND execution_generation >= 1 AND execution_lease_expires_at IS NOT NULL AND execution_purpose = 'execute')
    );

CREATE INDEX IF NOT EXISTS region_agent_operations_active_execution_lease_idx
    ON region_agent_operations (execution_lease_expires_at)
    WHERE state = 'pending' AND execution_token IS NOT NULL;

COMMENT ON COLUMN region_agent_operations.execution_generation IS
    'Monotonic fencing generation for the current execution claim. A stale generation cannot renew or complete.';
COMMENT ON COLUMN region_agent_operations.execution_lease_expires_at IS
    'Database-clock expiry for the active execution claim. Expiry never authorizes an automatic side-effect retry.';

COMMENT ON COLUMN region_agent_config_versions.fencing_generation IS
    'Monotonic per-configuration execution claim generation. Incremented under the configuration version row lock for every new operation claim.';
