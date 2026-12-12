# Security headers and third-party requests

Opening a page of NewsGeister makes no request to any host but ours: no fonts, scripts, pictures or beacons from anyone else. The privacy policy draft says so, and `make browser-check` holds us to it. Phase 8a, §8.

## Headers (`security/security.go`)

Every response carries:

| Header | Value |
| --- | --- |
| `Content-Security-Policy` | `default-src 'self'`; scripts only with the request's nonce (`script-src 'nonce-…' 'strict-dynamic'`); styles `'self' 'unsafe-inline'` (React and Inertia's progress bar set inline styles, which can't run code); pictures and fonts `'self' data:`; `connect-src 'self'`; `frame-src 'none'`; `frame-ancestors 'none'`; `form-action 'self'`; `base-uri 'none'`; `object-src 'none'` |
| `X-Content-Type-Options` | `nosniff` |
| `Referrer-Policy` | `strict-origin-when-cross-origin` |
| `Permissions-Policy` | every device feature off (camera, microphone, geolocation, payment, USB, topics, …) |
| `X-Frame-Options` | `DENY` (for browsers without `frame-ancestors`) |
| `Cross-Origin-Opener-Policy` | `same-origin` |
| `Strict-Transport-Security` | `max-age=31536000`, in production only |

- **The nonce** is new for each request. The Vite tags get it through `vite.WithCSPNonce`, so `@vite` output works unchanged. Never add an inline `<script>` without it; inline event handlers (`onclick="…"`) are blocked.
- **Locally** (`APP_ENV=local`) the policy also allows the Vite dev server on `localhost`/`127.0.0.1` (any port, with its HMR socket). Nowhere else.
- A handler that sets its own, stricter policy keeps it (stored files are served sandboxed).
- **Article pictures** come from our own host: `/img/<key>-<width>.webp`, our WebP copies (`docs/how-to/ingest.md`, "Pictures"). Only names of that shape are served, always as `image/webp` with `nosniff`, the sandboxed policy and `Cross-Origin-Resource-Policy: same-origin`; the route has no session, so it sets no cookie. `img-src` needs nothing new.
- The headers cost nothing measurable: `/stream` p95 was 139.5 ms with them and 142.0 ms without (phase 8a result file).

## Session cookie

In production `security.Configure` makes the session cookie `Secure`, `HttpOnly` and `SameSite=Lax` (or `Strict` if `SESSION_SAME_SITE` asks for it), whatever the environment says. The cookies we set are listed in the privacy policy draft (`docs/legal/drafts/*/privacy.md`, "Cookies"; the served policy is a stub until the product owner writes it); all are strictly necessary, so there is no cookie banner.

## Fonts

Lexend is self-hosted: the WOFF2 files of the weights in use and the OFL licence are in `resources/fonts/lexend/`, bundled by Vite. The design system's `tokens.css` imports Lexend from Google Fonts and may not be changed, so a Vite plugin (`noGoogleFonts` in `vite.config.ts`) takes that import out of the CSS, in the build and on the dev server, and fails the build if any CSS still loads Google Fonts.

## Checking for third-party requests

```shell
npm install -g playwright && npx playwright install chromium   # once
make web                                                        # in another terminal, after npm run build
make browser-check                                              # guest pages, English and German
EMAIL=… PASSWORD=… make browser-check                           # also the main signed-in pages
```

`tests/browser/no-third-party.cjs` loads each page in Chromium and fails on any request to another host and on any CSP violation reported by the browser. It doesn't run in `make test` (it needs a browser and a running app); run it after changing the frontend, the headers or anything that renders a picture.

Tests in `tests/feature/security_test.go` check the headers on every kind of page, HSTS only in production, the dev server only locally, and the session cookie's flags in production.
