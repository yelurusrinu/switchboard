/**
 * Does pasting a screenshot actually work?
 *
 * The upload path has backend tests and a jsdom test that fires a synthetic
 * paste event with a hand-built clipboardData. Neither proves the real thing: a
 * genuine ⌘V from the OS clipboard goes through Chromium's own clipboard
 * plumbing, and `event.clipboardData.files` is populated by the browser rather
 * than by the test.
 *
 *   node scripts/browser-check-paste.mjs --base http://127.0.0.1:7799
 */
import { chromium } from 'playwright';
import { mkdirSync, readFileSync, writeFileSync, existsSync, rmSync } from 'node:fs';
import path from 'node:path';

const args = process.argv.slice(2);
const flag = (name, fallback = null) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const base = flag('base', 'http://127.0.0.1:7799');
const shotDir = path.resolve('browser-check');
mkdirSync(shotDir, { recursive: true });
const tokenFile = path.join(shotDir, '.token');

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

const browser = await chromium.launch();
const context = await browser.newContext({
  viewport: { width: 1440, height: 900 },
  permissions: ['clipboard-read', 'clipboard-write'],
});
const page = await context.newPage();
const pageErrors = [];
const failedRequests = [];
const uploads = [];
page.on('pageerror', (error) => pageErrors.push(error.message));
page.on('request', (request) => {
  if (request.url().includes('/images') && request.method() === 'POST') uploads.push(request.url());
});
page.on('response', (response) => {
  if (response.url().includes('/images') && !response.ok()) {
    failedRequests.push(`${response.status()} ${response.url()}`);
  }
});

try {
  step('1. sign in');
  await page.goto(base, { waitUntil: 'networkidle' });
  const createButton = page.getByRole('button', { name: /create administrator/i });
  if (await createButton.isVisible().catch(() => false)) {
    await page.getByLabel('Your name').fill('paste-check');
    await createButton.click();
    await page.waitForTimeout(1500);
    const minted = await page.evaluate(() => localStorage.getItem('jcode-manager.token'));
    if (minted) writeFileSync(tokenFile, minted);
  } else if (existsSync(tokenFile)) {
    await page.evaluate(
      (v) => localStorage.setItem('jcode-manager.token', v),
      readFileSync(tokenFile, 'utf8').trim(),
    );
    await page.reload({ waitUntil: 'networkidle' });
    const stillSigningIn = await page.getByLabel('Access token').isVisible().catch(() => false);
    if (stillSigningIn) {
      rmSync(tokenFile, { force: true });
      await page.evaluate(() => localStorage.removeItem('jcode-manager.token'));
      await page.reload({ waitUntil: 'networkidle' });
    }
  } else {
    throw new Error(`Already initialized and no token at ${tokenFile}.`);
  }
  await page.waitForSelector('aside', { timeout: 15000 });

  step('2. open a throwaway session');
  await page.getByRole('button', { name: /new session/i }).first().click();
  await page.getByLabel(/working directory/i).fill(flag('dir', '/tmp'));
  await page.getByRole('button', { name: /create session/i }).click();
  await page.locator('[data-session-id]').first().waitFor({ timeout: 30000 });
  const box = page.getByLabel('Message the agent');
  await box.waitFor({ timeout: 20000 });
  check('composer ready', true);

  step('3. put a real PNG on the system clipboard and press the paste keystroke');
  // A genuine clipboard image, written through the async clipboard API, so the
  // paste that follows is the browser's own and not a synthetic event.
  await page.evaluate(async () => {
    // 1x1 red PNG.
    const b64 =
      'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==';
    const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
    const blob = new Blob([bytes], { type: 'image/png' });
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })]);
  });

  await box.click();
  await page.keyboard.press('ControlOrMeta+V');

  // The upload is asynchronous: FileReader, then a POST, then the draft updates.
  let pasted = null;
  try {
    await page.waitForFunction(
      () => {
        // The path is no longer typed into the textarea: it is shown as a chip
        // beside it and appended to the message at submit, so a 60-character
        // absolute path no longer fills a box meant for a sentence.
        return Boolean(document.querySelector('footer [aria-label^="Remove "]'));
      },
      undefined,
      { timeout: 15000, polling: 100 },
    );
    pasted = await page.evaluate(
      () =>
        document.querySelector('footer [aria-label^="Remove "]')?.getAttribute('aria-label') ?? '',
    );
  } catch {
    pasted = await page.evaluate(
      () =>
        document.querySelector('footer [aria-label^="Remove "]')?.getAttribute('aria-label') ?? '',
    );
  }

  check(
    'a real ⌘V attached the image',
    Boolean(pasted && pasted.includes('.png')),
    JSON.stringify(pasted),
  );
  check('the upload request did not fail', failedRequests.length === 0, failedRequests.join(' | '));
  // Handling paste on both the window and the textarea uploaded the same
  // screenshot twice, which jsdom caught and a human would have seen as two
  // identical attachments.
  check('the image was uploaded exactly once', uploads.length === 1, `${uploads.length} uploads`);

  step('3b. and a chip confirms which image landed');
  /**
   * The chip, not a thumbnail row.
   *
   * The preview moved into the chip's tooltip, which only exists while hovered:
   * a permanent 64px tile plus a full path in the draft cost two rows of a
   * composer that is three rows tall. What has to be true is that the
   * attachment is named and removable.
   */
  const chips = await page.locator('footer [aria-label^="Remove "]').count();
  check('the attachment is listed exactly once', chips === 1, `${chips} chips`);
  const chipText = await page.locator('footer [aria-label^="Remove "]').first().evaluate((el) => el.parentElement?.textContent?.trim() ?? '');
  check('the chip names the file rather than its path', !chipText.includes('/'), JSON.stringify(chipText));

  step('3c. ⌘V works without clicking into the composer first');
  // The reported failure: the paste handler only ran when the textarea already
  // had focus, so pressing ⌘V after taking a screenshot did nothing.
  await box.fill('');
  await page.locator('[data-session-id]').first().click({ position: { x: 400, y: 300 } });
  uploads.length = 0;
  // Counted from the chip already attached above, so this waits for a *second*
  // attachment rather than seeing the first one and passing immediately.
  const chipsBefore = await page.locator('footer [aria-label^="Remove "]').count();
  await page.keyboard.press('ControlOrMeta+V');
  let unfocused = null;
  try {
    await page.waitForFunction(
      (before) => document.querySelectorAll('footer [aria-label^="Remove "]').length > before,
      chipsBefore,
      { timeout: 15000, polling: 100 },
    );
    unfocused = 'attached';
  } catch {
    unfocused = '';
  }
  check(
    'pasting with focus elsewhere still attaches the image',
    Boolean(unfocused),
    JSON.stringify(unfocused),
  );

  step('4. pasting plain text still pastes as text');
  await box.fill('');
  await page.evaluate(async () => navigator.clipboard.writeText('just some text'));
  await box.click();
  await page.keyboard.press('ControlOrMeta+V');
  await page.waitForTimeout(800);
  check('text pasted normally', (await box.inputValue()) === 'just some text', await box.inputValue());

  await page.screenshot({ path: path.join(shotDir, 'paste.png') });

  step('5. no uncaught errors');
  check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));
} finally {
  await browser.close();
}

console.log(`\n${failures === 0 ? 'all checks passed' : `${failures} check(s) failed`}`);
process.exit(failures === 0 ? 0 : 1);
