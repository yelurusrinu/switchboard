/**
 * Real-browser checks for work done before the browser scripts existed.
 *
 * Two features were built and verified only in jsdom, which does no layout and
 * therefore cannot see a scroll position: opening a session at its newest
 * message, and pasting an image into the composer. Both live in SessionDetail,
 * whose DOM was later restructured to make room for the side panel, so neither
 * has been observed working in a real engine since that change.
 *
 *   node scripts/regression-check.mjs [--base http://127.0.0.1:7788]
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
await signIn(page, { name: 'regression-check' });

// Two sessions with real transcripts, so switching between them is meaningful.
const targets = await page.evaluate(async () => {
  const token = localStorage.getItem('jcode-manager.token');
  const list = await (
    await fetch('/api/v1/sessions?limit=200&sinceHours=0&sort=size', {
      headers: { Authorization: `Bearer ${token}` },
    })
  ).json();
  const out = [];
  for (const session of list.items ?? []) {
    // Skip sessions held by a jcode window: they cannot be attached at all.
    const open = await fetch(`/api/v1/sessions/${encodeURIComponent(session.sessionId)}/open`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    });
    if (open.ok) out.push(session.sessionId);
    if (out.length === 2) break;
  }
  return out;
});
if (targets.length < 2) {
  console.log(' FAIL  need two openable sessions with transcripts');
  await browser.close();
  process.exit(1);
}

console.log('\n=== a session opens at its newest message');
await page.goto(`${base}/s/${encodeURIComponent(targets[0])}`, { waitUntil: 'networkidle' });
// Rows are measured after mount, so the view settles over a few frames.
await page.waitForTimeout(5000);

const atBottom = async () =>
  await page.evaluate(() => {
    const log = document.querySelector('[role="log"]');
    if (!log) return null;
    return {
      scrollTop: Math.round(log.scrollTop),
      scrollHeight: Math.round(log.scrollHeight),
      clientHeight: Math.round(log.clientHeight),
      distance: Math.round(log.scrollHeight - log.scrollTop - log.clientHeight),
    };
  });

let view = await atBottom();
check('the transcript scrolled somewhere real', Boolean(view) && view.scrollHeight > view.clientHeight,
  view ? `${view.scrollHeight}px of content in ${view.clientHeight}px` : 'no transcript');
// The whole point: landing at the top of a long session means a manual scroll
// every time it is opened.
check('it landed at the newest message, not the oldest', Boolean(view) && view.distance < 120,
  view ? `${view.distance}px from the bottom (scrollTop ${view.scrollTop})` : 'no view');
await page.screenshot({ path: path.join(shotDir, 'regression-newest.png') });

console.log('\n=== a reload straight into a session lands at the newest message');
// Distinct from the case above. Navigating within the app changes the entry
// count, which the follow-new-output effect already handles. A reload mounts
// with the whole transcript at once, so the count never changes after mount and
// only the settling pass keeps the view at the end while rows are measured.
await page.reload({ waitUntil: 'networkidle' });
await page.waitForTimeout(6000);
view = await atBottom();
check('a reloaded session opens at its newest message', Boolean(view) && view.distance < 120,
  view ? `${view.distance}px from the bottom` : 'no view');

console.log('\n=== switching sessions lands at the newest message again');
// Scroll up first, so the next session cannot pass by inheriting this position.
await page.evaluate(() => {
  const log = document.querySelector('[role="log"]');
  if (log) log.scrollTop = 0;
});
await page.waitForTimeout(400);
await page.goto(`${base}/s/${encodeURIComponent(targets[1])}`, { waitUntil: 'networkidle' });
await page.waitForTimeout(5000);
view = await atBottom();
check('the second session also opens at its newest message', Boolean(view) && view.distance < 120,
  view ? `${view.distance}px from the bottom` : 'no view');

console.log('\n=== scrolling up is not fought by the view');
await page.evaluate(() => {
  const log = document.querySelector('[role="log"]');
  if (log) log.scrollTop = 0;
});
await page.waitForTimeout(1500);
view = await atBottom();
check('reading history stays where it was put', Boolean(view) && view.scrollTop < 200,
  view ? `scrollTop ${view.scrollTop}` : 'no view');

console.log('\n=== the composer still accepts a pasted image');
// A real paste event carrying a PNG, dispatched at the window as ⌘V does. The
// handler listens on window rather than the textarea, which is the part that
// only a real engine can confirm.
const pasteResult = await page.evaluate(async () => {
  const png = Uint8Array.from(
    atob(
      'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
    ),
    (c) => c.charCodeAt(0),
  );
  const file = new File([png], 'shot.png', { type: 'image/png' });
  const data = new DataTransfer();
  data.items.add(file);
  const event = new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true });
  window.dispatchEvent(event);
  await new Promise((resolve) => setTimeout(resolve, 3000));
  const composer = document.querySelector('textarea');
  return {
    draft: composer ? composer.value : '',
    bodyText: document.body.innerText,
  };
});
// The Manager writes the image beside the session and sends the agent a path,
// because protocol v1 cannot carry an image in a message.
check('a pasted image becomes a path in the draft', /\.(png|jpe?g|webp)/i.test(pasteResult.draft),
  pasteResult.draft ? pasteResult.draft.slice(0, 70) : '(draft empty)');
check('no upload error is shown', !/could not|failed/i.test(pasteResult.bodyText));
await page.screenshot({ path: path.join(shotDir, 'regression-paste.png') });

console.log('\n=== no uncaught errors');
check('no page errors', pageErrors.length === 0, pageErrors.join(' | '));

await browser.close();
console.log(failures === 0 ? '\nREGRESSION CHECK PASSED' : `\nREGRESSION CHECK FAILED (${failures} problems)`);
process.exit(failures === 0 ? 0 : 1);
