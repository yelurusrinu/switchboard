// Reproduce the reported group expand/collapse failures.
//
//   - Clicking a group's disclosure opens the "tmp" project folder instead.
//   - The group's own chevron does not change, while a project folder's does.
//
// Both are checked by watching what actually changes in the DOM after one click on
// the group's disclosure button.
import { chromium } from 'playwright';

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
const errors = [];
page.on('pageerror', (error) => errors.push(String(error)));

await page.goto(process.argv[2], { waitUntil: 'networkidle' });
const create = page.getByRole('button', { name: /create administrator/i });
if (await create.isVisible().catch(() => false)) {
  await page.getByLabel('Your name').fill('expand');
  await create.click();
}
await page.waitForSelector('text=By project', { timeout: 30000 });

// A group with a session in it, so it has something to expand.
const state = await page.evaluate(async () => {
  const token = window.localStorage.getItem('jcode-manager.token');
  const headers = { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' };

  const group = await (
    await fetch('/api/v1/groups', {
      method: 'POST',
      headers,
      body: JSON.stringify({ name: 'Expand me' }),
    })
  ).json();

  const session = await (
    await fetch('/api/v1/sessions', {
      method: 'POST',
      headers,
      body: JSON.stringify({ workingDir: '/tmp', prompt: '' }),
    })
  ).json();

  await fetch(`/api/v1/sessions/${encodeURIComponent(session.sessionId)}/group`, {
    method: 'POST',
    headers,
    body: JSON.stringify({ groupId: group.id }),
  });

  return { groupId: group.id, sessionId: session.sessionId };
});
console.log('created group', state.groupId, 'with session', state.sessionId);

await page.reload({ waitUntil: 'networkidle' });
await page.waitForSelector('text=By project', { timeout: 30000 });
await page.waitForTimeout(1200);

const snapshot = () =>
  page.evaluate(() => {
    const disclosure = [...document.querySelectorAll('button[aria-label]')].find((b) =>
      /^(expand|collapse) expand me/i.test(b.getAttribute('aria-label') ?? ''),
    );
    const svg = disclosure?.querySelector('svg');
    return {
      groupLabel: disclosure?.getAttribute('aria-label'),
      groupExpanded: disclosure?.getAttribute('aria-expanded'),
      groupTransform: svg ? getComputedStyle(svg).transform : 'missing',
      groupSessionsVisible: Boolean(document.querySelector('[data-group-sessions]')),
      buckets: [...document.querySelectorAll('[data-project-bucket]')].map((b) => ({
        project: b.getAttribute('data-project-bucket'),
        expanded: b.getAttribute('aria-expanded'),
      })),
    };
  });

const before = await snapshot();
console.log('\nbefore clicking the group disclosure:');
console.log('  group:', JSON.stringify(before.groupLabel), before.groupExpanded,
  'transform', before.groupTransform, 'sessions shown', before.groupSessionsVisible);
console.log('  buckets:', JSON.stringify(before.buckets));

await page.getByRole('button', { name: /^(expand|collapse) expand me/i }).click();
// Collapse is persisted through the API, so allow for the round trip.
await page.waitForTimeout(2500);

const after = await snapshot();
console.log('\nafter clicking the group disclosure:');
console.log('  group:', JSON.stringify(after.groupLabel), after.groupExpanded,
  'transform', after.groupTransform, 'sessions shown', after.groupSessionsVisible);
console.log('  buckets:', JSON.stringify(after.buckets));

let failures = 0;
const report = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

console.log('\nfindings:');
report('the group disclosure changed state', before.groupExpanded !== after.groupExpanded,
  `${before.groupExpanded} then ${after.groupExpanded}`);
report('the group chevron rotated', before.groupTransform !== after.groupTransform,
  `${before.groupTransform} vs ${after.groupTransform}`);
const bucketsChanged = before.buckets.filter(
  (b, i) => b.expanded !== after.buckets[i]?.expanded,
);
report('no project folder was touched', bucketsChanged.length === 0,
  JSON.stringify(bucketsChanged));
// The point of expanding: the group's sessions must actually appear. Toggling
// aria-expanded while showing nothing is what made this look broken.
report('an expanded group shows its sessions',
  before.groupExpanded === 'true' ? before.groupSessionsVisible : after.groupSessionsVisible,
  `expanded state showed sessions: ${before.groupExpanded === 'true' ? before.groupSessionsVisible : after.groupSessionsVisible}`);
report('a collapsed group hides them',
  before.groupExpanded === 'true' ? !after.groupSessionsVisible : !before.groupSessionsVisible);

// The Add Group button must not be underlined.
const addGroupUnderlined = await page.evaluate(() => {
  const button = document.querySelector('button[aria-label="New top-level group"]');
  if (!button) return 'missing';
  return getComputedStyle(button).textDecorationLine;
});
report('the Add Group button is not underlined', addGroupUnderlined === 'none', String(addGroupUnderlined));

report('no page errors', errors.length === 0, errors[0] ?? '');

// Clean up what this created.
await page.evaluate(async ({ groupId, sessionId }) => {
  const token = window.localStorage.getItem('jcode-manager.token');
  const headers = { Authorization: `Bearer ${token}` };
  await fetch(`/api/v1/sessions/${encodeURIComponent(sessionId)}/archive`, { method: 'POST', headers });
  await fetch(`/api/v1/groups/${encodeURIComponent(groupId)}`, { method: 'DELETE', headers });
}, state);

await page.screenshot({ path: 'browser-check/expand-bug.png' });
await browser.close();
console.log(failures === 0 ? '\nEXPAND CHECK PASSED' : `\nEXPAND CHECK FAILED (${failures})`);
process.exit(failures === 0 ? 0 : 1);
