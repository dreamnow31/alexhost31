# AlexHost31 Android completion roadmap

This roadmap tracks the remaining Android work. It is intentionally split into independently testable stages; a checklist item is not considered complete until implementation, automated tests, and device-level validation appropriate to the feature are recorded.

## Highest-priority execution policy — autonomous, task-by-task

The user has explicitly authorized full Android development and the normal delivery actions required to finish it, including merging completed PRs to `main`, publishing APKs/releases, production deployments, and changes to live servers. This is standing authorization for the AlexHost31 project; do not pause between ordinary tasks to ask for a `+` or routine confirmation.

- Execute Android work sequentially by task and stage. As soon as one task is implemented, start its relevant tests/CI and immediately move to the next independent task.
- Never stop development merely because CI, a build, an artifact, or a runner is queued, pending, or running. Keep doing independent work while it runs; poll until completion, inspect results, fix failures, and rerun affected checks.
- After every completed task, repeat this cycle automatically: validate, update/create the Draft PR and documentation, check compatibility with related PRs, and continue to the next task.
- Keep related work in reviewable branches and Draft PRs while implementation is in progress. Promote, merge, publish, or deploy only after the relevant integrated checks and release gates pass.
- For production/server changes, verify the exact target, backup/rollback path, health checks, and post-deployment behavior. If credentials, infrastructure access, or a required external approval are unavailable, continue all other work and record the precise blocker rather than claiming completion.
- Preserve existing account credentials, subscriptions, payment history, user settings, and VPN profiles unless the requested feature explicitly requires a tested migration.
- Do not claim server-backed features are operational until the central API and regional adapter are verified end to end. Do not claim physical-device acceptance without device evidence.


## Implementation status — 2026-12-25

The following work is present in Draft branches and must be validated against each branch's latest head before any stage is marked complete:

- Authentication/session: PR #178 adds Android Keystore instrumentation coverage; PR #198 hardens cancellation-safe logout cleanup; PR #202 handles invalidated Keystore aliases; PR #212 guards initial/manual cabinet refreshes and account mutations (device revocation, auto-renew, prepaid activation/cancellation, tariff purchase, payment checkout) against stale session responses and delayed errors, including 401s. It also prevents the location-only refresh from overlapping initial dashboard loading and scopes shared busy-state release to the originating session, so an old request cannot unlock a newer account's controls. Keep process-death, reboot, token-expiry, offline and full UI-state verification open until explicitly covered by passing tests.
- Cabinet presentation: PR #175 contains the personal-cabinet visual refresh, launcher icon, Anime Aero/standard palette selection, visible palette names, and preservation of the current theme when importing older settings backups. PRs #209–#211 add loading/empty states, an error banner, and branded splash/Quick Settings presentation; PR #207 tightens adaptive-icon safe zones. PR #222 builds a clearly labeled `.preview` debug APK with `REMOTE_ACTION_PREVIEW=true`; the preview build blocks remote action catalog/form execution and VK continuation/recovery flows, while core account/VPN integration remains available for testing. A 7-day `alexhost31-android-debug-preview` artifact is uploaded and is visible to readers of this public repository; it is not a production release. The two earlier public debug APK artifacts were deleted. PR #222 also adds a tag-triggered signed APK/AAB release workflow that requires repository signing secrets; it has not been triggered. The cabinet branch also contains account device and location presentation, authenticated device list/register/revoke calls, and location-catalog loading. Account API contract tests cover these routes; end-to-end regional provisioning is not implied.
- VPN lifecycle: PR #177 implements unexpected-disconnect fallback policy with explicit manual-disconnect exclusions; PR #201 protects existing profile choice during app updates; PR #213 restores the persisted preferred profile once per launcher process and stores manual-disconnect suppression durably. An explicit stop blocks launcher, boot, and background auto-restoration across process restarts, reboots, and app updates until the user explicitly connects again. PR #214 was closed as a superseded duplicate after its manual-stop handling was replaced by the current preferred-profile auto-start gate. The fallback audit confirms that only an already-running secondary profile failing due to network recovery, wake recovery, critical error, or lost VPN interface falls back to VPN1. Manual/shortcut stop, VPN-slot transfer/revocation, slot unavailability, trusted Wi-Fi, access expiry, CAPTCHA cancellation, and restore-preparation failure are intentionally excluded. `ServiceDestroyed` is currently only an `onDestroy` cleanup reason; do not start a replacement tunnel from teardown without a separately designed lifecycle-safe recovery path. Keep permission, reboot, process-recreation and device-level service checks open until verified.
- Locations/provisioning backend: PR #180 adds the authenticated locations endpoint. PRs #194–#197 build the staged reservation, private mTLS routing and startup integrity checks; PR #203 adds a read-back inspection primitive. These are Draft-only building blocks: profile grant, verified commit, compensation and production region activation remain disabled.
- Do not duplicate the already-present account device API/UI or the first-launch VPN1 policy. Prefer missing tests, failure-state coverage and safe UI polish while backend-dependent transfer remains gated.

