-- Optimistic concurrency for administrator-managed billing settings.
-- Existing trial policy remains unchanged; version starts at 1.
ALTER TABLE billing_settings
    ADD COLUMN version BIGINT NOT NULL DEFAULT 1,
    ADD CONSTRAINT billing_settings_version_check CHECK (version >= 1);
