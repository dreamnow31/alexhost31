-- Administrator controls for ticket lifecycle and the centrally shared community chat.
CREATE TABLE IF NOT EXISTS support_chat_settings (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by UUID REFERENCES admin_users(id) ON DELETE SET NULL
);
INSERT INTO support_chat_settings(singleton, enabled)
VALUES (TRUE, TRUE)
ON CONFLICT (singleton) DO NOTHING;
