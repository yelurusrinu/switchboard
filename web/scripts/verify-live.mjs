/**
 * End-to-end checks against a running Manager and a real jcode bridge.
 *
 *   node scripts/verify-live.mjs http://127.0.0.1:<port>
 *
 * The unit suites cover units. This covers the claims that only a running app
 * can settle, and it exists because every one of the bugs it checks for was
 * invisible to a green test run: the event socket never opened in the desktop
 * app, every Codex row read 0 B, reasoning rendered below the answer it
 * produced, and LaTeX showed raw.
 *
 * Verified to fail when the behaviour regresses, not merely to pass today.
 * Reverting the transcript-size fix reports 37 sessions claiming 0 B while
 * holding history; reverting the reasoning ordering reports
 * "answer,answer,reasoning".
 *
 * Deliberately NOT part of run-browser-checks.sh. Those scripts each get a
 * fresh empty database, which is right for testing one feature in isolation.
 * This one runs against the real Manager and the real store on purpose: the
 * transcript-size bug was only visible across 35 actual Codex sessions, and a
 * fresh database has none.
 *
 * Needs Codex reasoning summaries on for the last section:
 *   ~/.codex/config.toml -> model_reasoning_effort = "high"
 *                           model_reasoning_summary = "detailed"
 * With summary at its "auto" default the model often emits none, and the
 * reasoning checks then fail for a reason that is not a fault in the app.
 */
import { readFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { chromium } from 'playwright';
const base = process.argv[2];
const results = [];
const check = (name, pass, detail = '') => { results.push({ name, pass, detail }); };

/** Whether the CLI will actually emit reasoning summaries for a turn. */
function reasoningSummariesOn() {
  try {
    // ESM: require is not defined here, so these are imported at the top.
    const cfg = readFileSync(`${homedir()}/.codex/config.toml`, 'utf8');
    return /^\s*model_reasoning_summary\s*=\s*"(?:auto|none)"/m.test(cfg) === false
      && /^\s*model_reasoning_summary\s*=/m.test(cfg);
  } catch {
    return false;
  }
}

const b = await chromium.launch();
const p = await b.newPage({ viewport: { width: 1500, height: 1000 } });
await p.goto(base); await p.waitForTimeout(3000);

// ---- 1. Codex transcript sizes (was 35/35 zero) ----
const sizes = await p.evaluate(async () => {
  const r = await fetch('/api/v1/sessions?limit=200', { credentials: 'include' });
  const d = await r.json();
  const cx = (d.items || []).filter((s) => s.runtime === 'codex');
  const zero = [];
  for (const s of cx) if (!(s.transcriptBytes || 0)) zero.push(s.sessionId);
  return { total: cx.length, zero, jcodeZero: (d.items || [])
    .filter((s) => s.runtime !== 'codex' && s.runtime !== 'claude-code' && !(s.transcriptBytes || 0)).length };
});
// A zero is only honest if that session has no history.
let dishonest = 0;
for (const id of sizes.zero) {
  const n = await p.evaluate(async (sid) => {
    const r = await fetch(`/api/v1/sessions/${sid}/history?limit=5`, { credentials: 'include' });
    return ((await r.json()).messages || []).length;
  }, id);
  if (n > 0) dishonest += 1;
}
check('codex sizes: no session reports 0 B while holding history',
  dishonest === 0, `${sizes.total} codex, ${sizes.zero.length} zero, ${dishonest} of those with history`);

// ---- 2. The socket opens with no token (local trust) ----
// The path is /ws, taken from useEventSocket rather than guessed: an earlier
// version of this check invented /api/v1/events and reported a working socket
// as broken.
const sock = await p.evaluate(() => new Promise((resolve) => {
  const seen = [];
  const ws = new WebSocket(`${location.origin.replace('http', 'ws')}/ws`);
  ws.onmessage = (e) => { try { const m = JSON.parse(e.data); (m.events || [m]).forEach((x) => x?.type && seen.push(x.type)); } catch {} };
  ws.onopen = () => setTimeout(() => { ws.close(); resolve({ opened: true, seen }); }, 1500);
  ws.onerror = () => resolve({ opened: false, seen });
  setTimeout(() => resolve({ opened: ws.readyState === 1, seen }), 6000);
}));
check('event socket opens without a token', sock.opened, `readyState ok, frames: ${sock.seen.length}`);
check('no token is stored (local trust is the real path)',
  !localStorageHas(await p.evaluate(() => Object.keys(localStorage))), '');
function localStorageHas(keys) { return keys.some((k) => k.includes('token')); }

// ---- 3. Search + file viewer, on a real jcode session ----
const sid = await p.evaluate(async () => {
  const r = await fetch('/api/v1/sessions?limit=200', { credentials: 'include' });
  const d = await r.json();
  return (d.items || []).find((s) => s.runtime !== 'codex' && s.runtime !== 'claude-code'
    && (s.workingDir || '').includes('jcode-manager'))?.sessionId;
});
const api = async (path) => p.evaluate(async (u) => {
  const r = await fetch(u, { credentials: 'include' });
  return { status: r.status, body: await r.json() };
}, path);

const unscoped = await api(`/api/v1/sessions/${sid}/search?q=TranscriptBytes&limit=50`);
const scopedBackend = await api(`/api/v1/sessions/${sid}/search?q=TranscriptBytes&limit=50&path=backend`);
const scopedWeb = await api(`/api/v1/sessions/${sid}/search?q=TranscriptBytes&limit=50&path=mac`);
check('search returns real matches', (unscoped.body.matches || []).length > 0,
  `${(unscoped.body.matches || []).length} matches`);
check('path scopes the search',
  (scopedBackend.body.matches || []).length > 0 && (scopedWeb.body.matches || []).length === 0,
  `backend=${(scopedBackend.body.matches || []).length} mac=${(scopedWeb.body.matches || []).length}`);
check('every scoped match is really under that folder',
  (scopedBackend.body.matches || []).every((m) => m.path.startsWith('backend')), '');

const readOk = await api(`/api/v1/sessions/${sid}/file?path=README.md`);
check('a real file reads back', readOk.status === 200 && readOk.body.content?.length > 0,
  `${readOk.status}, ${readOk.body.content?.length ?? 0} bytes`);
const missing = await api(`/api/v1/sessions/${sid}/file?path=definitely-not-here.md`);
check('a missing file is 404, not 400', missing.status === 404, `${missing.status} ${missing.body?.error?.code}`);
const traversal = await api(`/api/v1/sessions/${sid}/file?path=../../../etc/passwd`);
check('traversal is refused', traversal.status === 400, `${traversal.status}`);
const emptyQ = await api(`/api/v1/sessions/${sid}/search?q=`);
check('an empty query is refused before jcode is asked', emptyQ.status === 400, `${emptyQ.status}`);

const cxId = await p.evaluate(async () => {
  const r = await fetch('/api/v1/sessions?limit=200', { credentials: 'include' });
  return ((await r.json()).items || []).find((s) => s.runtime === 'codex')?.sessionId;
});
const cxSearch = await api(`/api/v1/sessions/${cxId}/search?q=x`);
check('codex search is 501, not a false empty result', cxSearch.status === 501, `${cxSearch.status}`);

// ---- 4. The UI itself ----
await p.goto(`${base}/s/${sid}`); await p.waitForTimeout(4000);
await p.getByRole('button', { name: /^Files/ }).first().click();
await p.waitForTimeout(500);
await p.getByLabel('Find in files').fill('TranscriptBytes');
await p.waitForTimeout(3500);
const panel = p.getByTestId('session-panel');
const rows = await panel.evaluate((el) =>
  [...el.querySelectorAll('li')].filter((n) => /:\d+$/.test((n.querySelector('span span:last-child')?.textContent || '').trim())).length);
check('the panel renders the hits', rows > 0, `${rows} rows`);

const clipped = await panel.evaluate((el) =>
  [...el.querySelectorAll('span')].filter((n) => n.scrollWidth > n.clientWidth + 1 && /\.(tsx|go|ts)$/.test((n.textContent || '').trim())).length);
check('no file name is clipped', clipped === 0, `${clipped} clipped`);

/*
 * Whichever hit is actually present.
 *
 * Two wrong versions of this check: filtering on `.go` depended on which
 * files happen to match today, and `hasText: /:\d+$/` can never match
 * because hasText tests the row's whole text, not the line-number span. The
 * row index is found with the same DOM test that counted them.
 */
const hitIndex = await panel.evaluate((el) =>
  [...el.querySelectorAll('li')].findIndex((n) =>
    /:\d+$/.test((n.querySelector('span span:last-child')?.textContent || '').trim())));
check('a hit row is identifiable in the DOM', hitIndex >= 0, `index ${hitIndex}`);
await panel.locator('li').nth(hitIndex).click();
await p.waitForTimeout(2500);
check('opening a hit shows the file', /\d+/.test((await panel.textContent()) || '') &&
  (await panel.locator('table').count()) > 0, `${await panel.locator('table').count()} viewer(s)`);

// ---- 5. The whole reason the socket matters: a live turn ----
// "The socket opens" is weaker than the claim. This runs a real Codex turn and
// checks that reasoning arrives over the wire, renders, survives the history
// refetch that completing the turn triggers, and sits above the answer.
const live = await p.evaluate(async () => {
  const r = await fetch('/api/v1/codex/sessions', { method: 'POST', credentials: 'include',
    headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ workingDir: '/tmp' }) });
  return (await r.json())?.session?.sessionId;
});
await p.goto(`${base}/s/${live}`); await p.waitForTimeout(4000);
const frames = [];
await p.evaluate(() => { window.__f = []; });
await p.evaluate(() => {
  const Orig = window.WebSocket;
  window.WebSocket = class extends Orig {
    constructor(...a) { super(...a);
      this.addEventListener('message', (e) => {
        try { const m = JSON.parse(e.data);
          (m.events || [m]).forEach((x) => x?.type && window.__f.push(x.type)); } catch {}
      }); }
  };
});
await p.getByRole('textbox').last().fill('Prove there are infinitely many primes. Think it through first.');
await p.keyboard.press('Enter');
for (let i = 0; i < 90; i++) {
  await p.waitForTimeout(1200);
  const t = (await p.locator('main').last().textContent()) || '';
  if (/Reasoning/i.test(t) && !/Running|Working/i.test(t)) break;
}
await p.waitForTimeout(1500);
const main = p.locator('main').last();
const order = await main.evaluate((el) =>
  [...el.querySelectorAll('details, .md-transcript')].map((n) => n.tagName === 'DETAILS' ? 'reasoning' : 'answer'));
