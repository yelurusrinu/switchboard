/**
 * Choosing a model for a Codex session.
 *
 * The picker was empty: the models endpoint answered with an empty list for
 * every Codex session, on the belief that the CLI "offers no way to
 * enumerate". There is no `codex models` subcommand, but the CLI keeps its own
 * catalogue on disk and picks from it, so a session's model could not be
 * changed from the UI at all.
 *
 * Driven against the real CLI's files, because the bug was a belief about what
 * the CLI keeps rather than a coding mistake.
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
const page = await browser.newPage({ viewport: { width: 1500, height: 1000 } });

try {
  await page.goto(base);
  await page.waitForTimeout(2500);

  const session = await page.evaluate(async () => {
    const response = await fetch('/api/v1/sessions?limit=60', { credentials: 'include' });
    const items = (await response.json()).items ?? [];
    return items.find((s) => s.runtime === 'codex')?.sessionId ?? null;
  });
  if (!session) {
    console.log('  no Codex session on this machine; nothing to check');
    await browser.close();
    process.exit(0);
  }

  console.log('Codex model picker');

  const listed = await page.evaluate(async (id) => {
    const response = await fetch(`/api/v1/sessions/${id}/models`, { credentials: 'include' });
    return response.ok ? response.json() : { error: response.status };
  }, session);

  check('the model list is not empty', (listed.models ?? []).length > 0, `${(listed.models ?? []).length} models`);
  check('a current model is reported', Boolean(listed.current), listed.current);
  /*
   * The names come from the CLI's own catalogue, so they are names it will
   * accept. A hand-written list here would be correct until the day it was
   * not, and the failure would land as a turn dying on an unknown model.
   */
  check(
    'the CLI would accept every name offered',
    (listed.models ?? []).every((m) => typeof m === 'string' && m.trim() && !m.startsWith('codex-')),
    (listed.models ?? []).join(', '),
  );

  // The header names the button after the model, which needs the snapshot.
  await page.goto(`${base}/s/${session}`);
  await page.waitForTimeout(6000);
  const button = page.getByRole('button', { name: /gpt-|choose model/i }).first();
  const label = ((await button.textContent()) ?? '').trim();
  check('the header names the current model, not "Choose model"', /gpt-/i.test(label), label);

  await button.click();
  await page.waitForTimeout(1200);
  const panel = page.locator('[role="dialog"]').last();
  const text = (await panel.textContent()) ?? '';
  check('the picker lists the models', (listed.models ?? []).every((m) => text.includes(m)));
  check(
    'it does not claim the change happens in jcode',
    !/in jcode itself/i.test(text),
    text.slice(-70),
  );
  check('it says when the change takes effect', /next turn/i.test(text));

  // Choosing one really changes what the next turn will use.
  const target = (listed.models ?? []).find((m) => m !== listed.current);
  if (target) {
    await panel.getByRole('button', { name: target, exact: true }).first().click();
    await page.waitForTimeout(2500);
    const after = await page.evaluate(async (id) => {
      const response = await fetch(`/api/v1/sessions/${id}`, { credentials: 'include' });
      return response.ok ? (await response.json()).snapshot?.model : null;
    }, session);
    check('choosing a model changes what the session will use', after === target, `${after} vs ${target}`);

    // Put it back, so the check leaves the session as it found it.
    await page.evaluate(
      async ([id, model]) =>
        fetch(`/api/v1/sessions/${id}/model`, {
          method: 'POST',
          credentials: 'include',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ model }),
        }),
      [session, listed.current],
    );
  }
} catch (error) {
  failures += 1;
  console.log(`  FAIL unexpected error — ${error.message}`);
} finally {
  await browser.close();
}

console.log(failures ? `\ncodex-model-check: ${failures} failed` : '\ncodex-model-check: all good');
process.exit(failures ? 1 : 0);
