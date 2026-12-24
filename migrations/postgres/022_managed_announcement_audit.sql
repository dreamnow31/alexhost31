-- Expand the legacy single announcement into an audited, platform-aware feed.
CREATE TABLE IF NOT EXISTS managed_announcements (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    is_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    starts_at TIMESTAMPTZ,
    ends_at TIMESTAMPTZ,
    priority INTEGER NOT NULL DEFAULT 0,
    platforms TEXT[] NOT NULL DEFAULT ARRAY['both']::TEXT[],
    action_url TEXT NOT NULL DEFAULT '',
    is_mandatory BOOLEAN NOT NULL DEFAULT FALSE,
    created_by UUID REFERENCES admin_users(id) ON DELETE SET NULL,
    updated_by UUID REFERENCES admin_users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at TIMESTAMPTZ,
    CONSTRAINT managed_announcements_title_length CHECK (length(title) BETWEEN 1 AND 120),
    CONSTRAINT managed_announcements_body_length CHECK (length(body) BETWEEN 1 AND 5000),
    CONSTRAINT managed_announcements_priority_range CHECK (priority BETWEEN 0 AND 1000000),
    CONSTRAINT managed_announcements_window_valid CHECK (starts_at IS NULL OR ends_at IS NULL OR ends_at > starts_at),
    CONSTRAINT managed_announcements_platforms_valid CHECK (
        cardinality(platforms) BETWEEN 1 AND 2
        AND platforms <@ ARRAY['android','windows','both']::TEXT[]
        AND NOT ('both'=ANY(platforms) AND cardinality(platforms)>1)
    )
);
CREATE INDEX IF NOT EXISTS managed_announcements_public_order
    ON managed_announcements (priority DESC, starts_at, updated_at DESC)
    WHERE is_enabled = TRUE AND archived_at IS NULL;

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

-- Enforce append-only semantics at the database boundary, not only in application code.
CREATE OR REPLACE FUNCTION reject_managed_announcement_audit_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $
BEGIN
    RAISE EXCEPTION 'managed announcement audit is append-only'
        USING ERRCODE = '55000';
END;
$;

DROP TRIGGER IF EXISTS managed_announcement_audit_no_mutation
    ON managed_announcement_audit;
CREATE TRIGGER managed_announcement_audit_no_mutation
    BEFORE UPDATE OR DELETE ON managed_announcement_audit
    FOR EACH ROW
    EXECUTE FUNCTION reject_managed_announcement_audit_mutation();
