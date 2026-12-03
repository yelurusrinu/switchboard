/**
 * Paste an image into the composer, in a real browser, against live jcode.
 *
 * This is the check that matters: the unit tests stub the network, and the
 * clipboard is a browser API that jsdom only pretends to have. It confirms the
 * image reaches disk, that the path the agent is given actually exists and holds
 * the right bytes, and that the file lands inside the session's own directory.
 *
 * SAFETY: creates its own session, writes only inside that session's directory,
 * and archives the session afterwards.
 */
import { chromium } from 'playwright';
import { readFileSync, existsSync, rmSync } from 'node:fs';
import path from 'node:path';

const base = process.argv[2] ?? 'http://127.0.0.1:7895';
let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

// A real 3x3 PNG, so the bytes on disk can be compared against something known.
const PNG_BASE64 =
  'iVBORw0KGgoAAAANSUhEUgAAAAMAAAADCAYAAABWKLW/AAAAFUlEQVR4nGP8z8DAwMDAwMTAwMAAAA8IAgH9tQGkAAAAAElFTkSuQmCC';

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
const errors = [];
page.on('pageerror', (error) => errors.push(String(error)));

let ownId = '';
let workingDir = '';

try {
  step('1. sign in and create a session to paste into');
  await page.goto(base, { waitUntil: 'networkidle' });
  const create = page.getByRole('button', { name: /create administrator/i });
  if (await create.isVisible().catch(() => false)) {
    await page.getByLabel('Your name').fill('paste-check');
    await create.click();
  }
  await page.waitForSelector('text=By project', { timeout: 30000 });

  const created = await page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch('/api/v1/sessions', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ workingDir: '/tmp', prompt: '' }),
    });
    const body = await response.json();
    return { id: body.sessionId ?? '', dir: body.workingDir ?? '' };
  });
  ownId = created.id;
  workingDir = created.dir;
  check('a scratch session was created', Boolean(ownId), `${ownId} in ${workingDir}`);
  if (!ownId) throw new Error('refusing to paste into a session we did not create');

  step('2. open it');
  await page.goto(`${base}/s/${encodeURIComponent(ownId)}`, { waitUntil: 'networkidle' });
  const box = page.getByPlaceholder(/send a prompt/i);
  await box.waitFor({ state: 'visible', timeout: 30000 });

  step('3. paste an image from the clipboard');
  await box.click();
  await box.type('look at this: ');

  // Put a real image on the page's clipboard and fire a genuine paste event, so
  // the browser's own ClipboardEvent plumbing is exercised.
  await page.evaluate(async (b64) => {
    const binary = atob(b64);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i += 1) bytes[i] = binary.charCodeAt(i);
    const file = new File([bytes], 'clipboard.png', { type: 'image/png' });

    const transfer = new DataTransfer();
    transfer.items.add(file);

    const textarea = document.querySelector('textarea');
    textarea.dispatchEvent(
      new ClipboardEvent('paste', { clipboardData: transfer, bubbles: true, cancelable: true }),
    );
  }, PNG_BASE64);

  // The upload is a round trip to disk.
  await page.waitForTimeout(2500);

  const draft = await box.inputValue();
  console.log(`  draft is now: ${JSON.stringify(draft)}`);
  check('what was already typed survived', draft.includes('look at this: '));

  const pastedPath = draft.split('\n').find((line) => line.trim().endsWith('.png'))?.trim();
  check('a file path was inserted', Boolean(pastedPath), pastedPath ?? '(none)');

  step('4. the path is real, and the bytes are right');
  if (pastedPath) {
    check('the file exists on disk', existsSync(pastedPath), pastedPath);
    if (existsSync(pastedPath)) {
      const onDisk = readFileSync(pastedPath);
      const expected = Buffer.from(PNG_BASE64, 'base64');
      check('the bytes match what was pasted', onDisk.equals(expected),
        `${onDisk.length} bytes on disk, ${expected.length} sent`);
      // A PNG must still be a PNG: the server sniffs rather than trusting the
      // declared type, and this proves it did not mangle the content.
      check('it is still a PNG', onDisk.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])));
    }

    // It must land inside the session's own directory, where the agent can reach
    // it, and under the Manager's subdirectory rather than beside real files.
    const expectedDir = path.join(workingDir || '/tmp', '.jcode-manager', 'pasted');
    check('it was written next to the session', pastedPath.startsWith(expectedDir),
      `expected under ${expectedDir}`);
  }

  step('5. a text paste is untouched');
  await box.fill('');
  await page.evaluate(() => {
    const transfer = new DataTransfer();
    transfer.setData('text/plain', 'just some words');
    document.querySelector('textarea').dispatchEvent(
      new ClipboardEvent('paste', { clipboardData: transfer, bubbles: true, cancelable: true }),
    );
  });
  await page.waitForTimeout(800);
  // The browser inserts the text itself; the handler must not have intercepted it.
  const afterText = await box.inputValue();
  check('a plain text paste was not intercepted', !afterText.includes('.jcode-manager'), afterText);

  check('no uncaught page errors', errors.length === 0, errors[0] ?? '');

  step('6. clean up');
  if (pastedPath && existsSync(pastedPath)) {
    rmSync(path.dirname(pastedPath), { recursive: true, force: true });
    check('the pasted file was removed', !existsSync(pastedPath));
  }
  const archived = await page.evaluate(async (id) => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch(`/api/v1/sessions/${encodeURIComponent(id)}/archive`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    });
    return response.ok;
  }, ownId);
  check('the scratch session was archived', archived);
} catch (error) {
  console.log(`\nunexpected failure: ${error.message}`);
  await page.screenshot({ path: 'browser-check/paste-error.png' }).catch(() => {});
  failures += 1;
} finally {
  await browser.close();
}

console.log(failures === 0 ? '\nPASTE CHECK PASSED' : `\nPASTE CHECK FAILED (${failures} problems)`);
process.exit(failures === 0 ? 0 : 1);
