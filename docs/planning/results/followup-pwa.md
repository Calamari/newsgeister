# Follow-up – Installable app (PWA): result

Design: ADR 0014. How-to: `docs/how-to/pwa.md`. Updated: `troubleshooting.md`.

## What was built

- **Manifest** at `/manifest.webmanifest`, in the request's language: name, description, `start_url` `/stream` (signed out: the login page, then back to the stream), standalone display, the `ground` theme colour, shortcuts to Stream and Saved.
- **Icons** in `public/icons/` (192, 512, maskable 512, Apple touch 180, SVG), drawn from the design system's mark on `ground` by `scripts/make-app-icons.mjs`.
- **Page head**: manifest link, theme colour, touch icon, SVG icon, app title.
- **Service worker** at `/sw.js` (`resources/serviceworker/sw.js`): pages from the network, the Offline page when that fails, fingerprinted assets from the cache. Versioned by the build; a new deploy drops the old caches. CSP gains `worker-src 'self'`.
- **Offline page** `/offline` and **"No connection" notice** in every shell; Inertia's network errors no longer end as unhandled errors.

Checked in Chromium (Playwright): no manifest or installability errors, the worker controls the page, offline loads show the Offline page at the same address in English and German, it reloads by itself once back online, and a failed visit shows the notice.

## New components, for review

- `OfflineState` (`components/ErrorState.tsx`): the ghost holding a plug pulled from its socket, in the ErrorState style. Screenshots: `followup-pwa/offline-desktop.png`, `followup-pwa/offline-phone.png`.
- `ConnectionNotice` (`components/ConnectionNotice.tsx`): a warn `Notice`.
- `GuestShell` gains `offline`: only the logo, no links that need the server.

`OfflineState` and `ConnectionNotice` are on `/dev/components`; `GuestShell offline` is seen on the Offline page itself (`/offline`).

## Not built

- Offline reading of the stream or saved stories (needs its own privacy decision, see ADR 0014).
- Store screenshots in the manifest (for the richer install dialog) and push notifications.
