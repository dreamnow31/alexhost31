-- Transactional WDTT account import and one-time password setup.
-- Source credentials, password_key values, VPN keys and share links are never stored.

CREATE TABLE IF NOT EXISTS wdtt_import_batches (
    id UUID PRIMARY KEY,
    source_namespace TEXT NOT NULL CHECK (length(source_namespace) BETWEEN 1 AND 512),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 16 AND 128),
    source_version TEXT NOT NULL CHECK (length(source_version) BETWEEN 1 AND 32),
    plan_id TEXT NOT NULL REFERENCES plans(id) ON DELETE RESTRICT,
    actor_admin_id UUID NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
    imported_count INTEGER NOT NULL CHECK (imported_count > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (source_namespace, idempotency_key)
);

CREATE TABLE IF NOT EXISTS wdtt_import_records (
    source_namespace TEXT NOT NULL,
    source_fingerprint CHAR(64) NOT NULL CHECK (source_fingerprint ~ '^[0-9a-f]{64}$'),
    batch_id UUID NOT NULL REFERENCES wdtt_import_batches(id) ON DELETE RESTRICT,
    account_id UUID NOT NULL UNIQUE REFERENCES accounts(id) ON DELETE RESTRICT,
    source_version TEXT NOT NULL CHECK (length(source_version) BETWEEN 1 AND 32),
    source_active BOOLEAN NOT NULL,
    source_expires_at TIMESTAMPTZ,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(metadata) = 'object' AND pg_column_size(metadata) <= 32768),
    imported_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    password_setup_completed_at TIMESTAMPTZ,
    PRIMARY KEY (source_namespace, source_fingerprint)
);

CREATE INDEX IF NOT EXISTS wdtt_import_records_batch_idx
    ON wdtt_import_records(batch_id);

CREATE TABLE IF NOT EXISTS account_password_setup_tokens (
    token_hash BYTEA PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS account_password_setup_tokens_account_idx
    ON account_password_setup_tokens(account_id, expires_at DESC);
