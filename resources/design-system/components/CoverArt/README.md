The picture of a story: the article's own og:image when it has one, and a generated placeholder (a flat sky, a sun and two hills in one of six palettes) when it has none or the image fails to load.

- You provide: `image`, the og:image URL read from the article when it is crawled, plus `palette` and `sunX` for the placeholder. Derive those two from the story id so a story always gets the same placeholder.
- Always pass the placeholder props, even when there is an image: the palette's sky colour shows while the image loads, and the full placeholder takes over if loading fails.
- The image is cropped to fill the area. Never stretch it, letterbox it or put text on it.
- `side` fills the left part of a side tile.
