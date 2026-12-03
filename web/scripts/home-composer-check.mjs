/**
 * The home composer, against a real Manager.
 *
 * The unit tests stop at "onCreate was called with this". Whether that
 * actually starts a session, in the right directory, on the right runtime, is
 * only answerable by doing it and then asking the server.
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
const p = await b.newPage({ viewport: { width: 1400, height: 1000 } });
await p.goto(base);
await p.waitForTimeout(2500);

console.log('Home composer');
const box = p.getByRole('textbox', { name: /what should the agent do/i });
check('the prompt box is on the page you land on', (await box.count()) > 0);
check('it is a box, not a one-line field', (await box.evaluate((n) => n.tagName)) === 'TEXTAREA');

// The two controls that must sit inside it, bottom-left.
const composer = p.locator('div').filter({ has: box }).last();
check('the runtime is chosen inside the box', (await composer.getByRole('button', { name: /^jcode$/ }).count()) > 0);
check('the folder is chosen inside the box', (await composer.getByRole('button', { name: /choose a folder/i }).count()) > 0);
check('the group is chosen inside the box', (await composer.getByRole('button', { name: /choose a group/i }).count()) > 0);

// Icon AND text on both, not a bare glyph: these are met once, while
// deciding, so an unlabelled icon is a puzzle rather than a shortcut.
for (const [what, name, word] of [
  ['folder', /choose a folder/i, 'Folder'],
  ['group', /choose a group/i, 'Group'],
]) {
  const button = composer.getByRole('button', { name });
  const text = (await button.textContent())?.trim();
  const hasIcon = (await button.locator('svg').count()) > 0;
  check(`the ${what} button has an icon and a word`, hasIcon && text === word, `icon=${hasIcon} text=${text}`);
}

// Both on one row, which is what "bottom left" means.
const [runtimeBox, folderBox] = await Promise.all([
  composer.getByRole('button', { name: /^jcode$/ }).boundingBox(),
  composer.getByRole('button', { name: /choose a folder/i }).boundingBox(),
]);
check(
  'they share a row rather than stacking',
  Math.abs(runtimeBox.y - folderBox.y) < 8,
  `y ${runtimeBox.y.toFixed(0)} vs ${folderBox.y.toFixed(0)}`,
);
check('the folder sits beside the runtime, not before it', folderBox.x > runtimeBox.x);

/*
 * The animated edge, which only a real browser can judge.
 *
 * jsdom runs no animations and resolves no conic gradient, so the unit test
 * can only check that the class is applied. Everything that actually makes
 * this an effect rather than a static border is checked here.
 */
const glow = p.locator('.ew-glow-edge');
check('the composer has an animated edge', (await glow.count()) > 0);
if (await glow.count()) {
  const sweep = [];
  for (let i = 0; i < 4; i++) {
    sweep.push(await glow.evaluate((el) => getComputedStyle(el, '::before').transform));
    await p.waitForTimeout(250);
  }
  check('the light actually travels', new Set(sweep).size === sweep.length, `${new Set(sweep).size} distinct of ${sweep.length}`);

  // Faster while typing, which says "live" at the moment attention is here.
  const resting = await glow.evaluate((el) => getComputedStyle(el, '::before').animationDuration);
  await box.click();
  await p.waitForTimeout(300);
  const focused = await glow.evaluate((el) => getComputedStyle(el, '::before').animationDuration);
  check('it quickens on focus', parseFloat(focused) < parseFloat(resting), `${resting} -> ${focused}`);

  /*
   * The glow must stay on the edge.
   *
   * A translucent inner surface let the gradient flood the middle of the box,
   * which looked like a teal cloud inside the composer rather than a border.
   * Checked by sampling the middle of the box for colour.
   */
  const middleIsPlain = await glow.evaluate((el) => {
    const surface = el.firstElementChild;
    const bg = getComputedStyle(surface).backgroundColor;
    /*
     * Opaque means either no alpha channel or one at 1.
     *
     * A first version matched `rgba?(..., a)` against `rgb(240, 243, 247)` and
     * captured the blue channel as the alpha, so a perfectly opaque surface
     * was reported as translucent. Only rgba() carries an alpha, and only when
     * it has four components.
     */
    const parts = bg.match(/[\d.]+/g) ?? [];
    const opaque = parts.length < 4 || parseFloat(parts[3]) === 1;
    return { bg, opaque };
  });
  check('the light stays on the edge, not inside the box', middleIsPlain.opaque, middleIsPlain.bg);
}

// Recent shows three.
const recent = p.getByRole('region', { name: /recent/i });
if (await recent.count()) {
  const rows = await recent.getByRole('listitem').count();
  check('recent shows at most three', rows <= 3, `${rows} rows`);
}

/*
 * Start one for real, with the defaults, and confirm the server made it.
 *
 * Identified by creation time rather than by the prompt: the session list
 * carries no prompt or title for a fresh session, so a first version of this
 * check searched for text that is never in the payload and failed against a
 * feature that was working. Anything created after the click is ours, because
 * nothing else on this machine creates one in the same second.
 */
const before = Date.now();
await box.fill(`composer check ${before}`);

/*
 * Pick a group too, since filing happens in the call site rather than in the
 * composer and no unit test reaches it.
 */
