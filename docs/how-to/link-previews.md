# Link previews and llms.txt

## Link previews (Open Graph)

Every page someone sees signed out carries Open Graph and Twitter card tags, so a link shared in a chat or a post shows NewsGeister's name, a line about it and a picture. Signed-in pages get none: they are private, and a shared link to one opens the sign-in page anyway.

| Part | Where |
| --- | --- |
| Tags, added for guests | `opengraph.Guests` (web middleware in `bootstrap/app.go`), rendered by the framework's `head` package into `{{.Head}}` |
| Description (also the manifest's) | `opengraph.Description`, English or German like the page |
| Page titles (sign in, sign up, legal pages, contact, report) | `title` in `opengraph/opengraph.go`, by route name; other pages preview as "NewsGeister" |
| Picture, 1200×630 | `public/social.png`, drawn by `node scripts/make-social-image.mjs` (needs Playwright with Chromium) |

Addresses (`og:url`, `og:image`) use the host the page was asked for, so production needs Caddy to pass the real host (it does).

To give a new public page its own preview title, add its route name to `title`. Redraw the picture when the mark or the landing headline changes.

Check a page: `curl -s https://<host>/login | grep 'og:'`, or paste the link into a chat app. Social sites cache previews; Facebook's Sharing Debugger and LinkedIn's Post Inspector fetch them afresh.

## llms.txt

`/llms.txt` ([llmstxt.org](https://llmstxt.org)) tells language models what NewsGeister is and links its public pages. The text is `resources/llms/llms.txt`, a Go template filled with the app's name and `APP_URL`; `handlers/llmstxt` serves it as Markdown. Keep it in step when features change.
