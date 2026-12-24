-- Durable central idempotency journal for account-wide regional speed policies.
-- A pending operation is safe to retry with the same operation_id at the region agent.
CREATE TABLE IF NOT EXISTS account_speed_policy_operations (
    operation_id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    device_id UUID NOT NULL,
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE RESTRICT,
    remote_account_ref TEXT NOT NULL,
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 16 AND 128),
    speed_mbps NUMERIC(8,3) NOT NULL CHECK (
        speed_mbps = 0 OR (speed_mbps >= 0.100 AND speed_mbps <= 10000.000)
    ),
    state TEXT NOT NULL CHECK (state IN ('pending', 'committed')),
    applied_devices INTEGER CHECK (applied_devices IS NULL OR applied_devices BETWEEN 0 AND 100000),
    last_error_code TEXT CHECK (last_error_code IS NULL OR length(last_error_code) <= 96),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT account_speed_policy_device_owner_fk
        FOREIGN KEY (account_id, device_id)
        REFERENCES account_devices (account_id, id) ON DELETE RESTRICT,
    UNIQUE (account_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS account_speed_policy_pending_idx
    ON account_speed_policy_operations (updated_at)
    WHERE state = 'pending';

CREATE UNIQUE INDEX IF NOT EXISTS account_speed_policy_one_pending_idx
    ON account_speed_policy_operations (account_id)
    WHERE state = 'pending';

COMMENT ON TABLE account_speed_policy_operations IS
    'Central idempotency journal for account-wide speed changes and pending rows can be retried using the same regional operation UUID.';
