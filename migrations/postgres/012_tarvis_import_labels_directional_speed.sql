-- Preserve sanitized source labels and directional speed limits in TARVIS staging.
-- Raw source keys and credential material remain excluded.

ALTER TABLE tarvis_import_clients
    ADD COLUMN source_label TEXT NOT NULL DEFAULT '',
    ADD COLUMN source_download_speed_kbps BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN source_upload_speed_kbps BIGINT NOT NULL DEFAULT 0,
    ADD CONSTRAINT tarvis_import_source_label_bounds_chk
        CHECK (length(source_label) <= 80 AND source_label !~ '[[:cntrl:]]'),
    ADD CONSTRAINT tarvis_import_directional_speed_bounds_chk
        CHECK (
            source_download_speed_kbps BETWEEN 0 AND 10000000
            AND source_upload_speed_kbps BETWEEN 0 AND 10000000
        );
