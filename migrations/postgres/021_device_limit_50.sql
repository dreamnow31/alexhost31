-- Align all persisted device limits with the confirmed AlexHost31 policy:
-- five included devices, paid slots 6-50, and a hard maximum of 50 per account.
-- Existing subscriptions and trial grants above the cap are reduced to 50.
-- Existing device rows are not revoked by this migration.

ALTER TABLE plans
    ALTER COLUMN max_devices SET DEFAULT 50;

-- Drop the old range constraint before normalizing rows: a legacy plan may
-- have included_devices > 50, which would otherwise make the UPDATE fail.
ALTER TABLE plans
    DROP CONSTRAINT IF EXISTS plans_max_devices_range_check;

-- The confirmed tariff includes five devices and allows at most fifty.
UPDATE plans
SET included_devices = 5,
    max_devices = GREATEST(5, LEAST(max_devices, 50)),
    updated_at = now()
WHERE included_devices <> 5
   OR max_devices < 5
   OR max_devices > 50;

ALTER TABLE plans
    ADD CONSTRAINT plans_max_devices_range_check
    CHECK (max_devices >= included_devices AND max_devices <= 50);

UPDATE subscriptions
SET device_limit_snapshot = 50
WHERE device_limit_snapshot > 50;

ALTER TABLE subscriptions
    DROP CONSTRAINT IF EXISTS subscriptions_device_limit_snapshot_check;

ALTER TABLE subscriptions
    ADD CONSTRAINT subscriptions_device_limit_snapshot_check
    CHECK (device_limit_snapshot IS NULL OR device_limit_snapshot BETWEEN 1 AND 50);

UPDATE trial_grants
SET device_limit = 50
WHERE device_limit > 50;

ALTER TABLE trial_grants
    DROP CONSTRAINT IF EXISTS trial_grants_device_limit_check;

ALTER TABLE trial_grants
    ADD CONSTRAINT trial_grants_device_limit_check
    CHECK (device_limit BETWEEN 1 AND 50);

-- Clamp large numeric JSON values without casting them to PostgreSQL integer:
-- old or manually edited settings may contain values outside int32 range.
UPDATE billing_settings
SET value = jsonb_set(value, '{device_limit}', '50'::jsonb, true),
    updated_at = now()
WHERE key = 'trial_policy'
  AND jsonb_typeof(value) = 'object'
  AND (value->>'device_limit') ~ '^[0-9]+$'
  AND (
      length(ltrim(value->>'device_limit', '0')) > 2
      OR (
          length(ltrim(value->>'device_limit', '0')) = 2
          AND ltrim(value->>'device_limit', '0') > '50'
      )
  );
