-- Durable, non-secret staging records for the TARVIS import workflow.
-- This migration creates no accounts, subscriptions, VPN peers, or remote operations.
-- Passwords, private keys, backup payloads, and temporary credentials are never stored here.

CREATE TABLE IF NOT EXISTS tarvis_import_operations (
    operation_id UUID PRIMARY KEY,
    admin_actor_id UUID NOT NULL REFERENCES accounts(id),
    target_region_id TEXT NOT NULL REFERENCES regions(id),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 128),
    request_sha256 BYTEA NOT NULL CHECK (octet_length(request_sha256) = 32),
    source_format_version SMALLINT NOT NULL CHECK (source_format_version BETWEEN 2 AND 4),
    state TEXT NOT NULL CHECK (state IN (
        'received', 'validated', 'staged', 'provisioning', 'verifying',
        'completed', 'compensation_required', 'rolled_back', 'failed'
    )),
    client_count SMALLINT NOT NULL CHECK (client_count BETWEEN 0 AND 500),
    failure_code TEXT CHECK (failure_code IS NULL OR length(failure_code) BETWEEN 1 AND 64),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ,
    UNIQUE (admin_actor_id, idempotency_key)
);

CREATE INDEX IF NOT EXISTS tarvis_import_operations_recovery_idx
    ON tarvis_import_operations(state, updated_at)
    WHERE state NOT IN ('completed', 'rolled_back', 'failed');

CREATE TABLE IF NOT EXISTS tarvis_import_clients (
    operation_id UUID NOT NULL REFERENCES tarvis_import_operations(operation_id) ON DELETE CASCADE,
    client_index SMALLINT NOT NULL CHECK (client_index BETWEEN 0 AND 499),
    source_record_sha256 BYTEA NOT NULL CHECK (octet_length(source_record_sha256) = 32),
    source_status TEXT NOT NULL CHECK (source_status IN ('active', 'expired', 'disabled')),
    source_expires_at TIMESTAMPTZ,
    source_traffic_bytes BIGINT NOT NULL DEFAULT 0 CHECK (source_traffic_bytes >= 0),
    source_quota_bytes BIGINT CHECK (source_quota_bytes IS NULL OR source_quota_bytes >= 0),
    source_speed_limit_mbps INTEGER CHECK (source_speed_limit_mbps IS NULL OR source_speed_limit_mbps >= 0),
    state TEXT NOT NULL CHECK (state IN (
        'staged', 'provisioning', 'active', 'compensation_required',
        'rolled_back', 'failed', 'skipped'
    )),
    target_account_id UUID REFERENCES accounts(id) ON DELETE SET NULL,
    target_binding_id UUID REFERENCES vpn_account_bindings(id) ON DELETE SET NULL,
    failure_code TEXT CHECK (failure_code IS NULL OR length(failure_code) BETWEEN 1 AND 64),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (operation_id, client_index),
    UNIQUE (operation_id, source_record_sha256)
);

CREATE INDEX IF NOT EXISTS tarvis_import_clients_target_account_idx
    ON tarvis_import_clients(target_account_id)
    WHERE target_account_id IS NOT NULL;
