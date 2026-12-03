/**
 * The composer's four newer affordances, in a real browser.
 *
 * Escape-then-Enter, editing the running prompt, the expanded editor, and
 * markdown in the composer. jsdom proves the wiring; only a browser proves the
 * built bundle ships it, that focus actually lands where it should, and that a
 * portalled modal really appears.
 *
 * SAFETY: read-only except on a session it creates itself. It interrupts and
 * replaces the prompt of that session only, and archives it afterwards. No
 * existing session is touched.
 *
 *   node scripts/composer-ux-check.mjs [base-url]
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

const workingDir = mkdtempSync(path.join(tmpdir(), 'jcm-composer-'));
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
let created = '';

try {
  step('1. sign in and open a session in this repository');
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'composer-ux-check' });

  const existing = await page.evaluate(async () => {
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
  check('found an idle session to compose in', Boolean(existing), existing ?? 'none');
  if (!existing) throw new Error('no session to check against');

  await page.goto(`${base}/s/${existing}`, { waitUntil: 'networkidle' });
  const composer = page.locator('textarea').first();
  await composer.waitFor({ state: 'visible', timeout: 30_000 });

  step('2. the composer expands into a larger editor, keeping the draft');
  await composer.click();
  await composer.fill('');
  // fill, not type: a literal newline in `type` presses Enter, which sends the
  // draft and leaves only the last line behind. This is a paste, which is how a
  // long markdown prompt actually arrives.
  await composer.fill('# A heading\n\nSome `code` and **bold**.');
  await page.getByRole('button', { name: /expand the composer/i }).click();

  // exact: "Prompt" is a substring of "Prompt being processed", and role-name
  // matching is substring-based, so the loose form can match either editor.
  const roomy = page.getByRole('textbox', { name: 'Prompt', exact: true });
  await roomy.waitFor({ state: 'visible', timeout: 10_000 });
  check('the roomy editor opened', await roomy.isVisible());
  check(
    'it carries the draft rather than opening empty',
    (await roomy.inputValue()).includes('A heading'),
  );

  // The editor is the point: it must actually be taller than the inline box.
  const inlineBox = await composer.boundingBox();
  const roomyBox = await roomy.boundingBox();
  check(
    'it is materially taller than the inline composer',
    (roomyBox?.height ?? 0) > (inlineBox?.height ?? 0) * 2,
    `${Math.round(roomyBox?.height ?? 0)}px vs ${Math.round(inlineBox?.height ?? 0)}px`,
  );

  step('3. the editor previews markdown rather than showing the markers');
  await page.getByRole('button', { name: /^preview$/i }).click();
  await page.waitForTimeout(400);
  const previewHtml = await page.locator('[role="dialog"], .fixed').last().innerHTML();
  check(
    'the preview formats the markdown',
    /<h1|<code|<strong/.test(previewHtml),
    /<h1/.test(previewHtml) ? 'heading rendered' : 'inline markup rendered',
  );
  await page.getByRole('button', { name: /^edit$/i }).click();
  await page.getByRole('button', { name: /^cancel$/i }).click();
  await page.waitForTimeout(300);

  step('4. a sent prompt renders as markdown in the transcript');
  await composer.fill('');
  // Its own session, so nothing existing is disturbed by a real send.
  created = await page.evaluate(async (dir) => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/sessions', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({
        workingDir: dir,
        prompt: 'Reply with the single word ok. Then run `sleep 45` and report what happened.',
      }),
    });
    const body = await res.json();
    return body.sessionId ?? body.snapshot?.sessionId ?? '';
  }, workingDir);
  check('created a session of its own for the write checks', Boolean(created), created);
  if (!created) throw new Error('could not create a session');

  await page.goto(`${base}/s/${created}`, { waitUntil: 'networkidle' });
  await page.locator('textarea').first().waitFor({ state: 'visible', timeout: 30_000 });
  await page.waitForTimeout(2500);

  const promptHtml = await page.locator('main').innerHTML();
  check(
    'the prompt shows formatted code rather than backticks',
    /<code[^>]*>sleep 45<\/code>/.test(promptHtml),
    /<code/.test(promptHtml) ? 'code element present' : 'no code element',
  );

  step('5. Escape focuses Interrupt, so Enter confirms');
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

  await page.evaluate(() => document.activeElement?.blur?.());
  await page.waitForTimeout(400);
  await page.keyboard.press('Escape');

  const confirm = page.getByRole('button', { name: 'Interrupt' });
  await confirm.waitFor({ state: 'visible', timeout: 5_000 });
  check(
    'the Interrupt button has focus',
    await confirm.evaluate((node) => node === document.activeElement),
  );

  // Enter, not a click: the whole point is never touching the mouse.
  await page.keyboard.press('Enter');
  await page.waitForTimeout(1200);
  check(
    'Enter dismissed the dialog',
    (await page.getByText(/stop this turn/i).count()) === 0,
  );

  step('6. the running prompt can be edited, which replaces the turn');
  /**
   * Reuse the turn already running rather than sending a second prompt.
   *
   * A prompt typed while a turn is in flight is *queued*, not sent, so it does
   * not become the running instruction: the agent is still working on the first
   * one. An earlier version of this check sent a second prompt and then
   * asserted the editor showed it, which failed for the right reason and looked
   * like a seeding bug. Step 5's interrupt already left this session mid-turn
   * on its original prompt, which is exactly the state being tested.
   */
  /**
   * The control lives on the message, not in the composer row.
   *
   * It began beside Send, which acts on the draft, so a button that edits a
   * message already in the transcript sat next to an unrelated empty text box.
   * Its presence is now the signal that a turn is in flight, which is the same
   * condition the old polling loop waited for.
   */
  const editButton = page.getByRole('button', { name: /edit this prompt/i });
  running = false;
  for (let attempt = 0; attempt < 40 && !running; attempt += 1) {
    running = await editButton.isEnabled().catch(() => false);
    if (!running) await page.waitForTimeout(500);
  }
  check('a second turn is running to correct', running);

  // Hover-revealed, so this proves it is actually reachable rather than merely
  // present in the DOM at zero opacity.
  await editButton.hover();
  check(
    'the edit control is visible once its message is pointed at',
    await editButton.isVisible(),
  );

  // On the message it corrects, not in the row that acts on the draft.
  const editIsInComposerRow = await editButton.evaluate((node) => {
    const send = [...document.querySelectorAll('button')].find(
      (button) => button.textContent?.trim() === 'Send',
    );
    return Boolean(send?.parentElement?.contains(node));
  });
  check('the edit control is not in the composer row', editIsInComposerRow === false);

  await editButton.click();
  // Named, not by placeholder: both editors share one placeholder, so a
  // leftover modal from an earlier step would otherwise be matched instead.
  const editor = page.getByRole('textbox', { name: 'Prompt being processed', exact: true });
  await editor.waitFor({ state: 'visible', timeout: 10_000 });
  // Visible is not yet populated: the modal mounts, then an effect seeds it
  // from the transcript, so reading immediately catches an empty box.
  let seeded = '';
  for (let attempt = 0; attempt < 20 && !seeded; attempt += 1) {
    seeded = (await editor.inputValue()).trim();
    if (!seeded) await page.waitForTimeout(200);
  }
  check(
    'the editor is seeded with the prompt being processed',
    // Asserts on the distinctive part, not on `sleep 45`, which both this
    // prompt and the earlier one contain and so cannot tell them apart.
    seeded.includes('single word ok'),
    `got ${JSON.stringify(seeded.slice(0, 60))}`,
  );

  /**
   * Dictation is offered here too, when a speech server is running.
   *
   * The mic began as a composer-only control, so opening the roomier editor
   * for a long prompt silently removed it. Conditional because these checks
   * run on machines with no speech server, where hiding the button is the
   * correct behaviour rather than a failure.
   */
  const speechUp = await page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/speech/status', {
      headers: { Authorization: `Bearer ${token}` },
    });
    return (await res.json()).available === true;
  });
  const editorMic = page.getByRole('button', { name: /dictate into the expanded editor/i });
  check(
    speechUp
      ? 'the expanded editor offers dictation'
      : 'the expanded editor hides dictation with no speech server',
    (await editorMic.count()) > 0 === speechUp,
    speechUp ? 'speech server up' : 'no speech server on this machine',
  );

  await editor.fill('Reply with the single word corrected.');
  await page.getByRole('button', { name: 'Replace prompt' }).click();

  // The turn must stop and the corrected prompt must reach the transcript.
  let replaced = false;
  for (let attempt = 0; attempt < 30 && !replaced; attempt += 1) {
    await page.waitForTimeout(500);
    replaced = (await page.locator('main').innerText()).includes('corrected');
  }
  check('the corrected prompt was sent', replaced);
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
console.log('\nAll composer UX checks passed.');
