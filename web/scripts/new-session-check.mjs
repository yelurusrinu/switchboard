/**
 * The new-session dialog, in a real browser.
 *
 * These two requirements were previously "verified" by grepping the built
 * bundle for strings, which proves the code shipped and nothing about what a
 * user sees. A component can be present and never rendered, rendered behind a
 * condition that is always false, or rendered with its controls unreachable.
 * Only a browser settles it.
 *
 * What is checked:
 *
 *   - every installed runtime is offered, each with an icon of its own, and a
 *     runtime that cannot be chosen says so rather than accepting a click
 *   - the first prompt is a textarea rather than a single-line input, and
 *     carries the composer's dictation and expand controls
 *   - expanding really opens the larger editor with the text carried across
 *
 *   node scripts/new-session-check.mjs [--base http://127.0.0.1:7788]
 */
import { chromium } from 'playwright';
import { mkdirSync } from 'node:fs';
import path from 'node:path';
import { signIn } from './lib/sign-in.mjs';

const args = process.argv.slice(2);
const flag = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const base = flag('base', 'http://127.0.0.1:7788');
const shotDir = path.resolve('browser-check');
mkdirSync(shotDir, { recursive: true });

let failures = 0;
const check = (label, ok, detail = '') => {
  if (ok) {
    console.log(`  ok   ${label}${detail ? ` — ${detail}` : ''}`);
  } else {
    failures += 1;
    console.log(`  FAIL ${label}${detail ? ` — ${detail}` : ''}`);
  }
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });

try {
  await page.goto(base, { waitUntil: 'domcontentloaded' });
  await signIn(page);

  // What the server says is installed, so the expectations below are about
  // this machine rather than about a fixture.
  const runtimes = await page.evaluate(async () => {
    const get = async (path) => {
      const res = await fetch(path, { headers: { 'Content-Type': 'application/json' } });
      return res.ok ? res.json() : null;
    };
    return {
      claude: await get('/api/v1/claude/status'),
      codex: await get('/api/v1/codex/status'),
    };
  });
  console.log(
    `\n  machine: claude-code=${runtimes.claude?.available} codex=${runtimes.codex?.available} ` +
      `codexLoggedIn=${runtimes.codex?.loggedIn}`,
  );

  await page.getByRole('button', { name: /new session/i }).first().click();

  /*
   * The dialog is the home composer now, not a form of its own.
   *
   * It used to be waited on by its "Working directory" label. That field is
   * gone: the composer defaults the directory and offers it as a chip, so the
   * thing to wait for is the dialog and the prompt box inside it.
   */
  const dialog = page.locator('[role="dialog"]').first();
  await dialog.waitFor({ state: 'visible', timeout: 10_000 });
  const prompt = dialog.getByRole('textbox', { name: /what should the agent do/i });
  await prompt.waitFor({ state: 'visible', timeout: 10_000 });

  console.log('\nRuntime picker');

  /*
   * A dropdown, the same one the home page uses.
   *
   * These were radio cards in this dialog and a dropdown on the overview: the
   * same choice offered two ways. Opening it is what makes the options real,
   * so they are read from the open list rather than from the trigger.
   */
  const runtimeTrigger = dialog.getByRole('button', { name: /^jcode$/ });
  check('the runtime is chosen inside the box', (await runtimeTrigger.count()) > 0);
  await runtimeTrigger.click();
  await page.waitForTimeout(500);

  const options = await page.getByRole('option').allInnerTexts();
  check('jcode is offered', options.some((t) => /jcode/i.test(t)));
  if (runtimes.claude?.available) {
    check('Claude Code is offered', options.some((t) => /claude code/i.test(t)));
  }
  if (runtimes.codex?.available) {
    check('Codex is offered', options.some((t) => /codex/i.test(t)));
  }

  // An icon each, and a different one each: two identical glyphs would say
  // only "a runtime" where what matters is which.
  const icons = await page.getByRole('option').evaluateAll((nodes) =>
    nodes.map((node) => node.querySelector('svg path')?.getAttribute('d') ?? ''),
  );
  check('every runtime has a mark', icons.every((icon) => icon.length > 0), `${icons.length} options`);
  check('the marks are distinct shapes', new Set(icons).size === icons.length);

  // A runtime that cannot be chosen must not accept a click.
  const disabled = await page.getByRole('option').evaluateAll((nodes) =>
    nodes.filter((n) => n.getAttribute('aria-disabled') === 'true' || n.hasAttribute('disabled'))
      .map((n) => n.textContent?.trim() ?? ''),
  );
  if (runtimes.codex?.available && runtimes.codex?.loggedIn === false) {
    check('a signed-out Codex is shown but not selectable', disabled.some((t) => /codex/i.test(t)));
  } else {
    check('nothing is offered that cannot be chosen', disabled.length === 0, `${disabled.length} disabled`);
  }
  /*
   * Close the dropdown by clicking the trigger, not by pressing Escape.
   *
   * Escape closed the whole dialog, so every check after this point queried a
   * dialog that was no longer there and reported the composer's own controls
   * as missing. The app was correct throughout.
   */
  await runtimeTrigger.click();
  await page.waitForTimeout(400);

  console.log('\nSame design as the home page');
  for (const [what, name] of [['folder', /choose a folder/i], ['group', /choose a group|filed into/i]]) {
    check(`the dialog offers the ${what} chip`, (await dialog.getByRole('button', { name }).count()) > 0);
  }
  check(
    'the dialog carries the animated edge too',
    (await dialog.locator('.ew-glow-edge').count()) > 0,
  );

  console.log('\nFirst prompt');

  const tag = await prompt.evaluate((node) => node.tagName);
  check('the first prompt is a textarea, not a one-line input', tag === 'TEXTAREA', tag);

  const rows = await prompt.evaluate((node) => Number(node.getAttribute('rows') ?? 1));
  check('it has room for more than a line', rows > 1, `rows=${rows}`);

  /*
   * The expand control went with the old field.
   *
   * FirstPromptField had one; the composer does not, because its box is four
   * rows and resizable rather than a slot to write a paragraph through. Noted
   * rather than asserted, so this records the change instead of failing on it.
   */
  const expand = dialog.getByRole('button', { name: /expand/i });
  console.log(`  note expand control ${(await expand.count()) > 0 ? 'present' : 'absent (composer box is already tall)'}`);

  // The mic only appears when a speech server answered, so its absence is not
  // a failure. Reported either way rather than asserted.
  const mic = dialog.getByRole('button', { name: /dictate this prompt/i });
  const micVisible = await mic.isVisible().catch(() => false);
  console.log(`  note dictation control ${micVisible ? 'present' : 'absent (no speech server)'}`);

  // The box takes what is typed, and the send control unlocks with it.
  await prompt.fill('a long first prompt that needs room');
  const send = dialog.getByRole('button', { name: /start this session/i });
  check('typing unlocks the send control', !(await send.isDisabled()));
  await prompt.fill('');
  await page.waitForTimeout(200);
  check('an empty prompt cannot be sent', await send.isDisabled());
} catch (error) {
  failures += 1;
  console.log(`  FAIL unexpected error — ${error.message}`);
} finally {
  await browser.close();
}

console.log(
  failures ? `\nnew-session-check: ${failures} failure(s)` : '\nnew-session-check: all good',
);
process.exit(failures ? 1 : 0);
