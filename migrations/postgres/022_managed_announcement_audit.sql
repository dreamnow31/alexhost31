-- Append-only history for administrator changes to managed announcements.
CREATE TABLE IF NOT EXISTS managed_announcement_audit (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    announcement_id BIGINT NOT NULL REFERENCES managed_announcements(id) ON DELETE RESTRICT,
    -- Preserve the actor identifier even if the administrator account is later removed.
    actor_id UUID NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('created','updated','published','unpublished','archived')),
    before_data JSONB,
    after_data JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT managed_announcement_audit_snapshot_present CHECK (before_data IS NOT NULL OR after_data IS NOT NULL)
);
CREATE INDEX IF NOT EXISTS managed_announcement_audit_history
    ON managed_announcement_audit (announcement_id, id DESC);

-- These rules prevent destructive changes while remaining compatible with
-- the repository's semicolon-delimited migration runner.
CREATE RULE managed_announcement_audit_no_update AS
    ON UPDATE TO managed_announcement_audit DO INSTEAD NOTHING;
CREATE RULE managed_announcement_audit_no_delete AS
    ON DELETE TO managed_announcement_audit DO INSTEAD NOTHING;
