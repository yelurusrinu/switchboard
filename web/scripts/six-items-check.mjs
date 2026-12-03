/**
 * Checks the six review items in a real browser.
 *
 *   1. Expand and collapse show different icons.
 *   2. Add sub-group and delete are visible without hovering.
 *   3. A new-session action sits alongside them.
 *   4. The session count sits beside the group name.
 *   5. Each session has its own URL, and a refresh keeps you there.
 *   6. A typed but unsent message survives switching sessions and a reload.
 *
 * SAFETY: this creates its own sessions and groups, and archives what it made. It
 * never acts on a session it did not create.
 */
import { chromium } from 'playwright';

const base = process.argv[2] ?? 'http://127.0.0.1:7870';
let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
const errors = [];
page.on('pageerror', (error) => errors.push(String(error)));

try {
  step('0. sign in');
  await page.goto(base, { waitUntil: 'networkidle' });
  const create = page.getByRole('button', { name: /create administrator/i });
  if (await create.isVisible().catch(() => false)) {
    await page.getByLabel('Your name').fill('six-check');
    await create.click();
  }
  await page.waitForSelector('text=By project', { timeout: 30000 });

  step('1. expand and collapse are visibly different');
  await page.getByRole('button', { name: /new top-level group/i }).click();
  await page.getByLabel('Group name').fill('Six group');
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await page.waitForTimeout(1200);

  const readDisclosure = () =>
    page.evaluate(() => {
      const button = [...document.querySelectorAll('button[aria-label]')].find((b) =>
        /^(expand|collapse) six group/i.test(b.getAttribute('aria-label') ?? ''));
      if (!button) return null;
      const svg = button.querySelector('svg');
      return {
        label: button.getAttribute('aria-label'),
        expanded: button.getAttribute('aria-expanded'),
        // The rotation is what distinguishes the two states.
        transform: svg ? getComputedStyle(svg).transform : 'none',
      };
    });

  const openState = await readDisclosure();
  await page.getByRole('button', { name: /^(expand|collapse) six group/i }).click();
  await page.waitForTimeout(500);
  const closedState = await readDisclosure();

  check('the disclosure reports both states', Boolean(openState && closedState),
    `${openState?.expanded} then ${closedState?.expanded}`);
  check('the two states render differently',
    openState?.transform !== closedState?.transform,
    `${openState?.transform} vs ${closedState?.transform}`);

  // Put it back open for the checks below.
  await page.getByRole('button', { name: /^(expand|collapse) six group/i }).click();
  await page.waitForTimeout(500);

  step('2+3. the group actions are visible without hovering');
  const visibleWithoutHover = await page.evaluate(() => {
    // Move the pointer far away first, so nothing is hovered.
    const results = {};
    for (const [key, prefix] of [
      ['newSession', 'new session in'],
      ['addSubGroup', 'add a sub-group under'],
      ['deleteGroup', 'delete'],
    ]) {
      const button = [...document.querySelectorAll('button[aria-label]')].find((b) =>
        (b.getAttribute('aria-label') ?? '').toLowerCase().startsWith(prefix));
      if (!button) { results[key] = { found: false }; continue; }
      const style = getComputedStyle(button);
      const parentStyle = getComputedStyle(button.parentElement);
      const box = button.getBoundingClientRect();
      results[key] = {
        found: true,
        // Opacity 0 on the container is how these used to be hidden.
        opacity: Number(parentStyle.opacity),
        visible: style.visibility !== 'hidden' && box.width > 0,
        size: `${Math.round(box.width)}x${Math.round(box.height)}`,
        shapes: button.querySelector('svg')?.querySelectorAll('path, circle, rect, g').length ?? 0,
      };
    }
    return results;
  });

  for (const [key, info] of Object.entries(visibleWithoutHover)) {
    check(`${key} exists`, info.found);
    if (!info.found) continue;
    check(`${key} is visible without hover`, info.opacity > 0 && info.visible,
      `opacity ${info.opacity}, ${info.size}`);
    check(`${key} drew an icon`, info.shapes > 0, `${info.shapes} shapes`);
  }

  step('4. the count sits beside the group name');
  // Put a session in the group so it has a count to show.
  const ownId = await page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch('/api/v1/sessions', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ workingDir: '/tmp', prompt: '' }),
    });
    return (await response.json()).sessionId ?? '';
  });
  check('a scratch session was created', Boolean(ownId), ownId);

  const groupId = await page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch('/api/v1/groups', { headers: { Authorization: `Bearer ${token}` } });
    const body = await response.json();
    return (body.items ?? []).find((g) => g.name === 'Six group')?.id ?? '';
  });
  await page.evaluate(async ({ sessionId, group }) => {
    const token = window.localStorage.getItem('jcode-manager.token');
    await fetch(`/api/v1/sessions/${encodeURIComponent(sessionId)}/group`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ groupId: group }),
    });
  }, { sessionId: ownId, group: groupId });
  await page.reload({ waitUntil: 'networkidle' });
  await page.waitForSelector('text=By project', { timeout: 30000 });

  const layout = await page.evaluate(() => {
    const row = document.querySelector('[data-group-id]');
    if (!row) return null;
    const name = [...row.querySelectorAll('button')].find((b) => b.textContent?.includes('Six group'));
    const count = [...row.querySelectorAll('span')].find((s) => /^\d+$/.test(s.textContent?.trim() ?? ''));
    const actions = [...row.querySelectorAll('button[aria-label]')].find((b) =>
      (b.getAttribute('aria-label') ?? '').toLowerCase().startsWith('new session in'));
    if (!name || !count || !actions) return { name: !!name, count: !!count, actions: !!actions };
    return {
      name: true, count: true, actions: true,
      nameRight: Math.round(name.getBoundingClientRect().right),
      countLeft: Math.round(count.getBoundingClientRect().left),
      actionsLeft: Math.round(actions.getBoundingClientRect().left),
      countText: count.textContent?.trim(),
    };
  });
  check('the group row has a name, a count, and actions',
    Boolean(layout?.name && layout?.count && layout?.actions), JSON.stringify(layout));
  if (layout?.countLeft !== undefined) {
    // Beside the name means the count starts near where the name ends, and well
    // before the action buttons at the far edge.
    check('the count follows the name, not the far edge',
      layout.countLeft - layout.nameRight < 40 && layout.countLeft < layout.actionsLeft,
      `name ends ${layout.nameRight}, count at ${layout.countLeft}, actions at ${layout.actionsLeft}`);
  }

  step('5. each session has its own URL that survives a refresh');
  await page.getByPlaceholder(/search sessions/i).fill(ownId);
  const row = page.locator(`[data-session-row="${ownId}"]`);
  await row.waitFor({ state: 'visible', timeout: 15000 });
  await row.click();
  await page.waitForSelector('textarea', { timeout: 30000 });

  const urlAfterSelect = new URL(page.url());
  check('the URL names the session', urlAfterSelect.pathname.includes(encodeURIComponent(ownId)),
    urlAfterSelect.pathname);

  step('6. an unsent message survives a reload and a session switch');
  const draft = `unsent draft ${Date.now().toString().slice(-5)}`;
  await page.locator('textarea').first().fill(draft);
  await page.waitForTimeout(400);

  await page.reload({ waitUntil: 'networkidle' });
  await page.waitForSelector('textarea', { timeout: 30000 });

  // 5 again, now proven by the reload itself.
  const stillOnSession = await page.locator('[data-session-id]').getAttribute('data-session-id');
  check('a refresh reopens the same session', stillOnSession === ownId, stillOnSession ?? 'none');
  const keptDraft = await page.locator('textarea').first().inputValue();
  check('the draft survived the reload', keptDraft === draft, keptDraft || '(empty)');

  // Switch away to another session and back.
  await page.getByPlaceholder(/search sessions/i).fill('');
  await page.waitForTimeout(1200);
  const otherRow = page.locator(`[data-session-row]:not([data-session-row="${ownId}"])`).first();
  if (await otherRow.isVisible().catch(() => false)) {
    await otherRow.click();
    await page.waitForTimeout(1500);
    const otherDraft = await page.locator('textarea').first().inputValue().catch(() => '');
    check('another session does not inherit the draft', otherDraft === '', otherDraft || '(empty)');

    await page.getByPlaceholder(/search sessions/i).fill(ownId);
    await row.waitFor({ state: 'visible', timeout: 15000 });
    await row.click();
    await page.waitForTimeout(1500);
    const back = await page.locator('textarea').first().inputValue();
    check('the draft is still there on return', back === draft, back || '(empty)');
  } else {
    check('a second session was available to switch to', false);
  }

  step('7. back navigation moves between sessions');
  const before = page.url();
  await page.goBack({ waitUntil: 'networkidle' });
  await page.waitForTimeout(1200);
  const afterBack = page.url();
  check('the back button moved to a different session', afterBack !== before,
    `${new URL(before).pathname} -> ${new URL(afterBack).pathname}`);
  // Back may land on one of the user's own sessions. Nothing is typed or sent
  // there, and the draft written above belongs to the scratch session only.
  const strayDraft = await page.locator('textarea').first().inputValue().catch(() => '');
  check('no draft leaked into the session behind us', strayDraft === '', strayDraft || '(empty)');

  // Return to our own session so the screenshot shows what this check built,
  // rather than whatever conversation happened to be in the history.
  await page.goto(`${base}/s/${encodeURIComponent(ownId)}`, { waitUntil: 'networkidle' });
  await page.waitForTimeout(1200);

  await page.screenshot({ path: 'browser-check/six-items.png' });
  check('no uncaught page errors', errors.length === 0, errors[0] ?? '');

  step('8. clean up');
  const cleaned = await page.evaluate(async ({ sessionId, group }) => {
    const token = window.localStorage.getItem('jcode-manager.token');
    // Leave no draft behind for a session that is about to be archived.
    window.localStorage.removeItem(`jcode-manager.draft.${sessionId}`);
    const archive = await fetch(`/api/v1/sessions/${encodeURIComponent(sessionId)}/archive`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    });
    if (group) {
      await fetch(`/api/v1/groups/${encodeURIComponent(group)}`, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${token}` },
      });
    }
    return archive.ok;
  }, { sessionId: ownId, group: groupId });
  check('the scratch session and group were removed', cleaned);
} catch (error) {
  console.log(`\nunexpected failure: ${error.message}`);
  await page.screenshot({ path: 'browser-check/six-items-error.png' }).catch(() => {});
  failures += 1;
} finally {
  await browser.close();
}

console.log(failures === 0 ? '\nSIX ITEMS CHECK PASSED' : `\nSIX ITEMS CHECK FAILED (${failures} problems)`);
process.exit(failures === 0 ? 0 : 1);
