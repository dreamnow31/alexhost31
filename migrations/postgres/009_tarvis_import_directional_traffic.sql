-- Preserve TARVIS directional traffic counters and split quota semantics.
-- Aggregate columns remain for compatibility; direction-specific values are authoritative
-- when source_quota_mode='split'. No account or VPN provisioning is performed here.

ALTER TABLE tarvis_import_clients
    ADD COLUMN source_download_traffic_bytes BIGINT NOT NULL DEFAULT 0
        CHECK (source_download_traffic_bytes >= 0),
    ADD COLUMN source_upload_traffic_bytes BIGINT NOT NULL DEFAULT 0
        CHECK (source_upload_traffic_bytes >= 0),
    ADD COLUMN source_quota_mode TEXT NOT NULL DEFAULT 'total'
        CHECK (source_quota_mode IN ('total', 'split')),
    ADD COLUMN source_download_quota_bytes BIGINT
        CHECK (source_download_quota_bytes IS NULL OR source_download_quota_bytes >= 0),
    ADD COLUMN source_upload_quota_bytes BIGINT
        CHECK (source_upload_quota_bytes IS NULL OR source_upload_quota_bytes >= 0);

ALTER TABLE tarvis_import_clients
    ADD CONSTRAINT tarvis_import_client_quota_shape_chk
        CHECK (
            (source_quota_mode = 'total'
                AND source_download_quota_bytes IS NULL
                AND source_upload_quota_bytes IS NULL)
            OR
            (source_quota_mode = 'split'
                AND source_quota_bytes IS NULL)
        );
