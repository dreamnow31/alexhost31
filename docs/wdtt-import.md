# WDTT v1.5.76 import foundation

AlexHost31 reads WDTT using the documented panel API over HTTPS: authenticate
with POST /login, then GET /panel/api/users. No WDTT mutation, restart, or
service-control endpoint is called.

WDTT masks the API's password field and exposes the canonical account identifier separately as password_key. The importer fingerprints password_key only; it never uses the masked password field. The system main account row (is_main=true) is excluded. A keyed HMAC-SHA256
fingerprint supports duplicate detection and a stable generated AlexHost31
username; the legacy value is never returned in previews or errors. The
fingerprint key must be at least 32 random bytes and must be kept server-side.
The source namespace scopes identifiers to one WDTT panel. Never use a
user-supplied key or log the fingerprint key.

Imported users must set a new AlexHost31 password. WDTT credentials, share
links, and WireGuard keys are not copied. Device IDs are preview metadata only;
new AlexHost31 devices and VPN keypairs must be provisioned independently.

total_gb is converted with decimal GB (1 GB = 1,000,000,000 bytes). Explicit
byte counters take precedence. expires_at is authoritative; human-readable
expiry labels require operator review and block import. Missing active status
also blocks import. Expired and inactive source users are marked inactive.
Duplicate source identifiers are not importable. The preview estimates the additional-device charge at 20 RUB per bound device above the first five, without charging anything during preview.

The URL must use HTTPS and may include a path prefix such as /wdtt. Redirects
must remain on the same HTTPS host, responses are capped at 4 MiB, and requests
have a 12-second timeout. Credentials are held only in the in-memory client.

## Administrator preview API

When the administrator API is enabled on its loopback listener, a super
administrator can request POST /api/v1/admin/import/wdtt/preview with JSON
fields panel_url, username, and password. The endpoint authenticates to WDTT,
reads users, checks generated usernames against PostgreSQL, and returns a
preview. Billing/support/read-only roles cannot use this endpoint.

Configure ALEXHOST31_WDTT_IMPORT_FINGERPRINT_KEY as base64-encoded random data
of at least 32 bytes. Keep it in the server secret store; never put it in a
request, source control, or logs. The fingerprint namespace includes the WDTT
panel origin and path. If the key is absent, the preview endpoint remains
unavailable.

Current scope: authenticated read-only retrieval and administrator preview.
Account creation, subscriptions, ledger entries, region provisioning, and
final import execution still require a separate transactional commit workflow
and an audit record.
