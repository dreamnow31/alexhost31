-- Central support tickets and a single cross-region community chat.
-- All messages and attachment bytes live in the central PostgreSQL database so
-- clients connected to any VPN region observe the same conversation history.

ALTER TABLE admin_users DROP CONSTRAINT IF EXISTS admin_users_role_check;
ALTER TABLE admin_users ADD CONSTRAINT admin_users_role_check
    CHECK (role IN ('super_admin', 'billing_admin', 'support_readonly', 'support_admin'));

ALTER TABLE admin_audit_events DROP CONSTRAINT IF EXISTS admin_audit_actor_role_check;
ALTER TABLE admin_audit_events ADD CONSTRAINT admin_audit_actor_role_check
    CHECK (actor_role IN ('super_admin', 'billing_admin', 'support_readonly', 'support_admin', 'system'));

CREATE TABLE IF NOT EXISTS support_conversations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind TEXT NOT NULL,
    account_id UUID REFERENCES accounts(id) ON DELETE CASCADE,
    subject TEXT,
    status TEXT NOT NULL DEFAULT 'open',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_message_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT support_conversations_kind_check CHECK (kind IN ('ticket', 'global')),
    CONSTRAINT support_conversations_status_check CHECK (status IN ('open', 'waiting_customer', 'waiting_support', 'resolved', 'closed')),
    CONSTRAINT support_conversations_owner_check CHECK (
        (kind = 'ticket' AND account_id IS NOT NULL AND subject IS NOT NULL AND length(btrim(subject)) BETWEEN 3 AND 160)
        OR (kind = 'global' AND account_id IS NULL AND subject IS NULL)
    )
);
CREATE UNIQUE INDEX IF NOT EXISTS support_conversations_one_global_idx
    ON support_conversations(kind) WHERE kind = 'global';
CREATE INDEX IF NOT EXISTS support_conversations_account_idx
    ON support_conversations(account_id, last_message_at DESC) WHERE kind = 'ticket';
CREATE INDEX IF NOT EXISTS support_conversations_queue_idx
    ON support_conversations(status, last_message_at DESC) WHERE kind = 'ticket';

INSERT INTO support_conversations(id, kind, account_id, subject, status)
VALUES ('00000000-0000-4000-8000-000000000001', 'global', NULL, NULL, 'open')
ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS support_messages (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    conversation_id UUID NOT NULL REFERENCES support_conversations(id) ON DELETE CASCADE,
    sender_type TEXT NOT NULL,
    sender_account_id UUID REFERENCES accounts(id) ON DELETE SET NULL,
    sender_admin_id UUID REFERENCES admin_users(id) ON DELETE SET NULL,
    body TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT support_messages_sender_type_check CHECK (sender_type IN ('customer', 'admin', 'system')),
    CONSTRAINT support_messages_body_check CHECK (length(body) <= 4000),
    CONSTRAINT support_messages_sender_check CHECK (
        (sender_type = 'customer' AND sender_account_id IS NOT NULL AND sender_admin_id IS NULL)
        OR (sender_type = 'admin' AND sender_admin_id IS NOT NULL AND sender_account_id IS NULL)
        OR (sender_type = 'system' AND sender_account_id IS NULL AND sender_admin_id IS NULL)
    )
);
CREATE INDEX IF NOT EXISTS support_messages_conversation_idx
    ON support_messages(conversation_id, id DESC);

CREATE TABLE IF NOT EXISTS support_message_attachments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id BIGINT NOT NULL REFERENCES support_messages(id) ON DELETE CASCADE,
    file_name TEXT NOT NULL,
    content_type TEXT NOT NULL,
    byte_size BIGINT NOT NULL,
    sha256 BYTEA NOT NULL,
    data BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT support_attachments_filename_check CHECK (length(file_name) BETWEEN 1 AND 180),
    CONSTRAINT support_attachments_type_check CHECK (content_type IN ('image/jpeg','image/png','image/webp','image/gif','application/pdf','text/plain')),
    CONSTRAINT support_attachments_size_check CHECK (byte_size BETWEEN 1 AND 8388608 AND octet_length(data) = byte_size),
    CONSTRAINT support_attachments_hash_check CHECK (octet_length(sha256) = 32)
);
CREATE INDEX IF NOT EXISTS support_attachments_message_idx
    ON support_message_attachments(message_id, created_at);
