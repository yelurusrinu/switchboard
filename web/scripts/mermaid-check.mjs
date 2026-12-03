/**
 * A ```mermaid fence draws a diagram, once, and then stops.
 *
 * Two claims, both of which need a real browser. jsdom has no SVG layout
 * engine, so Mermaid produces nothing there and an assertion waiting for an
 * `<svg>` fails for a reason unrelated to the code. And a flicker is a
 * question about *when* the DOM settles, which jsdom cannot answer at all.
 *
 * The second claim is why this exists. The first version of MermaidDiagram
 * drew the diagram, set state, and was remounted by the transcript — whose
 * rows are built with an inline `renderEntry`, so every parent render makes a
 * new element type — which re-ran the effect, which drew it again. 164 SVG
 * insertions and 37,000 DOM mutations in five seconds, never settling. On
 * screen that is a flickering transcript.
 *
 *   node scripts/mermaid-check.mjs [--base http://127.0.0.1:5173]
 *
 * Needs the probe page at /mermaid-probe.html, which renders a transcript with
 * a diagram in the middle of it.
 */
import { chromium } from 'playwright';

const args = process.argv.slice(2);
const base = args.includes('--base') ? args[args.indexOf('--base') + 1] : 'http://127.0.0.1:5173';

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1200, height: 900 } });
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));

// Installed before the page runs, so the whole settle is recorded rather than
// whatever is left once things are quiet.
await page.addInitScript(() => {
  window.__buckets = {};
  const start = () =>
    new MutationObserver((records) => {
      const second = Math.floor(performance.now() / 1000);
      window.__buckets[second] = (window.__buckets[second] ?? 0) + records.length;
    }).observe(document.body, { childList: true, subtree: true, attributes: true });
  if (document.body) start();
  else document.addEventListener('DOMContentLoaded', start);
});

await page.goto(`${base}/mermaid-probe.html`, { waitUntil: 'domcontentloaded' });
await page.waitForTimeout(9000);

const state = await page.evaluate(() => ({
  buckets: window.__buckets,
  svgs: document.querySelectorAll('svg').length,
  text: document.body.textContent ?? '',
}));

check('the fence became a diagram', state.svgs >= 1, `${state.svgs} svg`);
check('the arrow syntax is gone from the page', !state.text.includes('-->|'));

/**
 * Quiet well after first paint.
 *
 * Seconds 5 to 8, not "the last three seconds": an earlier version of this
 * check summed the highest bucket keys, which are the *only* keys when the
 * page settles early, so it reported a settled page as looping.
 */
const late = [5, 6, 7, 8].reduce((n, k) => n + (state.buckets[k] ?? 0), 0);
check('the DOM stops changing once drawn', late === 0, `${late} mutations in seconds 5-8`);

check('no page errors', errors.length === 0, errors.slice(0, 2).join(' | '));

await page.screenshot({ path: 'browser-check/mermaid.png' });
await browser.close();

console.log(failures ? `\n${failures} check(s) failed` : '\nall checks passed');
process.exitCode = failures ? 1 : 0;
