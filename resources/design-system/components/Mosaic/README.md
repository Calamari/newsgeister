The stream layout: up to seven stories on a six-column grid in tiles of different sizes, the best match largest.

- You provide: `stories` in match order and a `layout` (0, 1 or 2). `tileProps` returns the vote state and handlers for a story.
- Size means relevance: the first story gets the feature tile. Never sort by anything else inside a block.
- For longer streams render one Mosaic per seven stories and cycle the layouts 0, 1, 2 so the page does not repeat itself.
- Below 720px the grid becomes a single column by itself.
