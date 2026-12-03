/**
 * Correcting a held prompt, and the transcript's icon controls, in a real
 * browser against a real jcode.
 *
 * The component tests prove the wiring under jsdom, which cannot prove the
 * things that actually broke people before: that the built bundle ships the
 * code, that the backend really rewrites the entry in place rather than
 * reordering the queue, and that a copy reaches the system clipboard rather
 * than a mock of it.
 *
 * SAFETY: creates a session of its own in a temporary directory, queues
 * prompts behind a sleep, edits one, then interrupts and archives the session.
 * No existing session is touched, and no edited prompt is ever allowed to run.
 *
 *   node scripts/queue-edit-check.mjs [base-url]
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

const workingDir = mkdtempSync(path.join(tmpdir(), 'jcm-qedit-'));
const browser = await chromium.launch();
const context = await browser.newContext({
  viewport: { width: 1440, height: 900 },
  // Reading the clipboard back is the only way to prove a copy actually
  // happened rather than merely that a handler ran.
  permissions: ['clipboard-read', 'clipboard-write'],
});
const page = await context.newPage();
let created = '';

try {
  step('1. sign in and create a session of this check’s own');
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'queue-edit-check' });

  created = await page.evaluate(async (dir) => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/sessions', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({
        workingDir: dir,
        // Long enough that everything below queues behind it.
        prompt: 'Run `sleep 90` and then reply with the single word done.',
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

  step('2. queue two prompts behind the running turn');
  let running = false;
  for (let attempt = 0; attempt < 60 && !running; attempt += 1) {
    running = (await page.getByRole('button', { name: /edit this prompt/i }).count()) > 0;
    if (!running) await page.waitForTimeout(500);
  }
  check('the first turn is running', running);

  /**
   * Two prompts, because the property that matters is order: a correction must
   * not move a prompt behind one that was queued after it.
   *
   * Typed into the composer, which is the real user path and is deliberately
   * *not* the server queue: the client knows a turn is running and holds the
   * message itself rather than sending it to be refused. An earlier version of
   * this check read the server's queue back and found it empty for exactly that
   * reason. The server-side queue is exercised separately in step 4.
   */
  for (const text of ['teh frist held prompt', 'the second held prompt']) {
    await composer.click();
    await composer.fill(text);
    await page.keyboard.press('Enter');
    await page.waitForTimeout(1000);
  }

  const badge = page.getByTestId('queue-count-button');
  let queuedTwo = false;
  for (let attempt = 0; attempt < 40 && !queuedTwo; attempt += 1) {
    queuedTwo = (await badge.textContent().catch(() => ''))?.includes('2') ?? false;
    if (!queuedTwo) await page.waitForTimeout(500);
  }
  check('both prompts are held', queuedTwo, (await badge.textContent().catch(() => '')) ?? 'no badge');

  step('3. edit the first held prompt, and check the order survives');
  await badge.click();
  const editButton = page.getByRole('button', { name: /^edit$/i }).first();
  await editButton.waitFor({ state: 'visible', timeout: 10_000 });
  await editButton.click();

  const editor = page.getByRole('textbox', { name: /queued prompt/i });
  await editor.waitFor({ state: 'visible', timeout: 10_000 });
  const seeded = await editor.inputValue();
  check(
    'the editor opens on the held text, so this is a correction not a retype',
    seeded === 'teh frist held prompt',
    JSON.stringify(seeded),
  );

  await editor.fill('the first held prompt, corrected');
  await page.getByRole('button', { name: /^save$/i }).click();
  await editor.waitFor({ state: 'hidden', timeout: 10_000 });

  await badge.click();
  const rows = page.locator('[role="dialog"][aria-label="Queued messages"] li');
  await rows.first().waitFor({ state: 'visible', timeout: 10_000 });
  const texts = await rows.allTextContents();
  check(
    'the panel shows the corrected text',
    texts[0]?.includes('the first held prompt, corrected'),
    JSON.stringify(texts[0]?.slice(0, 60)),
  );
  check(
    'it kept its place: the correction did not go behind the later prompt',
    texts.length === 2 && texts[1]?.includes('the second held prompt'),
    JSON.stringify(texts.map((t) => t.slice(0, 40))),
  );
  // Nothing may have been sent: this text is still waiting its turn.
  check(
    'editing did not start a turn',
    (await page.getByText('the first held prompt, corrected').count()) === 1,
    'the corrected text must appear in the queue panel only, not the transcript',
  );
  await page.keyboard.press('Escape');

  /**
   * 4. The endpoint the panel calls.
   *
   * Everything above rides the client's own hold, which never reaches the
   * Manager, so it exercises the UI but not the PATCH route. The other case is a
   * prompt jcode itself refused mid-turn, and that cannot be provoked on demand:
   * this jcode accepts a send during a turn (202) and queues it internally
   * rather than refusing it, so the Manager-side queue simply stays empty. An
   * earlier version of this check waited for a refusal that never came.
   *
   * What is checkable from here is that the route is really in the built binary
   * and reaches the handler, rather than 404ing as an unknown path. The
   * in-place rewrite and the ordering guarantee are covered by the Go tests,
   * which can drive a mock bridge into refusing.
   */
  step('4. the edit endpoint is wired in the built server');
  const endpoint = await page.evaluate(async (id) => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch(`/api/v1/sessions/${id}/queue/definitely-not-a-real-id`, {
      method: 'PATCH',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ content: 'anything' }),
    });
    return { status: res.status, body: await res.text() };
  }, created);

  check(
    'PATCH on the queue route reaches the handler',
    // The handler's own sentence for an id it does not hold. A route that was
    // never registered would answer the SPA's index.html instead, and a
    // registered route with a broken body would say something else.
    endpoint.status === 404 && endpoint.body.includes('no longer queued'),
    `HTTP ${endpoint.status} ${endpoint.body.slice(0, 100)}`,
  );

  // The panel is a dialog with a full-screen backdrop, which would swallow the
  // hover the transcript controls need. Closed explicitly rather than hoped to
  // be gone: an earlier run failed here with the backdrop intercepting clicks.
  step('5. the transcript offers icons, and copy reaches the clipboard');
  await page.keyboard.press('Escape');
  await page
    .locator('[role="dialog"][aria-label="Queued messages"]')
    .waitFor({ state: 'hidden', timeout: 10_000 })
    .catch(() => {});
  const copyButtons = page.getByRole('button', { name: /copy this prompt/i });
  const copyCount = await copyButtons.count();
  check('every prompt offers a copy control', copyCount > 0, `${copyCount} found`);

  const firstCopy = copyButtons.first();
  // Hover, because the controls are deliberately quiet until the message is
  // pointed at: a permanent row of buttons on every reread is visual noise.
  await firstCopy.hover();
  await firstCopy.click();

  const clipboard = await page.evaluate(() => navigator.clipboard.readText());
  check(
    'the prompt text actually reached the system clipboard',
    clipboard.includes('sleep 90'),
    JSON.stringify(clipboard.slice(0, 60)),
  );

  // Confirmed on screen, or a copy is indistinguishable from a click that
  // missed and people click again and paste twice.
  const confirmed = await page
    .getByRole('button', { name: /prompt copied/i })
    .isVisible()
    .catch(() => false);
  check('the copy is confirmed on screen', confirmed);

  const editIcon = page.getByRole('button', { name: /edit this prompt/i }).first();
  const label = (await editIcon.textContent()) ?? '';
  check(
    'the edit control is an icon, not a line of text',
    label.trim() === '' && (await editIcon.locator('svg').count()) > 0,
    JSON.stringify(label),
  );

  // Being an icon is not enough: it has to still do the thing it replaced. A
  // control that looks right and opens nothing is the obvious way this change
  // could have gone wrong.
  await editIcon.hover();
  await editIcon.click();
  const runningEditor = page.getByRole('textbox', { name: /prompt being processed/i });
  const opened = await runningEditor
    .waitFor({ state: 'visible', timeout: 10_000 })
    .then(() => true)
    .catch(() => false);
  check('clicking the edit icon still opens the prompt editor', opened);
  if (opened) {
    // Seeded with the running prompt, so this corrects rather than retypes.
    // Polled, not read once: the dialog is visible a frame before the effect
    // that seeds it has run, so a single read here caught an empty box and
    // reported a bug that does not exist.
    let seededRunning = '';
    for (let attempt = 0; attempt < 40 && seededRunning === ''; attempt += 1) {
      seededRunning = await runningEditor.inputValue();
      if (seededRunning === '') await page.waitForTimeout(250);
    }
    check(
      'it opens on the prompt being processed',
      seededRunning.includes('sleep 90'),
      JSON.stringify(seededRunning.slice(0, 60)),
    );
    // Closed without submitting: this check must never actually restart a turn.
    await page.keyboard.press('Escape');
  }

  /**
   * The agent's reply carries the same control.
   *
   * An answer is the thing people actually lift out of a transcript, so copy
   * belongs there at least as much as on a prompt. The first pass added it to
   * the user's bubble only, which read the request too narrowly.
   *
   * Skipped rather than failed if the agent has not spoken yet: the prompt is a
   * `sleep`, so whether a reply exists by now is a timing question about jcode,
   * not a property of this change.
   */
  step('6. the reply offers copy as well');
  /**
   * Waited for, not skipped.
   *
   * The first version of this step skipped when no reply was on screen yet,
   * which made it vacuous: deleting the feature entirely still passed, because
   * "no copy control" and "no reply yet" were indistinguishable. The agent is
   * answering a `sleep`, so a reply does arrive; it just has to settle first,
   * since copy is deliberately withheld while text is still streaming and a
   * half-streamed reply would copy truncated.
   */
  const replyCopy = page.getByRole('button', { name: /copy this reply/i }).first();
  let replyReady = false;
  for (let attempt = 0; attempt < 120 && !replyReady; attempt += 1) {
    replyReady = (await replyCopy.count()) > 0;
    if (!replyReady) await page.waitForTimeout(1000);
  }
  check('a settled reply offers a copy control', replyReady);

  if (replyReady) {
    await replyCopy.hover();
    await replyCopy.click();
    const replyText = await page.evaluate(() => navigator.clipboard.readText());
    check(
      'the reply text reached the clipboard',
      // Not empty, and not the prompt: the prompt's own copy button sits a few
      // pixels away, so this also catches copying the wrong message.
      replyText.trim() !== '' && !replyText.includes('sleep 90'),
      JSON.stringify(replyText.slice(0, 60)),
    );
    const replyConfirmed = await page
      .getByRole('button', { name: /reply copied/i })
      .isVisible()
      .catch(() => false);
    check('the reply copy is confirmed on screen', replyConfirmed);
  }

} finally {
  if (created) {
    await page
      .evaluate(async (id) => {
        const token = localStorage.getItem('jcode-manager.token');
        const headers = { Authorization: `Bearer ${token}` };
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
console.log('\nAll queue edit checks passed.');
