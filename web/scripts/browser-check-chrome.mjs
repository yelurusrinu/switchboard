/**
 * Real-browser acceptance sweep for the August chrome and composer work.
 *
 * These requirements were first "verified" by grepping the shipped JS bundle
 * for the strings they introduced. That proves a string was compiled in and
 * nothing whatever about what renders: it cannot say whether the search field
 * sits in the middle of the bar, whether the working counter stays silent for a
 * session whose running state was only inferred, or whether a dictated message
 * actually leaves the browser carrying its voice note. Each of those is checked
 * here by driving the running app.
 *
 *   node scripts/browser-check-chrome.mjs --base http://127.0.0.1:7799
 *
 * The dictation case needs a microphone, so Chromium is launched with a fake
 * capture device and the speech endpoints are stubbed at the network edge. What
 * is under test is what the app does with a transcript, not whether Whisper
 * hears correctly; that was verified separately against the real engine.
 */
import { chromium } from 'playwright';
import { mkdirSync, readFileSync, rmSync, writeFileSync, existsSync } from 'node:fs';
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
/** Set when this run had to create an account, so it can remove it again. */
let registered = false;
let registeredEmail = '';

const results = [];
const check = (name, pass, detail) => {
  results.push({ name, pass });
  console.log(`  ${pass ? 'PASS' : 'FAIL'}  ${name}${detail ? ` :: ${detail}` : ''}`);
};

async function signIn(page) {
  await page.goto(base);
  if (existsSync(tokenFile)) {
    const token = readFileSync(tokenFile, 'utf8').trim();
    await page.evaluate((value) => localStorage.setItem('jcode-manager.token', value), token);
    await page.goto(base);
    if (await page.locator('[data-titlebar]').count()) return true;
  }
  /*
   * Fall back to registering, so the script works against a fresh database.
   *
   * The account is remembered so it can be removed again at the end. Every run
   * used to leave a uniquely-named one behind, and a real machine had
   * collected ten of them by the time the People screen made them visible: a
   * check that quietly accumulates accounts on the user's own install is a
   * check with a side effect nobody asked for.
   */
  const email = `chrome-check-${Date.now()}@test.local`;
  const response = await page.evaluate(
    async ([origin, address]) => {
      const res = await fetch(`${origin}/api/v1/auth/register`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: `Chrome Check ${Date.now()}`, email: address, password: 'correct-horse-battery' }),
      });
      return res.ok ? (await res.json()).token : null;
    },
    [base, email],
  );
  if (!response) return false;
  registered = true;
  registeredEmail = email;
  writeFileSync(tokenFile, response);
  await page.evaluate((value) => localStorage.setItem('jcode-manager.token', value), response);
  await page.goto(base);
  return true;
}

const browser = await chromium.launch({
  args: [
    '--use-fake-ui-for-media-stream',
    '--use-fake-device-for-media-stream',
  ],
});
const context = await browser.newContext({ viewport: { width: 1400, height: 900 } });
await context.grantPermissions(['microphone'], { origin: base });
const page = await context.newPage();

