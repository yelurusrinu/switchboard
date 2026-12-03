/**
 * A Codex session shows its conversation.
 *
 * This is the check that would have caught the bug it exists for: the Manager
 * answered every Codex history request with an empty list, so opening a Codex
 * session showed a blank transcript however much had been said in it. Only the
 * live events of the current process ever appeared, and quitting the app lost
 * the conversation entirely.
 *
 * Driven against the real CLI and the real rollout files, because the bug was
 * a belief about what the CLI offers rather than a coding mistake, and only
 * the CLI can settle that.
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
const page = await browser.newPage({ viewport: { width: 1500, height: 1000 } });
let created = null;

try {
  await page.goto(base);
  await page.waitForTimeout(2500);

  const codex = await page.evaluate(async () => {
    const response = await fetch('/api/v1/codex/status', { credentials: 'include' });
    return response.ok ? response.json() : null;
  });
  if (!codex?.available || codex.loggedIn === false) {
    console.log('  Codex is not installed or not signed in; nothing to check');
    await browser.close();
    process.exit(0);
  }

  console.log('Codex history');

  // A session of this check's own, so nothing real is disturbed.
  const marker = `codex history check ${Date.now()}`;
  const session = await page.evaluate(async (prompt) => {
    const response = await fetch('/api/v1/codex/sessions', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ workingDir: '/tmp', prompt }),
    });
    return response.ok ? response.json() : { error: response.status };
  }, `${marker}: reply with the single word ok`);

  created = session?.session?.sessionId;
  check('a Codex session can be started', Boolean(created), JSON.stringify(session).slice(0, 120));
  if (!created) throw new Error('no session');

  /*
   * The first turn has to finish before there is anything to read back. Waited
   * for rather than slept on: a model's latency is not a constant.
   */
  let history = { messages: [] };
  for (let i = 0; i < 40; i++) {
    await page.waitForTimeout(1500);
    history = await page.evaluate(async (id) => {
      const response = await fetch(`/api/v1/sessions/${id}/history`, { credentials: 'include' });
      return response.ok ? response.json() : { messages: [], error: response.status };
    }, created);
    /*
     * Waits for the ASSISTANT, not for any message at all.
     *
     * The user's prompt lands in the rollout as soon as the turn starts, so
     * "any message" was satisfied a second in and the check then asserted the
     * model had answered when it was still thinking. It reported a working
     * feature as broken twice before this.
     */
    if ((history.messages ?? []).some((m) => m.role === 'assistant' && m.content.trim())) break;
  }

  const messages = history.messages ?? [];
  check('the history is not empty', messages.length > 0, `${messages.length} messages`);
  check(
    'the shape matches the other runtimes',
    Array.isArray(history.messages) && messages.every((m) => m.role && typeof m.content === 'string'),
  );
  check('the prompt that was sent is in it', messages.some((m) => m.content.includes(marker)));
  check('the model answered', messages.some((m) => m.role === 'assistant' && m.content.trim()));

  /*
   * The CLI injects environment and plugin blocks with role "user". They are
   * indistinguishable from a real prompt by role alone, and showing them puts
   * machinery in the transcript where a person's words belong.
   */
  const machinery = messages.filter((m) =>
    /<environment_context>|<recommended_plugins>|<skills_instructions>|<permissions/.test(m.content),
  );
  check('no injected machinery is shown as something a person said', machinery.length === 0,
    machinery.length ? machinery[0].content.slice(0, 60) : '');
  check(
    'nothing the harness told the model is shown',
    messages.every((m) => m.role === 'user' || m.role === 'assistant'),
  );

  // And the CLI itself has a rollout for this thread, which is where it came from.
  const thread = await page.evaluate(async (id) => {
    const response = await fetch(`/api/v1/sessions/${id}`, { credentials: 'include' });
    return response.ok ? (await response.json()).snapshot : null;
  }, created);
  check('the session reports the Codex runtime', thread?.runtime === 'codex', thread?.runtime);

  // Finally, the transcript a person actually sees.
/*
   * Opened by its own URL, which is how a person shares one.
   *
   * Two earlier attempts failed for their own reasons: a title match clicked
   * whichever of the several "tmp" sessions came first and read 241 characters
   * of an unrelated transcript, and addressing the sidebar row by id found
   * nothing because the sidebar is filtered by recency. The route is /s/<id>,
   * not a hash.
   */
  await page.goto(`${base}/s/${created}`);
  await page
    .locator('main')
    .last()
    .getByText(marker, { exact: false })
    .first()
    .waitFor({ timeout: 25000 })
    .catch(() => {});
  const text = (await page.locator('main').last().textContent()) ?? '';
  check('the transcript renders the conversation', text.includes(marker), `${text.length} chars`);
  check(
    'and renders the reply',
    messages.filter((m) => m.role === 'assistant').every((m) => text.includes(m.content.trim().slice(0, 20))),
  );
} catch (error) {
  failures += 1;
  console.log(`  FAIL unexpected error — ${error.message}`);
} finally {
  // A real session and a real Codex thread; both go.
  if (created) {
    const status = await page.evaluate(
      async (id) => (await fetch(`/api/v1/sessions/${id}`, { method: 'DELETE', credentials: 'include' })).status,
      created,
    );
    console.log(`  note removed the session this check made (HTTP ${status})`);
  }
  await browser.close();
}

console.log(failures ? `\ncodex-history-check: ${failures} failed` : '\ncodex-history-check: all good');
process.exit(failures ? 1 : 0);
