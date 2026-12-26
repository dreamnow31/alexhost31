# Windows VPN1 auto-start and manual disconnect policy

## Startup and preferred profile

- A fresh profile store selects slot 0 (VPN1) by default; the startup coordinator uses the persisted selection for interactive launch.
- A user-selected VPN2/VPN3 profile remains preferred while available.
- If the selected non-VPN1 endpoint is unavailable or fails its health check, VPN1 is tried first; other configured VPN endpoints may be tried only if VPN1 is unavailable. The saved preferred slot is not replaced.

## Manual disconnect

- If a foreground interactive launch arrives while logon/background startup is queued or running, the interactive attempt is serialized immediately after it; it re-reads the current selected profile and never starts a competing tunnel in parallel.
- A deliberate disconnect sets `StartupPreferences.ManualDisconnectSuppressed` in the protected startup-preferences file.
- The flag is checked for both interactive launch and background/logon startup, so a manual disconnect remains effective across process restarts, reboot, and app updates.
- An explicit manual connect clears the flag and re-enables future automatic restoration of the selected profile.
- The suppression flag is cleared only after the explicit connect attempt proceeds; declining the RDP/WinRM interruption confirmation leaves automatic startup suppressed.

## Validation

- Startup-preference tests cover persistence, validation, and migration.
- Startup coordinator tests cover preferred-profile selection and fallback candidate handling.
- Windows CI validates the .NET tests and x64 build.
