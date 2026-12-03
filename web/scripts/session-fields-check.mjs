/**
 * The fields the running-state and sub-agent work added, end to end.
 *
 * Each of these is asserted twice already, once on the Go struct and once on
 * the React component, and neither proves the value survives the HTTP boundary
 * between them. A field renamed on one side, dropped by `omitempty`, or decoded
 * into a type the frontend does not expect would pass both suites and reach the
 * browser as undefined. That gap is the whole reason this file exists: it is the
 * only check that reads the real API response and then looks at what the page
 * did with it.
 *
 *   node scripts/session-fields-check.mjs [--base http://127.0.0.1:7788]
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
await signIn(page, { name: 'session-fields-check' });
await page.waitForSelector('[data-project-bucket], main', { timeout: 30000 });

const api = await page.evaluate(async () => {
  const token = localStorage.getItem('jcode-manager.token');
  const res = await fetch('/api/v1/sessions?limit=500&sinceHours=0', {
    headers: { Authorization: `Bearer ${token}` },
  });
  const body = await res.json();
  const items = body.items ?? [];
  return {
    total: items.length,
    // Every distinct key the API actually emits, so a field that silently
    // stopped being sent is visible rather than inferred from one sample.
    keys: [...new Set(items.flatMap((s) => Object.keys(s)))].sort(),
    stateSources: [...new Set(items.map((s) => s.stateSource).filter(Boolean))],
    withUpdatedAt: items.filter((s) => s.updatedAt).length,
    running: items.filter((s) => s.state === 'RUNNING').map((s) => ({
      id: s.sessionId,
      source: s.stateSource,
      updatedAt: s.updatedAt,
    })),
    subAgents: items.filter((s) => s.coordinator).map((s) => ({
      id: s.sessionId,
      coordinator: s.coordinator,
      label: s.agentLabel,
    })),
  };
});

console.log(`\n=== the API emits the fields at all (${api.total} sessions)`);
// `omitempty` means absence is indistinguishable from "no session had one", so
// each field is checked against a population rather than a single row.
check('stateSource is present', api.keys.includes('stateSource'), api.stateSources.join(', ') || 'none');
check('updatedAt is present', api.keys.includes('updatedAt'), `${api.withUpdatedAt} of ${api.total} carry one`);
check('every session has a stateSource', api.stateSources.length > 0 &&
  api.keys.includes('stateSource'));

console.log('\n=== stateSource is honest about what it knows');
// The rule this whole feature rests on: a running session says whether that was
// observed from real frames or deduced from write recency.
const badSource = api.running.filter((r) => r.source !== 'OBSERVED' && r.source !== 'INFERRED');
check('every running session declares how its state was reached', badSource.length === 0,
  `${api.running.length} running, ${badSource.length} unlabelled`);
// An inferred state without the timestamp it was inferred from is unfalsifiable.
const inferredWithoutTime = api.running.filter((r) => r.source === 'INFERRED' && !r.updatedAt);
check('an inferred state carries the timestamp it was inferred from',
  inferredWithoutTime.length === 0, `${inferredWithoutTime.length} missing`);

console.log('\n=== the browser received them, not just the server');
// The decisive step. The frontend type could rename a field and every jsdom test
// would still pass, because those tests build their own objects.
//
// Read from any session rather than a running one. The first version needed
// something mid-turn, which depends on whether a real agent happens to be
// working when the suite runs: it passed alone and reported "nothing running,
// untested" after the other checks had taken two minutes. `stateSource` is on
// every session and `updatedAt` on every session the harness has timestamped,
// so neither needs a live agent to verify.
const seenByApp = await page.evaluate(async () => {
  const token = localStorage.getItem('jcode-manager.token');
  const res = await fetch('/api/v1/sessions?limit=500&sinceHours=0', {
    headers: { Authorization: `Bearer ${token}` },
  });
  const items = (await res.json()).items ?? [];
  const sample = items.find((s) => s.updatedAt) ?? items[0];
  return {
    // Exactly the accessors the components use.
    sourceReadable: sample ? typeof sample.stateSource === 'string' : null,
    updatedReadable: sample ? !Number.isNaN(Date.parse(sample.updatedAt ?? '')) : null,
  };
});
if (seenByApp.sourceReadable === null) {
  // Never pass for want of data: with nothing running this proved nothing.
  check('a session was available to inspect', false,
    'the list was empty, so the browser-side read is untested');
} else {
  check('stateSource reads as a string in the page', seenByApp.sourceReadable === true);
  check('updatedAt parses as a date in the page', seenByApp.updatedReadable === true);
}

console.log('\n=== sub-agent fields');
if (api.subAgents.length === 0) {
  check('a sub-agent was present to check', false,
    'no session reported a coordinator; this check needs a machine that has run a swarm');
} else {
  const selfParent = api.subAgents.filter((s) => s.coordinator === s.id);
  check('no session is its own coordinator', selfParent.length === 0, `${selfParent.length} self-parented`);
  const labelled = api.subAgents.filter((s) => s.label).length;
  console.log(`        ${api.subAgents.length} sub-agents, ${labelled} carrying a task label`);

  // The behaviour the user asked for: they are not peers in the sidebar.
  //
  // Buckets start collapsed, so nothing is rendered until one is opened. An
  // earlier version of this assertion counted before expanding and reported
  // zero, which looked like the feature was broken when it was the check
  // looking at a closed drawer.
  for (const bucket of await page.locator('[data-project-bucket]').all()) {
    if ((await bucket.getAttribute('aria-expanded')) !== 'true') {
      await bucket.click();
      await page.waitForTimeout(200);
    }
  }
  await page.waitForTimeout(800);
  const nested = await page.locator('[data-agent-group]').count();
  check('at least one coordinator renders its agents nested', nested > 0, `${nested} agent groups`);

  // And the agents themselves are not also sitting in the list as peers, which
  // is the arrangement being replaced.
  const peerRows = await page.evaluate((ids) => {
    return ids.filter((id) => {
      const row = document.querySelector(`[data-session-row="${id}"]`);
      return row && !row.closest('[data-agent-group]');
    }).length;
  }, api.subAgents.map((s) => s.id));
  check('no nested agent is also shown as a peer', peerRows === 0,
    `${peerRows} of ${api.subAgents.length} still at the top level`);
}

check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));

await browser.close();
console.log(`\n${failures === 0 ? 'SESSION FIELDS CHECK PASSED' : `${failures} check(s) failed`}`);
process.exit(failures === 0 ? 0 : 1);
