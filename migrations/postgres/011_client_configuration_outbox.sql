-- Durable, secret-free dispatch queue for regional client configuration operations.
-- The outbox payload is metadata only; never place credentials, keys, PSKs or URIs here.

CREATE TABLE IF NOT EXISTS client_configuration_outbox (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    operation_id UUID NOT NULL UNIQUE,
    configuration_id UUID NOT NULL,
    account_id UUID NOT NULL,
    device_id UUID NOT NULL,
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE RESTRICT,
    operation_type TEXT NOT NULL CHECK (operation_type IN (
        'prepare', 'validate', 'activate', 'deactivate', 'revoke', 'status'
    )),
    config_version BIGINT NOT NULL CHECK (config_version >= 1),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'completed', 'dead')),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 12 CHECK (max_attempts BETWEEN 1 AND 100),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    last_error_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ,
    CONSTRAINT client_config_outbox_config_fk
        FOREIGN KEY (configuration_id, account_id, device_id)
        REFERENCES client_configurations (id, account_id, device_id) ON DELETE RESTRICT,
    CONSTRAINT client_config_outbox_payload_object
        CHECK (jsonb_typeof(payload) = 'object' AND pg_column_size(payload) <= 16384),
    CONSTRAINT client_config_outbox_lease_state CHECK (
        (status = 'processing' AND lease_owner IS NOT NULL AND lease_expires_at IS NOT NULL)
        OR (status <> 'processing' AND lease_owner IS NULL AND lease_expires_at IS NULL)
    ),
    CONSTRAINT client_config_outbox_completion_state CHECK (
        (status = 'completed' AND completed_at IS NOT NULL)
        OR (status <> 'completed' AND completed_at IS NULL)
    ),
    CONSTRAINT client_config_outbox_error_code_length
        CHECK (last_error_code IS NULL OR length(last_error_code) <= 96)
);

CREATE INDEX IF NOT EXISTS client_config_outbox_claim_idx
    ON client_configuration_outbox (available_at, id)
    WHERE status = 'pending';

CREATE INDEX IF NOT EXISTS client_config_outbox_expired_lease_idx
    ON client_configuration_outbox (lease_expires_at, id)
    WHERE status = 'processing';

CREATE INDEX IF NOT EXISTS client_config_outbox_configuration_idx
    ON client_configuration_outbox (configuration_id, created_at DESC);
