/**
 * The Changes section, driven against a real repository.
 *
 * The unit tests feed the component a fixture; this drives the real panel
 * against a session whose working directory is this checkout, and compares
 * what the panel says with what git itself reports. A panel that shows a
 * plausible number is worse than one that shows none.
 */
import { chromium } from 'playwright';
import { execFileSync } from 'node:child_process';

const base = process.argv.includes('--base')
  ? process.argv[process.argv.indexOf('--base') + 1]
  : 'http://127.0.0.1:8825';

let failures = 0;
const check = (name, ok, detail) => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'} ${name}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1500, height: 1100 } });

try {
  await page.goto(base);
  await page.waitForTimeout(2500);

  // A session running inside a git repository.
  const target = await page.evaluate(async () => {
    const response = await fetch('/api/v1/sessions?limit=60', { credentials: 'include' });
    const items = (await response.json()).items ?? [];
    for (const s of items) {
      if (!s.workingDir) continue;
      const git = await fetch(`/api/v1/sessions/${s.sessionId}/git`, { credentials: 'include' });
      if (!git.ok) continue;
      const body = await git.json();
      if (body.repository) return { id: s.sessionId, dir: s.workingDir, expected: body };
    }
    return null;
  });

  if (!target) {
    console.log('  no session is running inside a repository; nothing to compare');
    await browser.close();
    process.exit(0);
  }
  console.log(`Changes (session in ${target.dir.split('/').pop()})`);

  /*
   * The server's answer is compared against git run directly, so a parser that
   * agrees with itself but not with git is caught.
   */
  const real = execFileSync('git', ['-C', target.dir, 'status', '--porcelain=v2', '--untracked-files=all'], {
    encoding: 'utf8',
  })
    .split('\n')
    .filter((line) => /^[12?u] /.test(line)).length;
  check('the count matches git itself', target.expected.total === real, `panel ${target.expected.total} vs git ${real}`);

  const branch = execFileSync('git', ['-C', target.dir, 'branch', '--show-current'], { encoding: 'utf8' }).trim();
  check('the branch matches git itself', target.expected.branch === branch, `panel ${target.expected.branch} vs git ${branch}`);

  // Now the panel, which is the part a person sees.
  await page.evaluate((id) => {
    window.location.hash = `#/session/${id}`;
  }, target.id);
  await page.waitForTimeout(1500);
  const row = page.locator(`[data-session-id="${target.id}"]`);
  if (await row.count()) await row.first().click();
  else await page.getByRole('button', { name: new RegExp(target.dir.split('/').pop(), 'i') }).first().click();
  await page.waitForTimeout(7000);

  const section = page.getByRole('button', { name: /^Changes/ }).first();
  check('the panel has a Changes section', (await section.count()) > 0);
  await section.click();
  await page.waitForTimeout(2000);

  const panel = page.locator('aside').last();
  check('it names the branch', (await panel.getByText(branch, { exact: true }).count()) > 0);

  if (target.expected.files.length > 0) {
    const first = target.expected.files.find((f) => !f.untracked) ?? target.expected.files[0];
    check('it lists changed files', (await panel.getByText(first.path.split('/').pop()).count()) > 0);

    // A diff must not be fetched for a row nobody opened.
    const before = await page.evaluate(() => performance.getEntriesByType('resource')
      .filter((e) => e.name.includes('/git/diff')).length);
    check('no diff is fetched for an unopened row', before === 0, `${before} requests`);

    if (!first.untracked) {
      const fileRow = panel.getByRole('button', { name: new RegExp(first.path.split('/').pop().replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) }).first();
      if (await fileRow.count()) {
        await fileRow.click();
        await page.waitForTimeout(2500);
        const shown = await panel.locator('pre').first().textContent().catch(() => '');
        check('opening a file shows its diff', Boolean(shown && shown.length > 10), `${(shown || '').length} chars`);
        check('the diff is a real diff', /^diff --git|^@@|^[-+]/m.test(shown || ''));
      }
    }
  }

  // Read-only: nothing here may alter the repository.
  for (const name of [/^stage$/i, /^commit$/i, /^discard$/i, /^revert$/i]) {
    check(`no ${String(name)} control`, (await panel.getByRole('button', { name }).count()) === 0);
  }
} catch (error) {
  failures += 1;
  console.log(`  FAIL unexpected error — ${error.message}`);
} finally {
  await browser.close();
}

console.log(failures ? `\ngit-panel-check: ${failures} failed` : '\ngit-panel-check: all good');
process.exit(failures ? 1 : 0);
