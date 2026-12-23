-- Automatic per-user/device client configuration lifecycle.
-- This is schema foundation only: no protocol is enabled until a region advertises
-- a verified adapter capability and the regional agent supports provisioning.
-- Encrypted payloads must be produced by the application using envelope encryption;
-- plaintext keys, passwords and import URIs must never be stored here.

CREATE UNIQUE INDEX IF NOT EXISTS account_devices_account_id_id_idx
    ON account_devices (account_id, id);

CREATE TABLE IF NOT EXISTS region_protocol_capabilities (
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE CASCADE,
    protocol_mode TEXT NOT NULL CHECK (protocol_mode IN (
        'legacy', 'srtp', 'srtp-wrap', 'srtp-wrap-a', 'srtp-wrap-s', 'csqtt'
    )),
    is_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    adapter_version TEXT NOT NULL DEFAULT '',
    verified_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (region_id, protocol_mode),
    CONSTRAINT region_protocol_adapter_version_length CHECK (length(adapter_version) <= 64),
    CONSTRAINT region_protocol_verified_when_enabled
        CHECK (is_enabled = FALSE OR (verified_at IS NOT NULL AND adapter_version <> ''))
);

CREATE TABLE IF NOT EXISTS client_configurations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    device_id UUID NOT NULL,
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE RESTRICT,
    protocol_mode TEXT NOT NULL CHECK (protocol_mode IN (
        'legacy', 'srtp', 'srtp-wrap', 'srtp-wrap-a', 'srtp-wrap-s', 'csqtt'
    )),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'provisioning', 'active', 'failed', 'revoked', 'expired')),
    config_version BIGINT NOT NULL DEFAULT 1 CHECK (config_version >= 1),
    adapter_version TEXT NOT NULL DEFAULT '',
    encrypted_payload BYTEA,
    encryption_key_version TEXT,
    provisioning_operation_id UUID NOT NULL UNIQUE,
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 16 AND 128),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    activated_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    last_error_code TEXT,
    CONSTRAINT client_config_device_owner_fk
        FOREIGN KEY (account_id, device_id)
        REFERENCES account_devices (account_id, id) ON DELETE RESTRICT,
    CONSTRAINT client_config_expiry_after_creation CHECK (expires_at > created_at),
    CONSTRAINT client_config_encryption_pair CHECK (
        (encrypted_payload IS NULL AND encryption_key_version IS NULL)
        OR (encrypted_payload IS NOT NULL AND encryption_key_version IS NOT NULL
            AND length(encryption_key_version) BETWEEN 1 AND 64)
    ),
    CONSTRAINT client_config_active_has_payload CHECK (
        status <> 'active' OR (encrypted_payload IS NOT NULL AND activated_at IS NOT NULL)
    ),
    CONSTRAINT client_config_revoked_timestamp CHECK (
        status <> 'revoked' OR revoked_at IS NOT NULL
    ),
    CONSTRAINT client_config_id_account_device_unique UNIQUE (id, account_id, device_id),
    UNIQUE (account_id, device_id, idempotency_key)
);

CREATE INDEX IF NOT EXISTS client_configurations_device_history_idx
    ON client_configurations (account_id, device_id, created_at DESC);
CREATE INDEX IF NOT EXISTS client_configurations_expiry_idx
    ON client_configurations (expires_at) WHERE status = 'active';
CREATE INDEX IF NOT EXISTS client_configurations_region_pending_idx
    ON client_configurations (region_id, created_at)
    WHERE status IN ('pending', 'provisioning');

CREATE TABLE IF NOT EXISTS client_configuration_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    configuration_id UUID NOT NULL,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    device_id UUID NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN (
        'requested', 'provisioning_started', 'provisioned',
        'activated', 'refresh_requested', 'revoked', 'expired', 'failed'
    )),
    actor_type TEXT NOT NULL CHECK (actor_type IN ('user', 'system', 'admin')),
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE RESTRICT,
    protocol_mode TEXT NOT NULL,
    outcome_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT client_config_event_owner_fk
        FOREIGN KEY (configuration_id, account_id, device_id)
        REFERENCES client_configurations (id, account_id, device_id) ON DELETE RESTRICT,
    CHECK (outcome_code IS NULL OR length(outcome_code) <= 96)
);

CREATE INDEX IF NOT EXISTS client_configuration_events_account_idx
    ON client_configuration_events (account_id, created_at DESC);
