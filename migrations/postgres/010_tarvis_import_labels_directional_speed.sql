-- Preserve sanitized TARVIS labels and per-direction bandwidth limits during staging.
-- No source credentials, backup payloads, or private keys are stored.

ALTER TABLE tarvis_import_clients
    ADD COLUMN IF NOT EXISTS source_label TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS source_download_speed_kbps BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS source_upload_speed_kbps BIGINT NOT NULL DEFAULT 0;

ALTER TABLE tarvis_import_clients
    DROP CONSTRAINT IF EXISTS tarvis_import_clients_source_label_length_check,
    ADD CONSTRAINT tarvis_import_clients_source_label_length_check
        CHECK (length(source_label) <= 80),
    DROP CONSTRAINT IF EXISTS tarvis_import_clients_source_download_speed_kbps_check,
    ADD CONSTRAINT tarvis_import_clients_source_download_speed_kbps_check
        CHECK (source_download_speed_kbps BETWEEN 0 AND 10000000),
    DROP CONSTRAINT IF EXISTS tarvis_import_clients_source_upload_speed_kbps_check,
    ADD CONSTRAINT tarvis_import_clients_source_upload_speed_kbps_check
        CHECK (source_upload_speed_kbps BETWEEN 0 AND 10000000);
