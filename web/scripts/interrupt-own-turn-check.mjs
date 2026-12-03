/**
 * Interrupt a turn this check started itself.
 *
 * The sibling check waits for a session that happens to be running, and skips
 * when none is, which leaves the most important path unproven exactly when the
 * machine is quiet. This one creates its own session, gives it work long enough
 * to still be running a moment later, presses Escape, confirms, and then reads
 * the state back.
 *
 * It is the only check here that confirms an interrupt, which is safe because
 * the turn it stops is its own.
 *
 * SAFETY: creates a session in a scratch directory, sends one harmless prompt,
 * interrupts it, and archives the session afterwards. Never touches existing
 * sessions.
 *
 *   node scripts/interrupt-own-turn-check.mjs [base-url]
 */
import { chromium } from 'playwright';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { signIn } from './lib/sign-in.mjs';

const base = process.argv[2] ?? 'http://127.0.0.1:7777';
let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const workingDir = mkdtempSync(path.join(tmpdir(), 'jcm-interrupt-'));
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
let created = '';

try {
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'interrupt-check' });

  // A prompt with enough to do that the turn is still open when Escape lands.
  created = await page.evaluate(async (dir) => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/sessions', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({
        workingDir: dir,
        prompt:
          'Count slowly from 1 to 40, writing each number on its own line with a short remark about it.',
      }),
    });
    const body = await res.json();
    return body.sessionId ?? body.snapshot?.sessionId ?? '';
  }, workingDir);
  check('created a session of its own to interrupt', Boolean(created), created || 'none');
  if (!created) throw new Error('could not create a session');

  await page.goto(`${base}/s/${created}`, { waitUntil: 'networkidle' });
  await page.locator('textarea').first().waitFor({ state: 'visible', timeout: 30_000 });

  // Wait for the UI's own notion of running, which is what the handler keys off.
  const menuButton = page.getByRole('button', { name: /session actions/i });
  let running = false;
  for (let attempt = 0; attempt < 40 && !running; attempt += 1) {
    await menuButton.click();
    running = /Interrupt this turn/.test(await page.locator('body').innerText());
    await page.keyboard.press('Escape');
    await page.waitForTimeout(500);
  }
  check('the session reached a running turn', running);
  if (!running) throw new Error('the turn never started');

  /**
   * The menu entry point, clicked for real.
   *
   * Every other check only asserts the menu *contains* the item, which proves
   * nothing about what clicking it does: a menu item wired straight to
   * `interrupt.mutate()` would satisfy that assertion while stopping the agent
   * with no confirmation at all, which is the exact regression the confirmation
   * was added to prevent.
   */
  await menuButton.click();
  await page.getByText('Interrupt this turn').click();
  const menuDialog = page.getByText(/stop this turn/i);
  await menuDialog.waitFor({ state: 'visible', timeout: 5_000 }).catch(() => {});
  check('the menu item asks before stopping anything', await menuDialog.isVisible());

  // Still running: the question alone must not have stopped it.
  const afterAsking = await page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const id = location.pathname.split('/s/')[1];
    const res = await fetch(`/api/v1/sessions/${id}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    const body = await res.json();
    return body.snapshot?.state ?? body.state ?? 'unknown';
  });
  check(
    'asking has not stopped the turn',
    afterAsking === 'RUNNING',
    `state=${afterAsking}`,
  );

  // Decline, and confirm the turn survives being asked about.
  await page.keyboard.press('Escape');
  await page.waitForTimeout(500);
  check('declining leaves the dialog closed', !(await menuDialog.isVisible().catch(() => false)));

  /**
   * Escape from the transcript, nothing focused: the reported case.
   *
   * The menu above was closed with Escape, and the button keeps focus
   * afterwards. Blurring it and letting the frame settle is what separates this
   * keypress from the one that closed the menu; without the pause the check
   * pressed Escape while the menu was still closing and read no dialog, which
   * looked like the feature failing when it was the check racing itself.
   */
  await page.evaluate(() => document.activeElement?.blur?.());
  await page.waitForTimeout(400);
  await page.keyboard.press('Escape');
  const dialog = page.getByText(/stop this turn/i);
  await dialog.waitFor({ state: 'visible', timeout: 5_000 }).catch(() => {});
  check('Escape offered to stop the turn', await dialog.isVisible());

  // Confirm, which is the half no other check exercises.
  await page.getByRole('button', { name: /^interrupt$/i }).click();
  await dialog.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});
  check('the dialog closes once confirmed', !(await dialog.isVisible().catch(() => false)));

  // The turn must actually stop, which is the point of the feature.
  let stopped = false;
  let last = '';
  for (let attempt = 0; attempt < 30 && !stopped; attempt += 1) {
    await page.waitForTimeout(500);
    last = await page.evaluate(async () => {
      const token = localStorage.getItem('jcode-manager.token');
      const id = location.pathname.split('/s/')[1];
      const res = await fetch(`/api/v1/sessions/${id}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      const body = await res.json();
      return body.snapshot?.state ?? body.state ?? 'unknown';
    });
    stopped = last !== 'RUNNING';
  }
  check('the turn actually stopped', stopped, `state=${last}`);
} finally {
  if (created) {
    await page
      .evaluate(async (id) => {
        const token = localStorage.getItem('jcode-manager.token');
        await fetch(`/api/v1/sessions/${id}/archive`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${token}` },
        });
      }, created)
      .catch(() => {});
    console.log(`  (archived ${created})`);
  }
  await browser.close();
}

if (failures) {
  console.error(`\n${failures} check(s) failed.`);
  process.exit(1);
}
console.log('\nOwn-turn interrupt check passed.');