## Existing work to review, not duplicate

- Draft PR #148: encrypted account-session persistence and moving storage operations off the Compose main thread.
- Draft PR #175: personal-cabinet visual refresh and launcher icon; stacked on #148.
- Draft PR #23: partial dark visual theme; it does not constitute a complete redesign of every screen.
- Draft PR #35: WDTT account/subscription import only; it does not migrate WireGuard private keys, payment history, or provision VPN profiles.
- Draft PR #171: QWDTТ access-management specification only; it is not an implemented issuer or adapter.

## Stage 1 — Authentication and account cabinet

- [ ] Reconcile and validate PRs #148 and #175 against their latest base/head commits.
- [ ] Verify encrypted session restore after process death, force-stop, device reboot, token expiry, HTTP 401, and offline startup.
- [ ] Verify logout clears the durable session and does not leave stale account UI.
- [ ] Verify cabinet balance, plan, subscription status/expiry, traffic, ping, device count, payment history, and location status against API responses.
- [ ] Add/complete UI and integration tests for loading, empty, expired, offline, and error states, including billing-history labels, status normalization, and signed currency amounts.
- [ ] Confirm payment and renewal flows do not show success before server confirmation.

## Stage 2 — VPN profile lifecycle

- [ ] Verify VPN1 is the default on first launch; on later launcher launches, reconnect the persisted preferred profile (VPN1 unless the user selected another profile).
- [ ] Verify the user's explicitly selected profile remains preferred even while VPN1 is used as a temporary fallback.
- [ ] If an already-running secondary profile fails unexpectedly for a covered transport/tunnel failure reason, fall back to VPN1.
- [ ] Preserve an explicit user disconnect across process restarts, reboot, and app updates; only an explicit manual connect clears suppression and re-enables preferred-profile restoration.
- [ ] Verify exclusions for Android VPN-slot transfer/revocation, unavailable VPN permission, trusted Wi-Fi, access expiry, and failures before a tunnel was running.
- [ ] Test permission revocation, network changes, process recreation, reboot, battery restrictions, and Android background limits.
- [ ] Add deterministic unit tests for profile-selection state transitions and instrumentation tests for VPN permission/service lifecycle.

## Stage 3 — Locations and devices

- [ ] Load locations and server availability from the central API; no manual server IP entry.
- [ ] Display location, availability/load, selected server, and actual tunnel state distinctly.
- [ ] Verify device list, device limits, and device removal are account-scoped and server-confirmed.
- [ ] Implement account location transfer only with prepare/provision/verify/commit semantics; keep old access until new access is confirmed.
- [ ] Preserve account identity, tariff, subscription, balance, payment history, and device policy through transfer.
- [ ] Add API contract, failure/rollback, and UI tests.

## Stage 4 — WDTT/TARVIS backup import

