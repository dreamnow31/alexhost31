# Account VPN location discovery

Status: the authenticated read-only location-list endpoint is implemented on this branch. The migration must be applied before the PostgreSQL query can serve populated location data. This does not implement connection allocation, remote profile delivery, or account migration.

## Endpoint

`GET /api/v1/account/locations`

Requires `Authorization: Bearer <access_token>`. Responses are wrapped with `Cache-Control: no-store`.

Example:

```json
{
  "locations": [
    {
      "id": "de-fra-1",
      "name": "Germany — Frankfurt",
      "country_code": "DE",
      "city": "Frankfurt",
      "status": "available",
      "load_percent": 42,
      "maintenance": false
    }
  ],
  "generated_at": "2026-12-24T12:00:00Z"
}
```

Only locations explicitly enabled for the account in `account_region_entitlements`, enabled in `regions`, and backed by a currently valid `trial` or `active` subscription are returned. The endpoint does not expose `api_base_url`, node addresses, keys, or credentials. A missing load value is returned as JSON null.

## Migration

Apply `migrations/postgres/005_account_region_entitlements.sql` after migrations 001–004. Region metadata and account entitlements must be populated by an authorized operator or a future admin workflow. The migration does not populate entitlements or contact VPN nodes.

## Explicit non-goals

- No connection-config/grant endpoint is implemented.
- No VPN profile or private key is returned.
- No server allocation or account-region transfer occurs.
- No existing tunnel/profile is modified or revoked.

The Android client can display this list once the API is deployed and the account has region entitlements. Connection handover remains blocked until a separate device-bound allocation contract is implemented and tested.
