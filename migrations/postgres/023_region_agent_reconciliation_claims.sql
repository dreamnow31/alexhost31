-- Permit a separately fenced, read-only reconciliation claim.
-- Reconciliation never authorizes a protocol side-effect retry.
ALTER TABLE region_agent_operations
    DROP CONSTRAINT IF EXISTS region_agent_operations_execution_claim_check;

ALTER TABLE region_agent_operations
    ADD CONSTRAINT region_agent_operations_execution_claim_check
    CHECK (
        (execution_token IS NULL AND execution_lease_expires_at IS NULL AND execution_purpose IS NULL)
        OR
        (
            execution_token IS NOT NULL
            AND execution_generation >= 1
            AND execution_lease_expires_at IS NOT NULL
            AND execution_purpose IN ('execute', 'reconcile')
        )
    );

COMMENT ON COLUMN region_agent_operations.execution_purpose IS
    'execute authorizes the original side-effect call, while reconcile authorizes only an authoritative read-only external-state query.';
