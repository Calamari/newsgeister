// Phase 8a §8: no page asks another host for anything (fonts, pictures,
// scripts, beacons), and nothing breaks the Content Security Policy.
//
// Loads the guest pages in English and German and, with an account, the
// main signed-in pages, in Chromium, and fails on any request to a host
// other than the app's and on any CSP violation in the console.
//
//   BASE_URL=http://localhost:8000 node tests/browser/no-third-party.cjs
//   BASE_URL=… EMAIL=you@example.org PASSWORD=… node tests/browser/no-third-party.cjs
//
// Needs a running app with built assets (npm run build) and Playwright's
// Chromium (`make browser-check` says how). docs/how-to/security.md.
const { chromium } = require('playwright');

const base = new URL(process.env.BASE_URL || 'http://localhost:8000');
const guestPages = [
    '/',
    '/login',
    '/register',
    '/forgot-password',
    '/impressum',
    '/privacy',
    '/terms',
    '/reports/new',
    '/contact',
    '/no-such-page',
];
const userPages = [
    '/stream',
    '/saved',
    '/sources',
    '/sources/add',
    '/rules',
    '/friends',
    '/agent',
    '/stats',
    '/settings',
    '/impressum',
];

const problems = [];

function watch(page, label) {
    page.on('request', (request) => {
        const url = new URL(request.url());
        if (url.protocol === 'data:' || url.protocol === 'blob:') {
            return;
        }
        if (url.origin !== base.origin) {
            problems.push(`${label}: request to another host: ${request.url()}`);
        }
    });
    page.on('console', (message) => {
        const text = message.text();
        if (/Content Security Policy|Refused to (load|execute|apply|connect|frame)/i.test(text)) {
            problems.push(`${label}: ${text}`);
        }
    });
    page.on('pageerror', (error) => problems.push(`${label}: script error: ${error.message}`));
}

async function visit(page, label, path) {
    const response = await page.goto(new URL(path, base).href, { waitUntil: 'networkidle' });
    const status = response ? response.status() : 0;
    if (status >= 500 || (status >= 400 && path !== '/no-such-page')) {
        problems.push(`${label} ${path}: status ${status}`);
    }
    // Every page shows its footer: the app rendered.
    if ((await page.locator('footer').count()) === 0) {
        problems.push(`${label} ${path}: no footer, the page didn't render`);
    }
}

(async () => {
    const browser = await chromium.launch();
    try {
        for (const locale of ['en-GB', 'de-DE']) {
            const context = await browser.newContext({ locale, extraHTTPHeaders: { 'Accept-Language': locale } });
            const page = await context.newPage();
            watch(page, `guest ${locale}`);
            for (const path of guestPages) {
                await visit(page, `guest ${locale}`, path);
            }
            await context.close();
        }

        if (process.env.EMAIL && process.env.PASSWORD) {
            const context = await browser.newContext();
            const page = await context.newPage();
            watch(page, 'signed in');
            await page.goto(new URL('/login', base).href, { waitUntil: 'networkidle' });
            await page.fill('input[name="email"]', process.env.EMAIL);
            await page.fill('input[name="password"]', process.env.PASSWORD);
            await Promise.all([
                page.waitForURL((url) => !url.pathname.startsWith('/login')),
                page.press('input[name="password"]', 'Enter'),
            ]);
            for (const path of userPages) {
                await visit(page, 'signed in', path);
            }
            await context.close();
        } else {
            console.log('No EMAIL and PASSWORD: checked the guest pages only.');
        }
    } finally {
        await browser.close();
    }

    if (problems.length > 0) {
        console.error(problems.join('\n'));
        console.error(`\n${problems.length} problem(s).`);
        process.exit(1);
    }
    console.log('No request to another host and no CSP violation.');
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
