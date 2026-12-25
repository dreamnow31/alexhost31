# OK.ru and DION conference integration assessment

Status: public documentation and source review only. No live OK.ru or DION API calls were made; no credentials were used; no production service or VPN server was changed.

## Executive decision

- **OK.ru as a supported call-room provider: no-go for now.** The public OK API documents messaging and a `CALL` message attachment, but explicitly says creation of that attachment through Bot API is unsupported. The reviewed public API documentation does not provide a supported endpoint for creating/joining audio/video rooms, managing call participants, or issuing TURN/ICE credentials.
- **DION for ordinary audio/video rooms: feasible through the official IAPI.** It supports room creation, moderators, expiring guest invitations, registered-user allowlists, waiting rooms, room settings and session reporting.
- **DION as a VPN transport hidden inside a call: not approved by the public API contract.** The official IAPI is a conference-management API, not a supported arbitrary-data tunnel or TURN-proxy API. Do not treat a conference link or TURN allocation as permission to tunnel AlexHost31 VPN traffic through DION.

## OK.ru findings

The official Graph/Bot API supports sending messages and describes a `CALL` attachment as metadata about an audio/video call. Its documentation explicitly says that creating this attachment through Bot API is not supported. The reviewed public API material does not document a public call-room creation or media-participant API.

There is, however, a useful **chat control-plane API**: `POST graph.user.messages` documents the `add_members` and `remove_member` operations for an OK chat. AlexHost31 could optionally use an OK group chat to manage membership or distribute DION invite links. That would make OK.ru a messaging/invitation channel only; DION would still host the actual audio/video conference.

The current OK developer guidance also marks the old app-registration instructions as outdated and directs new games/mini-apps to VK Mini Apps. In addition, the OK platform rules state that apps published on the OK platform must not function as video chats or messengers. That restriction applies to apps published within OK; it is separate from the API limitation for an independently distributed AlexHost31 app.

**Conclusion:** do not build a new OK.ru call transport around undocumented/private WebRTC signaling endpoints. Such an integration would be fragile, unsupported by the documented API, and exposed to platform changes or access restrictions.

## DION official IAPI findings

Official documentation: https://faq.dion.vc/ru/deployment-settings/api

Base endpoint: `https://api-integration.dion.vc/v1/`

### Authentication and limits

- HTTPS with mutual TLS (mTLS).
- Integration token in `X-Client-Access-Token`.
- Token is created by a DION organization administrator and has a configured lifetime.
- Recommended limit: 100 requests per 60 seconds and 10 concurrent requests.
- Owner, moderator and allowlist email addresses must belong to DION accounts; those users must have logged in to DION at least once.
- The room owner is automatically a moderator.

The DION client certificate and integration token must remain on the AlexHost31 backend. They must never be embedded in Android/Windows clients, browser code, logs or ordinary API responses.

### Supported room and participant operations

| Operation | Official IAPI capability |
|---|---|
| Create room | `POST /events` |
| Read room | `GET /events/{event_id}` |
| Update room settings | `PUT /events/{event_id}` |
| Delete room | `DELETE /events/{event_id}` |
| Create individual guest invite | `POST /invites` |
| Read invite by hash | `GET /invites/{hash}` |
| Revoke invite | `DELETE /invites/{hash}` |
| Read room allowlist | `GET /events/{event_id}/whitelist` |
| Add registered DION users | `POST /events/{event_id}/whitelist` |
| Remove registered DION user | `DELETE /events/{event_id}/whitelist/{user_id}` |
| Read room/user session history | Event/session reporting endpoints |

An individual invite includes the room ID, a participant display name and an explicit `valid_before` timestamp. It can optionally include an AlexHost31 UUID in `intermediate_id`, allowing the backend to map the DION invitation to an AlexHost31 account. The invite link is a bearer credential and must be treated as a secret; store its hash/metadata, avoid logging the full link, and support revocation.

For registered DION users, the allowlist API supports adding and removing users. DION requires their email addresses to belong to existing DION accounts whose users have logged in at least once. For external guests without DION accounts, use the individual invite flow and validate its exact behavior in a DION test organization.

### Room security and media placement

Room creation accepts settings including:

- `guest_access` — enables guest entry for users with the room link or dial-in details;
- `waiting_room` — sends joining users to a waiting room for moderator approval;
- `access_only_with_moderators` — prevents the room from starting/continuing without the owner or a moderator;
- `access_code_for_guests` / `access_code_for_all` — require an access code from guests or all participants;
- `is_on_cloud` — selects DION cloud media servers when true. Setting it false requires the organization's hybrid DION deployment to be configured; it is not a generic way to send media through an arbitrary AlexHost31 server.

For persistent managed rooms that need waiting-room or access-code settings, do not use `is_temporary=true`: DION documents temporary links as quick links that do not support the additional room settings. Use a regular room (`is_temporary=false` or the documented default).

