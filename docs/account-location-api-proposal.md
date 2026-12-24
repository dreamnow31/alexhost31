# AlexHost31: proposal for central VPN locations API

**Status: proposal only. These routes are not implemented or deployed.** This document records the client/server contract that must be agreed before wiring location selection into the Android app. It does not change the existing VPN transport or server configuration.

## Goals

- The Android app is configured with one HTTPS account API origin; it does not ask users to enter server IP addresses.
- The API returns only locations that are eligible for the authenticated account.
- The app shows human-readable location names, availability and load.
- A connection profile is issued only after the account, subscription and registered device have been checked.
- Existing saved profiles and active tunnels remain usable if the location API is unavailable.

## Proposed routes

### `GET /api/v1/account/locations`

Requires `Authorization: Bearer <access_token>`.

Example response (illustrative, not a deployed response):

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

Contract:
- `id` is a stable opaque identifier, not an IP address or hostname.
- `status` is one of `available`, `busy`, `maintenance`, `offline`.
- `load_percent` is nullable and constrained to 0..100; null means unknown.
- The server must filter locations by account entitlement and policy. The client must not infer entitlement from a country or location name.
- Responses must not contain private server addresses, peer keys or connection credentials.
- The response should use `Cache-Control: no-store` or a short, explicit freshness policy; the UI must display stale data as stale and must not treat it as proof of availability.

### `POST /api/v1/account/locations/{location_id}/connection-config`

Requires bearer authentication and a registered device identity. The request should include a client-generated idempotency key and the device identifier already registered through `POST /api/v1/account/devices`.

The server must verify, atomically where state changes are involved:
1. the access token is valid and the account is active;
2. the requested location exists and is eligible for this account;
3. the subscription is active and grants access;
4. the requesting device is registered, not revoked, and within its device policy;
5. the target server is available and has capacity.

The response must be non-cacheable and contain a short-lived, device-bound connection grant. It must not expose administrative credentials or reusable server management secrets. Repeated requests with the same idempotency key must not create duplicate allocations.

**Payload format is intentionally not fixed here.** Before implementation, compare the actual profile import/parser path and the existing tunnel startup flow. Do not invent a JSON shape or silently convert a server profile into settings. The adapter must feed the existing validated profile path and preserve the current VPN transport behavior.

## Transfer and failure safety

- Selecting a location in the UI is not a migration by itself.
- Do not revoke the previous location's access until the new location's grant has been received, validated, stored and successfully started/verified.
- If allocation, profile validation or tunnel startup fails, retain the previous profile and connection. Release any incomplete target allocation idempotently.
- Never delete or overwrite a user's existing profile as a side effect of refreshing the location list.
- Return stable machine-readable error codes such as `subscription_required`, `device_revoked`, `location_unavailable`, `capacity_exceeded` and `allocation_expired`; user-facing text is localized by the client.
- Log allocation IDs and outcomes, but never log access tokens, private keys, full connection profiles or one-time grants.

## Suggested implementation sequence

1. Agree this contract and the profile payload against the existing importer.
2. Implement the central API and storage/capacity checks in the backend repository/branch that owns account HTTP routes.
3. Add backend tests for entitlement, revoked devices, capacity races, expiry and idempotency.
4. Add Android DTO/parser tests and a location list screen behind a feature flag; do not make it the default connection source yet.
5. Add explicit user-driven connection handover tests. Keep legacy/manual profiles available as fallback.
6. Enable only after end-to-end testing against two non-production locations.

## Current implementation boundary

The current account API contract documents login, account summary, devices, plans and billing. The account HTTP handler inspected during this work registers those account routes, but does not register a locations endpoint. The Android app has an existing tunnel/profile startup pipeline. Therefore this proposal is not evidence that central location discovery, allocation, or remote VPN configuration is working.
