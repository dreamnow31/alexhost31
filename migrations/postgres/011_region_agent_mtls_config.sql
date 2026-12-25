-- Central control-plane connection metadata for optional private region agents.
-- All agents remain disabled until an operator provisions mTLS identities and
-- explicitly enables a region. Application reads fail closed if either endpoint
-- value is absent. This migration does not contact any VPN node.

ALTER TABLE regions
    ADD COLUMN IF NOT EXISTS agent_base_url TEXT,
    ADD COLUMN IF NOT EXISTS agent_tls_server_name TEXT,
    ADD COLUMN IF NOT EXISTS agent_enabled BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN regions.agent_base_url IS
    'Private HTTPS origin for the region-agent mTLS service and never returned to account clients.';
COMMENT ON COLUMN regions.agent_tls_server_name IS
    'Expected DNS name in the region-agent server certificate, with SPIFFE region identity is checked separately.';
COMMENT ON COLUMN regions.agent_enabled IS
    'Operator-controlled gate. Defaults to false and must remain false until mTLS credentials and private routing are deployed.';
