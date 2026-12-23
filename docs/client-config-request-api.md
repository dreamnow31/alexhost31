# Authenticated client configuration request API

This slice adds the first central control-plane request path for per-device
client configurations. It is intentionally asynchronous: the API authorizes
the request and commits durable intent; a separate worker will contact the
regional agent in a later change.

## Endpoint

`POST /api/v1/account/configurations`

Requires the account's normal Bearer session. Request body:

```json
{
  "device_id": "registered-device-uuid",
  "region_id": "eu1",
  "protocol_mode": "srtp-wrap-a",
  "idempotency_key": "client-generated-random-value"
}
```

The idempotency key must be 16-128 characters. Supported protocol names are
allowlisted, but a mode is accepted only when the selected region has an
explicitly enabled capability with a non-empty adapter version and
`verified_at`. Current regional capability handshake advertises no protocols,
so requests correctly remain unavailable until a real adapter is verified.

## Authorization and transaction

The central API verifies:
- account session is live, not revoked, and account is enabled;
- device belongs to that account and is not revoked;
- a current trial or paid subscription is active and not past its end time;
- registered active device count does not exceed the subscription snapshot cap;
- selected region is enabled, has a heartbeat within two minutes, and has capacity;
- selected protocol adapter is enabled and verified for that region.

On success, one PostgreSQL transaction inserts the pending configuration,
metadata-only audit event and durable `prepare` outbox operation. No regional
network request occurs inside the transaction. The response is HTTP 202 and
contains identifiers/status only; it never includes credentials or config
material.

The same account/device/idempotency key returns the existing configuration
when region and protocol match. Reusing the key for a different region or mode
returns HTTP 409.

## Deliberate limitations

- No worker/dispatcher or regional provisioning call is included yet.
- No client secret, import URI, private key or encrypted payload is returned.
- No protocol mode is enabled by this change.
- No migration is executed and no live VPN/account state is modified.
- Existing active configurations are not deactivated here; safe handover is a
  later worker/state-machine task.
