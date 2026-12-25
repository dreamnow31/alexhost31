# Android personal cabinet layout

## Responsive behavior

The account dashboard uses the available Compose width rather than device model names:

- Below **380dp**, the brand header stacks the logo and account identity vertically, then places the session state below them.
- At **380dp and wider**, the brand header keeps its horizontal arrangement.
- Below **420dp**, paired summary metrics use a single column.
- At **420dp and wider**, paired summary metrics use two equal-width columns.

These breakpoints use the width available to the composable, so split-screen and resized windows follow the same rules as compact phones.

## Accessibility

The brand artwork is decorative because the adjacent text already announces “AlexHost31”. Its image semantics are therefore suppressed to avoid a duplicate announcement by screen readers. Session state remains visible as text. The login password field has an explicit show/hide control with matching accessibility labels; visibility resets after a successful login or session invalidation.

## Manual verification matrix

| Available width | Expected header | Expected summary |
| --- | --- | --- |
| 320dp | Stacked | Single column |
| 360dp | Stacked | Single column |
| 379dp | Stacked | Single column |
| 380dp | Horizontal | Single column |
| 400dp | Horizontal | Single column |
| 420dp | Horizontal | Two columns |
| 600dp | Horizontal | Two columns |

Also verify long tariff names and traffic values, large font/display scaling, landscape orientation, and split-screen resizing. CI verifies Kotlin compilation, unit tests, and the debug build; it does not replace this visual device pass.
