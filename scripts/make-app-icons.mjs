// Draws the installed app's icons in public/icons/ from the design system's
// mark (docs/how-to/pwa.md): the ghost on the `ground` colour, which the
// Logos README asks for. Run it again when the mark changes:
//
//   node scripts/make-app-icons.mjs
//
// It needs Playwright with Chromium (npx playwright install chromium), which
// is not one of the app's packages.
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { chromium } = require('playwright');

const root = new URL('../', import.meta.url);
const mark = readFileSync(new URL('resources/design-system/assets/Logos/newsgeister-mark.svg', root), 'utf8');
const tokens = JSON.parse(readFileSync(new URL('resources/design-system/tokens.json', root), 'utf8'));
const ground = tokens.color.tokens.find((token) => token.name === 'ground').value;

// The mark's height as a share of the icon. A maskable icon may be cut to
// a circle of 80% of its width, so its mark stays well inside that.
const icons = [
    { file: 'icon-192.png', size: 192, mark: 0.78 },
    { file: 'icon-512.png', size: 512, mark: 0.78 },
    { file: 'maskable-512.png', size: 512, mark: 0.58 },
    { file: 'apple-touch-icon.png', size: 180, mark: 0.72 },
];

const out = new URL('public/icons/', root);
mkdirSync(out, { recursive: true });

// The SVG icon, for browsers that take one: the same square, drawn as vector.
const inner = mark.replace(/^<svg[^>]*>/, '').replace(/<\/svg>\s*$/, '');
const svgMark = 0.78;
const scale = (100 * svgMark) / 130;
writeFileSync(
    new URL('icon.svg', out),
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect width="100" height="100" fill="${ground}"/>` +
        `<g transform="translate(${(100 - 124 * scale) / 2} ${(100 - 130 * scale) / 2}) scale(${scale})">${inner}</g></svg>\n`,
);

const browser = await chromium.launch();
const page = await browser.newPage({ deviceScaleFactor: 1 });
for (const icon of icons) {
    const height = Math.round(icon.size * icon.mark);
    await page.setViewportSize({ width: icon.size, height: icon.size });
    await page.setContent(
        `<body style="margin:0;width:${icon.size}px;height:${icon.size}px;display:grid;place-items:center;background:${ground}">` +
            mark.replace('<svg ', `<svg style="height:${height}px;width:auto" `) +
            '</body>',
    );
    writeFileSync(new URL(icon.file, out), await page.screenshot({ omitBackground: false }));
}
await browser.close();
