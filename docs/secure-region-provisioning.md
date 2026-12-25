# Secure VPN region provisioning — architecture and implementation gate

**Status: design-only Draft PR.** This document deliberately does not add a connection-config endpoint, allocate a VPN peer, issue a profile, or contact a VPN node. Those changes are blocked until the node-side agent contract and deployment trust model are implemented and tested.

## What exists today

- Draft PR #71 adds an account-scoped, read-only `GET /api/v1/account/locations` endpoint. It filters by account entitlement and active/trial subscription and returns public location metadata.
- The central `regions` table currently stores `api_base_url`; the public location response must never serialize that field.
- The account API has registered-device management. Device keys are hashed in storage; the API exposes a device ID, not the original device key.
- The Android client already has a WireGuard profile path. `WireGuardHelper.startTunnel` parses the supplied profile with the WireGuard `Config.parse` parser before building the backend configuration. The future provisioning adapter must use this validated path; it must not invent a second profile JSON format or silently translate untrusted settings.
- Android owns a single system VPN slot for this app. A true two-tunnel make-before-break handover cannot be assumed. The implementation must preserve the previous encrypted profile and provide rollback/reconnect behavior if the new tunnel cannot be started and verified.
- No documented, authenticated region-agent provisioning protocol or central allocation bridge was identified in the current account-location implementation.

## Repository integration findings

The existing region and account-move schema is a central registry/journal only. `regions.api_base_url` is stored centrally, but the public location DTO intentionally omits it. The current schema does not define a region-agent identity, certificate registry, agent heartbeat, peer allocation, or per-device region allocation record.

The existing VPN daemon is not an HTTP provisioning service:
- Its normal client transport is DTLS, followed by the custom `GETCONF:` exchange.
- The daemon resolves a client identity from its wrapped transport credentials, checks its active/expired state, and then processes the client connection.
- A WireGuard peer is applied locally through the daemon's WireGuard IPC adapter (`upsertPeerInWG`) after a valid client connection has been established. Peer removal is also a local daemon operation.
- The installer documentation describes SSH as an operator-only channel for installation, administration, updates and diagnostics; ordinary VPN clients do not use SSH.

Consequently, a central coordinator cannot safely provision a peer by calling an existing public node API: no such node provisioning API was found in the inspected server code. Nor should the coordinator edit the node's `passwords.json` or invoke raw `wg` commands remotely; that would bypass the daemon's access lifecycle, persistence and concurrency rules.

**Implementation prerequisite:** add a narrowly scoped node-local provisioning interface owned by the VPN daemon (or a tightly coupled local agent that calls an explicit daemon API). It must serialize changes with the daemon's existing database and WireGuard peer lifecycle, persist operation IDs for idempotency, and never expose the daemon's main password or general administrator functions. Only after that interface is specified and tested should the central coordinator call it over the authenticated private service channel.

**Current implementation milestone:** Draft branches now start a separate local Unix socket at `/run/wdtt/provisioning.sock` for the canonical installation. It reuses the daemon's safe socket-path helper, mode 0600, restricted parent directory and Linux peer-credential check. The endpoint supports read-only status, durable address/key reservation (`prepare`) and safe release of an unused pending reservation (`abort`). A reservation stores the private key only in the protected daemon database and does not create an active password/access record or apply a WireGuard peer. `commit` remains disabled until one-time profile-grant delivery, checked peer verification and restart compensation are implemented. This is not yet a peer-provisioning capability.

## Security boundary

The mobile app must communicate only with the central HTTPS account API. It must never receive:
- a region agent URL or management port;
- an agent credential, mTLS private key, shared management password, or server administrator token;
- a reusable node-management capability;
- another account's peer reference or allocation metadata.

The central backend is the policy enforcement point. A VPN region agent is a narrowly scoped executor, not a second account authority. It must not accept commands based only on a location ID, account ID, or caller-supplied device ID.

## Proposed control-plane topology

```text
Android app
  | HTTPS + account bearer session + registered device ID
  v
Central account API / provisioning coordinator
  | mutually authenticated, private service channel
  v
Region agent (one identity per region)
  |
  v
Local VPN daemon / peer allocator
```

The service-to-agent channel should use mutual TLS with independently issued, region-scoped certificates and server-side identity authorization. If the deployment environment cannot provide mTLS, stop and document an equivalent authenticated channel before implementation; do not fall back to a shared static secret embedded in the APK or copied to every region.

## Proposed provisioning lifecycle

