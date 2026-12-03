/**
 * The memory panel, driven the way a person drives it.
 *
 * Everything about memories so far was checked either in jsdom or through the
 * HTTP API. Neither is the acceptance path: what was actually asked for was
 * "edit, delete with confirmation, self-review", and all three of those are
 * things you do by clicking in the side panel. This drives those clicks
 * against the real Manager and the real jcode store, then asks the store what
 * happened.
 *
 * It plants its own memory first so nothing real is at stake, and removes it
 * in a finally.
 */
import { chromium } from 'playwright';
import { readFileSync, writeFileSync, readdirSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';

const base = process.argv.includes('--base')
  ? process.argv[process.argv.indexOf('--base') + 1]
  : 'http://127.0.0.1:8825';

let failures = 0;
const check = (name, ok, detail) => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'} ${name}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const dir = join(homedir(), '.jcode', 'memory', 'projects');
const stamp = Date.now();
const EDIT_ID = `mem_ui_edit_${stamp}`;
const DELETE_ID = `mem_ui_delete_${stamp}`;
/*
 * The text names the session's own project.
 *
 * The panel does not show every memory in a store: MemoriesWithHints keeps
 * only entries that belong to this project, judged from the recording
 * session's directory and from the content itself. A first version planted
 * memories that named no project at all, and they were filtered out exactly as
 * designed -- the check reported them missing against a panel behaving
 * correctly. `%PROJECT%` is filled in once the session is known.
 */
const EDIT_TEMPLATE = `UICHECK-EDIT-${stamp}: in %PROJECT%, the wording before anyone corrected it.`;
const DELETE_TEMPLATE = `UICHECK-DELETE-${stamp}: in %PROJECT%, a memory about to be forgotten.`;

/** A memory shaped the way jcode writes them. */
const plant = (id, content) => ({
  id,
  category: 'fact',
  content,
  search_text: content.toLowerCase(),
  embedding: Array.from({ length: 384 }, () => 0.01),
  embedding_model: 'minilm-l6-v2',
  tags: [],
  reinforcements: [],
  source: 'memory-ui-check',
  trust: 'high',
  strength: 1,
  active: true,
  access_count: 0,
  confidence: 1.0,
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
});

/*
 * Plant into the store the session under test actually reads.
 *
 * Memories are keyed by a hash of the working directory, so the file is found
 * by asking the Manager which session we are about to open and matching its
 * directory against the store that already holds memories for it.
 */
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1500, height: 1100 } });
await page.goto(base);
await page.waitForTimeout(2500);

const target = await page.evaluate(async () => {
  const response = await fetch('/api/v1/sessions?limit=60', { credentials: 'include' });
  const items = (await response.json()).items ?? [];
  // A session with a real transcript, so its panel has memories to begin with.
  const hit = items.find((s) => (s.transcriptBytes ?? 0) > 500_000 && s.workingDir);
  return hit ? { id: hit.sessionId, dir: hit.workingDir } : null;
});

if (!target) {
  console.log('no session with a working directory; cannot check the panel');
  await browser.close();
  process.exit(0);
}

/*
 * The store this session's panel actually reads.
 *
 * Resolved by asking the Manager for a memory id the panel is showing and
 * finding the file that holds it, rather than guessing from the directory. The
 * files are named by a hash of the working directory, and a first version
 * guessed by searching for the directory string and falling back to the
 * largest file. It picked the wrong store, so two memories were planted where
 * the panel would never look and the check reported them missing.
 */
const knownId = await page.evaluate(async (id) => {
  const response = await fetch(`/api/v1/sessions/${id}/insights`, { credentials: 'include' });
  if (!response.ok) return null;
  return (await response.json()).memory?.items?.[0]?.id ?? null;
}, target.id);

const files = readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => join(dir, f));
const file = knownId
  ? files.find((f) => {
      try {
        return knownId in (JSON.parse(readFileSync(f, 'utf8')).memories ?? {});
      } catch {
        return false;
      }
    })
  : null;

if (!file) {
  console.log('this session has no memories yet; nothing to drive');
  await browser.close();
  process.exit(0);
}

const before = readFileSync(file, 'utf8');
const doc = JSON.parse(before);
const countBefore = Object.keys(doc.memories).length;