await composer.getByRole('button', { name: /choose a group/i }).click();
await p.waitForTimeout(600);
/*
 * Scoped to the composer.
 *
 * The sidebar lists the same group names, so a page-wide match found five
 * "IHub" buttons and clicked a sidebar row -- which navigated away instead of
 * choosing a group, and the check then reported a working feature as broken.
 */
const firstGroup = composer.getByRole('button', { name: /^(IHub|Console|JM)$/ }).first();
const groupPicked = (await firstGroup.count()) > 0 ? await firstGroup.textContent() : null;
if (groupPicked) {
  await firstGroup.click();
  await p.waitForTimeout(400);
  check('the chosen group is named on the chip', (await composer.getByRole('button', { name: new RegExp(`filed into ${groupPicked}`, 'i') }).count()) > 0, groupPicked);
}

/*
 * REQUIREMENT: make a group from the home page.
 *
 * Driven end to end rather than asserted at the type level, because the
 * server call and the filing that follows it live outside the component.
 */
const freshName = `home-group-${before}`;
await composer.getByRole('button', { name: /filed into|choose a group/i }).click();
await p.waitForTimeout(500);
const makeOne = composer.getByRole('button', { name: /new group|make one/i }).first();
check('the home page offers to make a group', (await makeOne.count()) > 0);
if (await makeOne.count()) {
  await makeOne.click();
  await p.waitForTimeout(400);

  // An unnamed group cannot be created: "" cannot be found again.
  const createButton = composer.getByRole('button', { name: /^create$/i });
  check('an unnamed group cannot be created', await createButton.isDisabled());

  await composer.getByRole('textbox', { name: /new group name/i }).fill(freshName);
  await createButton.click();
  await p.waitForTimeout(2000);

  const madeIt = await p.evaluate(async (name) => {
    const response = await fetch('/api/v1/groups', { credentials: 'include' });
    if (!response.ok) return { error: response.status };
    const walk = (items) => (items ?? []).flatMap((i) => [i, ...walk(i.children ?? [])]);
    return { exists: walk((await response.json()).items).some((g) => g.name === name) };
  }, freshName);
  check('the group really exists on the server', madeIt.exists === true, JSON.stringify(madeIt));

  // Selected, not merely created: nobody names a group here for its own sake.
  check(
    'the new group is chosen for this session',
    (await composer.getByRole('button', { name: new RegExp(`filed into ${freshName}`, 'i') }).count()) > 0,
  );
}

await p.getByRole('button', { name: /start this session/i }).click();
await p.waitForTimeout(6000);

const made = await p.evaluate(async (since) => {
  const response = await fetch('/api/v1/sessions?limit=20', { credentials: 'include' });
  if (!response.ok) return { error: response.status };
  const items = (await response.json()).items ?? [];
  const hit = items.find((s) => new Date(s.createdAt).getTime() >= since);
  return {
    found: Boolean(hit),
    sessionId: hit?.sessionId,
    workingDir: hit?.workingDir,
    runtime: hit?.runtime,
  };
}, before);

check('typing and pressing send really starts a session', made.found, made.sessionId ?? JSON.stringify(made));
check('it runs in the default scratch directory', made.workingDir === '/tmp', made.workingDir);
check(
  'it runs on jcode, the default runtime',
  !made.runtime || made.runtime === 'jcode',
  made.runtime ?? '(unset, which is jcode)',
);

// The session landed in the group that was just made here.
if (made.sessionId) {
  const landed = await p.evaluate(
    async ([id, name]) => {
      const response = await fetch('/api/v1/groups', { credentials: 'include' });
      if (!response.ok) return { error: response.status };
      const walk = (items) => (items ?? []).flatMap((i) => [i, ...walk(i.children ?? [])]);
      const group = walk((await response.json()).items).find((g) => g.name === name);
      return { inGroup: (group?.sessionIds ?? []).includes(id), id: group?.id };
    },
    [made.sessionId, freshName],
  );
  check('the session was filed into the group made here', landed.inGroup === true, JSON.stringify(landed));

  // This creates a real group on the user's machine, so it goes again.
  if (landed.id) {
    const removed = await p.evaluate(async (id) => {
      const response = await fetch(`/api/v1/groups/${id}`, { method: 'DELETE', credentials: 'include' });
      return response.status;
    }, landed.id);
    check('the check removes the group it made', removed === 200 || removed === 204, `HTTP ${removed}`);
  }
}

/*
 * The group chosen before this point is deliberately not re-checked.
 *
 * Making a group above selects it, superseding the earlier choice -- correctly,
 * since a session has one destination. Asserting both reported the working
 * "choose an existing group" path as broken; that path is covered by the chip
 * assertion above and by the unit tests.
 */

// The session is real, so it is left behind unless this cleans up.
if (made.sessionId) {
  const gone = await p.evaluate(async (id) => {
    const response = await fetch(`/api/v1/sessions/${id}`, {
      method: 'DELETE',
      credentials: 'include',
    });
    return response.status;
  }, made.sessionId);
  check('the check cleans up the session it started', gone === 200 || gone === 204, `HTTP ${gone}`);
}

await b.close();
console.log(failures ? `\nhome-composer-check: ${failures} failed` : '\nhome-composer-check: all good');
process.exit(failures ? 1 : 0);
