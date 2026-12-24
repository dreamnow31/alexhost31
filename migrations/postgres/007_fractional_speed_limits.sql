-- Support fractional per-client and tariff speed limits (Mbps).
-- Existing integer values remain valid; zero is retained for legacy "unlimited" semantics.
ALTER TABLE accounts
    ALTER COLUMN max_client_mbps_override TYPE NUMERIC(10,3)
    USING max_client_mbps_override::NUMERIC(10,3);

ALTER TABLE plans
    ALTER COLUMN max_client_mbps TYPE NUMERIC(10,3)
    USING max_client_mbps::NUMERIC(10,3);

ALTER TABLE accounts
    DROP CONSTRAINT IF EXISTS accounts_max_client_mbps_override_check;
ALTER TABLE accounts
    ADD CONSTRAINT accounts_max_client_mbps_override_check
    CHECK (max_client_mbps_override IS NULL OR (max_client_mbps_override >= 0 AND max_client_mbps_override <= 1000));

ALTER TABLE plans
    DROP CONSTRAINT IF EXISTS plans_max_client_mbps_check;
ALTER TABLE plans
    ADD CONSTRAINT plans_max_client_mbps_check
    CHECK (max_client_mbps IS NULL OR (max_client_mbps >= 0 AND max_client_mbps <= 1000));
