-- Pending public registrations. No active account or VPN entitlement is created
-- until a future verification endpoint consumes the one-time token transactionally.
-- Existing imported accounts remain valid with NULL email.

ALTER TABLE accounts
    ADD COLUMN IF NOT EXISTS email_normalized TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS accounts_email_normalized_unique
    ON accounts (email_normalized)
    WHERE email_normalized IS NOT NULL;

CREATE TABLE IF NOT EXISTS pending_account_registrations (
    id UUID PRIMARY KEY,
    email_normalized TEXT NOT NULL,
    username TEXT NOT NULL,
    username_normalized TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    verification_token_hash BYTEA NOT NULL UNIQUE
        CHECK (octet_length(verification_token_hash) = 32),
    expires_at TIMESTAMPTZ NOT NULL,
    last_email_sent_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (length(email_normalized) BETWEEN 3 AND 254),
    CHECK (length(username_normalized) BETWEEN 3 AND 64),
    CHECK (length(password_hash) BETWEEN 1 AND 128),
    CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX IF NOT EXISTS pending_account_registrations_email_unique
    ON pending_account_registrations (email_normalized);

CREATE UNIQUE INDEX IF NOT EXISTS pending_account_registrations_username_unique
    ON pending_account_registrations (username_normalized);

CREATE INDEX IF NOT EXISTS pending_account_registrations_expiry_idx
    ON pending_account_registrations (expires_at);
