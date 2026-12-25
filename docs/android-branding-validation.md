# Android branding and account layout validation

## Launcher artwork

- `mipmap-anydpi-v26/ic_launcher.xml` and `ic_launcher_round.xml` share the same adaptive background, foreground and monochrome mark.
- `ic_alexhost31_adaptive.xml` is a 108dp vector. Its foreground group is scaled to 0.66 around the 54dp center, keeping the shield inside the 66dp circular safe zone used by common adaptive-icon masks.
- `ic_alexhost31_mark.xml` is the matching monochrome launcher mask.
- The legacy `ic_launcher_monochrome.xml` resource points to the same monochrome mark.

## Splash and system surfaces

- Android 12+ uses `values-v31/themes.xml` with the shared AlexHost31 navy splash background and the safe-zone foreground.
- Android 9–11 use `splash_legacy.xml` as the window background.
- The translucent shortcut/control activity keeps a transparent window and transparent system bars; it does not inherit the splash background.
- Quick Settings and notification resources use a separate 24dp monochrome vector. Its 0.90 scale fills the small-icon viewport without clipping.
- Existing tile/notification resource IDs are retained and point to the same new monochrome design.

## Account dashboard sizing

- The account brand header switches to a stacked layout below 380dp available width.
- Summary metrics use one column below 420dp and two equal columns at or above that width.
- Cards retain full-width content on narrow phones so long plan names and traffic values can wrap instead of being squeezed into half-width columns.

## Verification

- Android resource compilation and debug build are covered by the Android CI job.
- The manual device pass should still check circular, squircle and rounded-square launcher masks; Android 9–11 and Android 12+ splash transitions; notification shade and Quick Settings rendering; and narrow-phone versus tablet dashboard widths.
- CI success is not a substitute for that physical-device visual pass.
