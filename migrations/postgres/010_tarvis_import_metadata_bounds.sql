-- Keep staged metadata within the same bounds enforced by the Android parser and API.
-- These constraints also protect direct SQL writers and future recovery workers.

ALTER TABLE tarvis_import_clients
    ADD CONSTRAINT tarvis_import_traffic_counter_bounds_chk
        CHECK (
            source_traffic_bytes BETWEEN 0 AND 2305843009213693951
            AND source_download_traffic_bytes BETWEEN 0 AND 2305843009213693951
            AND source_upload_traffic_bytes BETWEEN 0 AND 2305843009213693951
        ),
    ADD CONSTRAINT tarvis_import_quota_bounds_chk
        CHECK (
            (source_quota_bytes IS NULL OR source_quota_bytes BETWEEN 0 AND 1000000000000000)
            AND (source_download_quota_bytes IS NULL OR source_download_quota_bytes BETWEEN 0 AND 1000000000000000)
            AND (source_upload_quota_bytes IS NULL OR source_upload_quota_bytes BETWEEN 0 AND 1000000000000000)
        ),
    ADD CONSTRAINT tarvis_import_expiry_bounds_chk
        CHECK (
            source_expires_at IS NULL
            OR source_expires_at BETWEEN TIMESTAMPTZ '1970-01-01 00:00:00+00'
                                     AND TIMESTAMPTZ '9999-12-31 23:59:59+00'
        );