- [ ] Support selecting a backup through Android's document picker. PR #170 implements encrypted TARVIS `.wdtt` document selection and local preview with strict UTF-8/JSON/type validation and memory-only password handling; it does not provision accounts or modify the source file. PR #176 is the execution roadmap plus encrypted transfer-envelope hardening (AES-GCM authenticated metadata v2 with v1 read compatibility) and billing-history presentation tests; it is not the TARVIS parser.
- [ ] Enter archive password only in a protected local UI; never send it to logs or chat.
- [ ] Parse and validate the archive without modifying the source file; keep archive credentials and plaintext payloads out of persistent storage, logs, and analytics.
- [ ] Preview records and show duplicates, expiry, status, and unsupported fields before commit. PR #170 currently covers the local preview boundary.
- [ ] Add a separately authenticated, idempotent staging/commit API for selected TARVIS records and show per-record success/failure; keep actual account provisioning disabled until regional-agent verification and rollback are implemented.
- [ ] Keep the separate WDTT account-import flow aligned: PR #228 contains the Android API wizard, per-record override UI and secure one-time-token recovery, including a manual retry with the same idempotency key after re-entering the source password; per-record editing requires the matching server contract in Draft PR #230.
- [ ] Never claim that private WireGuard keys, wallet balance, payment history, or live VPN access were migrated unless each is actually supported and verified.
- [ ] Test malformed, oversized, encrypted, wrong-password, duplicate, partial-failure, and retry cases.

## Stage 5 — QWDTТ and VK hash integration (VK Teams excluded)

- [ ] Consume only verified central-API contracts for QWDTТ access and managed VK hash/TURN inventory.
- [ ] Let users inspect and replace only eligible working options assigned to their own access.
- [ ] Validate a replacement before switching; retain rollback to the last known working configuration.
- [ ] Keep guest links, short-lived TURN credentials, QWDTТ access passwords, and per-device WireGuard keypairs as distinct credential types.
- [ ] Keep VK Teams out of scope. Admin announcements remain a separate desired feature and must use the authenticated central API; do not infer a supported public VK Teams bulk-generation API.
- [ ] Keep secret values out of logs, analytics, screenshots, and ordinary list endpoints.

## Stage 6 — Design, accessibility, and release readiness

- [ ] Complete AlexHost31 branding, launcher/adaptive/monochrome icons, splash screen, and user-facing strings.
- [ ] Finish VPN home, locations, statistics, payments, account, devices, profiles, and settings screens.
- [ ] Validate dark theme contrast, large fonts, screen readers, touch targets, orientation, and small/large displays.
- [ ] Run unit, instrumentation, lint, dependency/security, and build checks on supported Android API levels.
- [ ] Keep the Android debug build in CI for validation. PR #222 uploads only a clearly labeled `.preview` debug artifact with remote action/continuation flows disabled; it is public to repository readers and is not a production release. The core account/VPN integration still targets configured services. Publish production APK/AAB artifacts only after integrated tests, security checks, signing validation, and release gates pass.

## Stage 7 — Integration and delivery

- [ ] Reconcile the stacked Android PRs in dependency order; preserve the latest Anime Aero theme, standard/indigo fallback, account-session protections, and VPN1 policy while resolving overlapping file changes.
- [ ] Run one final Android unit-test and Debug build against the fully integrated branch, plus Go/Account API and Windows compatibility checks for shared code.
- [ ] Merge completed PRs to `main` in dependency order after required checks and review gates pass.
- [ ] Produce the signed Android APK and publish the release after verifying signing configuration, versioning, permissions, backup/restore behavior, and release artifacts. Draft PR #222 adds a tag-triggered signed release workflow that validates `android-v<versionCode>` against `main`, runs Go tests plus Android release unit tests/lint, builds four ABI/universal APKs and an AAB, verifies signatures, and publishes SHA-256 checksums. It requires the repository secrets `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, and `ANDROID_KEY_PASSWORD`; no release tag has been pushed and the workflow has not yet published a production release. The local `release-audit` executable remains ignored and is not run by this CI workflow, which performs its own artifact-signature checks.
- [ ] Deploy required backend changes only after database migration review, backup/rollback readiness, and API/region health checks; verify the Android client against the deployed contract.
- [ ] Record any unavailable signing credentials, infrastructure access, or required external approvals as specific blockers while continuing independent tasks.

