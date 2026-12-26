# Android WDTT migration client — implementation contract

This document defines the Android administrator flow for issue #225. It is intentionally limited to the Android client: the existing server-side preview/commit API remains authoritative. The Android app must not call WDTT mutation endpoints, provision VPN keys, or change production servers as part of this client workflow.

## Existing server contract

The current administrator API exposes:

- `POST /api/v1/admin/import/wdtt/preview`: `panel_url`, `username`, and `password`; returns a preview containing counts and per-user source fingerprints, generated AlexHost31 usernames, activity/expiry, device count/limits, quota/traffic metadata, and importability warnings.
- `POST /api/v1/admin/import/wdtt/commit`: the same WDTT connection fields plus `plan_id`, a caller-generated `idempotency_key` (16–128 allowed characters), and 1–20 `selected_source_keys`. The server refreshes WDTT data and rejects stale or no-longer-eligible selections before its all-or-nothing transaction.
- `POST /api/v1/admin/import/wdtt/setup-token/reissue`: `source_namespace` and `source_fingerprint`; returns a replacement one-time setup token only while the imported account is still inactive.
- The administrator plans endpoint supplies eligible plans. The server remains the source of truth for role checks, plan compatibility, duplicate detection, and transaction outcome.

The exact JSON DTOs must be shared with the Account API contract tests; do not infer missing fields from the web wizard.

## Android flow

1. Show the migration action only in the administrator area. Hiding the action is not authorization: every API request must be authenticated and rejected by the server for users without the required import permissions.
2. Collect WDTT HTTPS panel URL, login, and password in a dedicated step. Validate URL shape locally, but let the server enforce HTTPS, redirect-host restrictions, timeouts, response limits, and authentication.
3. Request preview. Render totals (total/importable/duplicates/invalid/skipped main) and a scrollable record list. Each record must expose its eligibility and warning reasons before it can be selected.
4. Allow selecting only records marked importable. Require a compatible active AlexHost31 plan; display the device-limit and additional-device price implications from the preview/plan response. Do not silently rewrite plan/device limits.
5. On explicit confirmation, generate a fresh random idempotency key and submit the selected source fingerprints. Disable duplicate submission while the request is in flight.
6. Treat a successful commit as final only when the server returns the batch ID and account results. Show each generated login and its one-time setup token exactly once, with an explicit copy/share-to-secure-channel action and expiry time. Never persist tokens in preferences, logs, analytics, crash reports, clipboard history by default, or navigation state.
7. If the commit response is lost, mark the outcome unknown and lock the source URL, credentials, plan, and selection. Do not retry the commit: the server returns HTTP 409 for an already-committed batch and does not replay the one-time credentials. Instead, call the audited setup-token reissue endpoint for each selected source fingerprint. It returns a replacement token only for an imported account that has not completed activation (409 means already activated). A 404 may be transient while the original database transaction is still becoming visible; keep that fingerprint unresolved, wait briefly, and retry the reissue check rather than declaring the account absent. Never claim that nothing was imported.
8. Keep device re-enrollment explicit: imported WDTT device IDs are metadata only. Users must register devices again and receive new VPN configurations. Do not copy old WireGuard keys, credentials, or WDTT passwords.
9. Allow the administrator to reissue a setup token only after re-entering/confirming the source namespace and fingerprint. The server rejects already activated accounts.

## State model and failure handling

Use a UI state machine rather than a collection of unrelated booleans:

- `Credentials`: editable WDTT connection form.
- `LoadingPreview`: request in flight; prevent duplicate requests.
- `PreviewReady`: current preview and selection set.
- `Committing`: immutable selected keys, plan and idempotency key.
- `CommitResult`: batch ID and one-time tokens held only in ephemeral in-memory state.
- `CommitOutcomeUnknown`: timeout/network loss after submission; require refresh/reconciliation, never assume rollback.
- `ReissuingToken`: explicit single-account recovery operation.
- `Failure`: sanitized, actionable error; preserve non-secret form context only when safe.

A changed preview invalidates prior selections and the previous confirmation. A refreshed commit that reports stale source data returns to preview and requires a new confirmation. HTTP 409 duplicate/idempotency/plan conflicts must be shown as conflicts, not generic success. Network failures after commit submission are outcome-unknown.

## Secret handling

