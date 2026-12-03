/**
 * The app is a fixed-height shell: the sidebar, the main pane, and the right
 * pane scroll, and the window itself never does.
 *
 * It regressed invisibly. `sr-only` is `position:absolute`, and the scroll
 * containers were `position:static`, so that offscreen text had no positioned
 * ancestor to resolve against and anchored to the page instead. Each hidden
 * label sat a little further down than the last, the document grew past the
 * viewport, and the window got a scrollbar with an empty gap below the app.
 *
 * Nothing about it was visible in a screenshot, and jsdom has no layout, so it
 * takes a real browser measuring documentElement.scrollHeight to see it.
 *
 *   node scripts/browser-check-scroll.mjs --base http://127.0.0.1:7777
 */
import { chromium } from 'playwright';
import { readFileSync, existsSync, writeFileSync, rmSync, mkdirSync } from 'node:fs';
import path from 'node:path';

const args = process.argv.slice(2);
const flag = (name, fallback = null) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const base = flag('base', 'http://127.0.0.1:7799');
const shotDir = path.resolve('browser-check');
mkdirSync(shotDir, { recursive: true });
const tokenFile = path.join(shotDir, '.token');

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

/** Every size the app is plausibly used at, including short windows. */
const VIEWPORTS = [
  { width: 1440, height: 900 },
  { width: 1280, height: 720 },
  { width: 1512, height: 820 },
  { width: 1440, height: 600 },
  { width: 1024, height: 768 },
];

const browser = await chromium.launch();
try {
  for (const viewport of VIEWPORTS) {
    step(`${viewport.width}x${viewport.height}`);
    const context = await browser.newContext({ viewport });
    const page = await context.newPage();

    await page.goto(base, { waitUntil: 'networkidle' });
    const createButton = page.getByRole('button', { name: /create administrator/i });
    if (await createButton.isVisible().catch(() => false)) {
      await page.getByLabel('Your name').fill('scroll-check');
      await createButton.click();
      await page.waitForTimeout(1500);
      const minted = await page.evaluate(() => localStorage.getItem('jcode-manager.token'));
      if (minted) writeFileSync(tokenFile, minted);
    } else if (existsSync(tokenFile)) {
      const saved = readFileSync(tokenFile, 'utf8').trim();
      await page.evaluate((value) => localStorage.setItem('jcode-manager.token', value), saved);
      await page.reload({ waitUntil: 'networkidle' });
      const stillSigningIn = await page.getByLabel('Access token').isVisible().catch(() => false);
      if (stillSigningIn) {
        rmSync(tokenFile, { force: true });
        await page.evaluate(() => localStorage.removeItem('jcode-manager.token'));
        await page.reload({ waitUntil: 'networkidle' });
      }
    } else {
      throw new Error(`No token at ${tokenFile}; run another browser check first.`);
    }
    await page.waitForSelector('aside', { timeout: 15000 });
    await page.waitForTimeout(1200);

    const overflow = async () =>
      page.evaluate(() => {
        const de = document.documentElement;
        // Content inside a scroller is *supposed* to extend past the viewport;
        // that is what scrolling is. Only elements no ancestor clips can push
        // the page itself taller, so those are the ones worth failing on.
        const escapes = (el) => {
          let a = el.parentElement;
          while (a && a !== document.body) {
            const o = getComputedStyle(a);
            if (o.overflowY !== 'visible' || o.overflowX !== 'visible') return false;
            a = a.parentElement;
          }
          return true;
        };
        const loose = [...document.querySelectorAll('*')]
          .filter((e) => e.getBoundingClientRect().bottom > innerHeight + 1 && escapes(e))
          .map((e) => ({
            tag: e.tagName,
            cls: String(e.className).slice(0, 60),
            bottom: Math.round(e.getBoundingClientRect().bottom),
          }));
        return { over: de.scrollHeight - de.clientHeight, vh: innerHeight, loose };
      });

    const home = await overflow();
    check('dashboard does not scroll the window', home.over === 0, `overflow ${home.over}px`);
    check(
      'nothing unclipped extends below the dashboard viewport',
      home.loose.length === 0,
      home.loose.length ? JSON.stringify(home.loose.slice(0, 3)) : '',
    );

    // A session page: a different pane arrangement, and the transcript is the
    // tallest content in the app.
    const row = page.locator('aside a[href*="/sessions/"], aside button').first();
    if ((await row.count()) > 0) {
      await row.click().catch(() => {});
      await page.waitForTimeout(3000);
      const detail = await overflow();
      check('session page does not scroll the window', detail.over === 0, `overflow ${detail.over}px`);
      check(
        'nothing unclipped extends below the session viewport',
        detail.loose.length === 0,
        detail.loose.length ? JSON.stringify(detail.loose.slice(0, 3)) : '',
      );
    }

    await context.close();
  }
} finally {
  await browser.close();
}

console.log(failures === 0 ? '\nAll scroll checks passed.' : `\n${failures} check(s) failed.`);
process.exit(failures === 0 ? 0 : 1);
