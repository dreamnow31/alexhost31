-- Persist the administrator's per-client target tariff and duration selection.
-- Existing staged rows remain nullable until explicitly reviewed; new API submissions
-- require both fields and the service verifies that the tariff is active.

ALTER TABLE tarvis_import_clients
    ADD COLUMN target_plan_id TEXT REFERENCES plans(id),
    ADD COLUMN duration_days SMALLINT,
    ADD CONSTRAINT tarvis_import_target_plan_duration_pair_chk
        CHECK (
            (target_plan_id IS NULL AND duration_days IS NULL)
            OR
            (target_plan_id IS NOT NULL AND duration_days BETWEEN 1 AND 3650)
        );

CREATE INDEX IF NOT EXISTS tarvis_import_clients_target_plan_idx
    ON tarvis_import_clients(target_plan_id)
    WHERE target_plan_id IS NOT NULL;
