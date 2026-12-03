/**
 * Editing and forgetting a memory, against the real store.
 *
 * The unit tests use a fixture. This one writes into the user's actual jcode
 * memory files, because the risk being managed is not "does the handler work"
 * but "does another program still understand the file afterwards". It creates
 * its own memory first so nothing real is at stake, and removes it at the end.
 */
import { chromium } from 'playwright';
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync, writeFileSync, readdirSync } from 'node:fs';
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
const id = `mem_check_${Date.now()}`;
const original = 'CHECK MEMORY: the original wording that is about to be corrected.';

// Plant a memory in the largest store, shaped like the ones jcode writes.
const file = readdirSync(dir)
  .filter((f) => f.endsWith('.json'))
  .map((f) => join(dir, f))
  .sort((a, b) => readFileSync(b).length - readFileSync(a).length)[0];
const before = readFileSync(file, 'utf8');
const doc = JSON.parse(before);
doc.memories[id] = {
  id,
  category: 'fact',
  content: original,
  search_text: original.toLowerCase(),
  embedding: Array.from({ length: 384 }, () => 0.01),
  embedding_model: 'minilm-l6-v2',
  tags: [],
  reinforcements: [],
  source: 'memory-edit-check',
  trust: 'high',
  strength: 1,
  active: true,
  access_count: 0,
  confidence: 1.0,
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
};
writeFileSync(file, JSON.stringify(doc));
console.log(`Memory edit (in ${file.split('/').pop()})`);

/*
 * Ask jcode itself, from the directory the store belongs to.
 *
 * `jcode memory search` is scoped to the working directory: run anywhere else
 * it answers "No memories found" for everything, which a first version of this
 * check read as a real failure. The store file is named by a hash of its
 * directory, so the directory is recovered from the memories' own recorded
 * sources instead.
 */
const projectDir = (() => {
  for (const memory of Object.values(doc.memories)) {
    const match = /(\/[^\s"']*?\/(?:Projects|src|repos)\/[A-Za-z0-9._-]+)/.exec(
      memory.content ?? '',
    );
    if (match && existsSync(match[1])) return match[1];
  }
  return null;
})();

const jcodeSees = (text) => {
  if (!projectDir) return null;
  try {
    const out = execFileSync('jcode', ['memory', 'search', text], {
      encoding: 'utf8',
      cwd: projectDir,
    });
    return out.includes(id);
  } catch {
    return false;
  }
};

/** Skip rather than fail when the directory could not be recovered. */
const checkJcode = (name, value) => {
  if (value === null) {
    console.log(`  skip ${name} — could not tell which directory this store belongs to`);
    return;
  }
  check(name, value);
};

try {
  checkJcode('jcode can see the planted memory', jcodeSees('CHECK MEMORY'));

  const b = await chromium.launch();
  const p = await b.newPage({ viewport: { width: 1400, height: 1000 } });
  await p.goto(base);
  await p.waitForTimeout(2500);

  // Edit through the API the UI calls, then confirm with jcode itself.
  const corrected = 'CHECK MEMORY: the corrected wording, entirely different.';
  const patched = await p.evaluate(
    async ([memoryId, content]) => {
      const response = await fetch(`/api/v1/memories/${memoryId}`, {
        method: 'PATCH',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ content }),
      });
      return response.status;
    },
    [id, corrected],
  );
  check('the edit was accepted', patched === 200, `HTTP ${patched}`);

  const saved = JSON.parse(readFileSync(file, 'utf8'));
  check('the store still parses after the write', Boolean(saved.memories));
  check('every other memory survived', Object.keys(saved.memories).length === Object.keys(doc.memories).length);
  check('the text really changed on disk', saved.memories[id].content === corrected);
  check('the stale embedding was cleared', (saved.memories[id].embedding ?? []).length === 0);
  check('fields the Manager does not know were kept', saved.memories[id].embedding_model === 'minilm-l6-v2');

  // The point of clearing the vector: jcode must find the new words.
  checkJcode('jcode finds the corrected wording', jcodeSees('corrected wording'));

  const deleted = await p.evaluate(async (memoryId) => {
    const response = await fetch(`/api/v1/memories/${memoryId}`, {
      method: 'DELETE',
      credentials: 'include',
    });
    return response.status;
  }, id);
  check('the delete was accepted', deleted === 200, `HTTP ${deleted}`);

  const after = JSON.parse(readFileSync(file, 'utf8'));
  check('the memory is gone from the store', !(id in after.memories));
  // The whole reason delete is hard rather than soft: an inactive memory is
  // still returned by jcode's own CLI.
  const stillThere = jcodeSees('corrected wording');
  checkJcode('jcode no longer returns it', stillThere === null ? null : !stillThere);

  await b.close();
} finally {
  // Whatever happened, leave the store as it was found.
  const now = JSON.parse(readFileSync(file, 'utf8'));
  if (id in now.memories) {
    delete now.memories[id];
    writeFileSync(file, JSON.stringify(now));
    console.log('  note cleaned up the planted memory');
  }
}

console.log(failures ? `\nmemory-edit-check: ${failures} failed` : '\nmemory-edit-check: all good');
process.exit(failures ? 1 : 0);
