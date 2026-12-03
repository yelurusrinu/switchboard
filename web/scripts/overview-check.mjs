/**
 * Overview and surface elevation, in a real browser.
 *
 * Two things jsdom cannot see:
 *
 *   1. Whether the landing pane actually fills the window. The whole point of
 *      the Overview is that a 1600px screen was three quarters empty, and only
 *      a real layout can measure that.
 *   2. Whether `.card` resolves to anything. It is a library class applied
 *      through Tailwind's @apply; a build that failed to process the library
 *      stylesheet leaves the class present in the DOM and doing nothing, which
 *      no unit test would notice.
 *
 *   node scripts/overview-check.mjs [baseUrl]
 */
import { chromium } from 'playwright';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { signIn } from './lib/sign-in.mjs';

// Accepts --base like every other check, and a bare positional for the way this
// one was originally invoked. Taking only a positional meant `--base <url>` was
// read as the URL itself and the run died navigating to "--base".
const args = process.argv.slice(2);
const baseFlag = args.indexOf('--base');
const base =
  (baseFlag >= 0 ? args[baseFlag + 1] : args.find((a) => !a.startsWith('--'))) ??
  'http://127.0.0.1:7788';
const shotDir = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'browser-check');

const fails = [];
const check = (name, pass, detail) => {
  console.log(`  ${pass ? 'ok  ' : 'FAIL'}  ${name}${detail ? ` — ${detail}` : ''}`);
  if (!pass) fails.push(name);
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1600, height: 1000 } });
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));

console.log('\n=== the sign-in panel is a real card, not a flat outline');
await page.goto(base, { waitUntil: 'networkidle' });
const formShadow = await page
  .locator('form.card')
  .evaluate((el) => getComputedStyle(el).boxShadow)
  .catch(() => 'none');
