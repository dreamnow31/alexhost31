-- Tighten TARVIS staging invariants at the database boundary.
-- These checks duplicate service validation intentionally: direct SQL paths and
-- future workers must not be able to persist malformed or secret-bearing state.

ALTER TABLE tarvis_import_operations
    ADD CONSTRAINT tarvis_import_idempotency_key_format_chk
        CHECK (idempotency_key ~ '^[A-Za-z0-9._:-]{8,128}$'),
    ADD CONSTRAINT tarvis_import_request_digest_nonzero_chk
        CHECK (request_sha256 <> decode(repeat('00', 32), 'hex')),
    ADD CONSTRAINT tarvis_import_client_count_positive_chk
        CHECK (client_count BETWEEN 1 AND 500),
    ADD CONSTRAINT tarvis_import_failure_code_format_chk
        CHECK (failure_code IS NULL OR failure_code ~ '^[a-z0-9_-]{1,64}$'),
    ADD CONSTRAINT tarvis_import_completion_timestamp_chk
        CHECK (
            (state IN ('completed', 'rolled_back', 'failed') AND completed_at IS NOT NULL)
            OR
            (state NOT IN ('completed', 'rolled_back', 'failed') AND completed_at IS NULL)
        );

ALTER TABLE tarvis_import_clients
    ADD CONSTRAINT tarvis_import_client_speed_limit_chk
        CHECK (source_speed_limit_mbps IS NULL OR source_speed_limit_mbps BETWEEN 0 AND 100000),
    ADD CONSTRAINT tarvis_import_client_failure_code_format_chk
        CHECK (failure_code IS NULL OR failure_code ~ '^[a-z0-9_-]{1,64}$');

ALTER TABLE tarvis_import_clients
    ADD CONSTRAINT tarvis_import_client_digest_nonzero_chk
        CHECK (source_record_sha256 <> decode(repeat('00', 32), 'hex'));

ALTER TABLE tarvis_import_operations
    ADD CONSTRAINT tarvis_import_failure_code_state_chk
        CHECK (failure_code IS NULL OR state IN ('compensation_required', 'rolled_back', 'failed'));

ALTER TABLE tarvis_import_clients
    ADD CONSTRAINT tarvis_import_client_failure_code_state_chk
        CHECK (failure_code IS NULL OR state IN ('compensation_required', 'rolled_back', 'failed'));
