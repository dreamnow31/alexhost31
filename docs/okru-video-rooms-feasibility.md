# OK.ru video rooms feasibility

**Status: research only; no implementation or use of private OK infrastructure is approved by this note.**

## Executive conclusion

AlexHost31 can build audio/video rooms with administrator-managed membership using its own WebRTC signaling and media infrastructure. It should **not** depend on OK.ru's internal calling endpoints or present the room feature as an OK catalog mini-app without written platform approval.

The intended product shape—live audio/video rooms with an administrator adding participants—falls directly within the platform rules' prohibited categories for apps functioning as video chats or messengers (rule 2.16). The same rules also restrict links/redirects outside OK (rule 5.1). Therefore, embedding the complete room experience as an OK mini-app is a high-risk / currently unsupported route.

## What public OK documentation supports

- OK provides OAuth as a platform option for applications that need authorization using an OK profile. The developer setup guide documents the OAuth platform and redirect URI configuration, including Android's `okauth://ok{APP_ID}` callback format: [Create an application](https://apiok.ru/dev/app/create).
- The documented application permissions include `VALUABLE_ACCESS`, `LONG_ACCESS_TOKEN`, `VIDEO_CONTENT`, and others. The permissions page says to request access by emailing OK support with the app ID, requested permissions, and use case; this is not evidence of access to calling/signaling infrastructure: [Application permissions](https://apiok.ru/ext/oauth/permissions).
- OK's Bot API documentation describes group-message webhooks and replies, which may be useful for notifications or support workflows, but it does not document a public API for creating WebRTC calls or controlling room membership: [OK services verification / Bot API](https://new.apiok.ru/en/dev/verification).

## Platform constraints that block an OK-hosted room app

The official [OK platform rules (English PDF)](https://apiok.ru/res/files/apps/OK_platform_rules_EN.pdf) state:
- Rule 2.16: apps functioning as video chats or messengers are not accepted.
- Rule 5.1: apps containing links or redirects outside OK are not accepted, subject to limited exceptions/approval.
- Rule 2.19 separately restricts audio-player apps to authorized OK users and audio already added to their personal OK pages; that is not a general-purpose calling API.

These are product-review constraints, not merely technical limitations. Do not build an OK mini-app wrapper for AlexHost31 rooms unless OK gives explicit written approval for this exact use case and confirms the applicable external-link rules.

## Calling protocol and CSQTT findings

- WebRTC itself is suitable for the feature: it provides encrypted real-time media, while the application must supply signaling, identity, room membership, and connection setup. See [MDN: Signaling and video calling](https://developer.mozilla.org/en-US/docs/Web/API/WebRTC_API/Signaling_and_video_calling).
- A community-maintained reverse-engineered document describes OK's internal `videowebrtc.okcdn.ru` signaling endpoint and TURN credentials. It is not official API documentation or a stable integration contract: [unofficial protocol notes](https://github.com/pr0bel1230/max-api-docs/blob/main/protocol/calls.md). Do not ship against these private endpoints, scrape credentials, or impersonate official clients.
- The referenced [CSQTT repository](https://github.com/amurcanov/csqtt) describes a TURN/RTP tunnel implementation, but its README explicitly states a PolyForm Noncommercial License 1.0.0 and prohibits commercial use. AlexHost31 must not copy, bundle, or derive a commercial product from that code without a separate license from the rights holder. A protocol/architecture review is distinct from permission to reuse its implementation.

## Recommended AlexHost31 architecture

1. **Keep rooms native to AlexHost31.** Use the existing AlexHost31 account/session as the application identity. If OK login is desired, use only the documented OAuth flow and request the minimum permissions that OK explicitly approves.
2. **Own the room control plane.** Add room records, administrator/owner roles, invitation or allow-list membership, admission/removal, moderation, audit events, and short-lived room join tokens to the AlexHost31 backend.
3. **Use standards-based media infrastructure.** Use WebRTC with an independently operated signaling service and TURN relay; for multi-party rooms, evaluate an SFU (for example, a self-hosted WebRTC SFU) rather than mesh connections. Do not rely on OK's private call endpoints or TURN credentials.
4. **Separate notifications from media.** If useful and approved, use the public OK Bot API for group notifications only. Do not send room media through OK messaging APIs.
5. **Gate any OK distribution.** Before publishing any OK-hosted entry point, obtain written confirmation from OK that the described audio/video room functionality and any external navigation are permitted.

## Decision

**Proceed:** design and implement AlexHost31-owned rooms, administrator-managed membership, WebRTC signaling, TURN/SFU, and optional documented OAuth identity.

**Do not proceed without written OK approval:** an OK mini-app that itself functions as a video chat/messenger, external redirects from an OK mini-app, or use of undocumented OK calling endpoints.

**Do not reuse without a separate commercial license:** source code from the referenced CSQTT repository.
