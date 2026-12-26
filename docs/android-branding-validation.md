# Android branding and account layout validation

## Launcher artwork

- Source artwork: `docs/icon-sources/alexhost31_anime_icon.jpg`.
- `generate_icon_assets.py` creates the drawable copy `ic_alexhost31_anime_brand.jpg` and an adaptive foreground wrapper with 22dp insets on a 108dp canvas. The resulting 64dp artwork area follows the generator's Android mask-safe sizing.
- Adaptive launcher and round launcher use the same anime foreground, the shared AlexHost31 navy background, and the monochrome WDTT mark from `wdtt_plus_monochrome.svg`.
- The account dashboard keeps the compact AlexHost31 shield mark for a crisp in-app identity; the anime artwork is reserved for launcher and splash branding.

## Splash and system surfaces

- Android 12+ uses `@mipmap/ic_launcher` for the system splash icon.
- The app currently has `minSdk = 28`, so supported devices use the adaptive launcher resources in `mipmap-anydpi-v26`; the legacy splash references `@mipmap/ic_launcher` and therefore uses the same anime foreground. The matching `mipmap-anydpi` square/round resources are retained as a safe fallback if the minimum SDK is ever lowered below API 26.
- The translucent shortcut/control activity keeps a transparent window and transparent system bars; it does not inherit the splash background.
- Quick Settings and tunnel notifications use the SVG-generated 24dp monochrome vectors. The paused notification keeps its separate pause-state glyph.

## Appearance defaults and compatibility

- Fresh installs use light mode with the `bright` palette: warm ivory surfaces in light mode, rich warm charcoal surfaces in dark mode, vivid orange primary actions, teal secondary accents and violet tertiary accents. The personal cabinet uses lightly translucent cards with fine brand-color outlines; effects remain subtle so text stays readable. The Bright palette has coordinated light/dark schemes with WCAG AA contrast regression coverage. Every palette's control-outline token is also checked against its surface at the WCAG non-text 3:1 contrast threshold in light and dark modes.
- Android system dynamic color is off on fresh installs so Android 12+ does not replace the AlexHost31 brand palette; users can still enable it explicitly, and saved preferences are preserved. When enabled on Android 12+, the selected system dynamic palette is applied in both light and dark appearance modes.
- The system, light and dark appearance controls remain available; The previous `indigo` appearance remains available as «Стандартная»; `bright`, `forest` and `espresso` remain selectable alternatives.
- Theme mode, dynamic-color preference and palette continue to be stored in Android DataStore, so a user's selection survives process restarts and app updates.
- Unknown or future palette identifiers resolve to the existing Standard/Indigo color scheme in both light and dark modes; the identifier remains available to be displayed as a readable custom name without introducing an unreviewed color scheme.
- A one-time DataStore migration distinguishes a fresh install from an upgraded installation: fresh installs receive light/Bright with dynamic colors off; existing installs without explicit theme keys retain the previous system/indigo/dynamic-color defaults. Any already saved user choices always win and are never overwritten.
- Theme mode, dynamic-color and palette fallbacks in settings import/export use the same install-aware defaults when older settings files omit those fields.
- Palette swatches expose localized names and selected state to accessibility services and remote-control focus navigation.
- Donation/support actions use the active theme's primary/secondary colors with their matching foreground tokens; online-client indicators select contrast-safe green tokens for the active light/dark surface.

## Account dashboard sizing

- At the default Android font scale, the account brand header switches to a stacked layout below 380dp available width.
- Summary metrics use one column below 420dp and two equal columns at or above that width.
- Both compact-layout thresholds scale with Android's font scale (never below the default threshold), so enlarged accessibility text gets more horizontal room and avoids cramped side-by-side summary cards.
- Cards retain full-width content on narrow phones so long plan names and traffic values can wrap instead of being squeezed into half-width columns.

## Verification

- Android resource compilation and debug build are covered by the Android CI job.
- The icon generator also produces density-specific launcher assets, a Play Store source image, notification/tile vectors and Android TV banners.
- The manual device pass should still check circular, squircle and rounded-square launcher masks; Android 9–11 and Android 12+ splash transitions; notification shade and Quick Settings rendering; and narrow-phone versus tablet dashboard widths.
- With TalkBack enabled, verify that the subscription auto-renew switch is announced as “Автопродление подписки” and exposes its checked/on-off state; also verify the password visibility action announces “Показать пароль” / “Скрыть пароль”.
- CI success is not a substitute for that physical-device visual pass.
