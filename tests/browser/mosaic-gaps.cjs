// No holes in the stream's Mosaic: loads /dev/mosaic (every block size, 1
// to 7 stories, in each of the three layouts, with a realistic mix of
// stories) at phone, tablet and desktop widths and measures, per block, the
// empty space no tile covers (the gaps between tiles aside). It fails when
// an empty area is more than 24 px wide and 24 px high, when the tiles'
// order in the page isn't their rank order, or when the best story's tile
// isn't the biggest.
//
//   BASE_URL=http://localhost:8000 node tests/browser/mosaic-gaps.cjs
//   SHOTS=dir … also saves a screenshot of each failing block
//
// Needs the app running with APP_ENV=local and built assets (npm run
// build), and Playwright's Chromium (`make mosaic-check` says how).
// docs/how-to/stream.md, "Mosaic".
const { chromium } = require('playwright');

const base = process.env.BASE_URL || 'http://localhost:8000';
const limit = 24;
const widths = [
    { name: 'phone', width: 390, height: 844 },
    { name: 'tablet', width: 768, height: 1024 },
    { name: '1280', width: 1280, height: 900 },
    { name: '1440', width: 1440, height: 900 },
    { name: '1920', width: 1920, height: 1080 },
];

// Runs in the page: the empty areas of each block and its tiles' order.
function measure(limit) {
    const step = 2;
    return [...document.querySelectorAll('[data-case]')].map((section) => {
        const grid = section.querySelector('.ng-mosaic');
        const box = grid.getBoundingClientRect();
        const style = getComputedStyle(grid);
        const gapX = parseFloat(style.columnGap) || 0;
        const gapY = parseFloat(style.rowGap) || 0;
        const tiles = [...grid.children].map((tile) => tile.getBoundingClientRect());
        // A point is covered when a tile, grown by half a gap on each side,
        // holds it: the gaps between tiles are the layout's, not holes.
        const covered = (x, y) =>
            tiles.some(
                (t) =>
                    x >= t.left - gapX / 2 - 1 &&
                    x <= t.right + gapX / 2 + 1 &&
                    y >= t.top - gapY / 2 - 1 &&
                    y <= t.bottom + gapY / 2 + 1,
            );
        const cols = Math.ceil(box.width / step);
        const rows = Math.ceil(box.height / step);
        const empty = new Uint8Array(cols * rows);
        for (let r = 0; r < rows; r++) {
            for (let c = 0; c < cols; c++) {
                empty[r * cols + c] = covered(box.left + c * step, box.top + r * step) ? 0 : 1;
            }
        }
        // Empty areas: connected empty points, with their bounding boxes.
        const holes = [];
        const seen = new Uint8Array(cols * rows);
        for (let i = 0; i < empty.length; i++) {
            if (!empty[i] || seen[i]) continue;
            let [x0, y0, x1, y1] = [cols, rows, 0, 0];
            const stack = [i];
            seen[i] = 1;
            while (stack.length) {
                const j = stack.pop();
                const x = j % cols;
                const y = (j - x) / cols;
                x0 = Math.min(x0, x);
                y0 = Math.min(y0, y);
                x1 = Math.max(x1, x);
                y1 = Math.max(y1, y);
                for (const [dx, dy] of [
                    [1, 0],
                    [-1, 0],
                    [0, 1],
                    [0, -1],
                ]) {
                    const nx = x + dx;
                    const ny = y + dy;
                    const k = ny * cols + nx;
                    if (nx >= 0 && ny >= 0 && nx < cols && ny < rows && empty[k] && !seen[k]) {
                        seen[k] = 1;
                        stack.push(k);
                    }
                }
            }
            holes.push({
                x: x0 * step,
                y: y0 * step,
                width: (x1 - x0 + 1) * step,
                height: (y1 - y0 + 1) * step,
            });
        }
        const biggest = holes.reduce((a, h) => (h.width * h.height > a.width * a.height ? h : a), {
            width: 0,
            height: 0,
        });
        // Rank order: the fixture numbers its stories best first, so the
        // tiles' DOM order (what screen readers and the one-column layout
        // follow) must be ascending, and the best story has the biggest tile.
        const ids = [...grid.children].map((tile) => Number(tile.dataset.story));
        const area = (t) => t.width * t.height;
        // (In one column every tile is as wide as the others and as high as
        // its text, so size says nothing there.)
        const oneColumn = tiles.every((t) => Math.abs(t.width - box.width) < 2);
        const orderOk =
            ids.every((id, i) => i === 0 || id > ids[i - 1]) &&
            (oneColumn || tiles.every((t) => area(t) <= area(tiles[0]) + 1));
        return {
            name: section.dataset.case,
            holes: holes.filter((h) => h.width > limit && h.height > limit),
            biggest,
            orderOk,
            top: section.getBoundingClientRect().top + window.scrollY,
        };
    });
}

(async () => {
    const browser = await chromium.launch();
    let failures = 0;
    for (const size of widths) {
        const page = await browser.newPage({ viewport: { width: size.width, height: size.height } });
        const response = await page.goto(new URL('/dev/mosaic', base).href, { waitUntil: 'networkidle' });
        if (!response || response.status() !== 200) {
            console.error(`/dev/mosaic answered ${response && response.status()}: run the app with APP_ENV=local`);
            process.exit(1);
        }
        await page.evaluate(() => document.fonts.ready);
        const blocks = await page.evaluate(measure, limit);
        const bad = blocks.filter((b) => b.holes.length > 0 || !b.orderOk);
        const worst = blocks.reduce((a, b) =>
            b.biggest.width * b.biggest.height > a.biggest.width * a.biggest.height ? b : a,
        );
        console.log(
            `${size.name.padEnd(6)} ${blocks.length} blocks, ${bad.length} with holes or out of order; ` +
                `largest empty area ${worst.biggest.width}×${worst.biggest.height} px (${worst.name})`,
        );
        for (const b of bad) {
            failures++;
            const hole = b.holes[0];
            console.log(
                `  ${b.name}: ${b.orderOk ? '' : 'tiles out of rank order; '}` +
                    (hole ? `empty ${hole.width}×${hole.height} px at ${hole.x},${hole.y} of the block` : ''),
            );
            if (process.env.SHOTS) {
                const file = `${process.env.SHOTS}/${size.name}-${b.name.replace(/[^a-z0-9]+/gi, '-')}.png`;
                await page.locator(`[data-case="${b.name}"]`).screenshot({ path: file });
            }
        }
        await page.close();
    }
    await browser.close();
    if (failures > 0) {
        console.error(`${failures} blocks with an empty area over ${limit} px or out of rank order.`);
        process.exit(1);
    }
    console.log(`No block has an empty area over ${limit} px, and every block is in rank order.`);
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
