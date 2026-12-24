# qWDTT client-profile import

AlexHost31 Android accepts qWDTT single-profile connection data from the
qWDTT client repository (qwdtt://config links, one-profile JSON/.qwdtt files,
and Base64-encoded JSON used by QR exports).

Supported profile fields:
- peer (host or host:DTLS-port)
- password or pass
- hashes or vkHashes
- workers or workersPerHash
- port or listenPort
- name
- optional dtls_port/dtlsPort/server_port/serverPort and wg_port/wgPort

qWDTT profiles do not normally carry the inner WireGuard port. AlexHost31 uses
the WDTT-compatible default 56001 unless an explicit WG port is present. The
default DTLS port is 56000 and the default local port is 9000.

Import is routed through the existing WDTT profile validation and overwrite
confirmation flow. It does not connect to a server, deploy software, alter
server-side credentials, or provision a VPN peer merely by parsing a file.
The imported connection password remains a connection credential and is
stored using the app's existing secure settings path.

A JSON subscription containing multiple profiles is deliberately rejected
with a clear message rather than silently importing only its first profile.
Batch subscription-folder import is a separate follow-up because AlexHost31
currently exposes three managed tunnel profile slots.

qWDTT-only diagnostic key, raw/direct routing extensions, and client UI
metadata are not copied because AlexHost31 does not have a verified equivalent
for those fields.
