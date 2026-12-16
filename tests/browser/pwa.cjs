// The installable app (docs/how-to/pwa.md): Chromium finds nothing that
// stops the install, the service worker takes over, a page loaded offline
// shows the Offline page at its own address and loads by itself once back
// online, a failed visit shows the "No connection" notice, and the
// installed app skips the landing page.
//
//   BASE_URL=http://localhost:8000 node tests/browser/pwa.cjs
//
// Needs a running app with built assets (npm run build: the worker is only
// registered by a build) and Playwright's Chromium (`make pwa-check` says how).
const { chromium } = require('playwright');

const base = new URL(process.env.BASE_URL || 'http://localhost:8000');
const at = (path) => new URL(path, base).href;
const failures = [];
const check = (ok, what) => {
    console.log(`${ok ? 'ok  ' : 'FAIL'} ${what}`);
    if (!ok) failures.push(what);
};

// Headless Chromium can't run as an installed app: matchMedia is faked,
// and window.__install() does what the browser does when the tab becomes
// the app's window.
function fakeInstall() {
    const real = window.matchMedia.bind(window);
    const listeners = [];
    window.matchMedia = (query) =>
        query !== '(display-mode: standalone)'
            ? real(query)
            : {
                  media: query,
                  get matches() {
                      return sessionStorage.getItem('installed') === '1';
                  },
                  addEventListener: (_type, listener) => listeners.push(listener),
                  removeEventListener() {},
              };
    window.__install = () => {
        sessionStorage.setItem('installed', '1');
        listeners.forEach((listener) => listener());
    };
}

void (async () => {
    const browser = await chromium.launch();
    try {
        const context = await browser.newContext();
        const page = await context.newPage();
        await page.goto(at('/login'));
        await page.evaluate(() => navigator.serviceWorker.ready);
        await page.reload();
        const cdp = await context.newCDPSession(page);
        const manifest = await cdp.send('Page.getAppManifest');
        check(manifest.errors.length === 0, `manifest has no errors ${JSON.stringify(manifest.errors)}`);
        const install = await cdp.send('Page.getInstallabilityErrors');
        check(install.installabilityErrors.length === 0, `installable ${JSON.stringify(install.installabilityErrors)}`);
        check(await page.evaluate(() => navigator.serviceWorker.controller !== null), 'the worker controls the page');

        await context.setOffline(true);
        await page.click('a[href="/register"]');
        await page.waitForTimeout(500);
        check((await page.locator('[role=alert]').count()) > 0, 'a failed visit shows the notice');
        const onlineTitle = await page.title();
        await page.goto(at('/privacy')).catch(() => undefined);
        await page.waitForTimeout(1000);
        const offlineTitle = await page.title();
        check(page.url() === at('/privacy'), `the Offline page keeps the address (${page.url()})`);
        check(offlineTitle !== onlineTitle && offlineTitle !== '', `the Offline page shows (${offlineTitle})`);
        await context.setOffline(false);
        await page.waitForTimeout(3000);
        check((await page.title()) !== offlineTitle, 'back online, it loads the page');
        await context.close();

        const app = await browser.newContext();
        await app.addInitScript(fakeInstall);
        const tab = await app.newPage();
        await tab.goto(at('/'));
        await tab.waitForTimeout(800);
        check(new URL(tab.url()).pathname === '/', 'a browser tab keeps the landing page');
        await tab.evaluate(() => window.__install());
        await tab.waitForURL(/\/login$/, { timeout: 5000 }).catch(() => undefined);
        check(new URL(tab.url()).pathname === '/login', `installing from the landing page goes on (${tab.url()})`);
        await app.close();
    } finally {
        await browser.close();
    }
    if (failures.length > 0) {
        console.error(`${failures.length} check(s) failed`);
        process.exit(1);
    }
})();
