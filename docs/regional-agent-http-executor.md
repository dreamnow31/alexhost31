# Regional agent HTTP executor

This change adds a server-side HTTP executor for the durable client-configuration
outbox. It resolves the regional URL and bearer secret through an injected
trusted resolver; account-supplied requests cannot select arbitrary URLs or
supply agent credentials.

## Security and protocol behavior

- HTTPS is mandatory; userinfo, query strings and fragments are rejected.
- TLS 1.2 or newer, bounded request timeout, no redirects, bounded JSON response.
- Bearer token is sent only to the configured HTTPS origin.
- Every operation first fetches authenticated agent capabilities and verifies
  region identity, contract version, protocol mode and non-empty verified
  adapter version. Missing/unverified modes fail closed.
- The stable outbox operation UUID is sent on every request for remote
  idempotency. Response operation/configuration/version metadata must match.
- Remote response bodies and credentials are never included in returned errors.

## Current integration boundary

The existing regional agent only exposes the legacy WDTT account endpoints and
an empty verified-protocol list. It does not yet implement the
`/v1/configurations/{id}/{prepare|validate|activate|deactivate|revoke|status}`
contract. Consequently this executor cannot provision any live configuration
against the current agent; it fails closed at capability verification. It is
not wired to a running worker process, no adapter is enabled, and no region is
contacted by this change.

Migration 012 adds the selected protocol mode to outbox rows and backfills
existing rows from their owning configuration. This avoids deriving a security-
critical protocol choice from free-form metadata.
