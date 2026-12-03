/**
 * Phone layout verification in a real engine.
 *
 * jsdom does no layout, so the unit tests can only assert which regions are in
 * the document and which carry `hidden`. That leaves the actual claim unchecked:
 * that at 360px one pane fills the screen instead of two panes fighting over it.
 * Only a real browser can measure that.
 *
 * It also checks the thing most likely to regress silently. The desktop layout
 * is the one people look at every day, so a phone bug is found late; a desktop
 * bug caused by the phone work is found immediately. Both widths are therefore
 * measured in one run.
 *
 *   node scripts/mobile-check.mjs [--base http://127.0.0.1:7777]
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
const base = flag('base', 'http://127.0.0.1:7777');
const shotDir = path.resolve('browser-check');
mkdirSync(shotDir, { recursive: true });

// A Pixel-class phone. Narrow enough to be the real constraint: the sidebar
// alone is 300 of these 360 pixels.
const PHONE = { width: 360, height: 800 };
const DESKTOP = { width: 1440, height: 900 };

/**
 * The sidebar's width in real pixels.
 *
 * `w-80` is 20rem, and the library's tokens set the root font to 15px rather
 * than the browser default of 16, so the column has always been 300px and never
 * the 320 the class name suggests. Measured against the value the app actually
 * had before any of this work, so a passing check means "unchanged" rather than
 * "matches a number someone assumed".
 */
const SIDEBAR = 300;

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const browser = await chromium.launch();

/** Anything actually painted, as opposed to merely present in the DOM. */
async function visibleBox(page, selector) {
  const el = page.locator(selector).first();
  if (!(await el.count())) return null;
  if (!(await el.isVisible().catch(() => false))) return null;
  return el.boundingBox();
}

async function firstSessionId(page) {
  return page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const r = await fetch('/api/v1/sessions?limit=50&sinceHours=0&sort=size', {
      headers: { Authorization: `Bearer ${token}` },
    });
    return ((await r.json()).items ?? [])[0]?.sessionId ?? '';
  });
}

// ---------------------------------------------------------------- phone

console.log('=== at 360x800, the list is the whole screen');
const phone = await browser.newContext({
  viewport: PHONE,
  // Without this the engine lays out as a desktop at a small size, which is not
  // what an Android webview does and would let a broken layout pass.
  isMobile: true,
  hasTouch: true,
  deviceScaleFactor: 3,
});
const p = await phone.newPage();
const phoneErrors = [];
p.on('pageerror', (e) => phoneErrors.push(e.message));

await p.goto(base, { waitUntil: 'networkidle' });
await signIn(p, { name: 'mobile-check' });
await p.waitForTimeout(1500);

const listBox = await visibleBox(p, 'aside[aria-label="Sessions"]');
check('the session list is shown', Boolean(listBox));
check(
  'it uses the full width rather than a 320px column',
  Boolean(listBox) && listBox.width >= PHONE.width - 2,
  listBox ? `${Math.round(listBox.width)}px of ${PHONE.width}` : 'not visible',
);

// Nothing may spill sideways: a horizontal scrollbar on a phone is the classic
// symptom of a desktop layout that was merely shrunk.
const overflow = await p.evaluate(() => ({
  doc: document.documentElement.scrollWidth,
  win: window.innerWidth,
}));
check(
  'the page does not scroll sideways',
  overflow.doc <= overflow.win + 1,
  `content ${overflow.doc}px in a ${overflow.win}px window`,
);
await p.screenshot({ path: path.join(shotDir, 'mobile-list.png') });

