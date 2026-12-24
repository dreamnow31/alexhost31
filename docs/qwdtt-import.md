# qWDTT client account import

AlexHost31 imports qWDTT client accounts from a local qWDTT `passwords.json`
backup. It does not connect to the qWDTT server. This is intentional:
qWDTT's current `GET /admin/passwords` handler performs expired-client cleanup
and saves the source database while serving the request, so it is not a
read-only export endpoint and must not be used by a migration tool.

## Preparing the source file

On the qWDTT server, make a secure copy of the `passwords.json` file from the
configured qWDTT `config-dir` (default: `/etc/qwdtt/passwords.json`). Use a
consistent backup/copy procedure appropriate for that server. Do not edit the
source database and do not stop or restart the running service for this import.

The original database file contains both:
- `passwords`: client access entries used by this importer;
- `devices`: device records that can include WireGuard private keys.

In the browser wizard, select the original file locally. The browser extracts
and sends only the `passwords` object and an allowlist of client fields. The
`devices` object and its private keys are never sent to AlexHost31. The API
also rejects a request containing an unexpected `devices` field. The
passwords map is limited to 8 MiB and 10,000 client records.

## Imported data and credential handling

The qWDTT password-map key is the legacy client access password. It is used
only in memory as input to a server-side keyed HMAC fingerprint. The raw value
is never returned in the preview, written to the AlexHost31 database, included
in audit data, or used as an AlexHost31 account password.

The importer maps the qWDTT label, expiry, active/deactivated state, device
limit, bound device IDs, traffic counters, VK hash, and port configuration.
A zero expiry means unlimited. A legacy device limit of zero is normalized to
one, matching qWDTT semantics. Limits up to the AlexHost31 maximum of 50
devices are supported; larger source limits are held out of the import rather
than silently reduced. Expired or deactivated clients are imported as
inactive/expired.

The qWDTT VK hash and ports are retained only as migration metadata for future
manual review; they are not applied to a live VPN server. Online-device state,
live sessions, WireGuard private keys, diagnostic tokens, raw/direct routing
ports, and device private keys are not transferred. Every imported user must
set a new AlexHost31 password and re-enroll devices to receive new VPN
configuration.

qWDTT does not expose a compatible central-account traffic quota in this
backup, so the importer does not invent one. It also does not provide
AlexHost31 wallet balance or payment history, so neither is fabricated or
imported.

## Administrator wizard

Open `/admin/import/qwdtt` on the AlexHost31 administrator panel and sign in
with an AlexHost31 administrator account. Select qWDTT, enter the HTTPS source
server URL (used only to create a unique source namespace), and choose the
local `passwords.json` file.

The preview fingerprints source client keys using the configured
`ALEXHOST31_WDTT_IMPORT_FINGERPRINT_KEY` (at least 32 random bytes, base64
encoded in server configuration). qWDTT uses a distinct source namespace
(`qwdtt+https://...`) so its fingerprints cannot collide with WDTT imports
from the same host.

A keyed snapshot token binds the preview to the exact sanitized `passwords`
object. The commit re-parses the selected file and rejects it if any source
record or metadata changed after preview. Only selected, eligible records can
be committed.

The commit creates disabled AlexHost31 accounts, subscriptions, source mapping
rows, password-setup tokens, and audit events in one PostgreSQL transaction.
Batch idempotency, source namespace locking, and unique source fingerprints
prevent accidental repeat imports. Auto-renewal is disabled. The existing
AlexHost31 tariff policy (five included devices and 20 RUB/month per
additional device) remains unchanged; the selected plan must support each
imported device limit.

The database records source version `qwdtt-passwords-json`. This is the
backup schema identifier, not a claim about a particular qWDTT release number.
qWDTT uses the client password itself as the key in its `passwords` map; if a
source client password is rotated, its HMAC fingerprint changes and the new
backup record will require manual duplicate review.

## Safety and limitations

- No qWDTT HTTP endpoint is called. The old server, client database, and
  WireGuard peers are not modified by the import.
- The original file is read locally by the browser. Only the sanitized
  `passwords` object is sent to the authenticated AlexHost31 administrator
  API; the `devices` map and private keys are excluded.
- The source password is used only for a keyed fingerprint and is never
  persisted. Imported users set new AlexHost31 passwords using one-time setup
  tokens.
- Regional VPN peer provisioning is deliberately not part of this account
  import. It requires a separate, verified provisioning path.
- The qWDTT backup does not include AlexHost31 wallet balance or payment
  history, so those records are not created.
