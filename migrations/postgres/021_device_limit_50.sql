-- Align all persisted device limits with the confirmed AlexHost31 policy:
-- five included devices, paid slots 6-50, and a hard maximum of 50 per account.
-- Existing subscriptions and trial grants above the cap are reduced to 50.
-- Existing device rows are not revoked by this migration.

ALTER TABLE plans
    ALTER COLUMN max_devices SET DEFAULT 50;

UPDATE plans
SET max_devices = 50,
    updated_at = now()
WHERE max_devices > 50;

ALTER TABLE plans
    DROP CONSTRAINT IF EXISTS plans_max_devices_range_check;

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

-- Keep a previously configured trial policy valid under the new hard cap.
UPDATE billing_settings
SET value = jsonb_set(
    value,
    '{device_limit}',
    to_jsonb(LEAST(COALESCE((value->>'device_limit')::integer, 50), 50)),
    true
),
updated_at = now()
WHERE key = 'trial_policy'
  AND jsonb_typeof(value) = 'object'
  AND (value->>'device_limit') ~ '^[0-9]+$'
  AND (value->>'device_limit')::integer > 50;
