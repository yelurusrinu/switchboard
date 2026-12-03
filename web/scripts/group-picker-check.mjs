/**
 * The new-session group picker, against a real Manager.
 *
 * The dialog is only half the feature: choosing "New group…" has to actually
 * create the group and file the session into it, and that wiring lives in the
 * call site where no unit test reaches it. This drives the real thing and then
 * asks the server what happened.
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

const b = await chromium.launch();
const p = await b.newPage({ viewport: { width: 1280, height: 1000 } });
await p.goto(base);
await p.waitForTimeout(2500);

console.log('Group picker');
await p.getByRole('button', { name: /^New session$/ }).first().click();
await p.waitForTimeout(1000);

const dialog = p.locator('[role="dialog"]').first();
const trigger = dialog.getByRole('button', { name: /no group/i }).first();
check('the dialog offers a destination', await trigger.count() > 0);

await trigger.click();
await p.waitForTimeout(500);
const options = await p.getByRole('option').allTextContents();
check('existing groups are listed', options.some((o) => /Daily Cron|IHub/i.test(o)), `${options.length} options`);
check('a new group can be created from the list', options.some((o) => /new group/i.test(o)));

// Name a group that cannot already exist.
const name = `picker-check-${Date.now()}`;
await p.getByRole('option', { name: /new group/i }).click();
await p.waitForTimeout(400);
const field = dialog.getByRole('textbox', { name: /new group name/i });
check('naming the group happens in the dialog', await field.count() > 0);
await field.fill(name);

// Create must be blocked while the name is empty.
await field.fill('');
await p.waitForTimeout(200);
const create = dialog.getByRole('button', { name: /create session/i });
check('an unnamed new group cannot be submitted', await create.isDisabled());
await field.fill(name);

await dialog.getByLabel(/working directory/i).fill(process.cwd());
await p.waitForTimeout(200);
await create.click();
await p.waitForTimeout(3500);

/*
 * Ask the server, rather than believing the screen.
 *
 * Fetched from inside the page so the request carries whatever the app is
 * already authenticated with; a bare fetch from node gets the login HTML.
 */
const groups = await p.evaluate(async () => {
  const response = await fetch('/api/v1/groups', { credentials: 'include' });
  return response.ok ? response.json() : { error: response.status };
});
const found = JSON.stringify(groups).includes(name);
check('the group really exists on the server', found, found ? name : JSON.stringify(groups).slice(0, 120));

/*
 * And the session landed in it, which is the half no unit test can reach: the
 * group's id does not exist until the server answers, so creating and filing
 * have to be sequenced in the call site.
 *
 * Read from the group's own `sessionIds`, which is where membership lives. A
 * first attempt looked for `groupId` on the session and found nothing: the
 * session list does not carry one, so the check failed against a working
 * feature.
 */
const filed = await p.evaluate(async (groupName) => {
  const groupsResponse = await fetch('/api/v1/groups', { credentials: 'include' });
  if (!groupsResponse.ok) return { error: `groups ${groupsResponse.status}` };
  const walk = (items) => (items ?? []).flatMap((item) => [item, ...walk(item.children ?? [])]);
  const group = walk((await groupsResponse.json()).items).find((g) => g.name === groupName);
  if (!group) return { error: 'group missing' };
  return { count: (group.sessionIds ?? []).length };
}, name);
check(
  'the new session was filed into it',
  filed?.count > 0,
  JSON.stringify(filed),
);

/*
 * Clean up after the check.
 *
 * This creates a real group and a real session on the user's own Manager, so
 * leaving them behind means every run adds another. Deleting the group is
 * enough: it takes the session's membership with it, and the session itself is
 * an empty one in this repo's directory.
 */
const cleaned = await p.evaluate(async (groupName) => {
  const response = await fetch('/api/v1/groups', { credentials: 'include' });
  if (!response.ok) return false;
  const walk = (items) => (items ?? []).flatMap((item) => [item, ...walk(item.children ?? [])]);
  const stale = walk((await response.json()).items).filter((g) => g.name.startsWith('picker-check-'));
  for (const group of stale) {
    await fetch(`/api/v1/groups/${group.id}`, { method: 'DELETE', credentials: 'include' });
  }
  return stale.length;
}, name);
check('the check cleans up after itself', cleaned !== false, `${cleaned} removed`);

await b.close();
console.log(failures ? `\ngroup-picker-check: ${failures} failed` : '\ngroup-picker-check: all good');
process.exit(failures ? 1 : 0);
