# Windows VPN1 auto-start and manual disconnect policy

## Startup and preferred profile

- A fresh profile store selects slot 0 (VPN1) by default; the startup coordinator uses the persisted selection for interactive launch.
- A user-selected VPN2/VPN3 profile remains preferred while available.
- If the selected VPN endpoint is unavailable or fails its health check, startup can try the configured VPN fallback candidates without replacing the saved preferred slot.

## Manual disconnect

- A deliberate disconnect sets `StartupPreferences.ManualDisconnectSuppressed` in the protected startup-preferences file.
- The flag is checked for both interactive launch and background/logon startup, so a manual disconnect remains effective across process restarts, reboot, and app updates.
- An explicit manual connect clears the flag and re-enables future automatic restoration of the selected profile.

## Validation

- Startup-preference tests cover persistence, validation, and migration.
- Startup coordinator tests cover preferred-profile selection and fallback candidate handling.
- Windows CI validates the .NET tests and x64 build.
