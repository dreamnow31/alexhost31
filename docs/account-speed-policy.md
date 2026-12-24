# Account speed policy

The account speed-policy API is administrator-only. It exposes:

- `GET /api/v1/admin/accounts/{accountID}/speed-limit`
- `POST /api/v1/admin/accounts/{accountID}/speed-limit`

Routes are registered only when `ALEXHOST31_ADMIN_API_ENABLED=true` and
`ALEXHOST31_ACCOUNT_SPEED_POLICY_ENABLED=true`. The administrator API must remain
bound to a loopback address. Only administrators with the
`clients.speed.write` permission can read or change the policy. Customers cannot
change their own speed limits.

POST request (administrator Bearer token):

```json
{
  "device_id": "123e4567-e89b-12d3-a456-426614174001",
  "idempotency_key": "client-generated-stable-key",
  "speed_mbps": 0.1
}
```

- `accountID` is the central account UUID in the URL.
- `device_id` must identify an active, billed device belonging to that account.
- The server resolves the one active, healthy region binding and remote account reference itself. Administrators cannot override the region or remote account ID. Multiple active bindings fail closed.
- `idempotency_key` must be 16-128 characters. Reuse the same key and identical values after timeouts or network failures.
- `speed_mbps=0` means unlimited; otherwise values must be between 0.1 and 10000 Mbps, with at most three decimal places.
- The central database stores a durable operation UUID before contacting the regional agent and writes an administrator audit event. Pending operations are retried using that same UUID; committed retries return the stored result without another remote call.
- A successful response means the regional daemon committed the speed policy. It does not create VPN peers or migrate the account to another location.

The regional agent URL is resolved from the central region registry and the per-region
bearer token is read from the process environment via
`ALEXHOST31_REGION_AGENT_TOKEN_<REGION_ID>` (uppercase region ID, hyphens replaced
with underscores). Keep those secrets out of client requests and source control.

Apply migration `025_account_speed_policy_operations.sql` before enabling the endpoint.
The endpoint fails closed if PostgreSQL rate-limit protection is unavailable.