## Definition of done

A stage is complete only when code is reviewed, relevant automated checks pass, failure/rollback behavior is covered, and any required device-level verification is documented. After each stage, immediately continue with the next task while unrelated checks remain in progress. Backend-dependent functionality remains disabled or clearly unavailable until the central API and regional adapter pass end-to-end conformance tests.


### Latest offline encrypted-backup hardening (PR #261)
- The current Android offline `.wdtt` decryptor validates the authenticated AES-GCM envelope, bounded PBKDF2 parameters, bounded decompression, backup-file SHA-256 digests, database counts, and sanitized preview fields before returning the database bytes.
- Temporary UTF-8 HMAC fingerprint inputs and digest buffers are now wiped after each fingerprint is generated; the preview identity key remains session-scoped and is wiped by the preview builder.
- The local decrypt action now creates its mutable password buffer only after the request gate accepts the operation, preventing a duplicate tap from leaving an unwiped password copy when a request is already active.
- The wizard continues to expose preview only. Account creation, provisioning, and commit from this offline backup remain unimplemented until the authenticated import and regional-agent contract is verified.
- Latest PR #261 head: `55cd52e30ca72552b9cd7eecfb2fd50b94b60eaf`. No workflow run or commit status was returned for this head at the last check; validation remains pending, not passed.

- Follow-up hardening on PR #261 adds a 64-level JSON nesting guard before `org.json` materialization for the encrypted envelope, decrypted backup, and preview database; a regression test verifies deeply nested input is rejected and the password buffer is wiped. Latest tested-source head is recorded on PR #261; CI must still run before merge.


- PR #255 latest hardening: the WDTT import wizard now clears its in-memory admin password, admin bearer token, source-panel password, recovery password, and one-time setup-token result references when the dialog is disposed. Clipboard cleanup runs before dropping the token references so the existing sensitive-clipboard safeguard remains effective. CI for this new head is pending; do not treat the earlier green run as validation of this follow-up.


- PR #261 was rebased onto the latest PR #255 WDTT cabinet head after the wizard secret-disposal change. The offline decryptor, sanitized preview builder, UTF-8 guard, and both test files are preserved; the combined wizard retains clipboard-first cleanup and clears credentials/token references on disposal. New Android and Account API CI runs are queued.
- PR #237's API 35 emulator job failed before tests because the emulator never registered with ADB (device emulator-5554 not found, then boot timeout). Android unit tests/debug build, Go tests, and Windows tests/x64 build passed on that run. A workflow concurrency-key typo was corrected and fresh CI is running; emulator validation remains open.

- PR #261 follow-up also clears the local encrypted-backup password state when the import wizard is dismissed; decrypted file/database byte arrays remain wiped in the decrypt/preview finally path.

- PR #261 adds regression tests for PBKDF2 iteration counts below 100,000 and above 1,000,000, asserting rejection and password-buffer wiping.


- PR #210/#212 launcher-test stack correction: the parent cabinet branch now asserts the foreground asset actually present before the branding PR; PR #252 updates that assertion together with the AlexHost31 adaptive foreground resources. Fresh Android CI is running on both parent and child heads.
- PR #235/#236 preferred-VPN stack correction: the launch parent no longer references the durable manual-disconnect API introduced by its child. The child retains persisted suppression checks for launcher/boot restoration and explicit manual reconnect. Fresh Android CI is running on the parent head; the child head's earlier CI was green and must be revalidated against the updated base before merge.


- PR #235 fallback-journal regression tests now confirm VPN1 fallback before asserting PREVIOUS boot restoration; unconfirmed starts are intentionally not restored. The no-fallback stop-reason list no longer contradicts the required fallback on a failed restore of a saved secondary profile. Fresh Android/Go/Windows CI is running.
- PR #237's API 35 emulator instrumentation job now has a 45-minute job timeout in addition to the 15-minute emulator boot timeout; a fresh workflow run is queued.

