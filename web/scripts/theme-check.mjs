/**
 * The profile menu and the themes it offers, in a real browser.
 *
 * jsdom cannot see a palette. The app hardcoded `class="dark"` on <html> for its
 * whole life, so light mode has never actually been rendered: every surface,
 * every border, and every muted foreground is unproven until a real engine
 * paints it.
 *
 *   node scripts/theme-check.mjs [--base http://127.0.0.1:7788]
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

/** Relative luminance, for a real contrast ratio rather than a guess. */
const luminance = (rgb) => {
  const [r, g, b] = rgb.map((v) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a, b) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};
const parse = (css) => (css.match(/\d+(\.\d+)?/g) ?? []).slice(0, 3).map(Number);

const browser = await chromium.launch();
const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
const pageErrors = [];
page.on('pageerror', (e) => pageErrors.push(e.message));

await page.goto(base, { waitUntil: 'networkidle' });
// Whoever this ends up being. `signIn` only creates an account when the
// database has none; against a database another check already seeded, it signs
// in as that account instead. Two assertions below used to hardcode
// "theme-check" and so failed on every run but the first, which is a check
// reporting on the order it was run in rather than on the app.
await signIn(page, { name: 'theme-check' });
const whoami = await page.evaluate(async () => {
  const token = localStorage.getItem('jcode-manager.token');
  const res = await fetch('/api/v1/me', { headers: { Authorization: `Bearer ${token}` } });
  return res.ok ? (await res.json()).name : null;
});
await page.waitForSelector('[data-project-bucket]', { timeout: 30000 });

console.log('\n=== the avatar replaced the sign-out button');
const avatar = page.getByRole('button', { name: /account/i }).first();
check('an account control is in the header', await avatar.isVisible());
// Sign out must not still be sitting in the header at the same weight as the
// action that creates things.
const headerButtons = await page.locator('header button').allInnerTexts();
check('sign out is not a bare header button', !headerButtons.some((t) => /sign out/i.test(t)),
  headerButtons.filter(Boolean).join(' | ') || '(all icons)');

console.log('\n=== the menu opens with every promised option');
await avatar.click();
await page.waitForTimeout(500);
const menu = page.locator('[role="menu"]');
const menuText = await menu.innerText();
for (const option of ['Account settings', 'Preferences', 'Sign out']) {
  check(`"${option}" is offered`, menuText.includes(option));
}
check('the theme choices are offered', /Light/.test(menuText) && /Dark/.test(menuText) && /System/.test(menuText));
check('the signed-in user is named', Boolean(whoami) && menuText.includes(whoami),
  whoami ? `signed in as ${whoami}` : 'could not read the account');
await page.screenshot({ path: path.join(shotDir, 'profile-menu.png') });

console.log('\n=== switching to light actually repaints the app');
await page.getByRole('radio', { name: /^Light/ }).click();
await page.waitForTimeout(700);
const light = await page.evaluate(() => {
  const s = getComputedStyle(document.body);
  return { bg: s.backgroundColor, fg: s.color, dark: document.documentElement.classList.contains('dark') };
});
check('the dark class is off', light.dark === false);
const lightBg = parse(light.bg);
check('the page is actually light', luminance(lightBg) > 0.5, light.bg);
// A theme nobody can read is worse than no choice at all.
check('body text is legible on it', contrast(parse(light.fg), lightBg) >= 4.5,
  `contrast ${contrast(parse(light.fg), lightBg).toFixed(1)}:1`);
await page.keyboard.press('Escape');
await page.waitForTimeout(300);
await page.screenshot({ path: path.join(shotDir, 'theme-light-app.png') });

console.log('\n=== every surface follows, not just the body');
const surfaces = await page.evaluate(() => {
  const read = (sel) => {
    const el = document.querySelector(sel);
    return el ? getComputedStyle(el).backgroundColor : null;
  };
  return { header: read('header'), sidebar: read('aside'), main: read('main') };
});
for (const [name, colour] of Object.entries(surfaces)) {
  if (!colour || colour === 'rgba(0, 0, 0, 0)') {
    // Transparent is fine: it inherits the light page beneath it.
    check(`${name} inherits the page`, true, 'transparent');
    continue;
  }
  check(`${name} is light`, luminance(parse(colour)) > 0.5, colour);
}

console.log('\n=== the choice survives a reload, with no flash of the old palette');
await page.reload({ waitUntil: 'domcontentloaded' });
// Read before the app has hydrated: the inline script in index.html is what
// prevents a dark flash on every load.
const beforeHydration = await page.evaluate(() =>
  document.documentElement.classList.contains('dark'),
);
check('light is applied before React runs', beforeHydration === false);
await page.waitForTimeout(2500);
const afterHydration = await page.evaluate(() =>
  document.documentElement.classList.contains('dark'),
);
check('and still light once it has', afterHydration === false);

console.log('\n=== switching back to dark works too');
await page.getByRole('button', { name: /account/i }).first().click();
await page.waitForTimeout(500);
await page.getByRole('radio', { name: /^Dark/ }).click();
await page.waitForTimeout(700);
const dark = await page.evaluate(() => ({
  dark: document.documentElement.classList.contains('dark'),
  bg: getComputedStyle(document.body).backgroundColor,
}));
check('the page is dark again', dark.dark === true && luminance(parse(dark.bg)) < 0.5, dark.bg);
await page.keyboard.press('Escape');

console.log('\n=== settings open from the menu');
await page.getByRole('button', { name: /account/i }).first().click();
await page.waitForTimeout(400);
await page.getByRole('menuitem', { name: /account settings/i }).click();
await page.waitForTimeout(600);
const dialog = await page.locator('[role="dialog"]').innerText();
check('the account tab reports who you are', Boolean(whoami) && dialog.includes(whoami),
  whoami ?? dialog.split('\n')[0]);
check('preferences is reachable beside it', /Preferences/.test(dialog));
await page.screenshot({ path: path.join(shotDir, 'settings-account.png') });

console.log('\n=== no uncaught errors');
check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));

console.log('\n=== the signed-out screen is painted in both palettes');
// `.page-hero` carries its own dark variant, so this is a place where a theme
// bug shows up as a light gradient behind a dark card. Both are measured rather
// than eyeballed, because the class could be present and resolve to nothing.
for (const dark of [false, true]) {
  const hero = await browser.newPage({ viewport: { width: 1200, height: 800 } });
  await hero.goto(base, { waitUntil: 'networkidle' });
  if (dark) {
    await hero.evaluate(() => document.documentElement.classList.add('dark'));
    await hero.waitForTimeout(300);
  }
  const painted = await hero.evaluate(() => {
    const el = document.querySelector('.page-hero');
    if (!el) return null;
    const style = getComputedStyle(el);
    return { image: style.backgroundImage, layers: (style.backgroundImage.match(/gradient/g) ?? []).length };
  });
  check(`the ${dark ? 'dark' : 'light'} sign-in backdrop is painted`,
    painted !== null && painted.layers >= 2,
    painted ? `${painted.layers} gradients` : 'no .page-hero');
  await hero.close();
}

await browser.close();
console.log(failures === 0 ? '\nTHEME CHECK PASSED' : `\nTHEME CHECK FAILED (${failures} problems)`);
process.exit(failures === 0 ? 0 : 1);
