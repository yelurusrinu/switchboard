/**
 * How long does a typed prompt take to appear?
 *
 * The optimistic echo is supposed to render the user's message on the same frame
 * it is submitted, before jcode acknowledges anything. This measures the actual
 * delay in a real browser against live jcode, so "it feels slow" becomes a number.
 *
 *   node scripts/browser-check-echo.mjs --base http://127.0.0.1:7777
 */
import { chromium } from 'playwright';
import { mkdirSync, readFileSync, writeFileSync, existsSync, rmSync } from 'node:fs';
import path from 'node:path';

const args = process.argv.slice(2);
const flag = (name, fallback = null) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const base = flag('base', 'http://127.0.0.1:7777');
const shotDir = path.resolve('browser-check');
mkdirSync(shotDir, { recursive: true });
// One token file for every browser check: they run against the same Manager, and
// separate files meant a second script reused a token whose database had been
// recreated, so it silently failed to sign in.
const tokenFile = path.join(shotDir, '.token');

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

const browser = await chromium.launch();
const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
const pageErrors = [];
page.on('pageerror', (error) => pageErrors.push(error.message));

try {
  step('1. sign in');
  await page.goto(base, { waitUntil: 'networkidle' });
  const createButton = page.getByRole('button', { name: /create administrator/i });
  if (await createButton.isVisible().catch(() => false)) {
    await page.getByLabel('Your name').fill('echo-check');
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
    // A stale token from a recreated database leaves the sign-in screen up. Drop
    // it and bootstrap again rather than timing out on a missing sidebar.
    const stillSigningIn = await page
      .getByLabel('Access token')
      .isVisible()
      .catch(() => false);
    if (stillSigningIn) {
      rmSync(tokenFile, { force: true });
      await page.evaluate(() => localStorage.removeItem('jcode-manager.token'));
      await page.reload({ waitUntil: 'networkidle' });
    }
  } else {
    // Already bootstrapped, and no token on disk: there is no way to sign in from
    // the UI, so say that plainly instead of timing out on a missing sidebar.
    throw new Error(
      `This Manager is already initialized and no token was saved at ${tokenFile}.\n` +
        'Mint one and save it there, e.g.:\n' +
        `  curl -s -X POST ${base}/api/v1/bootstrap -H 'Content-Type: application/json' ` +
        `-d '{"name":"checks"}' | jq -r .token > ${tokenFile}\n` +
        'Or point --base at a fresh database.',
    );
  }
  await page.waitForSelector('aside', { timeout: 15000 });

  step('2. create a throwaway session to probe');
  // A dedicated session, not whichever one happens to be first: this sends a real
  // prompt, and doing that to the user's actual work would be rude and confusing.
  const workingDir = flag('dir', '/tmp');
  await page.getByRole('button', { name: /new session/i }).first().click();
  await page.getByLabel(/working directory/i).fill(workingDir);
  await page.getByRole('button', { name: /create session/i }).click();
  await page.locator('[data-session-id]').first().waitFor({ timeout: 30000 });
  // History has to finish loading, or the composer is not usable yet.
  await page.getByLabel('Message the agent').waitFor({ timeout: 20000 });
  await page.waitForTimeout(2000);
  check('session open with a composer', true);

  step('3. type a prompt and measure when it appears');
  // Short and self-explanatory, since a real agent will read and answer it.
  const marker = `echo probe ${Date.now()}, reply with just: ok`;
  const box = page.getByLabel('Message the agent');
  await box.click();
  await box.fill(marker);

  // Measure from the click on Send to the marker existing in the transcript.
  const started = Date.now();
  await page.getByRole('button', { name: /^send/i }).click();

  let appearedMs = null;
  try {
    await page.waitForFunction(
      (needle) => document.body.innerText.includes(needle),
      marker,
      { timeout: 15000, polling: 16 },
    );
    appearedMs = Date.now() - started;
  } catch {
    appearedMs = null;
  }

  check(
    'the prompt appears at all',
    appearedMs !== null,
    appearedMs === null ? 'never appeared within 15s' : `${appearedMs}ms`,
  );
  // Optimistic means "this frame". Anything past a few hundred ms means the echo
  // is not local: it is waiting on the network or on a refetch.
  if (appearedMs !== null) {
    check('and it appears optimistically, not after a round trip', appearedMs < 400, `${appearedMs}ms`);
  }

  step('4. the composer clears immediately, so the text is never in two places');
  const remaining = await box.inputValue();
  check('composer emptied', remaining === '', JSON.stringify(remaining));

  step('5. it is shown exactly once, not duplicated by the real turn');
  await page.waitForTimeout(6000);
  const occurrences = await page.evaluate(
    (needle) => document.body.innerText.split(needle).length - 1,
    marker,
  );
  check('appears exactly once', occurrences === 1, `${occurrences} occurrences`);

  step("6. and neither is the agent's reply");
  // The fix refetches history when a turn ends, which put the reply in both the
  // fetched history and the still-live event window. Counting a distinctive part
  // of the transcript is the only way to see that from outside.
  const replyCounts = await page.evaluate(() => {
    const text = document.body.innerText;
    const counts = {};
    for (const line of text.split('\n').map((l) => l.trim())) {
      if (line.length < 2 || line.length > 80) continue;
      counts[line] = (counts[line] ?? 0) + 1;
    }
    return Object.entries(counts)
      .filter(([, n]) => n > 1)
      .slice(0, 5);
  });
  // Chrome, sidebar labels and pill text legitimately repeat; only transcript
  // duplication matters, so this reports rather than hard-fails on any repeat.
  const duplicatedReply = replyCounts.find(([line]) => /^ok\.?$/i.test(line));
  check(
    'the reply is not rendered twice',
    !duplicatedReply,
    duplicatedReply ? JSON.stringify(duplicatedReply) : 'no duplicated reply line',
  );
  await page.screenshot({ path: path.join(shotDir, 'echo.png') });

  step('7. no uncaught errors');
  check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));

  step('8. tidy up after ourselves');
  // Every run of this check creates a real session that stays forever. They
  // accumulated into the hundreds and had to be deleted by hand once already,
  // and worse, a just-finished probe is inside the running-inference window, so
  // it shows up as RUNNING in the sidebar and looks like real work.
  //
  // Archiving is the reversible option: the session and its transcript stay on
  // disk, it just leaves the default list.
  const probeId = await page.evaluate(
    () => document.querySelector('[data-session-id]')?.getAttribute('data-session-id') ?? null,
  );
  if (probeId) {
    const archived = await page.evaluate(async (id) => {
      const token = localStorage.getItem('jcode-manager.token');
      const res = await fetch(`/api/v1/sessions/${id}/archive`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      });
      return res.status;
    }, probeId);
    check('probe session archived', archived === 200 || archived === 204, `http ${archived}`);
  } else {
    check('probe session archived', false, 'could not read the session id');
  }
} finally {
  await browser.close();
}

console.log(`\n${failures === 0 ? 'all checks passed' : `${failures} check(s) failed`}`);
process.exit(failures === 0 ? 0 : 1);
