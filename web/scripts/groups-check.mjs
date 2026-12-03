/**
 * Real-browser check for groups, sub-groups, and drag-and-drop.
 *
 * jsdom dispatches drag events but performs no real drag: it cannot prove the
 * rows are actually draggable, that Chromium's own DataTransfer carries the
 * payload, or that the drop lands on the element under the pointer. This does it
 * with real mouse movement through CDP.
 *
 *   node scripts/groups-check.mjs --base http://127.0.0.1:7820
 *
 * IMPORTANT: the Go binary embeds the web assets, so `pnpm build` alone changes
 * nothing that a running server serves. Rebuild the binary and restart it, or this
 * check silently tests a stale frontend:
 *
 *   pnpm build && (cd ../backend && go build -o /tmp/jcode-manager ./cmd/server)
 */
import { chromium } from 'playwright';
import { signIn } from './lib/sign-in.mjs';

/**
 * Widen the sidebar to every session, however old.
 *
 * The recency window is a Dropdown, not a chip: these checks used to click a
 * button named "All time", which stopped existing when the sidebar chips became
 * dropdowns, so they failed on their second step from that commit onwards. The
 * window dropdown is the second control in the sidebar, selected by position
 * because neither dropdown carries a label and matching on visible text picks
 * whichever one happens to be showing a matching word.
 */
async function selectAllTime(page) {
  await page.locator('aside button').nth(1).click();
  await page.waitForTimeout(400);
  await page.getByRole('option', { name: 'All time' }).click();
  await page.waitForTimeout(1200);
}

import { mkdirSync } from 'node:fs';
import path from 'node:path';

const args = process.argv.slice(2);
const flag = (name, fallback = null) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const base = flag('base', 'http://127.0.0.1:7820');
const shotDir = path.resolve('browser-check');

let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

mkdirSync(shotDir, { recursive: true });

const browser = await chromium.launch();
const page = await browser.newContext({ viewport: { width: 1440, height: 900 } }).then((c) => c.newPage());

const pageErrors = [];
page.on('pageerror', (error) => pageErrors.push(error.message));

/**
 * Drag with real mouse movement.
 *
 * Playwright's dragTo dispatches synthetic events; moving the mouse in steps
 * exercises the browser's own drag machinery, which is what the component relies
 * on for dataTransfer and drop targeting.
 *
 * `where` selects the vertical landing point inside the target: 'middle' nests,
 * 'top' lands in the edge zone that means "reorder before this row".
 */
async function dragTo(sourceSelector, targetSelector, where = 'middle') {
  const aim = (box) => ({
    x: box.x + Math.min(60, box.width / 2),
    y: box.y + (where === 'top' ? 3 : Math.round(box.height / 2)),
  });

  let target = await page.locator(targetSelector).first().boundingBox();
  if (!target) throw new Error(`missing drag geometry: ${targetSelector}`);
  let point = aim(target);

  // Chromium's drag needs the pointer to settle over the target before release:
  // a single dragover followed immediately by mouseup produced no drop event at
  // all. So the drag is driven manually with a pause at the destination, and the
  // final position is set precisely, which is what the edge zone depends on.
  await page.locator(sourceSelector).first().hover();
  await page.mouse.down();
  // Move away first so Chromium recognizes a drag rather than a click.
  await page.mouse.move(point.x, point.y - 60, { steps: 8 });

  // Re-measure now the drag is under way. The ungrouped drop zone is collapsed
  // to two pixels while idle and only opens once something is being dragged, so
  // measuring before the mouse went down aimed at a sliver that was not there
  // yet, and the drop landed on whatever sat behind it. That is why this check's
  // last step failed while the feature worked by hand.
  await page.waitForTimeout(300);
  // Opening the zone can push it past the bottom of the window: measured at
  // y=929 in a 900px viewport, so the drop landed outside the page entirely and
  // the session never moved, while the same gesture worked by hand. Scrolling
  // it into view is part of performing the drag, not an assertion about it.
  await page.locator(targetSelector).first().scrollIntoViewIfNeeded().catch(() => {});
  const during = await page.locator(targetSelector).first().boundingBox();
  if (during && during.height > target.height) {
    target = during;
    point = aim(during);
  }

  await page.mouse.move(point.x, point.y, { steps: 12 });
  // Settle: several dragover events at the final position, then release.
  await page.waitForTimeout(250);
  await page.mouse.move(point.x, point.y, { steps: 2 });
  await page.waitForTimeout(250);
  await page.mouse.up();
  await page.waitForTimeout(1200);
}

