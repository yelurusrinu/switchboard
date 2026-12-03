/**
 * Real-browser check for the palette, notifications toggle, model picker, and
 * steer control.
 *
 * jsdom proves the components render and are wired. It cannot prove the palette
 * portal is actually visible, that ⌘K reaches it through the real key pipeline,
 * or that the modal is not painted behind the transcript. Those need an engine.
 *
 *   node scripts/browser-check-ux.mjs --base http://127.0.0.1:7799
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
// The very first run mints an administrator; later runs reuse that token, since
// the Manager refuses a second bootstrap claim.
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
const context = await browser.newContext({
  viewport: { width: 1440, height: 900 },
  // Granting up front: the toggle's own prompt cannot be answered headlessly.
  permissions: ['notifications'],
});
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
    const saved = readFileSync(tokenFile, 'utf8').trim();
    await page.evaluate((value) => localStorage.setItem('jcode-manager.token', value), saved);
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
  await page.waitForSelector('text=Jcode Manager', { timeout: 15000 });
  await page.waitForSelector('aside', { timeout: 15000 });
  check('dashboard rendered', true);

  step('2. the command palette opens on the keyboard and is actually visible');
  await page.keyboard.press('Meta+k');
  const palette = page.getByPlaceholder(/jump to a session/i);
  await palette.waitFor({ state: 'visible', timeout: 5000 });
  const box = await palette.boundingBox();
  check('palette input has real dimensions', Boolean(box && box.width > 200), JSON.stringify(box));

  /**
   * Centring, measured rather than assumed.
   *
   * The panel was pinned with `left-1/2` plus a `-translate-x-1/2` class, but
   * Motion writes `transform` to animate scale and y, which replaced that class
   * outright and left the panel exactly half its own width right of centre.
   * Nothing in the DOM looked wrong; only the geometry did.
   */
  await page.waitForTimeout(400); // let the entry animation settle
  const centring = await page.evaluate(() => {
    const el = document
      .querySelector('input[placeholder*="Jump to"]')
      ?.closest('div[class*="fixed"]');
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { offset: Math.round(r.left + r.width / 2 - window.innerWidth / 2) };
  });
  check(
    'the palette is actually centred',
    centring !== null && Math.abs(centring.offset) <= 1,
    `${centring?.offset}px from centre`,
  );

  await palette.fill('running');
  await page.waitForTimeout(300);
  const rows = await page.locator('[data-cmd-flat]').count();
  check('filtering leaves matching rows', rows > 0, `${rows} rows`);
  await page.screenshot({ path: path.join(shotDir, 'ux-palette.png') });

  await page.keyboard.press('Escape');
  // Wait for the state, not a duration. A fixed 200ms was shorter than the exit
  // animation, so this passed or failed depending on machine load rather than on
  // whether Escape works.
  const closed = await palette
    .waitFor({ state: 'hidden', timeout: 5000 })
    .then(() => true)
    .catch(() => false);
  check('escape closes it', closed);

  step('3. the notifications toggle flips and persists');
  /**
   * Found by what it does, not by its wording.
   *
   * This asserted on the literal label "Notify me". When the control became an
   * icon button the label changed, the check failed, and it looked like the
   * feature had been deleted when it was only renamed. A check should break when
   * the behaviour breaks, not when someone rewords a tooltip; `aria-pressed` is
   * the part that is actually load-bearing here.
   */
  const bell = page.getByRole('button', { name: /notification|needs your attention/i });
  await bell.first().waitFor({ timeout: 10000 });
  await bell.first().click();

  // The list is the notification now, not a sentence pointing at one.
  const panel = page.getByRole('dialog', { name: /notifications/i });
  await panel.waitFor({ state: 'visible', timeout: 5000 });
  const panelBox = await panel.boundingBox();
  /**
   * Measured against the bell, not against a remembered number.
   *
   * This asserted `y > 40`, which encoded the header height at the time the
   * check was written. The header later tightened to 40px and the panel, which
   * positions itself from the bell's own bottom edge, opened at y=38 and failed
   * a check it had not regressed. The real requirement is that the panel hangs
   * below the control that opened it and is tall enough to be a panel.
   */
  const bellBox = await bell.first().boundingBox();
  check(
    'the panel opens below the bell, not clipped by it',
    Boolean(panelBox && bellBox && panelBox.height > 60 && panelBox.y >= bellBox.y + bellBox.height),
    JSON.stringify({ panel: panelBox, bell: bellBox }),
  );

  // The toggle moved inside the panel: one idea, one place.
  const toggle = panel.getByRole('button', { name: /desktop notifications/i });
  await toggle.waitFor({ timeout: 5000 });
  await toggle.click();
  await page.waitForTimeout(400);
  const stored = await page.evaluate(() => localStorage.getItem('jcode-manager.notifications'));
  check('preference stored', stored === 'on', String(stored));

  await page.keyboard.press('Escape');
  await page.waitForTimeout(300);
  check('escape closes the panel', !(await panel.isVisible().catch(() => false)));

  step('4. open a session from the palette, which is the point of having one');
  // Widen the window first: the palette only offers what the list holds, and a
  // machine with no work in the last three days would otherwise have nothing.
  // The recency chips are now the second dropdown in the compact filter row.
  await page.locator('aside [aria-haspopup="listbox"]').nth(1).click();
  await page.getByRole('option', { name: 'All time', exact: true }).click();
  await page.waitForTimeout(1500);
  await page.keyboard.press('Meta+k');
  await palette.waitFor({ state: 'visible', timeout: 5000 });
  // Step 2 left "running" in the box, and the palette keeps its query, so the
  // first row would be a filter action rather than a session.
  await palette.fill('');
  await page.waitForTimeout(300);
  // The first row is a session: sessions are listed before actions.
  const firstRow = page.locator('[data-cmd-flat="0"] button');
  await firstRow.waitFor({ state: 'visible', timeout: 5000 });
  const rowLabel = (await firstRow.textContent())?.trim();
  await firstRow.click();
  await page.waitForTimeout(1500);
  check('the palette routed to a session', page.url().includes('/s/'), page.url());
  console.log(`       opened: ${rowLabel}`);

  const detail = page.locator('[data-session-id]').first();
  const haveDetail = await detail.isVisible().catch(() => false);
  check('a session detail pane opened', haveDetail);

  if (haveDetail) {
    const modelButton = detail.getByTitle('Change the model for this session');
    check('model control is present in the header', await modelButton.isVisible());
    await modelButton.click();
    const filter = page.getByLabel('Filter models');
    await filter.waitFor({ state: 'visible', timeout: 10000 });
    // Wait for the list to arrive rather than guessing at it. A fixed 1200ms
    // pause failed about one run in four: the model list is fetched when the
    // popover opens, and on a cold cache that request outlasts the guess. A
    // flaky check is worse than no check, because it trains you to rerun.
    await page
      .locator('div.max-h-72 button')
      .first()
      .waitFor({ state: 'visible', timeout: 15000 })
      .catch(() => {});
    await filter.fill('sonnet');
    await page.waitForTimeout(400);
    await page.screenshot({ path: path.join(shotDir, 'ux-models.png') });
    const optionCount = await page
      .locator('div.max-h-72 button')
      .count()
      .catch(() => 0);
    check('the model list loaded and filtered', optionCount > 0, `${optionCount} models`);
    await page.keyboard.press('Escape');
  }

  step('5. no uncaught errors anywhere in that flow');
  check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));
} finally {
  await browser.close();
}

console.log(`\n${failures === 0 ? 'all checks passed' : `${failures} check(s) failed`}`);
process.exit(failures === 0 ? 0 : 1);
