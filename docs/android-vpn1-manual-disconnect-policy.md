# Android VPN1 fallback and manual-disconnect policy

The VPN1 fallback policy applies only to VPN mode. A failure of VPN2 or VPN3 may
start VPN1 automatically, while the user's preferred secondary profile remains
recorded for the next eligible restore.

An explicit user disconnect is different from a transport failure:

- User and Quick Settings/shortcut disconnect commands persist
  `manual_disconnect_suppressed=true` synchronously in the tunnel automation
  preferences before teardown.
- The preference blocks boot restoration, sticky-service restoration, preferred
  profile auto-start, and a delayed VPN1 fallback. A service restart or device
  reboot does not clear it.
- A later explicit Connect action clears the preference only after the request
  has passed stale-generation and in-flight-stop checks. If that durable write
  fails, the connection request is rejected.
- Automatic failure recovery does not clear the preference.
- Transport failures, trusted-Wi-Fi pauses, external VPN capture and Android
  VPN-slot handovers are not reclassified as user disconnects.

The flag is intentionally stored separately from the tunnel journal: the journal
tracks which profile should be restored, while the suppression flag records the
user's explicit decision not to reconnect automatically.