The DION moderator interface supports room security, participant management, waiting-room admission, moderator assignment and participant removal. The reviewed IAPI documents allowlist changes, but do not establish a supported API call to kick a participant from an already active session. If AlexHost31's admin panel must perform live kicks, confirm that capability with DION; otherwise use the DION moderator interface for active-session moderation. Do not reproduce undocumented signaling or moderation calls.

## What the CSQTT repository demonstrates — and what it does not

Repository reviewed: https://github.com/SanityProtocol/csqtt

The repository demonstrates a conference-based tunnel concept and contains DION account/server code. Its DION implementation uses web-client/session endpoints and measured browser behavior, rather than the documented `api-integration.dion.vc/v1` IAPI contract. That source is useful as a research reference for understanding the concept, but it is not evidence that DION officially supports arbitrary VPN tunneling through conference media.

The repository identifies a **PolyForm Noncommercial 1.0.0** license; its published notices state that commercial use requires a separate written license from the author. Do not copy, adapt or bundle CSQTT implementation code into AlexHost31 unless the license has been reviewed and the required permission has been obtained. A clean implementation against DION's official IAPI is the preferred path for ordinary conference rooms.

## Proposed AlexHost31 architecture for ordinary rooms

1. Add a backend-only DION provider adapter in or alongside the existing `accountapi` service. Reuse its admin authorization, CSRF protection and server-rendered admin UI patterns. Keep the mTLS certificate and IAPI token in deployment secret storage.
2. Add an AlexHost31 room record containing the internal room ID, DION event ID/slug, owner, security settings, creation status and timestamps.
3. Expose authenticated AlexHost31 endpoints for room creation, room details, invite creation/revocation, registered-member allowlist management and session reporting.
4. Enforce AlexHost31 RBAC: only authorized room admins can create/delete rooms, invite users, add/remove allowlist members or change security settings.
5. For registered DION members, use the DION allowlist API. For external guests, issue individual expiring invite links and store the DION invite hash plus AlexHost31 user mapping.
6. Optional: use the OK Graph API only as a control/notification channel (group-chat membership and DION-link delivery); keep DION room access and invite revocation authoritative.
6. Return only the room link or individual invite to the authorized client. Do not return DION integration credentials or mTLS material.
7. Apply a server-side rate limiter below DION's published limits and use idempotency/reconciliation for create/invite/delete operations.
8. Keep an audit trail of room and invite metadata without recording bearer invite URLs, access tokens or certificate material.
9. Open the DION link through the supported Android/Windows browser or application handoff. Validate the real mobile/desktop join experience before promising an embedded call UI.

## Alternative if DION access is unavailable

If AlexHost31 needs to own the media plane rather than use a DION organization, evaluate a standard self-hosted WebRTC SFU (for example, LiveKit, Janus, mediasoup or a Pion-based service). AlexHost31 would then own signaling, room/member authorization, moderator roles and media routing. This is a legitimate conference architecture, but it requires a separate design for TURN reachability, SFU capacity, TLS, abuse controls, recording/retention policy, observability and multi-region scaling. It should not be implemented as a covert VPN tunnel inside a call.

## Required sandbox validation before implementation is enabled

- Obtain a DION test organization, mTLS client certificate and integration token from DION's administrator.
- Confirm an owner account and at least one moderator account are registered and have logged in once.
- Create a room with the intended guest/waiting-room/moderator settings.
- Test one registered-user allowlist add/remove cycle.
- Test individual guest invitation creation, expiry, joining without DION login and revocation.
- Confirm whether an individual invite works when general `guest_access` is disabled; do not assume this from the API description alone.
- Verify room deletion, session reporting, rate limits and error handling.
- Confirm with DION that the intended AlexHost31 use case and media routing are permitted.

## Explicit non-goals

- No reverse-engineered OK.ru or DION web-client signaling integration.
- No VPN-over-conference/WebRTC DataChannel tunnel.
- No reuse of CSQTT source code or binaries.
- No live API calls, account credentials, room creation, server deployment or production configuration changes.
- No release or merge to `main`.

## References

- OK Graph API message attachments: https://apiok.ru/en/dev/graph_api/methods/graph.user/graph.user.messages/post
- OK app registration guidance and current VK Mini Apps direction: https://new.apiok.ru/apps/rules
- OK platform rules: https://apiok.ru/res/files/apps/OK_platform_rules_EN.pdf
- DION Integration API: https://faq.dion.vc/ru/deployment-settings/api
- DION room functionality and moderator controls: https://faq.dion.vc/ru/users/functionality_in_the_room
- CSQTT source repository and license: https://github.com/SanityProtocol/csqtt
- PolyForm Noncommercial license reference: https://polyformproject.org/licenses/noncommercial/1.0.0
