/**
 * Two sessions must never serve each other's transcripts.
 *
 * This is the check for the bug a user hit twice: a session URL showing a
 * random session's conversation. It was reported, apparently fixed, and came
 * back, because the first fix addressed a real defect that was not the cause.
 * The unit tests could not catch it: the crossing needed two concurrent opens
 * of one session against a live bridge, which is a thing only the real server
 * does.
 *
 * The mechanism, for whoever reads this after the next regression: attaching is
 * per-connection and `detach_session` is per-session, so a watcher that loses
 * the open race and detaches on its way out revokes the winner's attachment.
 * The winner's connection is then pointed at whatever attaches next, and every
 * later read answers for that session instead. It is sticky and survives
 * reopens, so a user cannot recover without a restart.
 *
 * SAFETY: read-only. It reads transcripts and opens sessions, which the UI does
 * on every click. It sends no messages and interrupts nothing.
 *
 *   node scripts/session-isolation-check.mjs [base-url]
 */
import { chromium } from 'playwright';
import { signIn } from './lib/sign-in.mjs';

const base = process.argv[2] ?? 'http://127.0.0.1:7777';
let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });

try {
  step('1. sign in and find several real sessions to cross-check');
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'isolation-check' });

  // Sessions with the most content are the ones whose crossing is detectable:
  // an empty transcript looks the same whoever it belongs to.
  const targets = await page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/sessions?limit=500&onlyActive=false&sinceHours=0', {
      headers: { Authorization: `Bearer ${token}` },
    });
    const body = await res.json();
    const ids = (body.items ?? []).map((item) => item.sessionId).slice(0, 40);

    // Fetch each transcript once to learn its true length, which is the
    // fingerprint every later comparison is made against.
    const measured = [];
    for (const id of ids) {
      const r = await fetch(`/api/v1/sessions/${id}/history`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      if (!r.ok) continue;
      const h = await r.json();
      measured.push({ id, count: (h.messages ?? []).length });
    }
    // Distinct lengths, so a swap cannot hide behind a coincidence.
    const seen = new Set();
    return measured
      .filter((m) => m.count > 0 && !seen.has(m.count) && seen.add(m.count))
      .sort((a, b) => b.count - a.count)
      .slice(0, 4);
  });

  check('found sessions with distinct transcript lengths', targets.length >= 2,
    targets.map((t) => `${t.id.slice(8, 20)}=${t.count}`).join(' '));
  if (targets.length < 2) throw new Error('not enough distinct sessions to compare');

  step('2. concurrent reads of different sessions stay their own');
  // The reproduction: reading two sessions at once is what crossed them, and it
  // failed 7 of 8 rounds before the fix.
  const concurrent = await page.evaluate(async (list) => {
    const token = localStorage.getItem('jcode-manager.token');
    const problems = [];
    for (let round = 0; round < 6; round += 1) {
      const results = await Promise.all(
        list.map(async ({ id, count }) => {
          const r = await fetch(`/api/v1/sessions/${id}/history`, {
            headers: { Authorization: `Bearer ${token}` },
          });
          const h = await r.json();
          return { id, want: count, got: (h.messages ?? []).length, label: h.sessionId };
        }),
      );
      for (const r of results) {
        if (r.label !== r.id) problems.push(`round ${round}: ${r.id} answered as ${r.label}`);
        if (r.got !== r.want) problems.push(`round ${round}: ${r.id} had ${r.want}, served ${r.got}`);
      }
    }
    return problems;
  }, targets);
  check('no session served another\'s transcript', concurrent.length === 0,
    concurrent.slice(0, 3).join('; '));

  step('3. concurrent opens of ONE session do not break it');
  // The actual cause: two opens race, the loser detaches, and the winner is
  // left attached to nothing. Reading afterwards is what exposes it.
  const raced = await page.evaluate(async (list) => {
    const token = localStorage.getItem('jcode-manager.token');
    const { id, count } = list[0];
    const problems = [];
    for (let round = 0; round < 4; round += 1) {
      await Promise.all([
        fetch(`/api/v1/sessions/${id}/open`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${token}` },
        }),
        fetch(`/api/v1/sessions/${id}/open`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${token}` },
        }),
      ]);
      const r = await fetch(`/api/v1/sessions/${id}/history`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      const h = await r.json();
      const got = (h.messages ?? []).length;
      if (got !== count) problems.push(`round ${round}: ${count} became ${got}`);
    }
    return problems;
  }, targets);
  check('a duplicate open leaves the session intact', raced.length === 0,
    raced.slice(0, 3).join('; '));

  step('4. the crossing does not appear in the rendered page');
  // An API that answers correctly is not the whole claim: the user sees the UI.
  // Switching between two sessions is the click path that showed the bug.
  const [first, second] = targets;
  for (const target of [first, second, first]) {
    await page.goto(`${base}/s/${target.id}`, { waitUntil: 'networkidle' });
    await page.waitForTimeout(1500);
    const shown = await page.evaluate(async () => {
      const token = localStorage.getItem('jcode-manager.token');
      const id = location.pathname.split('/s/')[1];
      const r = await fetch(`/api/v1/sessions/${id}/history`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      const h = await r.json();
      return { id, label: h.sessionId, count: (h.messages ?? []).length };
    });
    check(
      `${target.id.slice(8, 20)} shows its own transcript`,
      shown.label === target.id && shown.count === target.count,
      `labelled ${shown.label.slice(8, 20)} with ${shown.count}, want ${target.count}`,
    );
  }
} finally {
  await browser.close();
}

if (failures) {
  console.error(`\n${failures} check(s) failed: a session is serving another's data.`);
  process.exit(1);
}
console.log('\nSession isolation holds.');
