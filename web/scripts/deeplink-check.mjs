/**
 * A pasted session URL, for a session the sidebar is not showing.
 *
 * Every existing check that opens `/s/<id>` picks its target from the first
 * page of the session list, so all of them passed while a deep link to
 * anything further down answered 404. The handler asked List for 1,000 items,
 * MaxPageSize clamped that to 500, and this machine has 1,500 sessions: whether
 * a URL worked depended on where its session fell in the sidebar's sort order.
 *
 * This check deliberately goes looking for a session the sidebar's own defaults
 * hide, which is the case a user hits when they paste a link to something they
 * worked on last month.
 *
 *   node scripts/deeplink-check.mjs [--base http://127.0.0.1:7788]
 */
import { chromium } from 'playwright';
import { signIn } from './lib/sign-in.mjs';

const args = process.argv.slice(2);
const flag = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const base = flag('base', 'http://127.0.0.1:7788');

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const browser = await chromium.launch();
const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
const pageErrors = [];
page.on('pageerror', (e) => pageErrors.push(e.message));

await page.goto(base, { waitUntil: 'networkidle' });
await signIn(page, { name: 'deeplink-check' });
await page.waitForSelector('[data-project-bucket], main', { timeout: 30000 });

console.log('\n=== find a session the sidebar is not offering');
// The default view is a recency window over substantive sessions. Ask for
// everything, then take one from the far end, which is what a link to old work
// points at.
const found = await page.evaluate(async () => {
  const token = localStorage.getItem('jcode-manager.token');
  const get = (query) =>
    fetch(`/api/v1/sessions${query}`, { headers: { Authorization: `Bearer ${token}` } }).then((r) =>
      r.json(),
    );

  // Everything the Manager will admit to, paged to the end.
  const all = [];
  let cursor = 0;
  for (let page = 0; page < 10; page += 1) {
    const chunk = await get(
      `?limit=500&sinceHours=0&onlyActive=false&includeArchived=true&cursor=${cursor}`,
    );
    all.push(...(chunk.items ?? []));
    if (!chunk.hasMore || chunk.nextCursor == null) break;
    cursor = chunk.nextCursor;
  }

  // The exact set the old handler could see: it called List with
  // IncludeArchived and Limit 1000, which MaxPageSize clamps to 500, and with
  // OnlyActive left at the Go zero value rather than the API layer's default.
  // Reproducing those options precisely matters, because choosing a target by
  // "not in the sidebar's default window" picked sessions that were outside the
  // recency window but still inside the first page, and the check passed with
  // the bug present.
  const firstPage = new Set(
    (all.slice(0, 500) ?? []).map((s) => s.sessionId),
  );
  // With a real transcript, so "did the page open it" is answerable by looking
  // for content rather than by trusting the absence of an error.
  const withContent = all.filter(
    (s) => !firstPage.has(s.sessionId) && (s.transcriptBytes ?? 0) > 20000,
  );
  return {
    total: all.length,
    visible: firstPage.size,
    // The last one, furthest from the default view.
    target: withContent.length ? withContent[withContent.length - 1].sessionId : null,
    bytes: withContent.length ? withContent[withContent.length - 1].transcriptBytes : 0,
  };
});

check('there are more sessions than one page can hold', found.total > found.visible,
  `${found.total} total, ${found.visible} in the largest page`);
if (!found.target) {
  // Never pass for want of data: on a database with few sessions this check has
  // proved nothing, and saying so is the point.
  check('a session outside the default view was available', false,
    'every session is already visible; this check needs a fuller database');
  await browser.close();
  console.log(`\n${failures} check(s) failed`);
  process.exit(1);
}

console.log('\n=== the API resolves it by id');
// Before anything opens the session. Visiting its page attaches it, which
// creates a watcher, and a watched session is answered from the watcher rather
// than by looking it up, so this assertion would take a branch that was never
// broken. It passed with the bug present until it was moved above the goto.
const status = await page.evaluate(async (id) => {
  const token = localStorage.getItem('jcode-manager.token');
  const res = await fetch(`/api/v1/sessions/${encodeURIComponent(id)}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return res.status;
}, found.target);
check('a session the harness knows is not a 404', status === 200, `HTTP ${status} for ${found.target}`);

console.log('\n=== and the page opens on it');
// The transcript pane opens the session with POST /open, which attaches by id
// and never consulted the list, so it was unaffected by the bug and these two
// assertions cannot detect it. They are kept because they cover the rest of the
// deep-link path, but the assertion that actually guards the regression is the
// GET above. Saying which is which is the point: a check whose failure mode is
// undocumented gets misread as coverage it does not have.
await page.goto(`${base}/s/${encodeURIComponent(found.target)}`, { waitUntil: 'networkidle' });
await page.waitForTimeout(2500);
const body = await page.locator('body').innerText();
check('the page does not report the session missing',
  !/was not found|could not open this session/i.test(body),
  body.split('\n').slice(0, 2).join(' ').slice(0, 80));
check('the transcript actually loaded', !/No messages yet/i.test(body),
  `${Math.round(found.bytes / 1024)} KB of transcript was expected`);
// The URL must survive, so a refresh returns to the same place.
check('the url still names the session', page.url().includes(found.target));


console.log('\n=== an id nobody has heard of is still refused');
const ghost = await page.evaluate(async () => {
  const token = localStorage.getItem('jcode-manager.token');
  const res = await fetch('/api/v1/sessions/session_ghost_1786552523134_bbbbbbbbbbb', {
    headers: { Authorization: `Bearer ${token}` },
  });
  return res.status;
});
check('an invented id is a 404, so the fix did not make everything resolve', ghost === 404,
  `HTTP ${ghost}`);

check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));

await browser.close();
console.log(`\n${failures === 0 ? 'DEEPLINK CHECK PASSED' : `${failures} check(s) failed`}`);
process.exit(failures === 0 ? 0 : 1);
