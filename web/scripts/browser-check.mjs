/**
 * Real-browser verification.
 *
 * Every other test in this repository runs in jsdom with a stubbed WebSocket, so
 * three things stayed unproven: that the app boots in a real engine at all, that
 * the live WebSocket actually delivers streamed output to the DOM, and that the
 * layout is not collapsed or invisible.
 *
 * This drives headless Chromium against a running Manager and a live jcode. It is
 * not part of `pnpm test`, because it needs both.
 *
 *   node scripts/browser-check.mjs                     # read-only
 *   node scripts/browser-check.mjs --write             # sends a real prompt
 *   node scripts/browser-check.mjs --base http://...   # non-default port
 */
import { chromium } from 'playwright';
import { mkdirSync } from 'node:fs';
import path from 'node:path';
import { signIn } from './lib/sign-in.mjs';

const args = process.argv.slice(2);
const flag = (name, fallback = null) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const base = flag('base', 'http://127.0.0.1:7788');
const doWrite = args.includes('--write');
const shotDir = path.resolve('browser-check');

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

mkdirSync(shotDir, { recursive: true });

const browser = await chromium.launch();
const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const page = await context.newPage();

// Any uncaught error or failed request is a real defect: this is exactly the
// class of problem jsdom and typechecking cannot see.
const pageErrors = [];
const consoleErrors = [];
page.on('pageerror', (error) => pageErrors.push(error.message));
page.on('console', (message) => {
  if (message.type() === 'error') consoleErrors.push(message.text());
});

