-- Raise the account-wide device ceiling to 100 while preserving existing plan caps.
-- Existing plan rows are intentionally not widened: per-plan enforcement is added
-- with the subscription catalog implementation. No historical billing is changed.

ALTER TABLE plans
    ALTER COLUMN max_devices SET DEFAULT 100;

ALTER TABLE plans
    DROP CONSTRAINT IF EXISTS plans_max_devices_check;

ALTER TABLE plans
    ADD CONSTRAINT plans_max_devices_range_check
    CHECK (max_devices >= included_devices AND max_devices <= 100);

ALTER TABLE plans
    DROP CONSTRAINT IF EXISTS plans_extra_device_monthly_kopecks_check;

ALTER TABLE plans
    ADD CONSTRAINT plans_extra_device_monthly_kopecks_nonnegative_check
    CHECK (extra_device_monthly_kopecks >= 0);
