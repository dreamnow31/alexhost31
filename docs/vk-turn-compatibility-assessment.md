# VK TURN / WDTT compatibility assessment

Status: source review only; no live TURN, DTLS, WireGuard or VPN server was contacted.

## Findings

The iOS reference client documents six distinct modes: Legacy, SRTP, SRTP-WRAP,
SRTP-WRAP-A, SRTP-WRAP-S and csqtt. They are not interchangeable labels:

- SRTP is a server-side transport mode with a separate WireGuard endpoint.
- SRTP-WRAP-A is documented as the WDTT-compatible mode. WDTT embeds
  WireGuard in its server process.
- csqtt is a separate backend and does not use WireGuard.
- The other WRAP variants target different server implementations.

Reference: https://github.com/anton48/vk-turn-proxy-ios/blob/main/docs/setup.md#режимы-работы

The WDTT Android client obtains a per-device WireGuard configuration only
after its TURN allocation and DTLS session are established. Its client sends
the application-level request:

`GETCONF:<local-port>|<device-id>|<password>`

The server validates the password and, for generated credentials, checks
whether the credential is deactivated, expired, or bound to another device.
It creates or finds a device record, provisions a WireGuard key pair, adds the
peer, and returns a textual client configuration; unavailable provisioning
returns `NOCONF`, while rejected authentication returns a `DENIED:<reason>`
response.

References:
- https://github.com/amurcanov/proxy-turn-vk-android/blob/main/app/src/main/assets/android-client/protocol.go
- https://github.com/amurcanov/proxy-turn-vk-android/blob/main/app/src/main/assets/linux-server/net.go

## Integration implications

1. A REST operation endpoint is not itself a WDTT adapter. The actual
   implementation must establish the correct TURN/DTLS transport, implement
   the authenticated provisioning exchange, and manage WireGuard peers.
2. Device binding, subscription expiry, peer creation, configuration delivery,
   deactivation, and revocation must be made durable and idempotent.
3. Private keys and passwords must not be written to logs or stored as
   plaintext. The WDTT reference's JSON database contains device private keys
   and other credential material; do not copy that persistence design without
   replacing it with authenticated encryption and key management.
4. Protocol capability must remain unadvertised until an adapter passes
   repeatable end-to-end conformance tests against an isolated compatible
   server. The current production agent installs no per-device adapter and
   must continue to fail closed.
5. The iOS reference repository and WDTT Android repository identify
   GPL-3.0 licensing. Before copying or adapting implementation code, assess
   the licensing implications for AlexHost31. A clean-room implementation
   against documented wire behavior may be preferable.

## Acceptance tests before enabling any mode

- Valid account + new device: one peer and one configuration are created.
- Repeating the same operation ID: no duplicate peer or key rotation.
- Older configuration version: rejected without mutating peer state.
- Same credential on another device: rejected.
- Expired or deactivated account: no configuration delivered.
- Deactivate/revoke: peer is removed and subsequent reconnect is denied.
- Agent restart: device mapping and operation idempotency survive restart.
- Secrets are absent from HTTP errors, logs, process arguments, and plaintext
  persistent files.
- Tests cover packet exchange, DTLS handshake, TURN allocation, reconnect,
  and configuration parsing in an isolated lab.

This document records static source findings, not a claim that AlexHost31 is
currently compatible with any of these modes.

## Related provider assessment

For the current OK.ru and DION conference-room API findings, see [OK.ru and DION conference integration assessment](okru-dion-conference-integration-assessment.md).
