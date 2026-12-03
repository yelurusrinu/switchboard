/**
 * Escape-to-interrupt and `@` file mentions, in a real browser.
 *
 * The component tests prove the wiring under jsdom, which cannot prove three
 * things that matter here: that the built bundle actually ships the code, that
 * the window-level Escape handler survives the real event path (the first
 * attempt bound it to the textarea and only worked while the caret was inside,
 * which is exactly the case a jsdom test focusing the box could not catch), and
 * that the picker is visible rather than merely mounted.
 *
 * SAFETY: read-only. It types into a draft and dismisses menus. It never sends
 * a message, and never confirms an interrupt, so no agent is disturbed.
 *
 *   node scripts/composer-check.mjs [base-url]
 */
import { chromium } from 'playwright';
import { signIn } from './lib/sign-in.mjs';

const base = process.argv[2] ?? 'http://127.0.0.1:7777';
let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
const errors = [];
page.on('pageerror', (error) => errors.push(String(error)));

try {
  step('1. sign in and open a session working in this repository');
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'composer-check' });

  // `@` is only useful where there are files to offer, so this needs a session
  // whose working directory is this checkout.
  const target = await page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/sessions?limit=500&onlyActive=false&sinceHours=0', {
      headers: { Authorization: `Bearer ${token}` },
    });
    const body = await res.json();
    const here = (body.items ?? []).find((item) =>
      (item.workingDir ?? '').replace(/\/$/, '').endsWith('/jcode-manager'),
    );
    return here?.sessionId ?? null;
  });
  check('found a session in this repository', Boolean(target), target ?? 'none');
  if (!target) throw new Error('no session to check against');

  await page.goto(`${base}/s/${target}`, { waitUntil: 'networkidle' });
  const composer = page.locator('textarea').first();
  await composer.waitFor({ state: 'visible', timeout: 30_000 });

  step('2. `@` offers the project’s files');
  await composer.click();
  await composer.fill('');
  await composer.type('@insights');

  const picker = page.locator('[data-file-picker]');
  await picker.waitFor({ state: 'visible', timeout: 15_000 });
  // The panel appears with a "Looking for files…" line before the request
  // lands, so counting rows the moment it is visible races the response.
  const firstOption = picker.locator('[role="option"]').first();
  await firstOption.waitFor({ state: 'visible', timeout: 15_000 });
  const rows = await picker.locator('[role="option"]').count();
  check('the picker opens with matches', rows > 0, `${rows} rows`);

  const firstRow = (await firstOption.innerText())
    .replace(/\s+/g, ' ')
    .trim();
  check('rows name a real project file', /insights/i.test(firstRow), firstRow);

  step('3. choosing a file inserts its path');
  await firstOption.click();
  const inserted = await composer.inputValue();
  check(
    'the project-relative path replaces the token',
    /@\S*insights\S*/i.test(inserted),
    inserted.trim(),
  );
  check('the picker closes afterwards', !(await picker.isVisible()));

  step('4. the keyboard drives the picker without losing the caret');
  await composer.fill('');
  await composer.type('@insights');
  await picker.locator('[role="option"]').first().waitFor({ state: 'visible', timeout: 15_000 });
  await page.keyboard.press('ArrowDown');
  check(
    'a row is highlighted',
    (await picker.locator('[data-active="true"]').count()) === 1,
  );
  check(
    'the caret stays in the composer',
    await page.evaluate(() => document.activeElement?.tagName === 'TEXTAREA'),
  );

  step('4b. the picker handles the cases a single happy query cannot show');

  // A bare `@` must offer something, or the affordance is undiscoverable: a user
  // types the sigil first and only then knows what to narrow.
  await composer.fill('');
  await composer.type('@');
  await picker.locator('[role="option"]').first().waitFor({ state: 'visible', timeout: 15_000 });
  check(
    'a bare @ offers files before anything is typed',
    (await picker.locator('[role="option"]').count()) > 0,
  );

  // A query matching nothing must say so rather than showing a stale list from
  // the previous keystroke, which would invite choosing the wrong file.
  await composer.fill('');
  await composer.type('@zzzznosuchfile');
  await page.waitForTimeout(1200);
  const emptyRows = await picker.locator('[role="option"]').count();
  const emptyText = await picker.innerText();
  check(
    'an unmatched query says so instead of showing stale rows',
    emptyRows === 0 && /No file matches/i.test(emptyText),
    `${emptyRows} rows, "${emptyText.replace(/\s+/g, ' ').trim().slice(0, 60)}"`,
  );

  // A path fragment must work, since that is how a developer distinguishes two
  // files with the same name.
  await composer.fill('');
  await composer.type('@web/src/lib/api');
  await picker.locator('[role="option"]').first().waitFor({ state: 'visible', timeout: 15_000 });
  const pathMatch = await picker.locator('[role="option"]').first().innerText();
  check(
    'a path fragment finds the file',
    /api\.ts/i.test(pathMatch),
    pathMatch.replace(/\s+/g, ' ').trim(),
  );

  // An email address is not a mention; opening the picker there would fight the
  // user mid-sentence.
  await composer.fill('');
  await composer.type('mail me at someone@example.com');
  await page.waitForTimeout(600);
  check('an email address does not open the picker', !(await picker.isVisible()));

  // Noise directories must never be offered, however specifically asked for.
  await composer.fill('');
  await composer.type('@node_modules');
  await page.waitForTimeout(1200);
  check(
    'dependency directories are never offered',
    (await picker.locator('[role="option"]').count()) === 0,
  );
  await composer.fill('');

  step('5. Escape dismisses the picker before it reaches the agent');
  await page.keyboard.press('Escape');
  await picker.waitFor({ state: 'hidden', timeout: 5_000 }).catch(() => {});
  check('the picker closed', !(await picker.isVisible()));
  check(
    'no interrupt was offered',
    (await page.getByText(/stop this turn/i).count()) === 0,
  );

  step('6. Escape matches whether a turn is actually running');
  await composer.fill('');
  /**
   * Ask the UI whether it thinks a turn is running, not the API.
   *
   * The handler keys off the component's own `running`, which folds live events
   * over the snapshot, so it can legitimately differ from a separate API read
   * taken a moment earlier: a turn starting in between made this fail against a
   * session the API had just called idle. The menu item is rendered from that
   * same boolean, which makes it the honest oracle.
   */
  await page.getByRole('button', { name: /session actions/i }).click();
  const menuBefore = await page.locator('body').innerText();
  const isRunning = /Interrupt this turn/.test(menuBefore);
  await page.keyboard.press('Escape');
  await page.waitForTimeout(300);
  await composer.click();
  await page.keyboard.press('Escape');
  await page.waitForTimeout(300);
  const offered = (await page.getByText(/stop this turn/i).count()) > 0;
  check(
    isRunning
      ? 'a running turn is offered for interruption'
      : 'an idle session offers nothing to stop',
    offered === isRunning,
    `state=${isRunning ? 'RUNNING' : 'IDLE'} dialog=${offered}`,
  );
  // Dismiss without confirming: this check never stops a real agent.
  if (offered) {
    await page.keyboard.press('Escape');
    await page.waitForTimeout(200);
  }

  step('7. the session menu carries the interrupt action');
  await page.getByRole('button', { name: /session actions/i }).click();
  const menu = await page.locator('body').innerText();
  check(
    'interrupt is present, enabled or not',
    /Interrupt this turn|Nothing to interrupt/.test(menu),
  );
  await page.keyboard.press('Escape');

  step('8. the shortcut hints mention the new affordances');
  await page.getByRole('button', { name: /keyboard shortcuts/i }).hover();
  await page.waitForTimeout(300);
  const hints = await page.locator('body').innerText();
  check('the hints mention files', /files/i.test(hints));

  await page.screenshot({ path: '/tmp/composer-check.png' });
  console.log('\nscreenshot: /tmp/composer-check.png');
} finally {
  check('no uncaught page errors', errors.length === 0, errors.slice(0, 3).join(' | '));
  await browser.close();
}

if (failures) {
  console.error(`\n${failures} check(s) failed.`);
  process.exit(1);
}
console.log('\nAll composer checks passed.');
