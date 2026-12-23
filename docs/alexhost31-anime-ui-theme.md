# AlexHost31 anime-inspired client theme

This branch applies the shared dark neon visual foundation to the existing Android and Windows clients without changing VPN lifecycle, account, payment, profile storage, or network behavior.

## Visual direction

- Deep navy backgrounds: `#080F24` / `#101A35`.
- Electric blue and cyan primary accents: `#398DFF` / `#64D8FF`.
- Violet secondary accent: `#B69AFF`.
- Mint connection state: `#55E6B0`.
- Raised surfaces use blue-tinted navy rather than neutral grey.
- High-contrast typography and clear status colors remain the priority for accessibility.

## Android

- The Indigo Material 3 palette is now the AlexHost31 neon palette in light and dark modes.
- Connection/status, terminal and utility colors use the same cyan, violet and mint tokens.
- Existing Material components inherit the palette; this does not replace composables or alter VPN actions.

## Windows

- The app now starts with the dark visual theme.
- WinUI accent resources are set to electric blue/cyan.
- Optional action cards and navigation states use coordinated navy surfaces and blue borders.
- High-contrast resources remain separate.

## Product behavior preserved

- VPN1 remains a hidden managed tunnel and must never appear in user profile pickers.
- VPN2–VPN5 remain user-visible profiles.
- No connection state, profile index, credential, account, payment, or server behavior is changed by this theme slice.

## Follow-up visual work

The current change is a theme foundation, not a full screen-by-screen redesign. Dedicated anime artwork, the redesigned connection hero/dashboard composition, region selector cards, statistics/payment/account surfaces, responsive Windows layout, and screenshot/UI tests should be implemented as subsequent UI slices after the existing screen structure is mapped. Do not use the generated mockup as a live UI background; create optimized, licensed app assets with suitable contrast and accessibility descriptions.
