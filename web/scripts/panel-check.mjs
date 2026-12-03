/**
 * Side panel verification against a live Manager and a real jcode.
 *
 * jsdom cannot see whether the panel has width, whether its sections open, or
 * whether the data on this machine actually arrives. Those are exactly the
 * claims worth checking in a real engine.
 *
 *   node scripts/panel-check.mjs [--base http://127.0.0.1:7788]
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
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};

const browser = await chromium.launch();
const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
const pageErrors = [];
page.on('pageerror', (e) => pageErrors.push(e.message));

await page.goto(base, { waitUntil: 'networkidle' });
await signIn(page, { name: 'panel-check' });

// A session with a real transcript, so the panel has something to describe.
const target = await page.evaluate(async () => {
  const token = localStorage.getItem('jcode-manager.token');
  const r = await fetch('/api/v1/sessions?limit=500&sinceHours=0&sort=size', {
    headers: { Authorization: `Bearer ${token}` },
  });
  return ((await r.json()).items ?? [])[0]?.sessionId ?? '';
});
if (!target) {
  console.log(' FAIL  no session to open');
  await browser.close();
  process.exit(1);
}
await page.goto(`${base}/s/${encodeURIComponent(target)}`, { waitUntil: 'networkidle' });
await page.waitForTimeout(4000);

console.log('\n=== the panel is present and has real width');
const panel = page.locator('[data-testid="session-panel"]');
check('the panel renders', await panel.isVisible());
const box = await panel.boundingBox();
check('it occupies real space', Boolean(box) && box.width > 200 && box.height > 400,
  box ? `${Math.round(box.width)}x${Math.round(box.height)}` : 'no box');

console.log('\n=== the transcript still has room beside it');
const logBox = await page.locator('[role="log"]').boundingBox();
check('the transcript keeps its width', Boolean(logBox) && logBox.width > 500,
  logBox ? `${Math.round(logBox.width)}px` : 'no transcript');

console.log('\n=== every section opens');
for (const name of ['Context', 'Plan', 'Memory', 'Limits', 'Session']) {
  const header = panel.getByRole('button', { name: new RegExp(`^${name}`) });
  const visible = await header.isVisible().catch(() => false);
  if (!visible) {
    check(`${name} section exists`, false);
    continue;
  }
  if ((await header.getAttribute('aria-expanded')) !== 'true') await header.click();
  await page.waitForTimeout(300);
  check(`${name} opens`, (await header.getAttribute('aria-expanded')) === 'true');
}

console.log('\n=== the sections carry real content from this machine');
const text = await panel.innerText();
// The point of the Context section is a real number. A session with a large
// transcript has recorded usage in jcode's session file, so "no token usage"
// here means the panel is not reading it.
check('context reports a real token count', /\d+(\.\d+)?[KM]?\s*$|in context/i.test(text) &&
  !/has not recorded any token usage/i.test(text),
  (text.match(/([\d.]+[KM]?)\s*in context/i) ?? [])[1] ?? 'none');
check('context never claims a percentage of the model limit',
  /does not report a context limit/i.test(text));
check('provider limits or an explicit absence', /%|not available|did not report|no provider/i.test(text));
check('the session id is offered for copying',
  await panel.getByTitle('Copy session id').isVisible().catch(() => false));
await page.screenshot({ path: path.join(shotDir, 'panel-open.png') });

console.log('\n=== a session with a written plan shows it');
// Todos live in ~/.jcode/todos, so only some sessions have one. Finding any
// session that does is what proves the reader works against real files.
const planned = await page.evaluate(async () => {
  const token = localStorage.getItem('jcode-manager.token');
  const list = await (
    await fetch('/api/v1/sessions?limit=200&sinceHours=0&sort=size', {
      headers: { Authorization: `Bearer ${token}` },
    })
  ).json();
  for (const session of (list.items ?? []).slice(0, 25)) {
    const insights = await (
      await fetch(`/api/v1/sessions/${encodeURIComponent(session.sessionId)}/insights`, {
        headers: { Authorization: `Bearer ${token}` },
      })
    ).json();
    if ((insights.todos?.total ?? 0) > 0) {
      return { id: session.sessionId, total: insights.todos.total, first: insights.todos.items[0].content };
    }
  }
  return null;
});
if (planned) {
  await page.goto(`${base}/s/${encodeURIComponent(planned.id)}`, { waitUntil: 'networkidle' });
  await page.waitForTimeout(3000);
  // Sections open collapsed, so the panel is a short index on arrival. The plan
  // has to be expanded before it can be read, which is what a user does.
  const planHeader = page
    .locator('[data-testid="session-panel"]')
    .getByRole('button', { name: /^Plan/ });
  if ((await planHeader.getAttribute('aria-expanded')) !== 'true') await planHeader.click();
  await page.waitForTimeout(600);
  const planText = await page.locator('[data-testid="session-panel"]').innerText();
  check('the agent plan is rendered', planText.includes(planned.first.slice(0, 30)),
    `${planned.total} items`);
  // Each state is named as well as drawn, so the list is readable without
  // decoding four similar glyphs.
  check('plan items say what state they are in', /In progress|To do|Done|Dropped/.test(planText));
  await page.screenshot({ path: path.join(shotDir, 'panel-plan.png') });
} else {
  check('a session with a plan was found to verify against', false,
    'no session in the first 25 has todos');
}

console.log('\n=== the panel can be dismissed and brought back');
await panel.getByRole('button', { name: 'Hide details' }).click();
await page.waitForTimeout(400);
check('hiding removes it', !(await panel.isVisible().catch(() => false)));
const wider = await page.locator('[role="log"]').boundingBox();
check('the transcript reclaims the space', wider.width > logBox.width,
  `${Math.round(logBox.width)} -> ${Math.round(wider.width)}`);

await page.getByRole('button', { name: 'Show details' }).click();
await page.waitForTimeout(400);
check('it comes back', await panel.isVisible());

// The preference is what makes the panel feel offered rather than imposed.
await panel.getByRole('button', { name: 'Hide details' }).click();
await page.waitForTimeout(300);
await page.reload({ waitUntil: 'networkidle' });
await page.waitForTimeout(2500);
check('staying hidden survives a reload', !(await panel.isVisible().catch(() => false)));

console.log('\n=== the header is icons with tooltips, not prose');
await page.getByRole('button', { name: 'Show details' }).click();
await page.waitForTimeout(300);
// Sign out is no longer a header button: it lives in the account menu, checked
// by theme-check.mjs. What must stay true here is that the header's remaining
// icons are reachable by name rather than by shape.
for (const label of ['Search everything', 'New session', 'Account']) {
  check(`"${label}" is reachable by its accessible name`,
    await page.getByRole('button', { name: label }).isVisible().catch(() => false));
}
await page.getByRole('button', { name: 'New session' }).hover();
await page.waitForTimeout(700);
check('hovering an icon explains it',
  (await page.locator('body').innerText()).includes('New session'));
await page.screenshot({ path: path.join(shotDir, 'panel-header.png') });

console.log('\n=== expanding a busy project adds no second scrollbar');
await page.goto(base, { waitUntil: 'networkidle' });
await page.waitForTimeout(2000);
const bucket = page.locator('[data-project-bucket]').first();
if (await bucket.isVisible().catch(() => false)) {
  if ((await bucket.getAttribute('aria-expanded')) !== 'true') await bucket.click();
  await page.waitForTimeout(600);
}
// Count containers that *can* scroll, not ones that happen to be overflowing
// right now. The first version required scrollHeight > clientHeight, and the
// sidebar's own scroller is often exactly full, so reintroducing the nested
// scroller still counted as one and the check passed with the bug present.
const scrollers = await page.evaluate(() => {
  // The sidebar is the first aside; the details panel is the second.
  const sidebar = document.querySelectorAll('aside')[0];
  if (!sidebar) return { error: 'no sidebar found (not signed in?)' };
  const found = [sidebar, ...sidebar.querySelectorAll('*')].filter((el) => {
    const style = getComputedStyle(el);
    return style.overflowY === 'auto' || style.overflowY === 'scroll';
  });
  return { count: found.length, classes: found.map((el) => (el.className || '').toString().slice(0, 60)) };
});
check('the sidebar was reachable at all', !scrollers.error, scrollers.error ?? '');
// Exactly one: expanding a busy project must not add a second scrollbar beside
// the sidebar's own, which is impossible to tell apart while using it.
check('the sidebar has exactly one scrollable container', scrollers.count === 1,
  scrollers.classes ? scrollers.classes.join(' | ') : 'unknown');
await page.screenshot({ path: path.join(shotDir, 'panel-sidebar.png') });

console.log('\n=== no uncaught errors');
check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));

await browser.close();
console.log(failures === 0 ? '\nPANEL CHECK PASSED' : `\nPANEL CHECK FAILED (${failures} problems)`);
process.exit(failures === 0 ? 0 : 1);