- PR #234 compilation repair: moved the legacy first-launch VPN hook back inside `MainActivity.onStart()`; it had been left at class scope and prematurely closed `MainActivity`, causing cascading unresolved references. Fresh parent CI is queued; PR #235 contains the preferred-profile replacement hook.


- Account-cabinet stack synchronization: PR #212 was rebased onto the current PR #210 head, preserving the responsive-width helpers and session guards; fresh Android/Account API CI is running. PR #235 was rebased onto the corrected PR #234 VPN1 journal/lifecycle parent, and PR #236 was rebased onto the latest preferred-profile branch; fresh validation is running for both.
- WDTT import SSRF hardening: supplied HTTP clients can no longer bypass public-IP pinning. Standard transports are cloned with proxies and alternate TLS dialers disabled; custom RoundTrippers and insecure TLS are rejected. Local TLS test fixtures now exercise request/cookie/redirect behavior independently from the production constructor. CI is rerunning after the fixture cleanup.
- Android Keystore instrumentation: the API 35 emulator never registered with ADB on the Ubuntu 26.04 hosted runner. The instrumentation job is pinned to Ubuntu 24.04 and retains bounded emulator/job timeouts; a fresh emulator run is queued.

- Responsive cabinet/theme/launcher polish (replacement PR #263): the previous PR #232 branch diverged after the account-session parent was synchronized. The work was rebased onto the current PR #212 head, preserving theme migration, responsive layout, password visibility, and launcher/splash assertions. The replacement uses the `feature/**` CI trigger family; Android/Go/Windows validation is queued.

- Windows VPN startup parity: PR #208 persists the user's selected profile for interactive launch and keeps manual-disconnect suppression durable; PR #216 ensures automatic startup passes validated VPN1 fallback candidates while preserving the preferred secondary profile. Windows CI is green on both current heads; final integration remains in the Windows feature stack.

- Quick Settings tile branding (replacement PR #264): the previous tile-only branch inherited an outdated cabinet base and failed because the parent responsive-layout test helpers were absent. The replacement is rebased onto the current cabinet parent and changes only `ic_tile_logo.xml`; fresh Android/Account API CI is queued.

- WDTT SSRF transport review follow-up: supplied TLS server-name overrides are now rejected unless they match the configured panel hostname, preventing caller-provided transport settings from weakening hostname verification. A dedicated regression test is included; Account API CI is rerunning.

- WDTT public-IP validation now also rejects special-purpose IPv4/IPv6 ranges that can pass broad global-unicast checks, including NAT64, 6to4, IETF protocol assignments, deprecated relay space, and documentation ranges; regression cases are included.

- Offline WDTT backup preview: the temporary HMAC identity key used for local source/device fingerprints is now wiped after preview construction, including validation failures, alongside the password and decrypted buffers. PR #261 CI is rerunning.

- WDTT migration PR consolidation: PR #256 was closed after its changed files were compared against the newer PR #255 and PR #243. The cabinet/API/UI work is already in #255; its only additional transfer-file implementation/tests are byte-identical to #243. The cancellation-safe `TransferCenter` lifecycle from PR #244 is already present in #255, so the duplicate PR was closed as well.

- Android API 35 Keystore emulator root cause identified and corrected: hosted runners lack hardware acceleration; emulator 37.3 exits when launched with `-accel off` unless `ANDROID_I_WANT_MY_TCG=yes` is set. The instrumentation job now enables TCG software emulation and has extended boot/job bounds; a fresh run is queued.

- Theme migration consolidation: the responsive cabinet replacement PR #263 now includes the existing-install marker and race-safe DataStore initialization from PRs #253/#254, plus the marker regression test. PRs #253 and #254 were closed as superseded so bright defaults for fresh installs and legacy appearance preservation for upgrades ship together in one validated stack.
