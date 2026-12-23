-- Administrator identities, revocable sessions, and append-only audit events.
-- This migration creates storage only; it does not provision an administrator or expose routes.
CREATE TABLE IF NOT EXISTS admin_users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL,
    email_normalized TEXT GENERATED ALWAYS AS (lower(btrim(email))) STORED,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at TIMESTAMPTZ,
    CONSTRAINT admin_users_email_check
        CHECK (length(email) BETWEEN 3 AND 254 AND email = btrim(email)),
    CONSTRAINT admin_users_password_hash_check
        CHECK (length(password_hash) BETWEEN 20 AND 255),
    CONSTRAINT admin_users_role_check
        CHECK (role IN ('super_admin', 'billing_admin', 'support_readonly'))
);
CREATE UNIQUE INDEX IF NOT EXISTS admin_users_email_normalized_uidx
    ON admin_users (email_normalized);

CREATE TABLE IF NOT EXISTS admin_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_user_id UUID NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT admin_sessions_token_hash_check CHECK (octet_length(token_hash) = 32),
    CONSTRAINT admin_sessions_expiry_check CHECK (expires_at > created_at)
);
CREATE INDEX IF NOT EXISTS admin_sessions_user_active_idx
    ON admin_sessions (admin_user_id, expires_at)
    WHERE revoked_at IS NULL;

CREATE TABLE IF NOT EXISTS admin_audit_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_admin_id UUID REFERENCES admin_users(id) ON DELETE SET NULL,
    actor_email TEXT NOT NULL,
    actor_role TEXT NOT NULL,
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id TEXT,
    request_id TEXT,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT admin_audit_actor_role_check
        CHECK (actor_role IN ('super_admin', 'billing_admin', 'support_readonly', 'system')),
    CONSTRAINT admin_audit_action_check
        CHECK (length(action) BETWEEN 1 AND 120),
    CONSTRAINT admin_audit_resource_type_check
        CHECK (length(resource_type) BETWEEN 1 AND 80),
    CONSTRAINT admin_audit_details_object_check
        CHECK (jsonb_typeof(details) = 'object')
);
CREATE INDEX IF NOT EXISTS admin_audit_events_created_idx
    ON admin_audit_events (created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS admin_audit_events_actor_idx
    ON admin_audit_events (actor_admin_id, created_at DESC);
CREATE INDEX IF NOT EXISTS admin_audit_events_resource_idx
    ON admin_audit_events (resource_type, resource_id, created_at DESC);

-- Runtime DB roles should receive INSERT/SELECT on audit events, never UPDATE/DELETE.
-- Apply least-privilege grants in deployment-specific database provisioning, not here.