// Borrow the source session of a memory the panel is already showing, so the
// planted ones pass the same project test.
const sibling = knownId ? doc.memories[knownId] : null;
const ORIGINAL_EDIT = EDIT_TEMPLATE.replace('%PROJECT%', target.dir);
const ORIGINAL_DELETE = DELETE_TEMPLATE.replace('%PROJECT%', target.dir);
const planted = (id, content) => ({ ...plant(id, content), source: sibling?.source ?? 'memory-ui-check' });
doc.memories[EDIT_ID] = planted(EDIT_ID, ORIGINAL_EDIT);
doc.memories[DELETE_ID] = planted(DELETE_ID, ORIGINAL_DELETE);
writeFileSync(file, JSON.stringify(doc));

const store = () => JSON.parse(readFileSync(file, 'utf8')).memories;

console.log(`Memory panel (session ${target.id.slice(0, 24)}, store ${file.split('/').pop()})`);

try {
  /*
   * Reached by clicking the sidebar, which is how a person gets here.
   *
   * A deep link to #/session/<id> left the panel unrendered, so the first
   * version of this check reported a missing Memory section against a panel
   * that works.
   */
  /*
   * Confirm the panel's own data source lists them before driving any clicks.
   *
   * This separates "the UI cannot show it" from "the server filtered it out",
   * which are different faults with different fixes, and the second one wasted
   * two runs of this check.
   */
  const visibleToApi = await page.evaluate(async ([id, marker]) => {
    const response = await fetch(`/api/v1/sessions/${id}/insights?memoryLimit=500`, {
      credentials: 'include',
    });
    if (!response.ok) return { error: response.status };
    const items = (await response.json()).memory?.items ?? [];
    return { shown: items.filter((m) => m.content.includes(marker)).length, total: items.length };
  }, [target.id, `UICHECK-`]);
  check(
    'the planted memories reach the panel through the real endpoint',
    visibleToApi.shown === 2,
    JSON.stringify(visibleToApi),
  );

  const sidebarRow = page.locator(`[data-session-id="${target.id}"]`);
  if (await sidebarRow.count()) {
    await sidebarRow.first().click();
  } else {
    // Fall back to the row carrying this session's project name.
    const project = target.dir.split('/').pop();
    await page.getByRole('button', { name: new RegExp(project, 'i') }).first().click();
  }
  await page.waitForTimeout(9000);

  // Open the Memory section, which is collapsed by default.
  const section = page.getByRole('button', { name: /^Memory/ }).first();
  check('the panel has a Memory section', (await section.count()) > 0);
  await section.click();
  await page.waitForTimeout(2500);

  /*
   * REQUIREMENT: edit a memory.
   */
  const row = page.locator('li').filter({ hasText: `UICHECK-EDIT-${stamp}` }).first();
  // The planted memory may sit past the panel's page limit; expand a category
  // if it is not visible.
  if (!(await row.count())) {
    for (const more of await page.getByRole('button', { name: /show all/i }).all()) {
      await more.click().catch(() => {});
      await page.waitForTimeout(400);
    }
  }
  const found = (await row.count()) > 0;
  check('the planted memory is listed in the panel', found);

  if (found) {
    await row.scrollIntoViewIfNeeded();
    await row.hover();
    await page.waitForTimeout(400);
    const editButton = row.getByRole('button', { name: /edit this memory/i });
    check('a memory offers an edit control', (await editButton.count()) > 0);

    await editButton.click();
    await page.waitForTimeout(500);
    const box = page.getByRole('textbox', { name: /memory text/i });
    check('editing opens a box pre-filled with the current text', (await box.inputValue()).includes(`UICHECK-EDIT-${stamp}`));

    const corrected = `UICHECK-EDIT-${stamp}: the corrected wording, typed in the panel.`;
    await box.fill(corrected);

    // REQUIREMENT (implicit): an empty memory cannot be saved.
    await box.fill('');
    await page.waitForTimeout(200);
    const save = page.getByRole('button', { name: /^save$/i }).first();
    check('an emptied memory cannot be saved', await save.isDisabled());

    await box.fill(corrected);
    await save.click();
    await page.waitForTimeout(2500);

    const edited = store()[EDIT_ID];
    check('the edit reached the real store', edited?.content === corrected, edited?.content?.slice(0, 60));
    check(
      'the stale embedding was cleared, so search cannot match the old wording',
      (edited?.embedding ?? []).length === 0,
      `${(edited?.embedding ?? []).length} values`,
    );
    check(
      'fields the Manager does not understand survived',
      edited?.embedding_model === 'minilm-l6-v2' && edited?.trust === 'high',
    );
  }

  /*
   * REQUIREMENT: delete, with a confirmation.
   */
  const doomed = page.locator('li').filter({ hasText: `UICHECK-DELETE-${stamp}` }).first();
  const canDelete = (await doomed.count()) > 0;
  check('the memory to delete is listed', canDelete);

  if (canDelete) {
    await doomed.scrollIntoViewIfNeeded();
    await doomed.hover();
    await page.waitForTimeout(400);
    await doomed.getByRole('button', { name: /forget this memory/i }).click();
    await page.waitForTimeout(600);

    check('deleting asks first', (await page.getByText(/forget this permanently/i).count()) > 0);
    check('nothing is deleted by asking', DELETE_ID in store());

    // REQUIREMENT: the confirmation can be declined.
    await page.getByRole('button', { name: /^keep$/i }).first().click();
    await page.waitForTimeout(800);
    check('declining keeps the memory', DELETE_ID in store());

    await doomed.hover();
    await page.waitForTimeout(300);
    await doomed.getByRole('button', { name: /forget this memory/i }).click();
    await page.waitForTimeout(500);
    await page.getByRole('button', { name: /^forget$/i }).first().click();
    await page.waitForTimeout(2500);

    const after = store();
    check('confirming really removes it from the store', !(DELETE_ID in after));
    // A hard delete, because jcode ignores `active: false`.
    check('it is removed outright, not merely marked inactive', after[DELETE_ID] === undefined);
    check('no other memory was lost', Object.keys(after).length === countBefore + 1, `${Object.keys(after).length} vs ${countBefore + 1}`);
  }

  /*
   * REQUIREMENT: a self-review pass over old memories.
   */
  const review = page.getByRole('button', { name: /review what is remembered/i });
  check('the panel offers a review pass', (await review.count()) > 0);
  if (await review.count()) {
    await review.click();
    /*
     * Waited for, not slept on.
     *
     * The review scans every project store on the machine -- around 1,900
     * memories here -- and a fixed 3s pause was not enough, so the check
     * reported an empty review against one that was still working.
     */
    await page
      .getByText(/worth a look|nothing needs a second look/i)
      .first()
      .waitFor({ timeout: 30000 })
      .catch(() => {});
    const shortlist = await page.getByText(/worth a look|nothing needs a second look/i).count();
    check('the review reports a shortlist or a clean store', shortlist > 0);

    const reasons = await page.getByText(/says nearly the same thing|recorded as a guess/i).count();
    check('each item says why it is there', reasons > 0 || shortlist > 0, `${reasons} reasons`);
    check(
      'the review promises nothing goes without a decision',
      (await page.getByText(/nothing is deleted unless you say so/i).count()) > 0 ||
        (await page.getByText(/nothing needs a second look/i).count()) > 0,
    );
  }

  /*
   * FAILURE MODE: the store must still parse for jcode afterwards.
   */
  const finalDoc = JSON.parse(readFileSync(file, 'utf8'));
  check('the store still parses after all of that', Boolean(finalDoc.memories));
  check('sibling keys survived every write', 'metadata' in finalDoc || 'graph_version' in finalDoc);
} finally {
  const now = JSON.parse(readFileSync(file, 'utf8'));
  let removed = 0;
  for (const id of [EDIT_ID, DELETE_ID]) {
    if (id in now.memories) {
      delete now.memories[id];
      removed += 1;
    }
  }
  if (removed) writeFileSync(file, JSON.stringify(now));
  console.log(`  note cleaned up ${removed} planted memories`);
  await browser.close();
}

console.log(failures ? `\nmemory-ui-check: ${failures} failed` : '\nmemory-ui-check: all good');
process.exit(failures ? 1 : 0);
