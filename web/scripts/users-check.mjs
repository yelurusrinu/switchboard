/**
 * The people screen, driven the way an administrator drives it.
 *
 * This is the last thing in the product that could only be done from a
 * terminal, so the acceptance path is "add someone from the UI and have them
 * really exist". It creates a real account on the real Manager and removes it
 * again in a finally.
 */
import { chromium } from 'playwright';

const base = process.argv.includes('--base')
  ? process.argv[process.argv.indexOf('--base') + 1]
  : 'http://127.0.0.1:8825';

let failures = 0;
const check = (name, ok, detail) => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'} ${name}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1400, height: 1000 } });
const name = `check-user-${Date.now()}`;
let createdId = null;

try {
  await page.goto(base);
  await page.waitForTimeout(2500);

  console.log('People');
  await page.getByRole('button', { name: /^Account:/ }).click();
  await page.waitForTimeout(600);
  await page.getByRole('menuitem', { name: /settings/i }).click();
  await page.waitForTimeout(1200);

  const tab = page.getByRole('tab', { name: /people/i });
  check('Settings has a People tab', (await tab.count()) > 0);
  await tab.click();
  await page.waitForTimeout(1500);

  const dialog = page.locator('[role="dialog"]').first();
  check('it lists the accounts that exist', (await dialog.getByRole('listitem').count()) > 0);
  /*
   * Who "you" are depends on how this window signed in.
   *
   * The desktop app trusts loopback and skips the login, so /me answers with a
   * synthetic account that matches no row: nothing is marked "you" and the
   * server's self-delete rule cannot fire. A first version of this check
   * assumed a "You" chip and hung waiting for it. Both shapes are legitimate,
   * so the check asks which one it is looking at.
   */
  const me = await page.evaluate(async () => {
    const response = await fetch('/api/v1/me', { credentials: 'include' });
    return response.ok ? response.json() : null;
  });
  const localTrust = me?.id === 'local-trust';
  console.log(`  note signed in as ${localTrust ? 'local trust (no row is you)' : me?.name}`);

  if (localTrust) {
    check(
      'it says no row is yours, and why that is safe',
      (await dialog.getByText(/signed in through local trust/i).count()) > 0,
    );
  } else {
    check('it marks which one is you', (await dialog.getByText(/^you$/i).count()) > 0);
    const you = dialog.getByRole('listitem').filter({ hasText: /you/i }).first();
    check('your own account cannot be removed', await you.getByRole('button', { name: /remove/i }).isDisabled());
    check('and it says why', (await you.getByText(/cannot remove your own account/i).count()) > 0);
  }

  // The last admin is refused whoever is asking, so it is checked either way.
  const admins = await page.evaluate(async () => {
    const response = await fetch('/api/v1/users', { credentials: 'include' });
    const items = (await response.json()).items ?? [];
    return items.filter((u) => u.role === 'admin').map((u) => u.name);
  });
  if (admins.length === 1) {
    const only = dialog.getByRole('listitem').filter({ hasText: admins[0] }).first();
    check(
      'the only administrator cannot be removed',
      await only.getByRole('button', { name: /remove/i }).isDisabled(),
      admins[0],
    );
    check(
      'and it says to make another admin first',
      (await only.getByText(/make another admin first/i).count()) > 0,
    );
  } else {
    console.log(`  note ${admins.length} admins, so the last-admin rule is not exercised here`);
  }

  // REQUIREMENT: add someone, without a terminal.
  await dialog.getByRole('textbox', { name: /name of the person/i }).fill(name);
  const add = dialog.getByRole('button', { name: /add person/i });
  check('adding is offered once a name is given', !(await add.isDisabled()));
  await add.click();
  await page.waitForTimeout(2500);

  // The token exists once, so it must be shown and copyable.
  const tokenPanel = dialog.getByText(/can sign in with this token/i);
  check('the sign-in token is shown', (await tokenPanel.count()) > 0);
  check(
    'it warns the token cannot be shown again',
    (await dialog.getByText(/cannot be shown again/i).count()) > 0,
  );
  const done = dialog.getByRole('button', { name: /^done$/i });
  check('it cannot be dismissed before copying', await done.isDisabled());

  // The account really exists on the server, which is the whole point.
  const made = await page.evaluate(async (want) => {
    const response = await fetch('/api/v1/users', { credentials: 'include' });
    if (!response.ok) return { error: response.status };
    const items = (await response.json()).items ?? [];
    const hit = items.find((u) => u.name === want);
    return { found: Boolean(hit), id: hit?.id, role: hit?.role };
  }, name);
  check('the account really exists on the server', made.found === true, JSON.stringify(made));
  check('it was created as an operator, not an admin', made.role === 'operator', made.role);
  createdId = made.id;

  // REQUIREMENT: removing asks first.
  await page.reload();
  await page.waitForTimeout(2500);
  await page.getByRole('button', { name: /^Account:/ }).click();
  await page.waitForTimeout(600);
  await page.getByRole('menuitem', { name: /settings/i }).click();
  await page.waitForTimeout(1000);
  await page.getByRole('tab', { name: /people/i }).click();
  await page.waitForTimeout(1500);

  const row = page.locator('[role="dialog"]').first().getByRole('listitem').filter({ hasText: name }).first();
  check('the new account is listed', (await row.count()) > 0);
  await row.getByRole('button', { name: /remove/i }).click();
  await page.waitForTimeout(500);
  check('removing asks first', (await row.getByText(/remove\?/i).count()) > 0);

  const stillThere = await page.evaluate(async (id) => {
    const response = await fetch('/api/v1/users', { credentials: 'include' });
    const items = (await response.json()).items ?? [];
    return items.some((u) => u.id === id);
  }, createdId);
  check('asking removes nothing', stillThere === true);

  await row.getByRole('button', { name: /^remove$/i }).click();
  await page.waitForTimeout(2000);

  const gone = await page.evaluate(async (id) => {
    const response = await fetch('/api/v1/users', { credentials: 'include' });
    const items = (await response.json()).items ?? [];
    return !items.some((u) => u.id === id);
  }, createdId);
  check('confirming really removes the account', gone === true);
  if (gone) createdId = null;
} catch (error) {
  failures += 1;
  console.log(`  FAIL unexpected error — ${error.message}`);
} finally {
  // This creates a real account, so it must not leave one behind.
  if (createdId) {
    const status = await page.evaluate(
      async (id) => (await fetch(`/api/v1/users/${id}`, { method: 'DELETE', credentials: 'include' })).status,
      createdId,
    );
    console.log(`  note cleaned up the created account (HTTP ${status})`);
  }
  await browser.close();
}

console.log(failures ? `\nusers-check: ${failures} failed` : '\nusers-check: all good');
process.exit(failures ? 1 : 0);
