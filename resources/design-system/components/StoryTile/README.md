One story in the stream: source line, title, the "what", tags, signals, the "why" and the actions.

- You provide: a `story` and a `variant`. The variant decides what is shown: `feature` and `tall` show everything, `side` puts the picture on the left and drops tags and why, `small` shows a cover strip, title and signals, `text` has no picture and keeps the why.
- The picture is the article's og:image when `story.image` is set; without one, or when it fails to load, the tile shows the generated cover from `story.palette` and `story.sunX`.
- The title links to the article. The summary is the "what" (one or two sentences). "Why?" is one sentence on why this person sees it and always starts with the accent label.
- Actions are always in this order: save, like, dislike, tell the agent. Pass `liked`, `disliked`, `saved` and the handlers.
- Do not add other content to a tile (comments, share counts, bylines).
