# Regional client-configuration operation status contract

This note specifies the metadata `status` returned by the existing regional-agent dispatch route:

`POST /v1/configurations/{configuration_id}/{operation}`

The response status is machine metadata, not proof that a customer tunnel is usable. It must never be used to deliver credentials or switch an endpoint on its own.

| Operation | Accepted terminal/intermediate status values |
| --- | --- |
| `prepare` | `prepared`, `already_prepared`, `pending` |
| `validate` | `validated`, `already_validated`, `pending` |
| `activate` | `active`, `already_active`, `pending` |
| `deactivate` | `deactivated`, `already_deactivated`, `pending` |
| `revoke` | `revoked`, `already_revoked`, `pending` |
| `status` | `pending`, `prepared`, `validated`, `active`, `deactivated`, `revoked`, `failed`, `expired` |

An operation must not return a status belonging to a different operation. For example, `prepare` returning `active` is a protocol error and the agent responds with HTTP 502. Unknown operations and unknown status strings are rejected. `pending` is accepted only for one of the six known operations.

The agent also requires a non-empty adapter version matching the verified capability version. These checks prevent a malformed or incompatible adapter response from being surfaced as a successful operation.

## Lifecycle boundary

The current adapter result contains only `status` and `adapter_version`. It does not carry a profile, private key, password, PSK, or encrypted secret payload. Therefore:

- `prepared` does not mean the central service has received or persisted a client profile.
- `active` does not prove a client has connected or that traffic works.
- `revoked` is meaningful only if the adapter actually invalidated the server-side credential.
- No client may use these metadata statuses as permission to switch VPN endpoints.

The central outbox and configuration lifecycle must separately reconcile state transitions, encrypted profile persistence, authenticated device delivery, health verification and revocation. Until that end-to-end lifecycle exists, all production protocol capabilities remain disabled.

This document and its corresponding validation do not install an adapter, enable a mode, run a migration, or change a live server.
