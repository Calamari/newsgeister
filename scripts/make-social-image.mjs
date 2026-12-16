// Draws public/social.png, the picture link previews show for the signed-out
// pages (docs/how-to/link-previews.md): the design system's mark and
// wordmark with the landing page's headline, on `ground`, 1200×630 as Open
// Graph asks. The type styles are the design system's, scaled up for a
// picture shown small. Run it again when the mark or the headline changes:
//
//   node scripts/make-social-image.mjs
//
// It needs Playwright with Chromium (npx playwright install chromium), which
// is not one of the app's packages.
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const require = createRequire(import.meta.url);
const { chromium } = require('playwright');

const root = new URL('../', import.meta.url);
const mark = readFileSync(new URL('resources/design-system/assets/Logos/newsgeister-mark.svg', root), 'utf8');
const css = ['resources/design-system/tokens.css', 'resources/fonts/lexend/lexend.css']
    .map((file) => `<link rel="stylesheet" href="${new URL(file, root)}">`)
    .join('');
// A page loaded from a file may load the stylesheets and fonts next to it.
const dir = mkdtempSync(join(tmpdir(), 'social-image-'));
const file = join(dir, 'social.html');

const html = `<!DOCTYPE html><html><head>${css}<style>
    body { margin: 0; width: 1200px; height: 630px; box-sizing: border-box; padding: 80px 96px;
        display: flex; flex-direction: column; justify-content: space-between;
        background: var(--ground); color: var(--ink); font-family: var(--font-sans); }
    .logo { display: flex; align-items: center; gap: var(--space-24); }
    .logo svg { height: 112px; width: auto; }
    .logo span { font: var(--text-wordmark); font-size: 56px; }
    h1 { margin: 0; font: var(--text-display); max-width: 16ch; }
    p { margin: 0; font: var(--text-body); font-size: 30px; color: var(--ink-soft); }
</style></head><body>
    <div class="logo">${mark}<span>newsgeister</span></div>
    <h1>The news you follow, without the noise.</h1>
    <p>Your own sources in one calm stream, checked for facts, hype and AI.</p>
</body></html>`;

const browser = await chromium.launch();
const page = await browser.newPage({ deviceScaleFactor: 1, viewport: { width: 1200, height: 630 } });
writeFileSync(file, html);
await page.goto(pathToFileURL(file).href, { waitUntil: 'networkidle' });
await page.evaluate(() => document.fonts.ready);
writeFileSync(new URL('public/social.png', root), await page.screenshot());
await browser.close();
rmSync(dir, { recursive: true });
