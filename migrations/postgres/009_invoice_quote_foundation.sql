-- Immutable plan snapshots, idempotent quotes and invoice storage.
-- No invoices are issued and no balances are charged by this migration.

CREATE TABLE IF NOT EXISTS plan_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    plan_id TEXT NOT NULL REFERENCES plans(id) ON DELETE RESTRICT,
    version INTEGER NOT NULL CHECK (version >= 1),
    category TEXT NOT NULL CHECK (category IN ('personal','family','team','business')),
    billing_interval TEXT NOT NULL CHECK (billing_interval = 'month'),
    monthly_price_kopecks BIGINT NOT NULL CHECK (monthly_price_kopecks >= 0),
    price_on_request BOOLEAN NOT NULL DEFAULT FALSE,
    included_devices SMALLINT NOT NULL CHECK (included_devices BETWEEN 1 AND 100),
    max_devices SMALLINT NOT NULL CHECK (max_devices BETWEEN included_devices AND 100),
    extra_device_monthly_kopecks BIGINT NOT NULL CHECK (extra_device_monthly_kopecks >= 0),
    max_members SMALLINT NOT NULL CHECK (max_members BETWEEN 1 AND 100),
    features JSONB NOT NULL CHECK (jsonb_typeof(features) = 'object'),
    created_by TEXT NOT NULL DEFAULT 'migration',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (plan_id, version)
);

INSERT INTO plan_versions (
    plan_id, version, category, billing_interval, monthly_price_kopecks,
    price_on_request, included_devices, max_devices, extra_device_monthly_kopecks,
    max_members, features, created_by
)
SELECT id, version, category, billing_interval, monthly_price_kopecks,
       price_on_request, included_devices, max_devices, extra_device_monthly_kopecks,
       max_members, features, 'migration'
FROM plans
ON CONFLICT (plan_id, version) DO NOTHING;

ALTER TABLE subscriptions
    ADD COLUMN plan_version_id UUID REFERENCES plan_versions(id),
    ADD COLUMN price_snapshot_kopecks BIGINT CHECK (price_snapshot_kopecks IS NULL OR price_snapshot_kopecks >= 0),
    ADD COLUMN included_devices_snapshot SMALLINT,
    ADD COLUMN max_devices_snapshot SMALLINT,
    ADD COLUMN extra_device_price_snapshot_kopecks BIGINT,
    ADD COLUMN billing_interval_snapshot TEXT NOT NULL DEFAULT 'month',
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

UPDATE subscriptions s
SET plan_version_id = pv.id,
    price_snapshot_kopecks = pv.monthly_price_kopecks,
    included_devices_snapshot = pv.included_devices,
    max_devices_snapshot = pv.max_devices,
    extra_device_price_snapshot_kopecks = pv.extra_device_monthly_kopecks,
    billing_interval_snapshot = pv.billing_interval,
    updated_at = now()
FROM plan_versions pv
WHERE pv.plan_id = s.plan_id
  AND pv.version = (SELECT MAX(pv2.version) FROM plan_versions pv2 WHERE pv2.plan_id = s.plan_id);

CREATE TABLE IF NOT EXISTS billing_quotes (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    plan_id TEXT NOT NULL REFERENCES plans(id) ON DELETE RESTRICT,
    plan_version_id UUID NOT NULL REFERENCES plan_versions(id) ON DELETE RESTRICT,
    device_count SMALLINT NOT NULL CHECK (device_count BETWEEN 0 AND 100),
    period_count SMALLINT NOT NULL CHECK (period_count BETWEEN 1 AND 12),
    currency CHAR(3) NOT NULL DEFAULT 'RUB' CHECK (currency = 'RUB'),
    plan_subtotal_kopecks BIGINT NOT NULL CHECK (plan_subtotal_kopecks >= 0),
    device_subtotal_kopecks BIGINT NOT NULL CHECK (device_subtotal_kopecks >= 0),
    discount_kopecks BIGINT NOT NULL DEFAULT 0 CHECK (discount_kopecks >= 0),
    total_kopecks BIGINT NOT NULL CHECK (total_kopecks >= 0),
    payload_sha256 BYTEA NOT NULL CHECK (octet_length(payload_sha256) = 32),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 128),
    quote_snapshot JSONB NOT NULL CHECK (jsonb_typeof(quote_snapshot) = 'object'),
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (account_id, idempotency_key),
    CHECK (expires_at > created_at)
);
CREATE INDEX IF NOT EXISTS billing_quotes_expiry_idx
    ON billing_quotes (expires_at) WHERE consumed_at IS NULL;

CREATE TABLE IF NOT EXISTS billing_invoices (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id),
    subscription_id UUID REFERENCES subscriptions(id),
    quote_id UUID UNIQUE REFERENCES billing_quotes(id),
    plan_version_id UUID NOT NULL REFERENCES plan_versions(id),
    period_start TIMESTAMPTZ NOT NULL,
    period_end TIMESTAMPTZ NOT NULL,
    amount_kopecks BIGINT NOT NULL CHECK (amount_kopecks >= 0),
    currency CHAR(3) NOT NULL DEFAULT 'RUB' CHECK (currency = 'RUB'),
    status TEXT NOT NULL CHECK (status IN ('draft','paid','past_due','void','refunded')),
    quote_snapshot JSONB NOT NULL CHECK (jsonb_typeof(quote_snapshot) = 'object'),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 128),
    paid_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (period_end > period_start),
    UNIQUE (account_id, idempotency_key)
);
CREATE UNIQUE INDEX IF NOT EXISTS billing_invoices_subscription_period_uidx
    ON billing_invoices (subscription_id, period_start) WHERE subscription_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS billing_invoices_account_created_idx
    ON billing_invoices (account_id, created_at DESC);

CREATE TABLE IF NOT EXISTS billing_invoice_lines (
    id UUID PRIMARY KEY,
    invoice_id UUID NOT NULL REFERENCES billing_invoices(id) ON DELETE RESTRICT,
    line_type TEXT NOT NULL CHECK (line_type IN ('plan','addon_device','discount','credit')),
    quantity INTEGER NOT NULL CHECK (quantity >= 0),
    unit_amount_kopecks BIGINT NOT NULL CHECK (unit_amount_kopecks >= 0),
    amount_kopecks BIGINT NOT NULL CHECK (amount_kopecks >= 0),
    description TEXT NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata) = 'object')
);
CREATE INDEX IF NOT EXISTS billing_invoice_lines_invoice_idx
    ON billing_invoice_lines (invoice_id);

ALTER TABLE account_ledger
    DROP CONSTRAINT IF EXISTS account_ledger_entry_type_check;
ALTER TABLE account_ledger
    ADD CONSTRAINT account_ledger_entry_type_check
    CHECK (entry_type IN ('top_up','subscription_charge','extra_device_charge','refund',
                          'adjustment','traffic_charge','invoice_charge','invoice_refund'));
