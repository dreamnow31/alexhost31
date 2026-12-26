# Android VPN1 auto-start and manual disconnect policy

## Startup behavior

- On the first launcher open, the app attempts to connect the persisted preferred profile. A fresh installation defaults to VPN1.
- If the user selects another profile, that profile remains preferred and is restored on the next eligible app launch.
- If the preferred non-default profile is unavailable at launch (for example, its saved configuration is missing), or cannot be restored after reboot, or stops unexpectedly/loses its tunnel, the app starts VPN1 for the current session while preserving the user's preferred profile in DataStore and the automation journal. The preferred profile is retried on the next eligible launch/recovery.
- If Android's VPN permission prompt is cancelled, or the queued control activity fails before dispatch, the process one-shot claim is released so a later launcher open can retry. A durable manual-disconnect flag always takes precedence and prevents that retry.

## Manual disconnect

- A deliberate disconnect is stored synchronously in the `tunnel_automation_runtime` preferences.
- The persisted flag survives app-process restarts, device reboot, and app updates.
- While the flag is set, launcher auto-start, boot restore (including `BootRestoreMode.ALWAYS`), periodic restart, trusted-Wi-Fi automation, and other service start requests are blocked.
- Notification, app-shortcut, Quick Settings tile, in-app, external-stop, and VPN-slot-transfer paths all suppress automatic restart.
- An explicit manual connect clears the flag and re-enables future automatic restoration of the selected profile.

## Validation

- `TunnelAutomationPolicyTest` covers the manual-stop reason mapping, suppression after a fresh process start, explicit manual-connect re-enable, and manual-disconnect override of `BootRestoreMode.ALWAYS`.
- Android CI validates the unit-test and debug-build paths; the account/API workflow also exercises Android instrumentation tests.


### Explicit reconnect from Quick Settings

The Quick Settings tile clears durable manual-disconnect suppression before sending its explicit service `START` command, and refuses the start if that preference cannot be committed. Launcher auto-start uses a separate control-activity path and does not clear suppression; the control generation is revalidated and the start configuration is prepared before an explicit in-app connect clears suppression. A deliberate tile reconnect therefore re-enables future launch restoration without allowing a stale launcher request to undo a later manual disconnect.
- A failed restore of a saved non-default profile is treated as an unavailable preferred profile and triggers the same temporary VPN1 fallback; the saved preference is not overwritten.
- If a non-default profile expires or is denied by the access lifecycle, VPN1 is attempted as the fallback; VPN1 expiry itself never loops back into another fallback.
