/**
 * Where the queue badge sits, measured against the message box.
 *
 * The badge was positioned against the footer, which spans the window, while
 * the message box is centred and capped at 4xl. On a wide window that put the
 * badge at the *window's* right edge, hundreds of pixels from the box it
 * belongs to: measured here at 2200px, the box is 840px wide, so the old
 * placement left roughly 600px of empty space between the two.
 *
 * Measured rather than eyeballed, and at a width where the gap is large: at
 * 1440px the box nearly fills the pane and the bug is close to invisible.
 *
 * SAFETY: creates a session of its own, queues a message behind a running
 * turn, then interrupts and archives it. No existing session is touched.
 *
 *   node scripts/queue-badge-position-check.mjs [base-url]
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
const step = (label) => console.log(`\n=== ${label}`);

const workingDir = mkdtempSync(path.join(tmpdir(), 'jcm-queue-'));
const browser = await chromium.launch();
// Deliberately wide. The message box is capped, so the further the window is
// past that cap, the further a footer-anchored badge drifts from the box.
const page = await browser.newPage({ viewport: { width: 2200, height: 900 } });
let created = '';

try {
  step('1. sign in and create a session of this check’s own');
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'queue-badge-check' });

  created = await page.evaluate(async (dir) => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/sessions', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({
        workingDir: dir,
        // Long enough that a second message has to queue behind it.
        prompt: 'Run `sleep 40` and then reply with the single word done.',
      }),
    });
    const body = await res.json();
    return body.sessionId ?? '';
  }, workingDir);
  check('created a session to queue against', Boolean(created), created);
  if (!created) throw new Error('could not create a session');

  await page.goto(`${base}/s/${created}`, { waitUntil: 'networkidle' });
  const composer = page.getByRole('textbox', { name: /message the agent/i });
  await composer.waitFor({ state: 'visible', timeout: 30_000 });

  step('2. queue a message behind the running turn');
  // Wait for the turn to actually be running, or the message would send
  // instead of queueing and no badge would ever appear.
  let running = false;
  for (let attempt = 0; attempt < 60 && !running; attempt += 1) {
    running = (await page.getByRole('button', { name: /edit this prompt/i }).count()) > 0;
    if (!running) await page.waitForTimeout(500);
  }
  check('the first turn is running', running);

  await composer.click();
  await composer.fill('This one waits its turn.');
  await page.keyboard.press('Enter');

  const badge = page.getByTestId('queue-count-button');
  let appeared = false;
  for (let attempt = 0; attempt < 30 && !appeared; attempt += 1) {
    appeared = (await badge.count()) > 0;
    if (!appeared) await page.waitForTimeout(500);
  }
  check('the queue badge appeared', appeared);

  step('3. the badge sits on the message box, not at the window edge');
  const shell = await page.locator('[data-composer-shell]').boundingBox();
  const box = await badge.boundingBox();

  // Inside the box's right edge, which is the corner it is meant to occupy.
  const inset = shell.x + shell.width - (box.x + box.width);
  check(
    'the badge is on the message box right edge',
    inset >= 0 && inset < 40,
    `${Math.round(inset)}px inside the box (box ${Math.round(shell.width)}px in a 2200px window)`,
  );

  // The old bug in one number: anchored to the footer, the badge would sit
  // near the window edge, far to the right of the box.
  check(
    'the badge is not adrift at the window edge',
    box.x + box.width < shell.x + shell.width + 40,
    `badge ends at ${Math.round(box.x + box.width)}, box ends at ${Math.round(shell.x + shell.width)}`,
  );

  // Straddling the top edge, so it reads as attached to the box.
  check(
    'the badge straddles the top edge of the box',
    Math.abs(box.y + box.height / 2 - shell.y) < 30,
    `badge centre ${Math.round(box.y + box.height / 2)}, box top ${Math.round(shell.y)}`,
  );
} finally {
  if (created) {
    await page
      .evaluate(async (id) => {
        const token = localStorage.getItem('jcode-manager.token');
        const headers = { Authorization: `Bearer ${token}` };
        // Stop the turn before archiving, so nothing is left running.
        await fetch(`/api/v1/sessions/${id}/interrupt`, { method: 'POST', headers });
        await fetch(`/api/v1/sessions/${id}/archive`, { method: 'POST', headers });
      }, created)
      .catch(() => {});
    console.log(`\n  (interrupted and archived ${created})`);
  }
  await browser.close();
}

if (failures) {
  console.error(`\n${failures} check(s) failed.`);
  process.exit(1);
}
console.log('\nAll queue badge position checks passed.');
