/**
 * Checks the rename/archive actions on a SIDEBAR ROW.
 *
 * The detail-pane header already had these, but the row is where a user looks
 * first, and it had no actions at all. This drives the row menu with a real mouse
 * and confirms the change reaches jcode, not just the local cache.
 *
 * SAFETY: renames and archives, so it acts only on a session it creates itself.
 */
import { chromium } from 'playwright';
import { signIn } from './lib/sign-in.mjs';

// Accepts --base like every other check, and a bare positional for the way this
// one was originally invoked. Taking only a positional meant `--base <url>` was
// read as the URL itself, which failed as "Cannot navigate to invalid URL".
const args = process.argv.slice(2);
const baseFlag = args.indexOf('--base');
const base =
  (baseFlag >= 0 ? args[baseFlag + 1] : args.find((a) => !a.startsWith('--'))) ??
  'http://127.0.0.1:7814';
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

/** Read a session's server-side record, so assertions do not trust the UI. */
const fetchSession = (id) =>
  page.evaluate(async (sessionId) => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch('/api/v1/sessions?limit=500&sinceHours=0&includeArchived=true', {
      headers: { Authorization: `Bearer ${token}` },
    });
    const body = await response.json();
    return (body.items ?? []).find((item) => item.sessionId === sessionId) ?? null;
  }, id);

