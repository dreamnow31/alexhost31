# VPN1 free profile and administrator-managed policy

## Goal

Keep the existing VPN1 profile at internal index 0 in Android and Windows clients. Display it to users as **VPN1 — Бесплатно**. Users may connect to it but cannot edit its name, connection parameters or reset it; administrators retain full access. VPN2 and VPN3 remain the existing user-editable profiles at indices 1 and 2. The current profile count remains three.

This document defines the current profile contract and the future central managed-tunnel integration. It does not enable a new managed policy, provision credentials, change a running server, or alter a released client.

## Profile model

- VPN1: reserved internal profile index 0; visible in the profile selector with a separate **Бесплатно** label. Its internal identifier and index must never be renamed or reinterpreted.
- VPN2 and VPN3: existing user-visible profiles mapped to internal indices 1 and 2.
- Existing installations keep their profile data and active selection unchanged. No profile-index migration or expansion to five profiles is part of this task.
- User mode is read-only for VPN1: no parameter edits, rename or reset. Administrator mode retains full VPN1 editing and reset access.
- Keep profile identity separate from display labels; **Бесплатно** is presentation metadata, not a profile ID or credential.

## VPN1 policy controlled by the administrator

The central account API is authoritative for any future remotely managed VPN1 policy. The policy contains:

- enabled (default false for the future remote policy);
- one or two credential references, stored server-side only;
- bandwidth limit in Mbps, minimum 0.1 Mbps, with a server-defined safe maximum;
- monotonically increasing policy version;
- updated_at and updated_by audit metadata.

The admin UI can eventually enable/disable a remote policy, add/rotate up to two credentials and change the bandwidth limit. A credential is write-only after creation: API responses return a masked identifier/status, never the secret. Secrets must be encrypted at rest using a deployment-managed key and must never appear in logs, client diagnostics, exports or analytics.

The admin API must validate that the configured speed is finite and within the supported range. The data plane must enforce the limit server-side; a client-side rate setting is not sufficient. If two credentials are configured, define an explicit active/standby policy and health-check behavior; do not start two competing VPN tunnels on the same device.

## Client control contract

Clients authenticate using the existing account session and poll or receive versioned policy updates for the future remotely managed service.

Suggested account endpoint:
- GET /api/v1/account/managed-tunnel
- Response: enabled, policy_version, bandwidth_mbps, credential_generation, issued_at, expires_at and a short-lived encrypted connection payload only when enabled.

The connection payload is device/account-bound, short-lived, and encrypted for the client. It must not expose the admin's original reusable key. Prefer a per-account/per-device credential derived or provisioned by the regional agent, with revocation support.

A disabled remote policy response contains no connection payload. Clients must stop a remotely managed VPN1 session and erase the in-memory decrypted configuration. Persist only the minimum protected material required for restart, using Android Keystore / Windows DPAPI or equivalent OS-protected storage.

Clients must fail closed for a future remote policy: if it is expired or cannot be refreshed beyond the documented grace period, stop that managed session rather than continuing indefinitely with stale credentials. This does not change the existing local VPN1 profile's current startup/fallback contract.

## Runtime arbitration

Only one full-device VPN may own the OS VPN slot at a time.

- On the first app launch with no prior profile selection, VPN1 is the default and connects automatically.
- After the user selects VPN2 or VPN3, persist that profile as preferred and restore it on the next fresh app/process launch.
- If the selected non-VPN1 profile fails unexpectedly, return to VPN1 using the existing fallback policy.
- An explicit user stop remains stopped for the current process and must not trigger an automatic fallback/reconnect.
- Serialize all start/stop transitions. Handle process death, device reboot, network changes, permission revocation and rapid user taps without two tunnels racing for the OS slot.
- Android must respect VpnService consent and foreground-service/background-start restrictions. If consent is absent, show the required system consent flow; do not bypass OS controls.
- Windows must use the existing tunnel service lifecycle and wait for interface/route teardown before starting the other tunnel.

## Server-side enforcement and regional agents

The regional agent must provision, inspect, activate, rotate and deactivate future managed-tunnel credentials idempotently. Each operation carries account ID, device ID, policy version and operation ID. Repeated operations must be safe.

The bandwidth ceiling must be applied at the regional data plane (per managed account/device) and verified by integration tests. If the underlying transport cannot enforce a per-client rate, the future managed policy must remain disabled rather than claiming that the limit is active.

The central service must use a durable outbox for region operations. Never call a region agent while holding an account database transaction. Retries must survive a region outage; stale policy versions must not reactivate an older credential after a disable/rotation.

## Suggested API and persistence work

- Add a managed_tunnel_policies table keyed by account, with enabled, bandwidth_mbps, version, credential generation and timestamps.
- Store credential ciphertext or external secret references separately from policy metadata.
- Add an append-only audit event for enable, disable, key add/remove/rotate and speed changes.
- Add an outbox event for provision/activate/deactivate/rate-limit changes.
- Admin endpoints require existing admin RBAC and explicit billing/server-management permission separation.
- Account endpoint requires a valid account bearer session and returns only device-bound short-lived material.
- Add rate validation and optimistic concurrency using expected_version.

## Migration and compatibility

- Keep VPN_PROFILE_COUNT at 3 for this scope. Do not reindex VPN1 or migrate existing VPN2/VPN3 data.
- The first-launch default remains VPN1. VPN2 and VPN3 remain available as user-editable profiles.
- Preserve Android and Windows parity. Do not change profile identifiers, saved credentials or active connections as part of the display/access-control change.
- Keep any future central managed-tunnel policy disabled until its account API and regional enforcement are verified in staging.