console.log('\n=== opening a session replaces the list');
const target = await firstSessionId(p);
if (!target) {
  check('a session exists to open', false, 'none returned by the API');
} else {
  await p.goto(`${base}/s/${encodeURIComponent(target)}`, { waitUntil: 'networkidle' });
  await p.waitForTimeout(3000);

  const listAfter = await visibleBox(p, 'aside[aria-label="Sessions"]');
  check('the list is no longer taking width', listAfter === null || listAfter.width < 1,
    listAfter ? `${Math.round(listAfter.width)}px` : 'hidden');

  const main = await visibleBox(p, 'main');
  check(
    'the session fills the screen',
    Boolean(main) && main.width >= PHONE.width - 2,
    main ? `${Math.round(main.width)}px of ${PHONE.width}` : 'not visible',
  );

  // The reason the panel is a sheet rather than a column here: 19rem of a 360px
  // screen would leave about sixty pixels of transcript.
  const panel = await visibleBox(p, '[data-testid="session-panel"]');
  check('the details panel is not covering the transcript', panel === null, panel ? 'open' : '');

  const back = p.getByLabel('Back to sessions');
  check('there is a way back to the list', await back.isVisible().catch(() => false));
  const backBox = await visibleBox(p, '[aria-label="Back to sessions"]');
  check(
    'the back control is a thumb-sized target',
    Boolean(backBox) && backBox.width >= 40 && backBox.height >= 40,
    backBox ? `${Math.round(backBox.width)}x${Math.round(backBox.height)}` : 'not visible',
  );
  await p.screenshot({ path: path.join(shotDir, 'mobile-session.png') });

  if (await back.isVisible().catch(() => false)) {
    await back.click();
    await p.waitForTimeout(1200);
    const listBack = await visibleBox(p, 'aside[aria-label="Sessions"]');
    check('going back returns to the list', Boolean(listBack) && listBack.width > 300,
      listBack ? `${Math.round(listBack.width)}px` : 'not visible');
  }

  // The header is the densest row in the app and the first thing to break at
  // this width. A few wrapped lines are fine; a third of the screen is not.
  const header = await visibleBox(p, 'header');
  check(
    'the header does not eat the screen',
    Boolean(header) && header.height <= 160,
    header ? `${Math.round(header.height)}px tall` : 'not visible',
  );
}

check('no page errors on the phone', phoneErrors.length === 0, phoneErrors.join(' | '));
await phone.close();

// -------------------------------------------------------------- desktop

console.log('\n=== at 1440x900, nothing changed');
const desktop = await browser.newContext({ viewport: DESKTOP });
const d = await desktop.newPage();
const deskErrors = [];
d.on('pageerror', (e) => deskErrors.push(e.message));

await d.goto(base, { waitUntil: 'networkidle' });
await signIn(d, { name: 'mobile-check' });
await d.waitForTimeout(1500);

const deskList = await visibleBox(d, 'aside[aria-label="Sessions"]');
check(
  'the sidebar is still its usual column',
  Boolean(deskList) && Math.abs(deskList.width - SIDEBAR) <= 2,
  deskList ? `${Math.round(deskList.width)}px, want ${SIDEBAR}` : 'not visible',
);

const deskTarget = await firstSessionId(d);
if (deskTarget) {
  await d.goto(`${base}/s/${encodeURIComponent(deskTarget)}`, { waitUntil: 'networkidle' });
  await d.waitForTimeout(3000);

  const stillThere = await visibleBox(d, 'aside[aria-label="Sessions"]');
  check(
    'the sidebar stays open beside an opened session',
    Boolean(stillThere) && Math.abs(stillThere.width - SIDEBAR) <= 2,
    stillThere ? `${Math.round(stillThere.width)}px` : 'hidden — the phone layout leaked upward',
  );

  const deskPanel = await visibleBox(d, '[data-testid="session-panel"]');
  check(
    'the details panel is a real column, not an overlay',
    Boolean(deskPanel) && deskPanel.width > 250,
    deskPanel ? `${Math.round(deskPanel.width)}px` : 'not visible',
  );

  // If the panel had stayed absolutely positioned it would sit on top of the
  // transcript instead of beside it, which a width check alone would not catch.
  const transcript = await visibleBox(d, 'main');
  check(
    'the panel sits beside the transcript rather than over it',
    Boolean(deskPanel) && Boolean(transcript) && deskPanel.x >= transcript.x,
    deskPanel && transcript ? `panel at x=${Math.round(deskPanel.x)}` : 'unknown',
  );

  check(
    'no Back control, because the list never left',
    !(await d.getByLabel('Back to sessions').isVisible().catch(() => false)),
  );
  await d.screenshot({ path: path.join(shotDir, 'mobile-check-desktop.png') });
}

check('no page errors on the desktop', deskErrors.length === 0, deskErrors.join(' | '));
await desktop.close();

await browser.close();
console.log(failures === 0 ? '\nMOBILE CHECK PASSED' : `\nMOBILE CHECK FAILED (${failures} problems)`);
process.exit(failures === 0 ? 0 : 1);