try {
  step('1. sign in and create a session of our own');
  await page.goto(base, { waitUntil: 'networkidle' });
  // The shared helper: "Create administrator" was the pasted-token sign-in and
  // no longer exists.
  await signIn(page, { name: 'row-actions-check' });
  // Wait for the sidebar itself, not for a session row: with a narrow default
  // recency window there may be no rows yet, and this check creates its own.
  await page.waitForSelector('text=By project', { timeout: 30000 });

  const ownId = await page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch('/api/v1/sessions', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ workingDir: '/tmp', prompt: '' }),
    });
    return (await response.json()).sessionId ?? '';
  });
  check('a scratch session was created', Boolean(ownId), ownId);
  if (!ownId) throw new Error('refusing to act on a session we did not create');

  // A session created a moment ago has no exchange in it yet, so the sidebar's
  // "never used" filter hides it, correctly: that filter is what keeps 1,500
  // tooling artefacts out of the list. This check makes its own session, so it
  // has to ask for those to be shown.
  await page.getByRole('button', { name: /more filters/i }).click();
  await page.getByRole('menuitem', { name: /show never-used sessions/i }).click();
  await page.waitForTimeout(800);

  // And widen the recency window. A session made seconds ago is inside "3 days",
  // but the window is applied to the id's timestamp and the sidebar was showing
  // "0 of 0", so both filters have to be opened for a freshly created session to
  // be reachable at all. The window dropdown is the second control in the
  // sidebar; neither carries a label.
  await page.locator('aside button').nth(1).click();
  await page.waitForTimeout(300);
  await page.getByRole('option', { name: 'All time' }).click();
  await page.waitForTimeout(800);

  // Search brings our session into view without depending on sort order.
  await page.getByLabel('Search sessions').fill(ownId);
  const row = page.locator(`[data-session-row="${ownId}"]`);
  const appeared = await row
    .waitFor({ state: 'visible', timeout: 15000 })
    .then(() => true)
    .catch(() => false);

  if (!appeared) {
    // jcode does not persist a session until something is said in it: probed
    // directly, three sessions created through create_session were absent from
    // list_sessions twenty seconds later and had no file on disk. The Manager
    // cannot show what the harness will not list, so this check has nothing to
    // act on. Reported rather than passed, because "we could not test it" and
    // "it works" are different answers.
    check('the created session was listed by jcode', false,
      'create_session returns an id for a session jcode does not list until it is used');
    throw new Error('cannot exercise row actions: the scratch session is not listed');
  }

  step('2. the row exposes its actions on hover');
  await row.hover();
  // Direct icon buttons now, not a menu behind an extra click.
  const renameButton = row.getByRole('button', { name: /^rename /i });
  const archiveButton = row.getByRole('button', { name: /^archive /i });
  check('the row has a rename button', await renameButton.isVisible());
  check('the row has an archive button', await archiveButton.isVisible());

  // Iconify renders an empty <svg> for an unknown name instead of throwing, so a
  // typo would ship as an invisible control that still passes a visibility check.
  const iconGeometry = await page.evaluate(() => {
    const measure = (needle) => {
      const button = [...document.querySelectorAll('button[aria-label]')].find((b) =>
        (b.getAttribute('aria-label') ?? '').toLowerCase().startsWith(needle));
      if (!button) return { needle, found: false };
      const svg = button.querySelector('svg');
      const box = button.getBoundingClientRect();
      return {
        needle,
        found: true,
        shapes: svg ? svg.querySelectorAll('path, circle, rect, g').length : 0,
        w: Math.round(box.width),
        h: Math.round(box.height),
      };
    };
    return [measure('rename'), measure('archive')];
  });
  for (const icon of iconGeometry) {
    check(`the ${icon.needle} icon actually drew`, icon.found && icon.shapes > 0,
      icon.found ? `${icon.shapes} shapes in ${icon.w}x${icon.h}` : 'button not found');
    // 24x24 is the usual minimum for a pointer target; these were 8x18 as text.
    check(`the ${icon.needle} button is a real target`, icon.w >= 24 && icon.h >= 24,
      icon.found ? `${icon.w}x${icon.h}` : '');
  }

  step('3. rename from the row');
  await renameButton.click();
  // Using an action must not also open the session.
  check('using an action did not open the session', !(await page.locator('textarea').isVisible().catch(() => false)));
  const field = page.getByLabel('New session name');
  await field.waitFor({ state: 'visible', timeout: 10000 });
  check('a rename dialog appeared', await field.isVisible());

  const newName = `Row rename ${Date.now().toString().slice(-5)}`;
  await field.fill(newName);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.waitForTimeout(3000);

  const renamed = await fetchSession(ownId);
  check('jcode recorded the new title', renamed?.title === newName, renamed?.title ?? '(none)');
  check('the row shows the new name', (await row.innerText()).includes(newName));

  step('4. archive from the row');
  await row.hover();
  await row.getByRole('button', { name: /^archive /i }).click();

  const dialog = page.locator('[role="dialog"]').filter({ hasText: /Archive "/ }).first();
  await dialog.waitFor({ state: 'visible', timeout: 10000 });
  const dialogText = await dialog.innerText();
  check('a confirmation names the session', dialogText.includes(newName), newName);
  check('it says the transcript is kept', /transcript is kept/i.test(dialogText));

  await page.getByRole('button', { name: 'Archive', exact: true }).click();
  await page.waitForTimeout(3000);

  const archived = await fetchSession(ownId);
  check('the session is archived, not deleted', archived?.archived === true);

  step('5. restore it from the row');
  // Archived sessions are hidden by default; the "Archived" switch is the only way
  // back, and without it the Restore action on the row would be unreachable.
  await page.getByText('Archived', { exact: true }).click();
  await page.getByLabel('Search sessions').fill(ownId);
  await page.waitForTimeout(1500);

  const stillListed = await row.isVisible().catch(() => false);
  if (stillListed) {
    await row.hover();
    const restore = row.getByRole('button', { name: /^restore /i });
    check('an archived row offers Restore', await restore.isVisible());
    await restore.click();
    await page.waitForTimeout(2500);
    const back = await fetchSession(ownId);
    check('the session came back', back?.archived === false);
  } else {
    // With the Archived switch on, the row must be here. If it is not, the
    // archived session is unreachable and Restore cannot be used at all.
    check('an archived session is reachable via the Archived switch', false);
  }

  await page.screenshot({ path: 'browser-check/row-actions.png' });
  check('no uncaught page errors', errors.length === 0, errors[0] ?? '');

  step('6. clean up');
  const cleaned = await page.evaluate(async (id) => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch(`/api/v1/sessions/${encodeURIComponent(id)}/archive`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    });
    return response.ok;
  }, ownId);
  check('the scratch session was archived', cleaned);
} catch (error) {
  console.log(`\nunexpected failure: ${error.message}`);
  await page.screenshot({ path: 'browser-check/row-actions-error.png' }).catch(() => {});
  failures += 1;
} finally {
  await browser.close();
}

console.log(failures === 0 ? '\nROW ACTIONS CHECK PASSED' : `\nROW ACTIONS CHECK FAILED (${failures} problems)`);
process.exit(failures === 0 ? 0 : 1);
