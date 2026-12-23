# WDTT v1.5.76 import foundation

AlexHost31 reads WDTT using the documented panel API over HTTPS: authenticate
with POST /login, then GET /panel/api/users. No WDTT mutation, restart, or
service-control endpoint is called.

The WDTT password is treated only as a source identifier. A keyed HMAC-SHA256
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
Duplicate source identifiers are not importable.

The URL must use HTTPS and may include a path prefix such as /wdtt. Redirects
must remain on the same HTTPS host, responses are capped at 4 MiB, and requests
have a 12-second timeout. Credentials are held only in the in-memory client.

Current scope: authenticated read-only retrieval and deterministic preview.
Account creation, subscriptions, ledger entries, region provisioning, and the
administrator UI are follow-up work requiring a transactional commit step and
audit record.
