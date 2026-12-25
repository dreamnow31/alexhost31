-- Central control-plane connection metadata for optional private region agents.
-- All agents remain disabled until an operator provisions mTLS identities and
-- explicitly enables a region. This migration does not contact any VPN node.

ALTER TABLE regions
    ADD COLUMN IF NOT EXISTS agent_base_url TEXT,
    ADD COLUMN IF NOT EXISTS agent_tls_server_name TEXT,
    ADD COLUMN IF NOT EXISTS agent_enabled BOOLEAN NOT NULL DEFAULT FALSE;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'regions_agent_endpoint_required_chk'
          AND conrelid = 'regions'::regclass
    ) THEN
        ALTER TABLE regions
            ADD CONSTRAINT regions_agent_endpoint_required_chk
            CHECK (
                NOT agent_enabled OR (
                    agent_base_url IS NOT NULL AND btrim(agent_base_url) <> ''
                    AND agent_tls_server_name IS NOT NULL AND btrim(agent_tls_server_name) <> ''
                )
            );
    END IF;
END $$;

COMMENT ON COLUMN regions.agent_base_url IS
    'Private HTTPS origin for the region-agent mTLS service; never returned to account clients.';
COMMENT ON COLUMN regions.agent_tls_server_name IS
    'Expected DNS name in the region-agent server certificate; SPIFFE region identity is checked separately.';
COMMENT ON COLUMN regions.agent_enabled IS
    'Operator-controlled gate. Defaults to false and must remain false until mTLS credentials and private routing are deployed.';
