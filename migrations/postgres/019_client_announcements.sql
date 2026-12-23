-- A single centrally managed announcement shown on the Windows and Android home screens.
CREATE TABLE IF NOT EXISTS client_announcements (
    id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    title TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    updated_by UUID REFERENCES admin_users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT client_announcements_title_length CHECK (length(title) <= 120),
    CONSTRAINT client_announcements_body_length CHECK (length(body) <= 2000)
);
INSERT INTO client_announcements(id, enabled, title, body)
VALUES (1, FALSE, '', '')
ON CONFLICT (id) DO NOTHING;