1. **Authorize** — validate the account session, account status, active subscription, entitlement for the target region, registered/non-revoked device, and device limit. Re-check these conditions at the point of allocation, not only when the location list was fetched.
2. **Create operation** — require a client-generated idempotency key. Persist an operation record with a unique account-scoped key and immutable target region/device binding. Replays return the same operation/result and must not allocate another peer.
3. **Reserve** — coordinator sends a narrowly scoped `reserve` command to the selected region agent over the authenticated service channel. The command carries an opaque operation ID and the minimum account/device binding needed by that region. The agent independently validates the command schema, region audience, expiry and replay state.
4. **Prepare** — agent reserves capacity and creates or identifies a pending peer without revoking the source region. The agent returns an opaque allocation reference and a one-time profile delivery result to the coordinator. Do not put profile material in ordinary logs or operation diagnostics.
5. **Deliver** — central API returns the profile only to the authenticated, registered device that requested the operation. Response must be `Cache-Control: no-store`, non-cacheable, bounded in size, and protected against cross-account/device access. Grants must be short-lived, audience-bound, operation-bound and single-use.
6. **Validate and start** — Android stores the candidate profile in protected app storage, validates it through the existing WireGuard parser, and attempts the normal tunnel start path. Keep the prior encrypted profile available for rollback. Do not overwrite the prior profile merely because a reservation or download succeeded.
7. **Verify and commit** — after the client reports successful tunnel establishment, coordinator confirms the operation and asks the target agent to commit. Only after target commit succeeds may the source allocation be retired. A client success callback alone is not sufficient proof that the server-side allocation committed.
8. **Compensate** — on expiry, parse failure, startup failure, timeout, or uncertain response, use the same operation ID to query/retry status or release the pending target allocation. Never revoke the source as part of compensation. Recovery must be safe after coordinator or agent restart.

The agent protocol should expose explicit, idempotent operations equivalent to `reserve`, `status`, `commit`, and `release`. Exact HTTP paths and wire payloads are intentionally left undefined until the existing daemon's peer-management capabilities and the agent's deployment identity are reviewed.

## Required invariants

- One idempotency key maps to one operation and at most one target allocation.
- An operation is bound to one account, one target region and one registered device; those bindings cannot be changed by retrying the key.
- A grant cannot be replayed, transferred to another device, used in another region, or used after expiry.
- Every state transition is persisted before an external side effect is treated as complete. Ambiguous network outcomes are resolved by querying the same operation ID, not by creating a new allocation.
- Source access remains valid until target allocation is committed and client handover has been verified.
- A target-side failure never disables or deletes the source profile.
- Region-agent credentials and private node addresses never leave the backend trust boundary.
- Public location metadata is not evidence that a region has capacity at the moment of allocation; capacity is rechecked by the agent.
- Logs contain operation IDs, state transitions and stable error codes only. They must not contain bearer tokens, device keys, private keys, complete WireGuard profiles, one-time grants or raw agent credentials.

## Suggested persistent operation state

Use a durable state machine with explicit terminal and recovery states, for example:

`requested -> authorized -> reserving -> reserved -> profile_issued -> client_started -> committing -> completed`

Compensation states:

`releasing -> released`, or `needs_reconciliation` when an external result is uncertain.

Do not reuse the existing account-migration journal as a peer-allocation journal without a schema review. Account migration and per-device VPN allocation have different ownership, retry and compensation semantics.

## Android handover requirements

- Bind the request to the registered device ID already stored by the account client; never send the device's raw local secret as a display identifier.
- Persist the old profile until the new profile passes parser validation and the new tunnel reaches a confirmed usable state.
- Since Android exposes one active VPN slot to this app, design and test a controlled switch with rollback/reconnect rather than promising simultaneous old/new tunnels.
- On API outage, expired grant, malformed profile, rejected device, or failed tunnel start, retain the previous profile and show a recoverable error.
- Do not silently switch the user's active location because the catalog order or load value changed.
- Do not make provisioning automatic on app launch; it must follow an explicit user location selection.

## Security and reliability test gate

Backend tests must cover:
- missing/expired/revoked account session;
- inactive account or subscription, missing entitlement, revoked/unregistered device;
- account/device/region binding mismatch;
- concurrent requests with the same idempotency key and concurrent requests with different keys;
- expired, replayed, wrong-audience and wrong-device grants;
- region-agent certificate rejection, wrong-region identity and certificate rotation;
- timeout after agent reservation but before coordinator receives the response;
- coordinator restart at every non-terminal state;
- commit timeout, duplicate commit and duplicate release;
- source allocation remains active until target commit;
- response headers and serialization never expose `api_base_url`, peer keys or agent credentials.

Android tests must cover:
- malformed and unsupported WireGuard profiles;
- failed tunnel start leaves the old encrypted profile intact;
- failed/expired grant does not change the active profile;
- rollback/reconnect after a failed switch;
- API unavailability does not interrupt an already-running tunnel;
- no automatic location switch based on stale catalog data.

End-to-end tests must run against at least two isolated, non-production regions with disposable accounts and test certificates. Do not test this by pointing a development build at production VPN nodes.

## Dependencies and non-goals

- This work depends on the read-only location catalog in Draft PR #71. This PR is intentionally stacked on that branch and must be reviewed together with its base.
- This document does not implement a production agent, mTLS certificate issuance, peer allocation, profile delivery, account migration, or a release artifact.
- The separate WDTT-Plus/TARVIS client migration remains a follow-up workstream. It must reuse the same authorization and safe-handover principles, but requires its own compatibility and rollback plan.
