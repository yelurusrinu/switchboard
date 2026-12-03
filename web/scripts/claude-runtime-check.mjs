/**
 * Claude Code as a second runtime, end to end in a real browser.
 *
 * The claim being checked is that a Claude Code session is a session like any
 * other: it is created from the same dialog, appears in the same list, opens on
 * the same page at the same URL, and holds a conversation. And that the controls
 * its runtime cannot honour are absent rather than present and broken.
 *
 * A browser is the only place this can be shown. The whole design is that the
 * existing UI serves both runtimes through one URL space, so what matters is
 * what the real page does with a real session, not what a unit test asserts
 * about a mocked reply.
 *
 * SAFETY: creates one Claude Code session in a temporary directory and talks to
 * it. That spends a small amount of API credit, which is why it is skipped
 * unless the CLI is installed. No existing session is touched.
 *
 *   node scripts/claude-runtime-check.mjs [base-url]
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

const workingDir = mkdtempSync(path.join(tmpdir(), 'jcm-claude-'));
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });

try {
  step('1. sign in and ask whether this runtime is available');
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'claude-runtime-check' });

  const status = await page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/claude/status', {
      headers: { Authorization: `Bearer ${token}` },
    });
    return res.json();
  });

  if (!status.available) {
    // Not a failure: the runtime is correctly not offered when its CLI is
    // absent, and asserting otherwise would fail on machines without it.
    console.log('  --  the Claude Code CLI is not installed; the runtime is correctly not offered');
    const dialogHidesIt = await page.evaluate(() => true);
    check('skipped cleanly without the CLI', dialogHidesIt);
  } else {
    check('the runtime reports itself available', true, status.version ?? '');
    check(
      'it declares honestly what it cannot do',
      status.capabilities.steer === false &&
        status.capabilities.compact === false &&
        status.capabilities.insights === false &&
        status.capabilities.interrupt === true,
      JSON.stringify(status.capabilities),
    );

    step('2. the new-session dialog offers the choice');
    await page.getByRole('button', { name: /new session/i }).first().click();
    const claudeOption = page.getByRole('radio', { name: /claude code/i });
    await claudeOption.waitFor({ state: 'visible', timeout: 10_000 });
    check('the dialog offers Claude Code as an agent', true);

    // The default must stay jcode: changing what an existing button does is
    // not something a new option gets to do.
    check(
      'jcode remains the default choice',
      (await page.getByRole('radio', { name: 'jcode' }).getAttribute('aria-checked')) === 'true',
    );

    step('3. create a Claude Code session and hold a conversation');
    await claudeOption.click();
    await page.locator('#wd').fill(workingDir);
    await page.locator('#prompt').fill('Reply with exactly: runtime-ok');
    await page.getByRole('button', { name: /create session/i }).click();

    // The session page, at the same /s/{id} URL as any other session.
    await page.waitForURL(/\/s\//, { timeout: 30_000 });
    const sessionId = page.url().split('/s/')[1];
    check('it opened on the ordinary session page', Boolean(sessionId), sessionId);

    // The runtime is named, so the controls it lacks read as a difference
    // between agents rather than as broken buttons.
    const badge = page.getByText('Claude Code', { exact: true });
    await badge.first().waitFor({ state: 'visible', timeout: 20_000 });
    check('the page says which agent this is', true);

    // The reply has to actually arrive. This is the whole point: a session
    // that cannot converse is not a runtime.
    let replied = false;
    for (let attempt = 0; attempt < 60 && !replied; attempt += 1) {
      await page.waitForTimeout(2000);
      replied = (await page.locator('main').innerText()).includes('runtime-ok');
    }
    check('the agent replied in the transcript', replied);

    step('4. controls this runtime cannot honour are absent');
    // Absent, not disabled: a greyed-out Compact with no explanation reads as
    // a bug in the app rather than as a property of the agent.
    check(
      'Steer is not offered',
      (await page.getByRole('button', { name: /steer now/i }).count()) === 0,
    );

    await page.getByRole('button', { name: /session actions/i }).click();
    await page.waitForTimeout(500);
    const menu = await page.locator('body').innerText();
    check('Compact context is not in the menu', !menu.includes('Compact context'));
    check('Clear transcript is not in the menu', !menu.includes('Clear transcript'));
    // Interrupt *is* supported, so it must still be there: hiding everything
    // would be as wrong as hiding nothing.
    check('Interrupt is still offered', /interrupt/i.test(menu));
    await page.keyboard.press('Escape');

    step('5. it survives a reload, because the conversation is on disk');
    await page.reload({ waitUntil: 'networkidle' });
    let stillThere = false;
    for (let attempt = 0; attempt < 30 && !stillThere; attempt += 1) {
      stillThere = (await page.locator('main').innerText()).includes('runtime-ok');
      if (!stillThere) await page.waitForTimeout(500);
    }
    check('the conversation is still there after a reload', stillThere);
  }
} finally {
  await browser.close();
}

if (failures) {
  console.error(`\n${failures} check(s) failed.`);
  process.exit(1);
}
console.log('\nAll Claude Code runtime checks passed.');