## Acceptance tests

1. New install shows VPN1, VPN2 and VPN3; VPN1 is labelled **Бесплатно**.
2. Upgrade preserves all three existing profile identifiers, settings and active selection.
3. User mode can connect to VPN1 but cannot edit, rename or reset it; administrator mode retains full access.
4. On first launch with no prior selection, VPN1 connects automatically.
5. After selecting VPN2 or VPN3, a fresh process restores that selected profile.
6. Unexpected failure of a selected secondary profile returns to VPN1; explicit manual disconnect does not trigger a reconnect during the current process.
7. Future remote policy disable stops the remotely managed session and survives app restart, reboot and temporary network loss.
8. Speed values below 0.1 Mbps, non-finite values and values above the configured maximum are rejected.
9. Server-side throughput enforcement is tested; client-side display alone is not accepted.
10. Secret values never appear in API logs, app logs, crash reports, backups or admin read responses.
11. Rapid transitions, process death, reboot, token expiry and region outage are covered by deterministic tests.
12. Android and Windows produce equivalent policy and transition behavior.

## Safety and rollout boundary

This document does not enable a future managed-tunnel policy, run migrations, provision keys, restart production services, or publish APK/Windows installers or releases.

## Automatic VPN1 credential retrieval and rotation

VPN1 credentials are managed centrally. The administrator must never need to distribute a raw key manually to individual clients.

### Admin workflow

- The admin panel allows an authorized administrator to add the first credential, add an optional second credential, replace either credential, revoke a credential, and inspect only its masked identifier, generation, status and last-rotation metadata.
- Credential material is write-only: after submission, the panel cannot retrieve the original secret again.
- Every add/replace/revoke operation increments a monotonically increasing credential_generation and the managed-tunnel policy version, and writes an audit event.
- A replacement is staged as pending. The regional agent provisions a new device/account-bound credential and reports readiness before the central service marks that generation active.
- Keep the previous generation valid only for a short, bounded overlap window needed for safe handover. Revoke it after the client confirms successful activation or when the overlap expires. Never leave superseded credentials valid indefinitely.
- If provisioning or validation fails, retain the last known-good generation, report rotation failure to the admin panel, and retry through the durable outbox. Do not send an unusable key to clients.

### Client retrieval and update algorithm

- On app/service startup, after account authentication, fetch the current managed-tunnel policy and credential generation.
- While VPN1 is eligible to run, refresh policy at least every 30 seconds, after network connectivity is restored, and before using a credential whose remaining lifetime is near its refresh threshold. Use bounded backoff when the API is unreachable.
- Compare policy_version and credential_generation monotonically. Ignore any response or queued command older than the highest version already applied. A newer disable command always takes precedence over an older enable or credential response.
- If the server reports a newer generation, request a fresh short-lived payload bound to the authenticated account, this device and the current policy version. Do not reuse another device's payload.
- Download the new payload over authenticated TLS, validate its signature/issuer, device binding, policy version, generation, expiry and expected tunnel parameters, then stage it in OS-protected storage.
- Apply the new credential using a controlled handover: establish/validate the new VPN1 configuration, confirm that it is usable, then mark the new generation active and erase/revoke the old local material. If the platform cannot safely overlap credentials within one tunnel, perform an atomic stop/update/start sequence with rollback to the still-valid previous generation on failure.
- A failed download, invalid payload, expired payload or failed activation must not overwrite the last known-good credential. Report a non-secret error code and retry safely.
- Never write raw keys or decrypted payloads to logs, crash reports, analytics, clipboard, backups or ordinary app preferences. Clear transient plaintext from memory as soon as practical.

### Expiry, offline behavior and disable priority

- Short-lived client payloads include issued_at, expires_at, policy_version and credential_generation. The client must stop VPN1 and discard expired material when policy cannot be refreshed before the configured expiry/grace boundary (fail closed).
- When offline, the client cannot learn about a new admin key or disable command immediately. It must not claim otherwise; it may use only the currently valid credential and policy until their expiry boundary, then stop VPN1.
- On network restoration, refresh immediately before attempting VPN1 restart. A remotely disabled policy must prevent restart even if an old local credential remains.
- Android background execution, Doze, force-stop and OS VPN consent restrictions, and Windows service/network lifecycle can delay polling. The 30-second interval is a target while the app/service is allowed to run, not a guarantee of immediate delivery while the device is offline or suspended.
- Reboot recovery must fetch authoritative policy before starting VPN1; do not blindly resume from a cached enable flag or stale key.

### Additional acceptance tests

13. Admin adds or rotates a key; connected clients detect the higher generation and fetch/apply it without user interaction.
14. A new credential is not made active until regional provisioning and client-side validation/activation succeed; failed rotation preserves the previous working generation.
15. A stale response or delayed enable command cannot overwrite a newer disable or credential generation.
16. The client refreshes on startup, periodically (nominally every 30 seconds while permitted), and immediately after network restoration.
17. Offline/suspended clients are documented as unable to receive immediate changes; VPN1 stops when the signed policy/credential expires and does not restart until a fresh enabled policy is obtained.
18. Revoked and superseded credentials are rejected by the regional agent, and credential rotation is audited without recording secret material.
