# AlexHost31 region registry and health

Migration `005_region_health.sql` extends the region registry introduced by migration 002. It does not contact or change any VPN server.

## Central API

### Public region catalog

`GET /api/v1/regions`

Returns enabled regions only. The response includes region ID, display name, country code, health status, availability, load, client count/capacity and last heartbeat. It deliberately does not expose `api_base_url`, agent credentials or internal network details.

A region is online only when its last authenticated heartbeat is no older than 120 seconds and is not more than 30 seconds in the future. A full region (active clients >= configured capacity) remains online but is marked unavailable. A capacity of zero means no central capacity ceiling has been configured.

### Account region

`GET /api/v1/account/region` requires the account Bearer session. It returns the account's active `vpn_account_bindings` entry. Invalid sessions return 401; accounts without an active binding return 404.

### Regional agent heartbeat

`POST /internal/v1/regions/{regionID}/heartbeat`

Requires `Authorization: Bearer <region-agent-token>` and JSON:

```json
{
  "load_percent": 42,
  "active_clients": 125,
  "capacity_clients": 500,
  "agent_version": "1.0.0"
}
```

The token is never stored in plaintext. The central database stores only SHA-256(token), and comparison is constant-time. Disabled regions cannot report heartbeats. Request bodies are size-limited and reject unknown JSON fields.

## Registering a region

Generate a unique 32-byte random token on a secure administrative workstation; do not put it in Git or a client APK:

```bash
openssl rand -hex 32
```

Store the token in the regional agent's secret manager/environment. Compute its SHA-256 digest locally:

```bash
printf '%s' 'PASTE_TOKEN_LOCALLY' | sha256sum
```

Insert the region using the digest only. The API URL must be HTTPS and point to the region's authenticated agent endpoint:

```sql
INSERT INTO regions
  (id, display_name, country_code, api_base_url, is_enabled, agent_token_hash, capacity_clients)
VALUES
  ('de-fra-1', 'Frankfurt', 'DE', 'https://region-fra.example.com', TRUE,
   decode('PASTE_64_HEX_SHA256_DIGEST', 'hex'), 500);
```

The example domain is a placeholder, not a configured endpoint. Use a real region URL only after its agent has been deployed and TLS verified. Never store the raw token in the database, SQL history, logs, or repository.

## Current implementation boundary

This change provides the central region directory, authenticated heartbeat ingestion and account-to-region lookup. It does not yet provision VPN credentials, disable a remote account, or move an account. Those operations require the regional agent and a transactional outbox/reconciliation flow. Until that is implemented and tested, the catalog must not be interpreted as proof that VPN provisioning is ready.

For account migration, migration 002 already provides `account_region_moves` with a persistent `operation_id`, idempotency key and recovery states. The next implementation step is to connect that journal to a regional agent using the existing server admin protocol (`export-client-state`, `create`, `import-client-state`, `deactivate`) and verify both directions before disabling the source.

## Deployment safety

Apply migration 005 only to a reviewed staging database after a backup. Configure region records and tokens out-of-band. The Account API must be served over HTTPS; heartbeat tokens must never traverse plaintext HTTP. No production database, VPS, DNS, APK or release was changed by this PR.
