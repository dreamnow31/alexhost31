# Per-plan device policy

This stage makes the device registration and renewal paths consume the active subscription plan's device policy rather than only global constants.

## Rules

- The active subscription plan controls included devices, maximum devices and monthly price per additional slot.
- The current product policy fixes five included devices; each plan can set a maximum from 5 through the global cap of 100.
- The active plan's additional-device fee is stored and charged in integer kopecks.
- Accounts without an active/trial/past-due subscription retain the existing fallback policy: five included devices, up to 100, 2,000 kopecks per additional slot.
- Existing device keys remain idempotent. Refreshing an already-active device does not create another charge.
- Revoked devices do not count toward the active limit or future renewal billing.
- Device registration locks the account row before counting devices and checking balance.
- The billing worker uses the same active-plan fee when renewing an additional device period.
- Device list and error responses return the effective plan limit and fee so clients can display accurate values.

## Compatibility and remaining billing work

This PR preserves the current per-device ledger entries and renewal worker. It does not implement invoice-based billing or plan price snapshots. The next billing stage must replace subscription and add-on device charges with a single invoice transaction to prevent duplicate charging and preserve immutable period pricing. No production database or server is changed.
