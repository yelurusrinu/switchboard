/**
 * Escape offers to stop a genuinely running turn.
 *
 * The other check runs against whichever session is to hand, which is usually
 * idle, so it proves the negative. This one targets a session the harness
 * reports as RUNNING with stateSource=OBSERVED, which is the case the user
 * actually reported, and the one a jsdom test can only simulate.
 *
 * SAFETY: dismisses the dialog and never confirms, so the running agent is not
 * touched. Verified afterwards by re-reading the session's state.
 *
 *   node scripts/escape-running-check.mjs [base-url]
 */
import { chromium } from 'playwright';
import { signIn } from './lib/sign-in.mjs';

const base = process.argv[2] ?? 'http://127.0.0.1:7777';
let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });

try {
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'escape-check' });

  // Only an observed RUNNING state will do. An inferred one means jcode merely
  // touched the session recently, which is also true just after a turn ends.
  const target = await page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/sessions?limit=500&onlyActive=false&sinceHours=0', {
      headers: { Authorization: `Bearer ${token}` },
    });
    const body = await res.json();
    const running = (body.items ?? []).find(
      (item) => item.state === 'RUNNING' && item.stateSource === 'OBSERVED',
    );
    return running?.sessionId ?? null;
  });

  if (!target) {
    console.log('  skip  no observably running session right now');
    await browser.close();
    process.exit(0);
  }
  check('found an observably running session', true, target);

  await page.goto(`${base}/s/${target}`, { waitUntil: 'networkidle' });
  const composer = page.locator('textarea').first();
  await composer.waitFor({ state: 'visible', timeout: 30_000 });

  // Escape from the transcript, with nothing focused: the reported case, and
  // the one the original textarea-bound handler got wrong.
  await page.evaluate(() => document.activeElement?.blur?.());
  await page.keyboard.press('Escape');
  const dialog = page.getByText(/stop this turn/i);
  await dialog.waitFor({ state: 'visible', timeout: 5_000 }).catch(() => {});
  check('Escape offers to stop the turn with nothing focused', await dialog.isVisible());

  // The confirm button exists and is the only thing that would act.
  const confirm = page.getByRole('button', { name: /^interrupt$/i });
  check('the dialog has an explicit confirm', await confirm.isVisible().catch(() => false));

  // Dismiss without confirming, with the keyboard.
  //
  // This is the regression worth guarding: the dialog closes on Escape without
  // marking the event handled, so the interrupt listener used to see a plain
  // Escape and immediately re-offer the question. Pressing it once must leave
  // the dialog closed and stay closed.
  await page.keyboard.press('Escape');
  await page.waitForTimeout(400);
  check('Escape dismisses the dialog without reopening it',
    !(await dialog.isVisible().catch(() => false)));

  const stillRunning = await page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const id = location.pathname.split('/s/')[1];
    const res = await fetch(`/api/v1/sessions/${id}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    // The single-session endpoint wraps the session in `snapshot`.
    const body = await res.json();
    return body.snapshot?.state ?? body.state;
  });
  check(
    'the agent was not interrupted by the check',
    stillRunning === 'RUNNING',
    `state=${stillRunning}`,
  );
} finally {
  await browser.close();
}

if (failures) {
  console.error(`\n${failures} check(s) failed.`);
  process.exit(1);
}
console.log('\nRunning-turn Escape check passed.');
