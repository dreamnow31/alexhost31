-- Selective invoice-based billing. Existing subscriptions remain on legacy
-- per-ledger billing until an explicit checkout/trial flow marks them invoice-managed.
ALTER TABLE subscriptions
    ADD COLUMN billing_mode TEXT NOT NULL DEFAULT 'legacy',
    ADD CONSTRAINT subscriptions_billing_mode_check
        CHECK (billing_mode IN ('legacy','invoice'));

CREATE INDEX IF NOT EXISTS subscriptions_invoice_renewal_due_idx
    ON subscriptions (ends_at, account_id)
    WHERE billing_mode='invoice' AND auto_renew=TRUE
      AND status IN ('trial','active','past_due');
