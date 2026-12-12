// No holes in the stream's Mosaic: loads /dev/mosaic (every block size, 1
// to 7 stories, in each of the three layouts, with a realistic mix of
// stories) at phone, tablet and desktop widths and measures, per block:
//
//   - the empty space no tile covers (the gaps between tiles aside): it
//     fails on an area more than 24 px wide and 24 px high;
//   - the order: the tiles' order in the page must be their rank order,
//     the best story's tile the biggest, and the order the eye takes (top
//     to bottom, then left to right) the one expected for the layout and
//     the block's size (readingOrder);
//   - the blank space inside each tile: the highest stretch of a tile with
//     nothing in it (its cover counts as filled) must be at most 120 px,
//     about four lines of body text.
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
const blankLimit = 120;

// The reading order of a block of size stories in layout (1–3): the ranks
// of its tiles top to bottom, then left to right. The blocks of seven are
// the design system's; the shorter ones read in rank order, but for layout
// 2's first row, where the feature is on the right as in its block of
// seven. In one column every block reads in rank order.
const sevens = { 1: [1, 4, 5, 3, 2, 6, 7], 2: [2, 1, 3, 4, 5, 6, 7], 3: [1, 2, 3, 4, 5, 6, 7] };
function readingOrder(layout, size, oneColumn) {
    const ranks = Array.from({ length: size }, (_, i) => i + 1);
    if (oneColumn) return ranks;
    if (size === 7) return sevens[layout];
    if (layout === 2 && size >= 2) return [2, 1, ...ranks.slice(2)];
    return ranks;
}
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
    // The highest stretch of a tile with nothing in it: between its leaf
    // elements (text, icons, pictures), its cover counting as one block.
    const blank = (tile) => {
        const box = tile.getBoundingClientRect();
        const spans = [...tile.querySelectorAll('*')]
            .filter((el) => el.classList.contains('ng-cover') || (!el.closest('.ng-cover') && el.children.length === 0))
            .map((el) => el.getBoundingClientRect())
            .filter((b) => b.width > 0 && b.height > 0)
            .map((b) => [b.top, b.bottom])
            .sort((a, b) => a[0] - b[0]);
        let reached = box.top;
        let most = 0;
        for (const [top, bottom] of spans) {
            most = Math.max(most, top - reached);
            reached = Math.max(reached, bottom);
        }
        return Math.round(Math.max(most, box.bottom - reached));
    };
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
        // Top to bottom, then left to right (a few px of rounding aside).
        const visual = tiles
            .map((t, i) => ({ rank: i + 1, top: Math.round(t.top / 4), left: t.left }))
            .sort((a, b) => a.top - b.top || a.left - b.left)
            .map((t) => t.rank);
        const blanks = [...grid.children].map(blank);
        return {
            name: section.dataset.case,
            holes: holes.filter((h) => h.width > limit && h.height > limit),
            biggest,
            orderOk,
            oneColumn,
            visual,
            blanks,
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
        for (const b of blocks) {
            const [, layout, stories] = b.name.match(/layout (\d), (\d) stor/).map(Number);
            b.expected = readingOrder(layout, stories, b.oneColumn);
            b.readingOk = b.visual.join(',') === b.expected.join(',');
            b.blank = Math.max(...b.blanks);
        }
        const bad = blocks.filter((b) => b.holes.length > 0 || !b.orderOk || !b.readingOk || b.blank > blankLimit);
        const worst = blocks.reduce((a, b) =>
            b.biggest.width * b.biggest.height > a.biggest.width * a.biggest.height ? b : a,
        );
        const blankest = blocks.reduce((a, b) => (b.blank > a.blank ? b : a));
        console.log(
            `${size.name.padEnd(6)} ${blocks.length} blocks, ${bad.length} with holes, out of order or blank inside; ` +
                `largest empty area ${worst.biggest.width}×${worst.biggest.height} px (${worst.name}); ` +
                `most blank inside a tile ${blankest.blank} px (${blankest.name}, rank ${blankest.blanks.indexOf(blankest.blank) + 1})`,
        );
        for (const b of bad) {
            failures++;
            const hole = b.holes[0];
            const problems = [];
            if (!b.orderOk) problems.push('tiles out of rank order');
            if (!b.readingOk) problems.push(`reads ${b.visual.join(',')}, want ${b.expected.join(',')}`);
            if (b.blank > blankLimit) problems.push(`${b.blank} px blank inside rank ${b.blanks.indexOf(b.blank) + 1}`);
            if (hole) problems.push(`empty ${hole.width}×${hole.height} px at ${hole.x},${hole.y} of the block`);
            console.log(`  ${b.name}: ${problems.join('; ')}`);
            if (process.env.SHOTS) {
                const file = `${process.env.SHOTS}/${size.name}-${b.name.replace(/[^a-z0-9]+/gi, '-')}.png`;
                await page.locator(`[data-case="${b.name}"]`).screenshot({ path: file });
            }
        }
        await page.close();
    }
    await browser.close();
    if (failures > 0) {
        console.error(
            `${failures} blocks with an empty area over ${limit} px, out of order or over ${blankLimit} px blank inside a tile.`,
        );
        process.exit(1);
    }
    console.log(
        `No block has an empty area over ${limit} px or a tile over ${blankLimit} px blank inside, and every block reads in order.`,
    );
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
