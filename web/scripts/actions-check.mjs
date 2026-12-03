/**
 * Checks the session actions menu and live progress in a real browser.
 *
 * Three claims are under test, and each was broken before:
 *   1. Renaming a session from the header actually changes what the list shows.
 *   2. Archiving hides it, and it can be brought back.
 *   3. While a turn runs, the header stops saying "Idle".
 *
 * SAFETY: this renames, archives, and sends a prompt, so it must only ever act on
 * a session it created itself. An earlier version clicked the first row in the
 * sidebar and wrote into a real conversation that happened to be at the top.
 */
import { chromium } from 'playwright';

const base = process.argv[2] ?? 'http://127.0.0.1:7806';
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
  step('1. sign in');
  await page.goto(base, { waitUntil: 'networkidle' });
  const create = page.getByRole('button', { name: /create administrator/i });
  if (await create.isVisible().catch(() => false)) {
    await page.getByLabel('Your name').fill('actions-check');
    await create.click();
  }
  await page.waitForSelector('[data-session-row]', { timeout: 30000 });

  step('1b. create a throwaway session to act on');
  // Everything below mutates the session it operates on, so it must be ours.
  const ownId = await page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch('/api/v1/sessions', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ workingDir: '/tmp', prompt: '' }),
    });
    const body = await response.json();
    return body.sessionId ?? '';
  });
  check('a scratch session was created', Boolean(ownId), ownId);
  if (!ownId) throw new Error('refusing to continue without a session of our own');

  const ownRow = page.locator(`[data-session-row="${ownId}"]`);

  step('2. the sidebar defaults to a recent window, not everything');
  const countLine = await page.locator('text=/\\d+ of \\d+ sessions/').first().textContent();
  check('the count line names the window', /last/.test(countLine ?? ''), countLine?.trim());
  // Switches now, not text links: each is a persistent state rather than a jump.
  const disclosure = await page.getByText('Never-used', { exact: true }).first().isVisible();
  check('withheld sessions are disclosed, not hidden silently', disclosure);
  const archivedToggle = await page.getByText('Archived', { exact: true }).first().isVisible();
  check('archived sessions can be revealed', archivedToggle);

  step('3. open our own session');
  // The new session may sit outside the default recency window's first page, so
  // the search box is used to bring it into view rather than scrolling blindly.
  await page.getByPlaceholder(/search sessions/i).fill(ownId);
  await ownRow.waitFor({ state: 'visible', timeout: 15000 });
  await ownRow.click();
  await page.waitForSelector('[data-session-id]', { timeout: 30000 });
  const paneHeader = page.locator('[data-session-id] header').first();
  const before = (await paneHeader.innerText()).split('\n')[1] ?? '';
  console.log(`  opened "${before.trim()}"`);

  step('4. rename it from the actions menu');
  const trigger = page.getByRole('button', { name: /session actions/i }).first();
  check('an actions menu is present', await trigger.isVisible());
  await trigger.click();
  await page.getByText('Rename session', { exact: false }).first().click();

  const field = page.getByLabel('Session name');
  check('a name field appears', await field.isVisible());
  const newName = `Renamed ${Date.now().toString().slice(-5)}`;
  await field.fill(newName);
  await page.getByRole('button', { name: 'Save', exact: true }).click();

  // The rename must reach jcode, not just the local input.
  await page.waitForTimeout(3000);
  const headerNow = await paneHeader.innerText();
  check('the header shows the new name', headerNow.includes(newName), newName);

  const persisted = await page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const id = document.querySelector('[data-session-id]')?.getAttribute('data-session-id');
    const response = await fetch(`/api/v1/sessions?limit=500&sinceHours=0`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    const body = await response.json();
    return (body.items ?? []).find((item) => item.sessionId === id)?.title ?? '';
  });
  check('jcode itself recorded the new title', persisted === newName, persisted || '(empty)');

  step('5. archive it, then restore it');
  await page.getByRole('button', { name: /session actions/i }).first().click();
  await page.getByText('Archive session', { exact: false }).first().click();
  // IconDropdown's own panel is also role=dialog, so the confirm dialog is found by
  // its heading instead of by position. Matching the menu made the text assertions
  // below pass or fail for entirely the wrong reason.
  const dialog = page.locator('[role="dialog"]').filter({ hasText: /Archive "/ }).first();
  await dialog.waitFor({ state: 'visible', timeout: 10000 });
  check('a confirmation is required', await dialog.isVisible());
  // The wording must not promise deletion, which the protocol cannot do. Read the
  // text while the dialog is open: an earlier version read it after closing and
  // compared against an empty string, which passes for the wrong reason.
  const dialogText = await dialog.innerText();
  check('the dialog names the session', /Archive "/.test(dialogText));
  check('the dialog says the transcript is kept', /transcript is kept/i.test(dialogText));
  check('the dialog does not claim deletion', !/\bdelete[sd]?\b/i.test(dialogText.replace(/no way to delete a session/gi, '')));

  await page.getByRole('button', { name: 'Archive', exact: true }).click();
  await page.waitForTimeout(3000);

  const state = await page.evaluate(async (id) => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const load = async (query) => {
      const response = await fetch(`/api/v1/sessions?${query}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      const body = await response.json();
      return body.items ?? [];
    };
    const visible = await load('limit=500&sinceHours=0');
    const all = await load('limit=500&sinceHours=0&includeArchived=true');
    return {
      inDefault: visible.some((item) => item.sessionId === id),
      archived: all.some((item) => item.sessionId === id && item.archived),
    };
  }, ownId);
  check('our session left the default list', !state.inDefault);
  check('it is archived, not deleted', state.archived);

  step('6. sending a prompt shows progress, not "Idle"');
  // Restore our session and reopen it: the previous step archived it, and sending
  // a prompt must go to ours rather than to whichever row is now first.
  await page.evaluate(async (id) => {
    const token = window.localStorage.getItem('jcode-manager.token');
    await fetch(`/api/v1/sessions/${encodeURIComponent(id)}/restore`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    });
  }, ownId);
  await page.getByPlaceholder(/search sessions/i).fill(ownId);
  await ownRow.waitFor({ state: 'visible', timeout: 15000 });
  await ownRow.click();
  await page.waitForSelector('textarea', { timeout: 30000 });
  const box = page.locator('textarea').first();
  await box.click();
  await box.fill('Count slowly from 1 to 8, one number per line.');
  await page.keyboard.press('Enter');

  // The echo must be immediate.
  const echoed = await page.getByText('Count slowly from 1 to 8', { exact: false }).first()
    .isVisible({ timeout: 5000 }).catch(() => false);
  check('the prompt appears immediately', echoed);

  // And the header must stop claiming the session is idle.
  let sawRunning = false;
  for (let attempt = 0; attempt < 40; attempt += 1) {
    const header = await paneHeader.innerText();
    if (/running|working|thinking/i.test(header)) {
      sawRunning = true;
      break;
    }
    await page.waitForTimeout(500);
  }
  check('the header reports the turn is running', sawRunning);

  await page.screenshot({ path: 'browser-check/actions.png' });
  check('no uncaught page errors', errors.length === 0, errors[0] ?? '');

  step('7. clean up after ourselves');
  // jcode cannot delete a session, so archiving is the most this can do. Leaving
  // the scratch session visible would add to exactly the clutter being fixed.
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
  await page.screenshot({ path: 'browser-check/actions-error.png' }).catch(() => {});
  failures += 1;
} finally {
  await browser.close();
}

console.log(failures === 0 ? '\nACTIONS CHECK PASSED' : `\nACTIONS CHECK FAILED (${failures} problems)`);
process.exit(failures === 0 ? 0 : 1);
