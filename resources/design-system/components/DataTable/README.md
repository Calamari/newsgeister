A plain table for records: sources, per-source statistics.

- You provide: `columns` (`key`, `label`, `align`, `width` in percent), `rows`, and an optional `footer` row for totals.
- Numbers are right-aligned. The first column names the row. Cells may hold a `Chip`, a `StatusBadge` or `IconButton`s.
- Wrap it in a `Card`. It scrolls sideways inside the card on narrow screens; never shrink the text.