try {
  if (!(await signIn(page))) {
    console.error('could not sign in; is the Manager running at', base, '?');
    process.exit(2);
  }
  await page.waitForSelector('[data-titlebar]', { timeout: 20000 });
  await page.waitForTimeout(1500);

  // --- The titlebar -------------------------------------------------------
  const search = page.getByRole('button', { name: /search sessions, agents and files/i });
  check('search is reachable from the titlebar actions', (await search.count()) > 0);

  if (await search.count()) {
    const insideTitlebar = await search.first().evaluate((node) =>
      Boolean(node.closest('[data-titlebar]')));
    check('the search control lives inside the titlebar', insideTitlebar);

    await search.first().click();
    const palette = page.getByPlaceholder(/jump to a session/i);
    await palette.waitFor({ timeout: 5000 }).catch(() => {});
    check('clicking it opens the command palette', (await palette.count()) > 0);
    await page.keyboard.press('Escape');
  }

  const newSession = page.getByRole('button', { name: /new session/i }).first();
  const bell = page.locator('[data-notifications-trigger] button').first();
  if ((await newSession.count()) && (await bell.count())) {
    const a = await newSession.boundingBox();
    const b = await bell.boundingBox();
    check('New session precedes notifications', a.x < b.x);
  }

  check('the sidebar no longer holds a second search box',
    (await page.getByPlaceholder(/filter sessions/i).count()) === 0);

  // --- Session rows -------------------------------------------------------
  // Rows live in the flat list, which the status filter switches to.
  const trigger = page.getByRole('button', { name: /^All$/ }).first();
  if (await trigger.count()) {
    await trigger.click().catch(() => {});
    await page.waitForTimeout(400);
    await page.getByText(/^Running$/).first().click().catch(() => {});
  }
  await page.waitForSelector('[data-session-row]', { timeout: 20000 }).catch(() => {});
  await page.waitForTimeout(1200);

  const order = await page.evaluate(() => {
    const row = document.querySelector('[data-session-row]');
    if (!row) return { found: false };
    const icons = [...row.querySelectorAll('[title]')];
    const state = icons.find((i) =>
      /running|idle|error|working|completed|unknown/i.test(i.getAttribute('title') || ''));
    const name = row.querySelector('[data-session-name]');
    if (!state || !name) return { found: false };
    const attention = icons.find((i) => i !== state &&
      /needs you|error|waiting|attention|permission/i.test(i.getAttribute('title') || ''));
    return {
      found: true,
      stateFirst: Boolean(state.compareDocumentPosition(name) & Node.DOCUMENT_POSITION_FOLLOWING),
      attentionLast: attention
        ? Boolean(name.compareDocumentPosition(attention) & Node.DOCUMENT_POSITION_FOLLOWING)
        : null,
    };
  });
  if (order.found) {
    check('the run-state icon comes before the session name', order.stateFirst);
    if (order.attentionLast !== null) {
      check('an attention badge comes after it', order.attentionLast);
    }
  } else {
    console.log('  (no session row on screen; row order not exercised)');
  }

  await page.screenshot({ path: path.join(shotDir, 'chrome-sweep.png') });

  // --- The composer, on a real session ------------------------------------
  const firstRow = page.locator('[data-session-row]').first();
  if (await firstRow.count()) {
    await firstRow.click();
    const composer = page.locator('textarea[aria-label="Message the agent"]');
    await composer.waitFor({ timeout: 20000 }).catch(() => {});

    if (await composer.count()) {
      const sessionId = page.url().split('/s/')[1];
      const snapshot = await page.evaluate(async ([origin, id]) => {
        const token = localStorage.getItem('jcode-manager.token');
        const res = await fetch(`${origin}/api/v1/sessions/${id}`, {
          headers: { Authorization: `Bearer ${token}` },
        });
        const body = await res.json();
        return body.snapshot || body.summary;
      }, [base, sessionId]);

      await page.waitForTimeout(1500);
      const placeholder = await composer.getAttribute('placeholder');
      const counting = /\(\d+s\)/.test(placeholder || '');

      // The counter claims to be watching a turn, so it needs stronger evidence
      // than the badge: a state merely inferred from write recency is also true
      // for a minute after a turn ends.
      if (snapshot.state === 'RUNNING' && snapshot.stateSource === 'INFERRED') {
        check('no working counter for an inferred running state', !counting,
          JSON.stringify(placeholder));
      } else if (snapshot.state === 'RUNNING' && snapshot.stateSource === 'OBSERVED') {
        check('the working counter runs for an observed turn', counting,
          JSON.stringify(placeholder));
      } else {
        console.log(`  (session is ${snapshot.state}/${snapshot.stateSource}; counter not exercised)`);
      }

      // --- Dictation ------------------------------------------------------
      const sent = [];
      await page.route('**/api/v1/speech/status', (route) =>
        route.fulfill({ status: 200, contentType: 'application/json',
          body: '{"available":true,"url":"stub"}' }));
      await page.route('**/api/v1/speech/transcribe', (route) =>
        route.fulfill({ status: 200, contentType: 'application/json',
          body: '{"text":"deploy RH to staging"}' }));
      await page.route('**/api/v1/sessions/*/message', async (route) => {
        try { sent.push(JSON.parse(route.request().postData() || '{}')); } catch { /* ignore */ }
        await route.fulfill({ status: 202, contentType: 'application/json', body: '{"accepted":true}' });
      });

      await page.reload();
      await composer.waitFor({ timeout: 20000 });
      await page.waitForTimeout(1500);

      await composer.fill('typed by hand');
      await page.getByRole('button', { name: /^Send$/ }).click();
      await page.waitForTimeout(1000);
      check('a typed message carries no voice note',
        sent.length > 0 && !/Dictated by voice/.test(sent.at(-1).content || ''));

      const dictate = page.getByRole('button', { name: /dictate/i });
      if (await dictate.count()) {
        await dictate.first().click();
        await page.waitForTimeout(1600);
        await page.getByRole('button', { name: /stop/i }).first().click();
        await page
          .waitForFunction(() => document
            .querySelector('textarea[aria-label="Message the agent"]')
            ?.value.includes('deploy RH to staging'), { timeout: 15000 })
          .catch(() => {});

        const draft = await composer.inputValue();
        check('a transcript lands in the composer', draft.includes('deploy RH to staging'));

        if (draft.includes('deploy RH to staging')) {
          await page.getByRole('button', { name: /^Send$/ }).click();
          await page.waitForTimeout(1200);
          const body = sent.at(-1)?.content || '';
          check('a dictated message carries the voice note', /Dictated by voice/.test(body));
          check('the spoken words still come first', body.startsWith('deploy RH to staging'));
        }
      }
    }
  }
} finally {
  /*
   * Remove the account this run created, if it created one.
   *
   * Only its own: an account reused from a previous run belongs to that run's
   * token file and deleting it would break the next invocation. Failure here
   * is reported rather than thrown, because a cleanup that fails the check
   * would turn tidying into a false alarm about the product.
   */
  if (registered) {
    /*
     * Deleted through a local-trust session, not by the account itself.
     *
     * The server refuses to let anyone delete their own account, so asking as
     * the account being removed returns 400 -- which is the rule working, and
     * what the first version of this cleanup ran into. A second page on the
     * same loopback origin is trusted as an administrator and can do it.
     */
    const removed = await context
      .newPage()
      .then(async (admin) => {
        await admin.goto(base);
        const status = await admin.evaluate(async (address) => {
          const list = await fetch('/api/v1/users', { credentials: 'include' });
          if (!list.ok) return `list ${list.status}`;
          const items = (await list.json()).items ?? [];
          const mine = items.find((u) => u.email === address);
          if (!mine) return 'already gone';
          const res = await fetch(`/api/v1/users/${mine.id}`, {
            method: 'DELETE',
            credentials: 'include',
          });
          return res.status;
        }, registeredEmail);
        await admin.close();
        return status;
      })
      .catch((error) => error.message);
    console.log(`  note removed the account this run created (${removed})`);
    // The token file names an account that no longer exists.
    if (removed === 200) rmSync(tokenFile, { force: true });
  }
  await browser.close();
}

const failed = results.filter((r) => !r.pass);
console.log(`\n${results.length - failed.length}/${results.length} checks passed`);
process.exit(failed.length ? 1 : 0);