- Keep WDTT password only in a short-lived in-memory secret holder; clear it after preview/commit completion, cancellation, navigation away, and errors.
- Do not store WDTT credentials, setup tokens, source secrets, or full import payloads in DataStore, saved-state bundles, disk caches, support logs, or analytics. For unknown-commit recovery only, a minimal set of non-secret identifiers (source namespace, source fingerprints, and idempotency key) may be retained in saved instance state; never persist the panel password or any setup token.
- Never display the WDTT source password or legacy password fields in the preview.
- Redact authorization headers, setup tokens, passwords, and source fingerprints from diagnostic output. Source fingerprints are still sensitive correlation identifiers and should be hidden by default.
- Use HTTPS and the app's authenticated administrator API client; do not embed API keys or fingerprint HMAC keys in Android.
- The setup token is a bearer credential. Show it once, mark the UI as sensitive, clear it when leaving the result screen, and require server-side reissue if lost.

## Android acceptance tests

- Compose tests: administrator-only entry visibility, preview loading/empty/error states, warning and ineligible rows, selection constraints, plan compatibility, commit confirmation, per-account result and token clearing on dismissal.
- Unit tests: DTO parsing for nullable/unknown fields, idempotency-key format/uniqueness, preview invalidation, selection bounds (1–20), state-machine transitions, sanitized errors and unknown commit outcomes.
- API contract tests: preview, commit, duplicate conflict, stale preview, plan conflict, lost response reconciliation, token reissue and activated-account refusal.
- Security tests: no secrets in saved state, logs, crash breadcrumbs, preferences, analytics or support diagnostics.
- Device tests: rotation/process recreation during preview and commit, offline transition, expired admin session, large previews and accessibility/font scaling.

## Non-production verification

Run Android unit tests and debug build on the branch, then run API contract tests against a disposable test database and fixture WDTT server. Real-device verification remains a separate checklist item. Never use live WDTT mutation or production account imports as test fixtures; after checks pass, merge, release, and deployment follow the project release workflow and current authorization.


## Android screen and clipboard protection

When one-time setup tokens are visible, the migration result screen must set Android `FLAG_SECURE` and restore the window's previous flag state when the screen is removed. Copy operations must mark clipboard content as sensitive on Android 13 and newer. Clear the clipboard after a short timeout only if it still contains the exact token copied by this screen; never erase unrelated clipboard content.


The Compose wizard also protects the result screen with Android `FLAG_SECURE` and marks copied setup tokens as sensitive clipboard content on Android 13+. An unknown commit outcome locks the original selection and resolves it through the audited per-account token-reissue endpoint, never by replaying the commit. The client waits briefly before recovery and keeps 404 responses pending for a later retry.

## Per-record edit contract and implementation status

The Android editor and override payload are implemented in Draft PR #228. The matching server validation, capability flag, and atomic commit support are implemented in Draft PR #230. The client checks the preview field `supports_user_overrides`; older servers omit it and the editor remains disabled until the matching server contract is available.

When `supports_user_overrides` is true, the commit API accepts exactly one validated override for every selected source fingerprint:
- `username`: destination login, checked against the account username policy and uniqueness inside the same transaction.
- `plan_id`: active destination plan for this account; validate its included-device and maximum-device policy under the same transaction.
- `expires_at`: RFC 3339 timestamp; an empty string explicitly means no expiry.
- `target_device_limit`: positive integer within the destination plan limit.
- `quota_bytes`: required non-negative integer; `0` maps to the destination schema's nullable unlimited quota.

The server refreshes WDTT source data, matches each selected fingerprint, applies overrides only after source eligibility is revalidated, and atomically creates all selected accounts/subscriptions. A per-record `plan_id` may override the request's default `plan_id`; omitted per-record plan IDs use the validated default. Required override fields (`username`, `expires_at`, `target_device_limit`, and `quota_bytes`) must be present; malformed or missing values are rejected rather than silently defaulted. Preserve source values separately in audit metadata and report source/effective values in the preview. The selected device limit must also be at least the number of already-bound devices and no greater than the chosen plan maximum.

Device IDs must not be copied as live device credentials; imported accounts require device re-enrollment. Traffic totals must not be written to the operational `traffic_usage` counter until the source billing period and counter semantics are defined. Speed values may remain source metadata but must not be presented as enforced destination limits until the regional tunnel adapter supports them.