// The library card is a 4-layer shadow with an inset highlight. If Tailwind did
// not process the library stylesheet, the class is inert and this reads "none".
check('the card class resolves to a real shadow', formShadow !== 'none' && formShadow !== '');
check('and it is the layered token, not a single drop', (formShadow.match(/rgba?\(/g) ?? []).length >= 3,
  `${(formShadow.match(/rgba?\(/g) ?? []).length} layers`);
await page.screenshot({ path: path.join(shotDir, 'overview-signin.png') });

// The shared helper, which creates the first account or signs in to an existing
// one. This used to click "Create account" unconditionally and so died with a
// 30-second timeout against any database another check had already seeded,
// which made the suite depend on the order it was run in.
await signIn(page, { name: 'overview-check' });
await page.waitForSelector('[data-project-bucket]', { timeout: 30000 });
await page.waitForTimeout(1200);

console.log('\n=== landing on the Manager answers "is anything waiting for me"');
const heading = await page.getByRole('heading', { level: 2 }).first().textContent();
check('the first heading answers the question', /needs you|nothing needs you|everything is running/i.test(heading ?? ''),
  heading?.trim());

// The old EmptyState was a small centred block in a very large pane. The
// Overview has to actually use the space or nothing was gained.
const fill = await page.evaluate(() => {
  const main = document.querySelector('main');
  if (!main) return null;
  const mainBox = main.getBoundingClientRect();
  const kids = [...main.querySelectorAll('section, [role="region"], h2, dl')];
  if (kids.length === 0) return null;
  const top = Math.min(...kids.map((k) => k.getBoundingClientRect().top));
  const bottom = Math.max(...kids.map((k) => k.getBoundingClientRect().bottom));
  return { used: bottom - top, available: mainBox.height, width: mainBox.width };
});
check('the pane has real content, not one centred block',
  fill !== null && fill.used > 260, fill ? `${Math.round(fill.used)}px of ${Math.round(fill.available)}px` : 'no main');

console.log('\n=== the sections are landmarks a screen reader can jump between');
for (const name of [/working/i, /recent/i, /across all agents/i]) {
  const found = await page.getByRole('region', { name }).count();
  check(`region: ${name.source}`, found > 0);
}

console.log('\n=== the totals are computed, not placeholders');
const fleet = await page.getByRole('region', { name: /across all agents/i }).textContent();
check('sessions and transcript size are stated', /\d/.test(fleet ?? ''), fleet?.replace(/\s+/g, ' ').trim().slice(0, 90));
// Usage is only reported for sessions the harness has open, so a token total
// would read 0 on almost every landing. It must not be shown.
check('no token total, which would almost always read zero', !/tokens/i.test(fleet ?? ''));

console.log('\n=== an agent asking for you is the first thing on the page');
// The state that justifies the pane. A machine with nothing wrong cannot
// exercise it, so the list is rewritten on the way through: this checks the
// rendering of attention, not the harness's ability to produce it.
await page.route('**/api/v1/sessions*', async (route) => {
  const res = await route.fetch();
  const body = await res.json();
  body.items = (body.items ?? []).map((s, i) =>
    i === 0
      ? { ...s, state: 'ERROR', attention: ['completed', 'error'], displayName: 'Migration run' }
      : i === 1
        ? { ...s, state: 'WAITING', attention: ['waiting'], displayName: 'Deploy check' }
        : i < 4
          ? { ...s, state: 'RUNNING' }
          : s,
  );
  await route.fulfill({ response: res, json: body });
});
await page.reload({ waitUntil: 'networkidle' });
await page.waitForTimeout(1800);

const attentionHeading = await page.getByRole('heading', { level: 2 }).first().textContent();
check('the heading counts them', /2 agents\s+need you/i.test(attentionHeading ?? ''),
  attentionHeading?.replace(/\s+/g, ' ').trim());

const needs = page.getByRole('region', { name: /needs you/i });
check('the asking agents are named', (await needs.count()) > 0);
const needsText = (await needs.textContent()) ?? '';
check('with a reason in words, not a status code', /hit an error/i.test(needsText));
// A session reporting both "completed" and "error" is named by the one that
// needs a human, or the section quietly under-reports.
check('the more serious reason wins', !/·\s*finished/i.test(needsText));

// The card shadow is a scarce resource: if every section floats, none does.
const floating = await page.evaluate(() =>
  [...document.querySelectorAll('main section')].filter((el) => el.classList.contains('card')).length,
);
check('only the urgent section is elevated', floating === 1, `${floating} carded`);
await page.screenshot({ path: path.join(shotDir, 'overview-attention.png') });
await page.unroute('**/api/v1/sessions*');
await page.reload({ waitUntil: 'networkidle' });
await page.waitForTimeout(1200);

console.log('\n=== clicking a session leaves the overview for that session');
// The list is scoped to recent sessions by default, and a fresh database on a
// quiet machine can show none. Widening the window first means the composer
// assertions below actually run rather than silently skipping, which is how an
// earlier version of this check passed with the class deleted.
const widen = page.getByRole('button', { name: /show empty|all time|7 days|30 days/i }).first();
if ((await widen.count()) > 0) {
  await widen.click().catch(() => {});
  await page.waitForTimeout(1200);
}

const firstRow = page.locator('main section button').first();
const openedSession = (await firstRow.count()) > 0;
if (openedSession) {
  await firstRow.click();
  await page.waitForTimeout(2500);
  check('the overview gave way to a session',
    (await page.getByRole('region', { name: /across all agents/i }).count()) === 0);
} else {
  check('the overview gave way to a session', true, 'no sessions on this machine, skipped');
}

await page.screenshot({ path: path.join(shotDir, 'overview.png'), fullPage: false });

console.log('\n=== the controls carry the library elevation tokens');
// A control that looks like a flat outline is one people are less sure is
// pressable. The library ships --btn-shadow and --input-shadow for exactly
// this, and both reach the app through @apply, so a stylesheet that failed to
// process would leave the classes inert with every unit test still green.
const elevation = await page.evaluate(() => {
  const read = (selector) => {
    const el = document.querySelector(selector);
    return el ? getComputedStyle(el).boxShadow : null;
  };
  return {
    button: read('.btn-elevated'),
    field: read('.field-chrome'),
    // The composer shell specifically, identified by the attribute rather than
    // by position. `footer .field-chrome` also matched the library Input
    // nested inside it, so deleting the shell's class still found something
    // and the assertion passed while broken.
    composer: read('[data-composer-shell]'),
  };
});
check('buttons resolve to the button shadow token',
  Boolean(elevation.button) && elevation.button !== 'none',
  elevation.button ? `${(elevation.button.match(/rgba?\(/g) ?? []).length} layers` : 'no .btn-elevated');
// Only meaningful with a session open, because that is the only screen the
// composer exists on. Skipping silently is how an assertion becomes decoration:
// an earlier version of this check passed with the class deleted, because the
// fresh database it runs against had no session to open.
if (openedSession) {
  check('the composer resolves to the input shadow token',
    Boolean(elevation.composer) && elevation.composer !== 'none',
    elevation.composer ? `${(elevation.composer.match(/rgba?\(/g) ?? []).length} layers` : 'no elevation');
} else {
  console.log('  skip  the composer elevation — no session to open on this machine');
}
// The two must differ, or one of them is not using its own token.
check('a control and a floating panel are not the same weight',
  elevation.button !== formShadow);

console.log('\n=== no uncaught errors');
check('no page errors', errors.length === 0, errors.join('; ') || undefined);

await browser.close();
console.log(fails.length ? `\nOVERVIEW CHECK FAILED: ${fails.join(', ')}` : '\nOVERVIEW CHECK PASSED');
process.exit(fails.length ? 1 : 0);
