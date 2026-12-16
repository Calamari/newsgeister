// NewsGeister's service worker (ADR 0014, docs/how-to/pwa.md).
//
// It keeps nobody's reading offline: pages and data always come from the
// server. It caches only the Offline page (fetched without cookies, so it
// holds no one's data) with the assets it needs, and the build's
// fingerprinted assets once they were loaded. When a page can't be loaded,
// it shows the Offline page at the address asked for.
//
// The app serves this file at /sw.js with VERSION set to a hash of this file
// and the build's manifest, so every deploy installs a new worker, and the
// new worker drops the old caches.

const VERSION = '__VERSION__';
const CACHE = `newsgeister-${VERSION}`;
// The page language outlives a new version: the first page after a deploy
// told the old worker.
const SETTINGS = 'newsgeister-settings';
const LANGS = ['en', 'de'];
const LANG_KEY = '/__sw/lang';

const KEPT_HEADERS = [
    'content-type',
    'content-language',
    'content-security-policy',
    'cross-origin-opener-policy',
    'permissions-policy',
    'referrer-policy',
    'x-content-type-options',
    'x-frame-options',
];

const offlineKey = (lang) => `/__sw/offline/${lang}`;

self.addEventListener('install', (event) => {
    event.waitUntil(precache().then(() => self.skipWaiting()));
});

self.addEventListener('activate', (event) => {
    event.waitUntil(
        (async () => {
            const names = await caches.keys();
            await Promise.all(
                names
                    .filter((name) => name.startsWith('newsgeister-') && name !== CACHE && name !== SETTINGS)
                    .map((name) => caches.delete(name)),
            );
            if (self.registration.navigationPreload) {
                await self.registration.navigationPreload.enable();
            }
            await self.clients.claim();
        })(),
    );
});

// The pages tell the worker their language (resources/js/lib/connection.ts),
// so the Offline page is shown in it.
self.addEventListener('message', (event) => {
    const lang = event.data?.lang;
    if (LANGS.includes(lang)) {
        event.waitUntil(caches.open(SETTINGS).then((cache) => cache.put(LANG_KEY, new Response(lang))));
    }
});

self.addEventListener('fetch', (event) => {
    const { request } = event;
    if (request.method !== 'GET') {
        return;
    }
    const url = new URL(request.url);
    if (url.origin !== self.location.origin) {
        return;
    }
    if (request.mode === 'navigate') {
        event.respondWith(navigate(event));
    } else if (url.pathname.startsWith('/build/assets/')) {
        event.respondWith(asset(request));
    }
});

async function precache() {
    const cache = await caches.open(CACHE);
    const assets = new Set();
    for (const lang of LANGS) {
        const response = await fetch('/offline', {
            credentials: 'omit',
            cache: 'no-store',
            headers: { 'Accept-Language': lang },
        });
        if (!response.ok) {
            throw new Error(`The Offline page answered ${response.status}`);
        }
        const html = await response.clone().text();
        await cache.put(offlineKey(lang), response);
        for (const path of buildPaths(html)) {
            assets.add(path);
        }
    }
    // The stylesheets, and the fonts they load.
    for (const path of assets) {
        if (path.endsWith('.css')) {
            const response = await fetch(path);
            if (!response.ok) {
                throw new Error(`${path} answered ${response.status}`);
            }
            await cache.put(path, response.clone());
            for (const match of (await response.text()).matchAll(/url\(\s*["']?(\/build\/[^"')\s]+\.woff2)/g)) {
                assets.add(match[1]);
            }
        }
    }
    await cache.addAll([...assets].filter((path) => !path.endsWith('.css')));
}

function buildPaths(html) {
    return [...html.matchAll(/(?:src|href)="(\/build\/[^"]+)"/g)].map((match) => match[1]);
}

async function navigate(event) {
    try {
        const preloaded = await event.preloadResponse;
        return preloaded ?? (await fetch(event.request));
    } catch {
        return offline(event.request);
    }
}

async function asset(request) {
    const cache = await caches.open(CACHE);
    const cached = await cache.match(request);
    if (cached) {
        return cached;
    }
    const response = await fetch(request);
    if (response.ok) {
        await cache.put(request, response.clone());
    }
    return response;
}

async function offline(request) {
    const cache = await caches.open(CACHE);
    const stored = await (await caches.open(SETTINGS)).match(LANG_KEY);
    const lang = stored ? await stored.text() : LANGS[0];
    const cached = (await cache.match(offlineKey(lang))) ?? (await cache.match(offlineKey(LANGS[0])));
    if (!cached) {
        return Response.error();
    }
    const html = atAddress(await cached.text(), request.url);
    // The page's own headers (its policy carries the nonce its scripts were
    // given), but not its length or encoding: the body changed.
    const headers = new Headers({ 'Cache-Control': 'no-store' });
    for (const name of KEPT_HEADERS) {
        const value = cached.headers.get(name);
        if (value !== null) {
            headers.set(name, value);
        }
    }

    return new Response(html, { status: 200, headers });
}

// Inertia takes the address from the page's JSON: it is set to the page
// asked for, so the address stays and reloading loads that page.
function atAddress(html, address) {
    const { pathname, search, hash } = new URL(address);
    return html.replace(
        /(<script data-page="[^"]*" type="application\/json">)([\s\S]*?)(<\/script>)/,
        (whole, open, json, close) => {
            try {
                const page = JSON.parse(json);
                page.url = pathname + search + hash;
                return open + JSON.stringify(page).replace(/</g, '\\u003c') + close;
            } catch {
                return whole;
            }
        },
    );
}
