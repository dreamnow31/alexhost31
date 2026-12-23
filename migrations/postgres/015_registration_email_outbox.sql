-- Durable, encrypted email-delivery queue for pending registrations.
-- The recipient is read from pending_account_registrations at claim time;
-- the outbox deliberately stores no duplicate plaintext email address.
-- Ciphertext format is nonce || AES-256-GCM ciphertext/tag.

CREATE TABLE IF NOT EXISTS registration_email_outbox (
    id UUID PRIMARY KEY,
    registration_id UUID NOT NULL UNIQUE
        REFERENCES pending_account_registrations(id) ON DELETE CASCADE,
    encrypted_token BYTEA NOT NULL
        CHECK (
            (status = 'completed' AND octet_length(encrypted_token) = 0)
            OR
            (status <> 'completed' AND octet_length(encrypted_token) BETWEEN 29 AND 256)
        ),
    key_version SMALLINT NOT NULL DEFAULT 1
        CHECK (key_version > 0),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'sending', 'completed', 'dead_letter')),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    attempt_count INTEGER NOT NULL DEFAULT 0
        CHECK (attempt_count >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 8
        CHECK (max_attempts BETWEEN 1 AND 20),
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    last_error_code TEXT,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (status = 'sending' AND lease_owner IS NOT NULL AND lease_expires_at IS NOT NULL)
        OR
        (status <> 'sending' AND lease_owner IS NULL AND lease_expires_at IS NULL)
    ),
    CHECK (
        (status = 'completed' AND completed_at IS NOT NULL AND octet_length(encrypted_token) = 0)
        OR
        (status <> 'completed' AND completed_at IS NULL AND octet_length(encrypted_token) > 0)
    ),
    CHECK (last_error_code IS NULL OR length(last_error_code) BETWEEN 1 AND 64)
);

CREATE INDEX IF NOT EXISTS registration_email_outbox_due_idx
    ON registration_email_outbox (available_at, created_at)
    WHERE status = 'pending';

CREATE INDEX IF NOT EXISTS registration_email_outbox_expired_lease_idx
    ON registration_email_outbox (lease_expires_at)
    WHERE status = 'sending';

CREATE INDEX IF NOT EXISTS registration_email_outbox_dead_letter_idx
    ON registration_email_outbox (updated_at)
    WHERE status = 'dead_letter';