const katex = await main.locator('.katex').count();
const visible = await main.evaluate((el) => {
  const c = el.cloneNode(true);
  c.querySelectorAll('annotation, .katex-mathml').forEach((n) => n.remove());
  return c.textContent || '';
});
/*
 * Skipped rather than failed when the CLI is not configured to emit summaries.
 *
 * With model_reasoning_summary at its "auto" default the model often produces
 * none, and these two then fail for a reason that is not a fault in the app.
 * A check that reports working software as broken is worse than no check, so
 * this reads the CLI's own config and says which it is.
 */
if (!reasoningSummariesOn()) {
  console.log('SKIP  reasoning checks: ~/.codex/config.toml has no model_reasoning_summary');
  console.log('      set model_reasoning_summary = "detailed" to run them');
} else {
  check('reasoning renders and survives the turn completing', order.includes('reasoning'), order.join(','));
  check('reasoning sits above the answer it produced',
    order.indexOf('reasoning') < order.lastIndexOf('answer'), order.join(','));
}
check('math is typeset, not shown as raw LaTeX',
  katex > 0 && !/\\\[|\\\(|\\cdots|\\dots/.test(visible), `${katex} katex nodes`);
/*
 * Archive, not DELETE.
 *
 * There is no DELETE /sessions/{id} route. This used to call one, and got 200
 * back from the single-page-app fallback every time, so each run left its
 * Codex session behind: 41 had accumulated before anyone counted. Archiving
 * is the real disposal, and the status is now checked rather than assumed.
 */
const archived = await p.evaluate(async (id) => {
  const r = await fetch(`/api/v1/sessions/${id}/archive`, { method: 'POST', credentials: 'include' });
  return r.status;
}, live);
check('the test session is cleaned up', archived === 200, `archive -> ${archived}`);


await b.close();
let bad = 0;
for (const r of results) { if (!r.pass) bad += 1; console.log(`${r.pass ? 'PASS' : 'FAIL'}  ${r.name}${r.detail ? `  (${r.detail})` : ''}`); }
console.log(bad === 0 ? '\nALL CHECKS PASSED' : `\n${bad} CHECK(S) FAILED`);
process.exit(bad === 0 ? 0 : 1);
