# AlexHost31 Android and Windows validation matrix

This checklist is the acceptance record for the VPN1, account/session, server-capacity, appearance and backup work. Automated CI results must be recorded separately from physical-device results. A successful emulator run is not evidence that a physical phone has been tested.

## Automated checks

| Area | Automated check | Acceptance |
| --- | --- | --- |
| VPN profile access | JVM tests for `canEditVpnProfile` | User role cannot edit VPN1; admin can; VPN2/VPN3 remain editable |
| Selected profile persistence | Android emulator instrumentation test | A selected profile survives a new SettingsStore instance/process boundary |
| Global device cap | Go unit tests | Limit 1–3000 is validated; shared capacity spans accounts; existing devices reconnect at capacity |
| Admin settings | Go unit tests | Invalid values are rejected; successful changes persist; failed writes roll back in-memory state; settings revision changes; old clients preserve the existing cap |
| Android build | Gradle unit tests + debug build | `:app:testDebugUnitTest` and `:app:assembleDebug` pass |
| Emulator | `:app:connectedDebugAndroidTest` | DataStore profile persistence and VPN1 access rules pass on API 34 emulator |
| Windows | .NET build and core/protocol tests | Startup profile restoration and fallback candidate tests pass |
| Backup | Import/export validation tests | `max_devices` and up to 3000 device records survive backup/restore; invalid limits are rejected |
| Account security | Android session unit/instrumented tests | Logout, stale 401, encrypted session storage and Keystore invalidation behave correctly |

## Emulator scenarios

1. Fresh install: VPN1 is selected by default, appears as **Бесплатно**, and auto-connect is attempted only after required VPN permission is granted.
2. Select VPN2, stop the app process, relaunch: VPN2 is restored as the preferred profile.
3. Select VPN3, stop the app process, relaunch: VPN3 is restored.
4. With VPN2 or VPN3 active, simulate unexpected network/interface failure: the app falls back to VPN1.
5. Explicitly disconnect manually: no VPN1 fallback or automatic reconnect occurs during the same process.
6. In user mode, VPN1 settings are read-only and rename/reset actions are unavailable; VPN2/VPN3 remain editable.
7. In administrator mode, VPN1 parameters, name and reset controls remain available.
8. Change the server-wide device limit to 1, create devices across two separate accounts, and verify that the second new device is rejected while a known device can reconnect.
9. Set the global limit to 3000 and verify that the admin panel displays a single shared count, not a per-account count.
10. Lower the limit below the existing registered-device count: existing devices remain usable, but new registrations are rejected until cleanup or a limit increase.
11. Create an orphan device record, verify it consumes capacity, run the admin orphan cleanup, then verify the slot is available.
12. Export and restore server settings: global cap, device records, VPN1 profile identity and other settings remain unchanged.
13. Trigger an account 401 while switching accounts: stale responses must not overwrite the new account or release its busy state.
14. Invalidate or remove the Android Keystore alias: the old session is cleared and a fresh login can create a new key.
15. Verify splash screen, adaptive launcher icon safe zone, round icon, Quick Settings icon, and profile selector at all supported emulator densities.

## Physical-device matrix

Physical testing must be performed on devices that are actually available to the project. Record the exact model, Android version/build, app commit, test date, and result. Do not mark a device as tested based on emulator results.

| Device class | Minimum scenarios |
| --- | --- |
| Google Pixel / AOSP | Fresh install, VPN consent, reboot, process death, profile restore, network switch, screen-off recovery |
| Samsung One UI | VPN permission, battery optimization, background service behavior, Wi-Fi/mobile handoff, manual disconnect |
| Xiaomi / HyperOS or MIUI | Autostart/background restrictions, battery saver, reboot recovery, profile restore |
| Android 9/API 28 device | Minimum supported API behavior, VPN lifecycle and session storage |
| Android 14/API 34 device | Foreground service and VPN permission behavior, Keystore/session lifecycle |
| Android 15/API 35 device | Background start restrictions, notification behavior, profile restoration |
| Windows 10/11 | Preferred profile restore, manual disconnect, fallback candidates, tunnel slot teardown |

For each physical device, record:

- Device model and Android/Windows version.
- Build commit SHA and debug build identifier.
- Whether VPN permission was granted before first launch.
- Whether VPN1 connected on a clean first launch.
- Whether VPN2/VPN3 selection survived force-stop and reboot.
- Whether unexpected failure returned to VPN1.
- Whether manual disconnect stayed disconnected for the current process.
- Whether user/admin VPN1 editing permissions were correct.
- Whether the global device limit behaved consistently across accounts.
- Whether backup/export/import completed without changing profile IDs or limits.
- Battery/background behavior and any OS-specific prompts.
- Logs with secrets, tokens and raw credentials removed.

## Physical-test sign-off

The physical-device section remains **not verified** until an actual device run is recorded. Hosted GitHub Actions can run the emulator job but cannot truthfully certify a user's physical phone. Do not publish APK/EXE/release artifacts as part of this test stage.
