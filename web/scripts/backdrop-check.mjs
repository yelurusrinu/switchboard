/**
 * The page backdrop, in a real browser.
 *
 * The library ships two abstract SVGs and the app used neither, so every surface
 * sat on flat grey. That is not only a look: `.card` is translucent over a 12px
 * backdrop blur, and frosted glass over nothing is just a slightly wrong grey.
 *
 * A DOM assertion cannot prove any of this, because the interesting failures are
 * all "the rule exists but nothing is visible": a wrong z-index, a shell that
 * still paints `bg-bg` over the top, a dev-server 403 on the symlinked asset, or
 * a variant that never changes with the theme. So this samples actual pixels.
 *
 *   node scripts/backdrop-check.mjs [--base http://127.0.0.1:7788]
 */
import { chromium } from 'playwright';
import { mkdirSync } from 'node:fs';
import path from 'node:path';
import { signIn } from './lib/sign-in.mjs';

const args = process.argv.slice(2);
const flag = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const base = flag('base', 'http://127.0.0.1:7788');
const shotDir = path.resolve('browser-check');
mkdirSync(shotDir, { recursive: true });

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

/**
 * How much colour variation a screenshot region actually contains.
 *
 * The backdrop is a mesh of teal and cyan blooms over a base tone, so a region
 * showing it has a spread of hues. A flat fill has none. This is the assertion
 * that a CSS-rule check cannot make: it fails when the rule is present but
 * something paints over it.
 */
async function regionSpread(page, clip) {
  const shot = await page.screenshot({ clip });
  return page.evaluate(async (bytes) => {
    const blob = new Blob([new Uint8Array(bytes)], { type: 'image/png' });
    const bitmap = await createImageBitmap(blob);
    const canvas = document.createElement('canvas');
    canvas.width = bitmap.width;
    canvas.height = bitmap.height;
    const ctx = canvas.getContext('2d');
    ctx.drawImage(bitmap, 0, 0);
    const { data } = ctx.getImageData(0, 0, canvas.width, canvas.height);
    let rMin = 255, rMax = 0, gMin = 255, gMax = 0, bMin = 255, bMax = 0;
    let rSum = 0, gSum = 0, bSum = 0, n = 0;
    for (let i = 0; i < data.length; i += 4) {
      const [r, g, b] = [data[i], data[i + 1], data[i + 2]];
      rMin = Math.min(rMin, r); rMax = Math.max(rMax, r);
      gMin = Math.min(gMin, g); gMax = Math.max(gMax, g);
      bMin = Math.min(bMin, b); bMax = Math.max(bMax, b);
      rSum += r; gSum += g; bSum += b; n += 1;
    }
    return {
      spread: Math.max(rMax - rMin, gMax - gMin, bMax - bMin),
      mean: [rSum / n, gSum / n, bSum / n],
    };
  }, Array.from(shot));
}

const browser = await chromium.launch();
const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
const pageErrors = [];
page.on('pageerror', (e) => pageErrors.push(e.message));
// A 403 on the symlinked asset is the dev-server failure mode, and it is silent:
// the page renders, the backdrop simply is not there.
const badResponses = [];
page.on('response', (r) => {
  if (r.status() >= 400 && /\.svg/.test(r.url())) badResponses.push(`${r.status()} ${r.url()}`);
});

await page.goto(base, { waitUntil: 'networkidle' });

console.log('\n=== the signed-out screen');
// page-hero owns this screen, so the backdrop is not expected to be the thing
// showing. What must hold is that nothing 404s or 403s.
await signIn(page, { name: 'backdrop-check' });
await page.waitForSelector('[data-project-bucket]', { timeout: 30000 });

console.log('\n=== the backdrop layer exists and is behind the app');
const layer = await page.evaluate(() => {
  const s = getComputedStyle(document.body, '::before');
  return {
    image: s.backgroundImage,
    position: s.position,
    zIndex: s.zIndex,
    size: s.backgroundSize,
    events: s.pointerEvents,
  };
});
check('body::before carries an image', /url\(/.test(layer.image), layer.image.slice(0, 42));
check('it is a fixed layer', layer.position === 'fixed', layer.position);
check('it sits behind the app', Number(layer.zIndex) < 0, layer.zIndex);
check('it covers rather than tiles', layer.size === 'cover', layer.size);
// A full-viewport fixed layer that swallows clicks would break every control.
check('it does not intercept clicks', layer.events === 'none', layer.events);

console.log('\n=== it is actually visible, not just declared');
// Sample a point the backdrop genuinely reaches rather than one that looks like
// it should. The first version of this check sampled the sidebar's left edge,
// where session rows have their own borders and text: it reported "spread 193"
// with the backdrop deleted entirely, so it was measuring row chrome and proved
// nothing. This asks the page which points are transparent all the way down,
// then measures one of those.
const clearPoint = await page.evaluate(() => {
  for (let x = 340; x < window.innerWidth - 40; x += 40) {
    for (let y = 120; y < window.innerHeight - 120; y += 40) {
      const el = document.elementFromPoint(x, y);
      if (!el) continue;
      let node = el;
      let opaque = false;
      while (node && node !== document.body) {
        const bg = getComputedStyle(node).backgroundColor;
        if (bg && bg !== 'rgba(0, 0, 0, 0)' && !/, 0\)$/.test(bg)) { opaque = true; break; }
        node = node.parentElement;
      }
      if (!opaque) return { x, y };
    }
  }
  return null;
});
check('some region lets the backdrop through at all', clearPoint !== null,
  clearPoint ? `at ${clearPoint.x},${clearPoint.y}` : 'every surface is opaque');
