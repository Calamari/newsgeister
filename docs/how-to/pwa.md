# The installable app (PWA)

NewsGeister installs as an app from the browser (Chrome, Edge and Android: the install button in the address bar or menu; Safari on iOS: Share → Add to Home Screen; Safari on macOS: File → Add to Dock). Why it works the way it does: [ADR 0014](../adr/0014-service-worker.md).

## The parts

| Part | Where |
| --- | --- |
| Manifest, in the browser's language (fetched without cookies) | `/manifest.webmanifest`, `handlers/webmanifest` |
| Icons (any, maskable, Apple touch, SVG) | `public/icons/`, drawn by `node scripts/make-app-icons.mjs` |
| Theme colour (`ground`) | `resources.ThemeColor`; a test keeps it equal to `tokens.json` |
| Service worker | `resources/serviceworker/sw.js`, served at `/sw.js` by `handlers/serviceworker` |
| Offline page | `/offline`, `resources/js/pages/Offline.tsx` (`OfflineState`) |
| "No connection" notice in every shell | `resources/js/components/ConnectionNotice.tsx` |
| No landing page in the installed app (also right after installing from it) | `resources/js/lib/installedApp.ts` |
| Registration | `startServiceWorker` in `resources/js/lib/connection.ts`, only in a build |

## Change the icons

Change the mark in the design system, then run `node scripts/make-app-icons.mjs` (it needs Playwright with Chromium) and commit `public/icons/`.

## Try it locally

`make pwa-check` runs the checks below in headless Chromium (with a running app on a build).

The worker is registered only by a build, so `make dev` doesn't use it.

1. `npm run build` and `make web`, then open http://localhost:8000 in Chrome (localhost counts as secure).
2. DevTools → Application → Manifest shows no errors and offers the install; Service workers shows `/sw.js` activated.
3. Network → Offline, then load any page: the Offline page shows at the same address. Switch back online and it reloads by itself.
4. On a page, go offline and click a link: the "No connection" notice shows above the page.

In production the site must be served over HTTPS (Caddy does this).

## What the worker keeps

Only the Offline page (fetched without cookies, in English and German) with its assets, the language of the last page, and the build's fingerprinted assets. Never pages or data. Each deploy with a new frontend build installs a new worker that deletes the old caches.