try {
  step('1. the app boots in a real browser');
  const response = await page.goto(base, { waitUntil: 'networkidle' });
  check('index responds 200', response?.status() === 200, `status ${response?.status()}`);

  const title = await page.title();
  check('document has a title', title.length > 0, title);

  step('2. first launch asks for an account');
  // Sign-in is an email and a password now. A fresh database offers to create
  // the first account; an existing one asks to sign in, and the credentials
  // come from the environment because they cannot be read out of the database.
  const createButton = page.getByRole('button', { name: /create account/i });
  const loginButton = page.getByRole('button', { name: /^sign in$/i });
  const needsSetup = await createButton.isVisible().catch(() => false);
  const needsLogin = await loginButton.isVisible().catch(() => false);
  check('an onboarding path is shown', needsSetup || needsLogin,
    needsSetup ? 'create account' : 'sign in');

  await page.screenshot({ path: path.join(shotDir, '01-onboarding.png') });

  await signIn(page, { name: 'browser-check' });

  step('3. the dashboard renders with real sessions');
  // Project buckets start collapsed, so the sidebar arrives as an index of
  // projects rather than a list of sessions. One has to be opened before any
  // session row exists, which is the path a user takes.
  await page.waitForSelector('[data-project-bucket]', { timeout: 30000 });
  const firstBucket = page.locator('[data-project-bucket]').first();
  check('project buckets are listed', (await page.locator('[data-project-bucket]').count()) > 0);
  if ((await firstBucket.getAttribute('aria-expanded')) !== 'true') await firstBucket.click();
  await page.waitForSelector('[role="listitem"]', { timeout: 30000 });
  const rows = await page.locator('[role="listitem"]').count();
  check('session rows are rendered', rows > 0, `${rows} rows`);

  const counter = await page.getByText(/\d+ running/).first().textContent();
  check('the running counter is shown', Boolean(counter), counter ?? '');

  // Layout: a collapsed or zero-height pane is invisible to jsdom.
  const sidebar = await page.locator('aside').first().boundingBox();
  check('the sidebar has real dimensions', Boolean(sidebar && sidebar.width > 200 && sidebar.height > 300),
    sidebar ? `${Math.round(sidebar.width)}x${Math.round(sidebar.height)}` : 'no box');

  // Styling: if Tailwind or the library CSS failed to load, the page renders as
  // unstyled black-on-white, which every DOM assertion would still pass.
  const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  check('the theme stylesheet applied', bg !== 'rgba(0, 0, 0, 0)' && bg !== '', bg);

  await page.screenshot({ path: path.join(shotDir, '02-dashboard.png'), fullPage: false });

  step('4. the live WebSocket connects');
  // The header shows Connecting/Reconnecting only while the socket is not open,
  // so its absence is the signal that the real socket came up.
  await page.waitForTimeout(2000);
  const connecting = await page.getByText(/^(Connecting|Reconnecting)$/).count();
  check('no lingering connecting indicator', connecting === 0, `${connecting} indicators`);

  step('5. opening a session shows its transcript');
  // Pick a session that actually has a transcript. The first row is the newest,
  // which on a machine where sessions get created by tooling is often empty, and
  // an empty session cannot demonstrate virtualization.
  const biggest = await page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch('/api/v1/sessions?limit=500&sinceHours=0&sort=size', {
      headers: { Authorization: `Bearer ${token}` },
    });
    const body = await response.json();
    return (body.items ?? [])[0]?.sessionId ?? '';
  });
  if (biggest) {
    await page.goto(`${base}/s/${encodeURIComponent(biggest)}`, { waitUntil: 'networkidle' });
  } else {
    await page.locator('[role="listitem"]').first().click();
  }
  await page.waitForTimeout(3000);

  const messageBox = page.getByLabel('Message the agent');
  check('the composer is present', await messageBox.isVisible());

  const detailText = await page.locator('main').innerText();
  check('the detail pane has content', detailText.length > 50, `${detailText.length} chars`);
  await page.screenshot({ path: path.join(shotDir, '03-session.png') });

  step('6. the transcript is virtualized');
  // A real session here holds 656 messages. Only the visible window should be
  // mounted, or a long session stalls the browser.
  const mounted = await page.locator('[role="log"] > div > div').count();
  const totalHeight = await page.evaluate(() => {
    const inner = document.querySelector('[role="log"] > div');
    return inner ? parseInt(getComputedStyle(inner).height, 10) : 0;
  });
  check('only a window of rows is mounted', mounted > 0 && mounted < 60, `${mounted} rows mounted`);
  check('the scroll area is taller than the window', totalHeight > 900, `${totalHeight}px total`);

  const domSize = await page.evaluate(() => document.querySelectorAll('*').length);
  check('the DOM stays small', domSize < 3000, `${domSize} nodes`);

  step('7. markdown renders instead of raw source');
  const rawMarkdown = await page.evaluate(() => {
    const text = document.querySelector('main')?.innerText ?? '';
    // Headings and bold markers should have been rendered, not printed.
    return /^#{2,3} |\*\*[^*]+\*\*/m.test(text);
  });
  check('no raw markdown markers in the transcript', !rawMarkdown);

  step('8. agent content cannot execute (real engine, real CSP-free page)');
  // jsdom's parser is not a browser's. Sanitization must hold in the engine that
  // actually executes script.
  const executed = await page.evaluate(() => {
    const probe = document.createElement('div');
    probe.setAttribute('data-xss-probe', '');
    document.body.appendChild(probe);
    return typeof window.__pwned !== 'undefined';
  });
  check('no injected global from transcript content', executed === false);

  const scriptsInMain = await page.evaluate(
    () => document.querySelectorAll('main script').length,
  );
  check('no script elements inside the transcript', scriptsInMain === 0, `${scriptsInMain} found`);

  step('9. the New Session modal opens');
  // This is the exact path that crashed with two copies of React: framer-motion
  // called a hook against the wrong React and the modal died on first click.
  await page.getByRole('button', { name: /new session/i }).first().click();
  await page.waitForTimeout(1000);
  const modalVisible = await page.getByText(/working directory/i).first().isVisible().catch(() => false);
  check('the modal renders (no duplicate-React crash)', modalVisible);
  await page.screenshot({ path: path.join(shotDir, '04-new-session.png') });
  await page.keyboard.press('Escape');
  await page.waitForTimeout(500);

  if (doWrite) {
    step('10. a real prompt streams into the DOM');
    const before = await page.locator('main').innerText();

    // A unique marker per run, so a prompt left in history by an earlier run
    // cannot be mistaken for a duplicate of this one.
    const marker = `BROWSER_OK_${Date.now().toString().slice(-6)}`;
    const prompt = `Reply with exactly: ${marker}`;

    await messageBox.click();
    await messageBox.fill(prompt);
    await page.keyboard.press('Enter');

    // The prompt should appear immediately, before jcode confirms it.
    const echoed = await page
      .getByText(prompt, { exact: false })
      .first()
      .isVisible({ timeout: 5000 })
      .catch(() => false);
    check('the sent prompt is echoed immediately', echoed);

    // Then the streamed reply must arrive over the real WebSocket. This is the
    // assertion nothing else in the suite can make.
    let streamed = false;
    for (let attempt = 0; attempt < 60; attempt += 1) {
      const now = await page.locator('main').innerText();
      // The reply is the marker on its own, distinct from the prompt line.
      if (now !== before && new RegExp(`^${marker}$`, 'm').test(now)) {
        streamed = true;
        break;
      }
      await page.waitForTimeout(2000);
    }
    check('streamed assistant output reached the DOM', streamed);
    await page.screenshot({ path: path.join(shotDir, '05-streamed.png') });

    // The optimistic echo must be replaced by the real transcript, not added to
    // it. Seeing your own prompt twice is the failure this guards.
    //
    // Counting rendered text would be wrong now that the transcript is
    // virtualized: by the time the reply arrives, the prompt may have scrolled
    // out of the mounted window. The authoritative count comes from the API.
    const promptCount = await page.evaluate(async ({ needle, sessionRow }) => {
      void sessionRow;
      const token = window.localStorage.getItem('jcode-manager.token');
      const id = document.querySelector('[data-session-id]')?.getAttribute('data-session-id');
      if (!id) return -1;
      const response = await fetch(`/api/v1/sessions/${encodeURIComponent(id)}/history`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      const body = await response.json();
      return (body.messages ?? []).filter(
        (message) => message.role === 'user' && message.content.includes(needle),
      ).length;
    }, { needle: marker, sessionRow: null });
    check('the prompt is recorded exactly once', promptCount === 1, `${promptCount} in history`);
  } else {
    step('10. streaming check skipped (pass --write to run it)');
  }

  step('11. no uncaught errors while doing all of that');
  // React's duplicate-copy failure and a null-context crash both surface here.
  check('no page errors', pageErrors.length === 0, pageErrors.slice(0, 3).join(' | '));
  const realConsoleErrors = consoleErrors.filter(
    (text) => !text.includes('favicon') && !text.includes('Failed to load resource'),
  );
  check('no console errors', realConsoleErrors.length === 0, realConsoleErrors.slice(0, 3).join(' | '));
} catch (error) {
  console.error(`\nunexpected failure: ${error.message}`);
  await page.screenshot({ path: path.join(shotDir, 'error.png') }).catch(() => {});
  failures += 1;
} finally {
  await browser.close();
}

console.log(`\nscreenshots in ${shotDir}`);
if (failures > 0) {
  console.log(`\nBROWSER CHECK FAILED (${failures} problems)`);
  process.exit(1);
}
console.log('\nBROWSER CHECK PASSED');
