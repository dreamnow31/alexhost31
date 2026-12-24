# iOS upstream profile and transport contract notes

## Purpose and evidence

This note records the externally visible profile fields and transport distinctions in the upstream iOS client. It is an interoperability reference for future AlexHost31 adapters; it is **not** a server-adapter implementation, a claim of Android/Windows compatibility, or authorization to enable a transport.

Reviewed upstream sources at pinned commit `5ece87a39c485f336cbf3e7e64c980b69f265d4a` (committed 2026-12-24; inspected 2026-12-25):
- `anton48/vk-turn-proxy-ios/docs/setup.md`: https://github.com/anton48/vk-turn-proxy-ios/blob/5ece87a39c485f336cbf3e7e64c980b69f265d4a/docs/setup.md
- `VKTurnProxy/VKTurnProxy/ServerProfile.swift`: https://github.com/anton48/vk-turn-proxy-ios/blob/5ece87a39c485f336cbf3e7e64c980b69f265d4a/VKTurnProxy/VKTurnProxy/ServerProfile.swift
- `VKTurnProxy/VKTurnProxy/ConfigValidation.swift`: https://github.com/anton48/vk-turn-proxy-ios/blob/5ece87a39c485f336cbf3e7e64c980b69f265d4a/VKTurnProxy/VKTurnProxy/ConfigValidation.swift
- `VKTurnProxy/VKTurnProxy/TunnelManager.swift`: https://github.com/anton48/vk-turn-proxy-ios/blob/5ece87a39c485f336cbf3e7e64c980b69f265d4a/VKTurnProxy/VKTurnProxy/TunnelManager.swift
- `VKTurnProxy/VKTurnProxy/ConnectionLinkImport.swift`: https://github.com/anton48/vk-turn-proxy-ios/blob/5ece87a39c485f336cbf3e7e64c980b69f265d4a/VKTurnProxy/VKTurnProxy/ConnectionLinkImport.swift
- `anton48/vk-turn-proxy-ios/pkg/proxy/getconf.go`: https://github.com/anton48/vk-turn-proxy-ios/blob/5ece87a39c485f336cbf3e7e64c980b69f265d4a/pkg/proxy/getconf.go
- `anton48/vk-turn-proxy-ios/pkg/proxy/wrapa.go`: https://github.com/anton48/vk-turn-proxy-ios/blob/5ece87a39c485f336cbf3e7e64c980b69f265d4a/pkg/proxy/wrapa.go

Upstream is actively developed. Pin a commit SHA and re-run compatibility tests before treating any observation here as a permanent wire contract.

## Common architecture

The iOS setup guide describes a client-to-TURN-relay path and a matching server process. The relay forwards traffic to the configured proxy server. WireGuard is present in all listed modes except csqtt; SRTP-WRAP-A uses the WDTT server's built-in WireGuard and obtains client configuration during the protocol exchange. The guide explicitly distinguishes server families and says their modes are not interchangeable.

Do not infer that a legacy WDTT account password is a per-device WireGuard profile. Do not send an iOS import link as an Android/Windows profile unless those clients implement and test the exact importer and transport contract.

## Mode-to-profile mapping observed upstream

| Mode ID | iOS profile fields / inputs | Important distinction |
| --- | --- | --- |
| `legacy` | Proxy endpoint, TURN settings, WireGuard private/public keys, optional PSK, tunnel address, DNS | Compatibility mode; guide describes poor throughput with VK relay shaping. |
| `srtp` | Same WireGuard identity and endpoint inputs; SRTP mode enabled | Uses the upstream SRTP transport and a separate WireGuard server. |
| `srtp-wrap` | SRTP/WireGuard fields plus a 64-hex-character WRAP key | WRAP key is shared transport material; this is not WRAP-A. |
| `srtp-wrap-a` | WDTT server password and per-server device ID; no user-entered WireGuard fields | Server obtains/mints WireGuard configuration through GETCONF. |
| `srtp-wrap-s` | WireGuard fields, 64-hex-character obfuscation key, client ID, and obfuscation profile | FreeTurn-compatible format; separate from WRAP-A. |
| `csqtt` | Per-client csqtt password, per-server device ID, and explicit generation selection | No WireGuard layer; v2.1.9 and v2.5 are distinct protocol generations. |

The iOS `ServerProfile` also carries common settings such as DNS, number of connections, TURN override, UDP/DTLS flags and mode booleans. Those are not automatically central account fields and must not be copied blindly into a public API.

## SRTP-WRAP-A details confirmed in upstream client code

The upstream profile documents that:
- `wrapAPassword` is the WDTT tunnel's main password.
- `deviceID` is stable for that device/server profile across reconnects; sharing it across devices can collide in the server's WireGuard peer pool.
- The server sends the WireGuard settings after connection setup; the UI therefore has no manual WireGuard section for this mode.

