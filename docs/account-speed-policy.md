# Account speed policy

The customer cabinet displays speed controls when the account speed-policy feature is enabled. The API exposes authenticated `GET` and `POST /api/v1/account/speed-limit` endpoints.
The endpoint is enabled only when the account API is started with
`ALEXHOST31_ACCOUNT_SPEED_POLICY_ENABLED=true`, PostgreSQL storage, a configured
regional-agent token source, and the matching regional agent local provisioning
socket enabled. It is not enabled by default.

Request (administrator Bearer token with the `clients.speed.write` permission):

```json
{
  "device_id": "123e4567-e89b-12d3-a456-426614174001",
  "idempotency_key": "client-generated-stable-key",
  "speed_mbps": 0.1
}
```

- `accountID` is the central account UUID in the URL. `device_id` must identify an active, billed device belonging to that account. The server resolves the account's current region and remote reference; administrators cannot override the region or remote account ID.
- The central API resolves the one active, healthy region binding itself. Requests with multiple active bindings fail closed.
- `idempotency_key` must be 16-128 characters. Reuse the same key and identical values after timeouts or network failures.
- `speed_mbps=0` means unlimited; otherwise values must be between 0.1 and 10000 Mbps, with at most three decimal places.
- The central database stores a durable operation UUID before contacting the regional agent and writes an administrator audit event. Pending operations are retried using that same UUID; committed retries return the stored result without another remote call.
- A successful response means the regional daemon committed the speed policy. It does not create VPN peers or migrate the account to another location.

The regional agent URL is resolved from the central region registry and the per-region
bearer token is read from the process environment via
`ALEXHOST31_REGION_AGENT_TOKEN_<REGION_ID>` (uppercase region ID, hyphens replaced
with underscores). Keep those secrets out of client requests and source control.

Apply migration `025_account_speed_policy_operations.sql` before enabling the endpoint.
The endpoint fails closed if PostgreSQL rate-limit protection is unavailable. Customers cannot change their own speed limits.
