# ADR 0014: Our own small service worker for the installable app

Status: accepted · 2026-12-15

## Context

NewsGeister should install as an app on phones and desktops and behave well without a connection. Browsers need a web app manifest with icons to offer the install; a service worker decides what happens when the network is gone.

Reading is private (ADR 0006). A phone or a shared computer must not keep someone's stream, saved stories or friends in a cache that outlives a sign-out, so offline reading of the stream is not something we want now.

## Options

1. **`vite-plugin-pwa` (Workbox)**, the usual choice for Vite apps. It writes the worker into the build directory (`/build/sw.js`), whose scope is `/build/` unless the server sends `Service-Worker-Allowed`, and by default precaches every chunk of the build: dozens of pages most people never open. Its support for Vite Plus (Rolldown) and `laravel-vite-plugin` is not something we can rely on.
2. **Workbox's runtime libraries only**, loaded into a worker we serve ourselves. Adds a dependency and a build step for three small strategies.
3. **Our own worker of about 150 lines**, served by the app at `/sw.js`.

## Decision

**Option 3.** The worker (`resources/serviceworker/sw.js`, embedded in the binary, served by `handlers/serviceworker`) does three things:

- **Pages** always come from the network (with navigation preload). When a page can't be loaded at all, the worker answers with the **Offline page**, at the address that was asked for, so reloading loads that page.
- The **Offline page** (`/offline`, `pages/Offline.tsx`) and the assets it needs are cached when the worker installs, fetched **without cookies**, once per language, so the cache holds no one's data. Pages tell the worker their language.
- The build's **fingerprinted assets** (`/build/assets/`) are cached once loaded and served from the cache, which keeps the app quick on a weak connection.

The app fills in the worker's version from a hash of the worker and the build's manifest, so each deploy with a new frontend build installs a new worker, which deletes the old caches (the page language is kept apart and survives). A deploy that changes only Go code keeps the worker and its cached Offline page; the page and its policy header stay a matching pair. In the dev server (`make dev`) the worker isn't registered.

The manifest (`/manifest.webmanifest`, `handlers/webmanifest`) is served by the app so that its description and shortcuts follow the request's language. Browsers fetch it without cookies, so that is the browser's language (Accept-Language), not the language switch's choice. The worker and the manifest are bare routes (`routes/webhooks.go`): no session, so no session row per request and no redirect, which a browser refuses for a service worker. Its theme colour is the design system's `ground` (`resources.ThemeColor`, kept equal to `tokens.json` by a test). The icons are drawn from the design system's mark by `scripts/make-app-icons.mjs`.

## Consequences

- No offline reading: the stream needs a connection. Visits that fail show a `ConnectionNotice` in the page; full loads show the Offline page.
- About 150 lines of worker code to maintain, covered by feature tests for what the server sends and by a browser check described in `docs/how-to/pwa.md`.
- Offline reading of the stream or of saved stories, should we want it later, needs a decision of its own: what is kept, for how long, and how a sign-out clears it.