The upstream implementation in `pkg/proxy/getconf.go` shows the client sends the first control message on the established WRAP-A DTLS connection as:

```text
GETCONF:<local-getconf-port>|<device-id>|<password>
```

The response is either a denial/no-configuration result or a WireGuard INI payload. The inspected parser requires `PrivateKey`, `PublicKey`, and `Address`; it reads optional `DNS`, `MTU`, and `PersistentKeepalive`. The client converts the keys for its local WireGuard UAPI and deliberately ignores the INI `Endpoint` line, using its local handoff endpoint instead.

The upstream `pkg/proxy/wrapa.go` describes WRAP-A as its own RTP-framed ChaCha20-Poly1305 envelope around a plain DTLS session. Despite the UI name, it is not the SRTP-WRAP format used by the other server family. Its key is derived from the shared password using HKDF-SHA256 with fixed protocol salt/info strings. This is a wire-level contract and must be implemented from the pinned upstream source plus interoperability tests, not reconstructed from the mode name.

## Matching WDTT server reference and maintenance status

The matching archived WDTT Android/server repository was also inspected at pinned commit `7355598eae4a359d6874409f3437768f3548565b` (2026-10-20):
- Repository: https://github.com/amurcanov/proxy-turn-vk-android
- Server GETCONF handler: https://github.com/amurcanov/proxy-turn-vk-android/blob/7355598eae4a359d6874409f3437768f3548565b/app/src/main/assets/linux-server/net.go
- Client GETCONF request: https://github.com/amurcanov/proxy-turn-vk-android/blob/7355598eae4a359d6874409f3437768f3548565b/app/src/main/assets/android-client/protocol.go
- Server README: https://github.com/amurcanov/proxy-turn-vk-android/blob/7355598eae4a359d6874409f3437768f3548565b/README.md

The README explicitly says WDTT development/support has stopped, the repository is archived, and the continuation is `amurcanov/csqtt`. The pinned server handler accepts the first DTLS application message beginning with `GETCONF:`, parses local WireGuard UDP port, device ID and password, and returns the device's WireGuard INI or a `NOCONF`/`DENIED:<reason>` response. For generated passwords, the first successful device request binds that password to one device ID; a later different device ID is denied. Device WireGuard keys and tunnel IP are created server-side when that device is first seen.

This is a client bootstrap exchange, not a central provisioning API: it does not authenticate a central account session, authorize a subscription, enforce AlexHost31's device ownership, or provide a transactional create/activate/revoke API. A main owner password is a different trust level from a generated per-client password and must never be embedded in a client profile or used as an account credential. The archived status also means compatibility must be pinned and tested against this exact server build; do not assume future fixes or protocol stability.

## Security and provisioning implications

1. A WRAP-A adapter needs a device-scoped identity and a server-side operation that creates/retrieves the exact credential expected by the target WDTT-compatible server.
2. The password and returned WireGuard private key are secrets. Never put them in operation metadata, logs, URLs, process arguments, error strings, capability responses, or status responses.
3. The server-issued profile must be bound to the authenticated central account, device, region, configuration ID and monotonic configuration version. A different device must not be able to retrieve it by changing a device ID.
4. Central storage must encrypt returned profile material. Delivery must be authenticated and scoped to the same account/device. Status and diagnostics return metadata only.
5. The iOS GETCONF exchange is not itself a central provisioning API. The existing AlexHost31 regional agent's legacy account/password commands do not implement this per-device contract.
6. Do not enable a protocol merely because the regional agent advertises a mode string. Require an operator-verified adapter, exact upstream parser tests, isolated integration tests for activation and traffic, and a tested revoke path.

## Required compatibility tests before implementation can be marked verified

- Pin the upstream source commit used as the reference.
- Test exact request framing and all successful/denied/no-config response forms against the target server implementation.
- Test profile parsing, key lengths, required fields, optional defaults and malformed/oversized payload rejection.
- Prove two devices receive distinct identities and cannot retrieve each other's credentials.
- Prove reconnect idempotency for one device and rejection of conflicting identity/configuration versions.
- Prove deactivate/revoke behavior at the target server, including stale retry rejection.
- Prove secret redaction from logs, errors, traces, metrics and status endpoints.
- Run a non-production end-to-end test through the actual TURN relay and tunnel data path; a unit-level format round-trip is not sufficient.

## Current AlexHost31 status

The regional-agent operation route is a metadata dispatch shell. No production per-device adapter, secret-bearing response, encrypted profile persistence, or end-to-end provisioning/revocation implementation is installed. Keep all modes disabled until the tests above pass. This document changes no runtime behavior and does not authorize deployment or live account changes.
