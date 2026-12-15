A 44px square button with an icon only. Used for the story actions (save, like, dislike, tell the agent) and row actions in tables.

- You provide: `icon`, a `label` that says what happens ("Like: more like this"), and `pressed` for toggles.
- `ghost` inside tiles and tables, `outline` next to an input.
- `outline` is raised like Button (the `raise` ledge, moving onto it by `raise-depth` when pressed); `ghost` stays flat.
- Never use it without `label`. Never put two meanings on one icon.
