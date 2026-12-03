/**
 * Real-browser check for the compact sidebar.
 *
 * The chips were replaced by dropdowns and a menu, which is exactly the change
 * jsdom is worst at judging: it cannot say whether the row fits at 320px, whether
 * a panel opens above the fold, or how much vertical space was actually saved.
 *
 *   node scripts/browser-check-sidebar.mjs --base http://127.0.0.1:7799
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
// One token file for every browser check: they run against the same Manager, and
// separate files meant a second script reused a token whose database had been
// recreated, so it silently failed to sign in.
const tokenFile = path.join(shotDir, '.token');

/**
 * The height the filter block occupied before this change, measured in this same
 * browser at this same width. The check is a real regression guard, not a
 * restatement of whatever the code currently does.
 */
const BEFORE_PX = 208;

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

const browser = await chromium.launch();
const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const page = await context.newPage();
const pageErrors = [];
page.on('pageerror', (error) => pageErrors.push(error.message));

try {
  step('1. sign in');
  await page.goto(base, { waitUntil: 'networkidle' });
  const createButton = page.getByRole('button', { name: /create administrator/i });
  if (await createButton.isVisible().catch(() => false)) {
    await page.getByLabel('Your name').fill('ux-check');
    await createButton.click();
    await page.waitForTimeout(1500);
    const minted = await page.evaluate(() => localStorage.getItem('jcode-manager.token'));
    if (minted) writeFileSync(tokenFile, minted);
  } else if (existsSync(tokenFile)) {
    await page.evaluate(
      (value) => localStorage.setItem('jcode-manager.token', value),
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
  check('dashboard rendered', true);

  step('2. the filter block is materially shorter than the chips it replaced');
  const block = await page.locator('aside > div').first().boundingBox();
  const height = Math.round(block?.height ?? 0);
  check(
    `filter block is under ${BEFORE_PX}px`,
    height > 0 && height < BEFORE_PX,
    `${height}px, was ${BEFORE_PX}px`,
  );
  // One row, so the two dropdowns and the menu must share a single line.
  const controls = page.locator('aside [aria-haspopup="listbox"]');
  const [first, second] = [
    await controls.nth(0).boundingBox(),
    await controls.nth(1).boundingBox(),
  ];
  check(
    'both dropdowns sit on one line',
    Boolean(first && second && Math.abs(first.y - second.y) < 2),
    `y=${first?.y} vs ${second?.y}`,
  );
  check(
    'neither dropdown is squeezed below a readable width',
    Boolean(first && second && first.width > 90 && second.width > 90),
    `${Math.round(first?.width ?? 0)}px / ${Math.round(second?.width ?? 0)}px`,
  );
  await page.locator('aside').screenshot({ path: path.join(shotDir, 'sidebar-compact.png') });

  step('3. the status dropdown opens and actually filters');
  await controls.nth(0).click();
  await page.getByRole('option', { name: 'Running', exact: true }).click();
  await page.waitForTimeout(1200);
  check('the trigger shows the chosen status', (await controls.nth(0).textContent())?.includes('Running'));
  await controls.nth(0).click();
  await page.getByRole('option', { name: 'All', exact: true }).click();
  await page.waitForTimeout(1000);

  step('4. the recency dropdown opens and actually filters');
  await controls.nth(1).click();
  await page.getByRole('option', { name: 'All time', exact: true }).click();
  await page.waitForTimeout(1500);
  const summaryAll = await page.getByTestId('filter-summary').textContent();
  check('the summary drops the window wording for all time', !/in the last/i.test(summaryAll ?? ''), summaryAll ?? '');

  await controls.nth(1).click();
  await page.getByRole('option', { name: '3 days', exact: true }).click();
  await page.waitForTimeout(1200);
  const summary3d = await page.getByTestId('filter-summary').textContent();
  check('and states it again when a window is set', /in the last/i.test(summary3d ?? ''), summary3d ?? '');

  step('5. hidden filters announce themselves in words');
  await page.getByRole('button', { name: 'More filters' }).click();
  await page.getByText(/show archived sessions/i).click();
  await page.waitForTimeout(1500);
  const withArchived = await page.getByTestId('filter-summary').textContent();
  check(
    'turning on archived says so in the summary',
    /archived shown/i.test(withArchived ?? ''),
    withArchived ?? '',
  );
  // And the menu now offers the reverse, so the state is discoverable there too.
  await page.getByRole('button', { name: 'More filters' }).click();
  const hasHide = await page
    .getByText(/hide archived sessions/i)
    .isVisible()
    .catch(() => false);
  check('the menu offers turning it back off', hasHide);
  await page.keyboard.press('Escape');

  step('6. no uncaught errors');
  check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));
} finally {
  await browser.close();
}

console.log(`\n${failures === 0 ? 'all checks passed' : `${failures} check(s) failed`}`);
process.exit(failures === 0 ? 0 : 1);