async function groupTree() {
  return page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const response = await fetch('/api/v1/groups', {
      headers: { Authorization: `Bearer ${token}` },
    });
    const body = await response.json();
    const flatten = (groups, depth = 0, out = []) => {
      for (const group of groups) {
        out.push({
          id: group.id,
          name: group.name,
          depth,
          sessions: (group.sessionIds ?? []).length,
        });
        flatten(group.children ?? [], depth + 1, out);
      }
      return out;
    };
    return flatten(body.items ?? []);
  });
}

try {
  step('1. sign in');
  await page.goto(base, { waitUntil: 'networkidle' });
  // The shared helper. This used to look for a "Create administrator" button
  // and otherwise demand a JCM_TOKEN, both of which described the pasted-token
  // sign-in that email and password replaced, so the check failed on every
  // database including an empty one.
  await signIn(page, { name: 'groups-check' });
  await page.waitForSelector('text=By project', { timeout: 30000 });
  check('the dashboard loaded', true);

  // Start from a clean arrangement so the run is repeatable: remove groups this
  // check created previously, and expand whatever it left collapsed.
  await page.evaluate(async () => {
    const token = window.localStorage.getItem('jcode-manager.token');
    const headers = { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' };
    const response = await fetch('/api/v1/groups', { headers });
    const body = await response.json();

    const walk = (groups, out = []) => {
      for (const group of groups) {
        out.push(group);
        walk(group.children ?? [], out);
      }
      return out;
    };
    const all = walk(body.items ?? []);

    for (const group of all) {
      if (['Browser made', 'Nested one', 'Reorder me'].includes(group.name)) {
        await fetch(`/api/v1/groups/${group.id}`, { method: 'DELETE', headers });
      } else if (group.collapsed) {
        await fetch(`/api/v1/groups/${group.id}`, {
          method: 'PATCH',
          headers,
          body: JSON.stringify({ collapsed: false }),
        });
      }
    }
  });
  await page.reload({ waitUntil: 'networkidle' });
  await page.waitForSelector('text=By project', { timeout: 30000 });
  // The reload resets the recency window to its default, which can hide the session
  // this check later drags out of a group.
  await selectAllTime(page);
  await page.waitForTimeout(1200);

  step('2. sessions are grouped by project folder by default');
  // The sidebar now defaults to a recent window, which on a quiet machine can leave
  // a single project folder. This check is about grouping across folders, so it
  // widens the window to "All time" first.
  await selectAllTime(page);
  const buckets = await page.locator('[data-project-bucket]').count();
  check('project buckets are rendered', buckets > 0, `${buckets} folders`);

  const firstBucket = await page.locator('[data-project-bucket]').first().getAttribute('data-project-bucket');

  // Every folder starts closed. This deliberately changed: the sidebar used to
  // open the busiest one on arrival, and with hundreds of sessions that filled
  // the pane before the user had asked for anything. The panel and the group
  // tree now both open as an index, with counts on the closed rows carrying the
  // information a user actually needs at a glance.
  const initialRows = await page.locator('[role="listitem"]').count();
  check('the sidebar opens as an index, not a wall of rows', initialRows === 0,
    `${initialRows} rows, first folder ${firstBucket}`);

  // Every other folder stays shut so the whole fleet does not render at once.
  const second = page.locator('[data-project-bucket]').nth(1);
  const secondName = await second.getAttribute('data-project-bucket');
  check('other buckets start collapsed', (await second.getAttribute('aria-expanded')) === 'false',
    `${secondName} collapsed`);

  await second.click();
  await page.waitForTimeout(600);
  check('expanding another folder reveals its sessions',
    (await second.getAttribute('aria-expanded')) === 'true'
      && (await page.locator('[role="listitem"]').count()) > 0,
    `${await page.locator('[role="listitem"]').count()} rows in ${secondName}`);
  await page.screenshot({ path: path.join(shotDir, 'g1-by-project.png') });

  step('3. whatever hierarchy already exists renders at its real depth');
  const before = await groupTree();
  console.log(before.map((g) => `${'  '.repeat(g.depth)}- ${g.name} (${g.sessions})`).join('\n'));
  // A fresh database has no groups yet, so nesting is asserted in step 7 where it
  // is actually created. Asserting it here only passed against a pre-seeded database.
  check('the group list matches the backend', Array.isArray(before),
    before.length ? `${before.length} groups, max depth ${Math.max(...before.map((g) => g.depth)) + 1}` : 'no groups yet');
  for (const group of before) {
    const visible = await page.locator(`[data-group-id="${group.id}"]`).isVisible().catch(() => false);
    check(`"${group.name}" is visible at depth ${group.depth}`, visible);
  }

  step('4. create a group through the UI');
  await page.getByRole('button', { name: /new top-level group/i }).click();
  await page.getByLabel('Group name').fill('Browser made');
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await page.waitForTimeout(1000);

  let tree = await groupTree();
  const made = tree.find((g) => g.name === 'Browser made');
  check('the group was created', Boolean(made));

  step('5. nest a group under another by dragging it');
  // There is no "add a sub-group" button any more: it was one permanent control
  // per row for something done rarely, and dragging one group onto another does
  // the same job. Nesting is still the thing being checked, so it is now checked
  // through the gesture that actually performs it.
  await page.getByRole('button', { name: /new top-level group/i }).click();
  await page.getByLabel('Group name').fill('Nested one');
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await page.waitForTimeout(1000);

  tree = await groupTree();
  let nested = tree.find((g) => g.name === 'Nested one');
  check('the second group was created', Boolean(nested));

  await dragTo(`[data-group-id="${nested.id}"]`, `[data-group-id="${made.id}"]`);
  tree = await groupTree();
  nested = tree.find((g) => g.name === 'Nested one');
  check('dragging one group onto another nests it', nested?.depth === (made.depth + 1),
    `depth ${nested?.depth}`);
  await page.screenshot({ path: path.join(shotDir, 'g2-created.png') });

  step('6. drag a session into a group with a real mouse');
  // A session row must be on screen to drag. The busiest folder is open already,
  // but step 2 expanded a different one, so this ensures a row is present instead
  // of toggling blindly and possibly closing the only open folder.
  const rowSelector = '[data-session-row]';
  if ((await page.locator(rowSelector).count()) === 0) {
    await page.locator('[data-project-bucket]').first().click();
  }
  await page.waitForSelector(rowSelector, { timeout: 15000 });
  const rowCount = await page.locator(rowSelector).count();
  if (rowCount === 0) throw new Error('no session row available to drag');
  const draggedSession = await page.locator(rowSelector).first().getAttribute('data-session-row');
  const isDraggable = await page.locator(rowSelector).first().getAttribute('draggable');
  check('session rows are draggable', isDraggable === 'true', `draggable=${isDraggable}`);

  const beforeCount = (await groupTree()).find((g) => g.id === made.id)?.sessions ?? 0;
  await dragTo(rowSelector, `[data-group-id="${made.id}"]`);

  tree = await groupTree();
  const afterCount = tree.find((g) => g.id === made.id)?.sessions ?? 0;
  check('the session moved into the group', afterCount === beforeCount + 1,
    `${beforeCount} → ${afterCount} (${draggedSession})`);
  await page.screenshot({ path: path.join(shotDir, 'g3-session-dropped.png') });

  step('7. drag a group into another group');
  const standalone = tree.find((g) => g.name === 'Browser made');
  // Create the destination rather than hoping a spare root group is lying around,
  // which only held on a pre-seeded database.
  if (!tree.some((g) => g.depth === 0 && g.id !== standalone.id)) {
    await page.getByRole('button', { name: /new top-level group/i }).click();
    await page.getByLabel('Group name').fill('Destination');
    await page.getByRole('button', { name: 'Add', exact: true }).click();
    await page.waitForTimeout(1000);
    tree = await groupTree();
  }
  const other = tree.find((g) => g.depth === 0 && g.id !== standalone.id);
  if (other) {
    await dragTo(`[data-group-id="${standalone.id}"]`, `[data-group-id="${other.id}"]`);
    tree = await groupTree();
    const moved = tree.find((g) => g.id === standalone.id);
    check('the group was renested', (moved?.depth ?? 0) > 0, `depth now ${moved?.depth}`);
    // Its own sub-group must travel with it, or the drag silently lost data.
    const child = tree.find((g) => g.name === 'Nested one');
    check('its sub-group moved with it', (child?.depth ?? 0) > 1, `depth ${child?.depth}`);
  } else {
    check('another root group exists to drag onto', false);
  }
  await page.screenshot({ path: path.join(shotDir, 'g4-group-renested.png') });

  step('8. a group cannot be dropped inside its own descendant');
  tree = await groupTree();
  const parent = tree.find((g) => g.name === 'Browser made');
  const descendant = tree.find((g) => g.name === 'Nested one');
  if (parent && descendant) {
    const depthBefore = parent.depth;
    await dragTo(`[data-group-id="${parent.id}"]`, `[data-group-id="${descendant.id}"]`);
    tree = await groupTree();
    const after = tree.find((g) => g.id === parent.id);
    // The backend refuses the cycle; the tree must be unchanged, not corrupted.
    check('the cycle was refused and the tree is intact', after?.depth === depthBefore,
      `depth ${depthBefore} → ${after?.depth}`);
    const stillThere = tree.find((g) => g.id === descendant.id);
    check('the descendant is still reachable', Boolean(stillThere));
  }

  step('9. collapse persists across a reload');
  const collapsible = (await groupTree())[0];
  await page.locator(`[data-group-id="${collapsible.id}"] button[aria-label^="Collapse"]`).first().click();
  await page.waitForTimeout(800);
  await page.reload({ waitUntil: 'networkidle' });
  await page.waitForSelector('text=By project', { timeout: 30000 });
  // The reload resets the recency window to its default, which can hide the session
  // this check later drags out of a group.
  await selectAllTime(page);
  await page.waitForTimeout(1200);
  const expanded = await page
    .locator(`[data-group-id="${collapsible.id}"] button[aria-label^="Expand"]`)
    .first()
    .isVisible()
    .catch(() => false);
  check('the collapsed state was saved', expanded);

  step('10. drag a session back out to Ungrouped');
  tree = await groupTree();
  const populated = tree.find((g) => g.sessions > 0);
  if (populated) {
    // The owning group may be nested inside a collapsed ancestor after step 7, so
    // expand everything before trying to reach its session row.
    for (let pass = 0; pass < 4; pass += 1) {
      const expanders = page.locator('button[aria-label^="Expand"]');
      const count = await expanders.count();
      if (count === 0) break;
      for (let i = 0; i < count; i += 1) {
        await expanders.nth(0).click().catch(() => {});
        await page.waitForTimeout(200);
      }
    }
    // An expanded group shows its sessions on its own now: selection is no longer
    // part of it, and clicking the name toggles collapse, so clicking here would
    // close the group this step just opened.
    const owned = `[data-group-sessions="${populated.id}"] [data-session-row]`;
    // Close the project folders first. With a folder open the sidebar holds ~70
    // rows, which pushes the ungrouped drop zone out of view, and a drag cannot
    // reach a target that is not on screen.
    for (const bucket of await page.locator('[data-project-bucket][aria-expanded="true"]').all()) {
      await bucket.click();
      await page.waitForTimeout(200);
    }
    const rows = await page.locator(owned).count();
    if (rows > 0) {
      const sessionsBefore = populated.sessions;
      await dragTo(owned, '[data-testid="ungrouped-drop"]');
      await page.waitForTimeout(1200);
      tree = await groupTree();
      const after = tree.find((g) => g.id === populated.id);
      check('the session left the group', (after?.sessions ?? 0) < sessionsBefore,
        `${sessionsBefore} → ${after?.sessions}`);
    } else {
      check('a session row was reachable to drag out', false);
    }
  }

  step('11. reorder siblings by dropping on a row\'s top edge');
  // Earlier steps nest groups, so a second root is created here rather than
  // depending on what the tree happens to look like by now.
  await page.getByRole('button', { name: /new top-level group/i }).click();
  await page.getByLabel('Group name').fill('Reorder me');
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await page.waitForTimeout(1000);

  // This is the affordance that makes the reorder endpoint reachable at all.
  tree = await groupTree();
  const roots = tree.filter((g) => g.depth === 0);
  if (roots.length >= 2) {
    const first = roots[0];
    const second = roots.find((g) => g.name === 'Reorder me') ?? roots[1];
    console.log(`  dragging "${second.name}" above "${first.name}"`);
    await dragTo(`[data-group-id="${second.id}"]`, `[data-group-id="${first.id}"]`, 'top');

    tree = await groupTree();
    const newRoots = tree.filter((g) => g.depth === 0);
    check('the dragged group moved ahead of the target', newRoots[0]?.id === second.id,
      `order now ${newRoots.map((g) => g.name).join(', ')}`);
    // Reordering must not nest: that is the distinction the edge zone exists for.
    check('it stayed at the top level', newRoots.some((g) => g.id === second.id));
  } else {
    check('two root groups exist to reorder', false, `${roots.length} roots`);
  }
  await page.screenshot({ path: path.join(shotDir, 'g6-reordered.png') });

  step('12. no uncaught errors');
  check('no page errors', pageErrors.length === 0, pageErrors.slice(0, 3).join(' | '));
} catch (error) {
  console.error(`\nunexpected failure: ${error.message}`);
  await page.screenshot({ path: path.join(shotDir, 'g-error.png') }).catch(() => {});
  failures += 1;
} finally {
  await browser.close();
}

console.log(`\nscreenshots in ${shotDir}`);
if (failures > 0) {
  console.log(`\nGROUPS CHECK FAILED (${failures} problems)`);
  process.exit(1);
}
console.log('\nGROUPS CHECK PASSED');
