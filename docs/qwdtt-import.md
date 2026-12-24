# qWDTT client account import

AlexHost31 can import qWDTT client accounts from the qWDTT read-only admin API.
The importer calls only:

- `GET /admin/passwords`
- `Authorization: Bearer <admin API token>`

It does not call qWDTT create, update, deactivate, delete, device-unbind,
WireGuard, or service-control endpoints. The source server and clients remain
unchanged.

## Source fields and credential handling

The qWDTT `password` field is the legacy client access key and is used only
in memory as the input to the server-side keyed HMAC fingerprint. The raw
value is never returned in the preview, written to the AlexHost31 database,
included in audit data, or used as an AlexHost31 account password. Imported
users receive a generated AlexHost31 username and a one-time password-setup
token; each user sets a new password.

The importer maps the qWDTT label, expiry, active/deactivated state, device
limit, bound device IDs, and traffic counters. A zero expiry means unlimited.
A legacy device limit of zero is normalized to one, matching qWDTT semantics.
Limits up to the AlexHost31 maximum of 50 devices are supported; larger
source limits are held out of the import rather than silently reduced.
Expired or deactivated clients are imported as inactive/expired. The qWDTT
VK hash and port configuration are retained only as migration metadata for
future manual review; they are not applied to a live VPN server. Online-device
count is retained as informational metadata only.

qWDTT does not expose a compatible central-account traffic quota in this API,
so the importer does not invent one. It also does not copy WireGuard private
keys, device keys, diagnostic tokens, raw/direct routing ports, or live
sessions. Every imported user must re-enroll devices and receive new VPN
configuration after the account migration has been independently reviewed.

## Administrator wizard

Open `/admin/import/qwdtt` on the AlexHost31 administrator panel, sign in with
an AlexHost31 administrator account, select qWDTT as the source, enter the
HTTPS panel URL and qWDTT admin API token, and load the preview. The token is
sent only to the server-side import API over the authenticated administrator
session; it is not placed in a URL or saved by the page.

The preview fingerprints source client keys using the configured
`ALEXHOST31_WDTT_IMPORT_FINGERPRINT_KEY` (at least 32 random bytes, base64
encoded in server configuration). qWDTT uses a distinct source namespace
(`qwdtt+https://...`) so its fingerprints cannot collide with WDTT imports
from the same host. Only selected, eligible records can be committed.

The commit re-reads qWDTT immediately before the transaction and rejects
records that changed or disappeared after preview. It creates disabled
AlexHost31 accounts, subscriptions, source mapping rows, password-setup
tokens, and audit events in one PostgreSQL transaction. Batch idempotency,
source namespace locking, and unique source fingerprints prevent accidental
repeat imports. Auto-renewal is disabled. The existing WDTT tariff policy
(five included devices and 20 RUB/month per additional device) remains
unchanged; the selected AlexHost31 plan must support each imported device
limit.

The database records source version `qwdtt-admin-api`. This is the API
compatibility identifier, not a claim about a particular qWDTT release number.

## Safety and limitations

- The source URL must use HTTPS. Redirects are restricted to the same HTTPS
  host; response size and request time are bounded.
- The admin token is sent in an Authorization header and is never logged or
  stored by the importer.
- The qWDTT API is used read-only. No client is disconnected, disabled,
  deleted, or modified on the source server.
- VPN peer provisioning and regional migration are deliberately not part of
  this account import. They require a separate, verified provisioning path.
- qWDTT does not provide AlexHost31 wallet balance or payment history, so
  neither is fabricated or imported.
