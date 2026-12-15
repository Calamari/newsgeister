A labelled action. Secondary (white with a `line` border) is the default; primary (`accent`) marks the one thing the screen is for.

- You provide: the label as children, optionally `variant`, `icon`, `size`, `href` (renders a link).
- At most one primary button per screen or per card.
- `danger` only for deleting an account or a source. `pill` only for quick answers in the agent composer.
- Labels are verb first, sentence case, no full stop: "Add a source", "Save changes", "Invite a friend".
- A toggle button sets `aria-pressed`; pressed buttons take the accent fill.
- Buttons are raised: they stand on the `raise` ledge and move onto it by `raise-depth` (right and down) while pressed, and stay sunk while a toggle is on. Disabled buttons are flat. Leave `raise-depth` of room to the right of and below a button so the ledge isn't clipped.