if (clearPoint) {
  const open = await regionSpread(page, {
    x: clearPoint.x, y: clearPoint.y, width: 120, height: 120,
  });
  // A flat fill has a spread of 0. The mesh gradient is far above this.
  check('it shows texture there, not a flat fill', open.spread >= 6, `spread ${open.spread}`);
}

console.log('\n=== the transcript stays opaque');
// Deliberate: a wall of code over a gradient is a legibility cost. Open a
// session and confirm the reading column is flat.
// Sessions live inside project buckets that are collapsed by default, so the
// bucket has to be opened first. An earlier version of this check looked for a
// row straight away, found none, and reported "no sessions" on a database that
// had plenty.
const bucket = page.locator('[data-project-bucket]').first();
if (await bucket.isVisible().catch(() => false)) {
  if ((await bucket.getAttribute('aria-expanded')) !== 'true') await bucket.click();
  await page.waitForTimeout(800);
}
const firstSession = page.locator('[role="listitem"]').first();
if (await firstSession.isVisible().catch(() => false)) {
  await firstSession.click();
  await page.waitForTimeout(2500);
    const detail = page.locator('[data-session-id]').first();
    if (await detail.isVisible().catch(() => false)) {
      // Ask the DOM whether the surface is opaque rather than sampling pixels.
      // Two earlier pixel versions both measured transcript text instead of the
      // surface, once from the composer's keyboard hints and once from a wide
      // tool result, so the result swung between 0 and 234 run to run. Whether
      // the pane paints an opaque background is the actual claim, and it does
      // not depend on what the agent happened to write.
      const surface = await detail.evaluate((el) => {
        let node = el;
        while (node && node !== document.body) {
          const bg = getComputedStyle(node).backgroundColor;
          const alpha = bg.startsWith('rgba') ? Number(bg.split(',')[3]) : 1;
          if (bg !== 'rgba(0, 0, 0, 0)' && alpha >= 0.95) return { opaque: true, bg };
          node = node.parentElement;
        }
        return { opaque: false, bg: 'none' };
      });
      check('the transcript sits on an opaque surface, so text stays legible',
        surface.opaque, surface.bg);
    } else {
    check('a session opened for the transcript check', false, 'no detail pane');
  }
} else {
  // Never pass silently for want of data: an empty database means this check
  // proved nothing, and saying so is the point.
  check('a session was available to open', false, 'no sessions in the list');
}

console.log('\n=== the backdrop follows the theme');
const readBackdrop = () => page.evaluate(() => getComputedStyle(document.body, '::before').backgroundImage);
// Measured where the backdrop actually shows. Comparing at a point covered by
// an opaque surface would compare the palette, not the backdrop, and would pass
// with no backdrop at all.
const themeSample = clearPoint ?? { x: 340, y: 300 };
const sampleMean = async () =>
  (await regionSpread(page, { x: themeSample.x, y: themeSample.y, width: 120, height: 120 })).mean;

await page.getByRole('button', { name: /account/i }).first().click();
await page.waitForTimeout(400);
await page.getByRole('radio', { name: /^Light/ }).click();
await page.waitForTimeout(700);
await page.keyboard.press('Escape');
await page.waitForTimeout(300);
const lightImage = await readBackdrop();
const lightMean = await sampleMean();
await page.screenshot({ path: path.join(shotDir, 'backdrop-light.png') });

await page.getByRole('button', { name: /account/i }).first().click();
await page.waitForTimeout(400);
await page.getByRole('radio', { name: /^Dark/ }).click();
await page.waitForTimeout(700);
await page.keyboard.press('Escape');
await page.waitForTimeout(300);
const darkImage = await readBackdrop();
const darkMean = await sampleMean();
await page.screenshot({ path: path.join(shotDir, 'backdrop-dark.png') });

check('the two themes use different backdrops', lightImage !== darkImage);
// The decisive one: a variant that is declared but never repaints is the exact
// bug a string comparison alone would miss.
const lightLum = lightMean.reduce((a, b) => a + b, 0) / 3;
const darkLum = darkMean.reduce((a, b) => a + b, 0) / 3;
check('the light backdrop is actually lighter on screen', lightLum > darkLum + 30,
  `light ${lightLum.toFixed(0)} vs dark ${darkLum.toFixed(0)}`);

console.log('\n=== nothing broke');
check('no asset was refused or missing', badResponses.length === 0, badResponses.join(', '));
check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));

await browser.close();
console.log(`\n${failures === 0 ? 'all checks passed' : `${failures} check(s) failed`}`);
process.exit(failures === 0 ? 0 : 1);
