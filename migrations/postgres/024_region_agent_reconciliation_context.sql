-- Persist the non-secret request descriptor needed for authoritative read-only reconciliation.
-- Existing journal rows remain NULL and therefore ineligible for automatic adoption.
ALTER TABLE region_agent_operations
    ADD COLUMN IF NOT EXISTS account_id UUID,
    ADD COLUMN IF NOT EXISTS device_id UUID,
    ADD COLUMN IF NOT EXISTS region_id TEXT,
    ADD COLUMN IF NOT EXISTS protocol_mode TEXT,
    ADD COLUMN IF NOT EXISTS metadata JSONB;

ALTER TABLE region_agent_operations
    DROP CONSTRAINT IF EXISTS region_agent_operations_reconciliation_context_check;

ALTER TABLE region_agent_operations
    ADD CONSTRAINT region_agent_operations_reconciliation_context_check
    CHECK (
        (
            account_id IS NULL
            AND device_id IS NULL
            AND region_id IS NULL
            AND protocol_mode IS NULL
            AND metadata IS NULL
        )
        OR
        (
            account_id IS NOT NULL
            AND device_id IS NOT NULL
            AND region_id IS NOT NULL
            AND length(region_id) > 0
            AND protocol_mode IS NOT NULL
            AND length(protocol_mode) > 0
            AND metadata IS NOT NULL
            AND jsonb_typeof(metadata) = 'object'
        )
    );

COMMENT ON COLUMN region_agent_operations.account_id IS
    'Non-secret account identifier copied from the original request for read-only reconciliation.';
COMMENT ON COLUMN region_agent_operations.device_id IS
    'Non-secret device identifier copied from the original request for read-only reconciliation.';
COMMENT ON COLUMN region_agent_operations.region_id IS
    'Region identifier copied from the original request for read-only reconciliation.';
COMMENT ON COLUMN region_agent_operations.protocol_mode IS
    'Protocol mode copied from the original request, with no credentials or protocol secrets stored.';
COMMENT ON COLUMN region_agent_operations.metadata IS
    'Allowlisted non-secret request metadata needed to query authoritative external state.';
