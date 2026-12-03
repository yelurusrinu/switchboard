/**
 * How long a keystroke in the composer blocks the main thread, in a real
 * browser against a real Manager.
 *
 * Opens the session with the largest transcript (the worst case for typing),
 * types a sentence one key at a time, and reports per-keystroke main-thread
 * time plus the functions that took it, from a CPU profile.
 *
 * SAFETY: read-only. It types into a draft and clears it. It never sends.
 *
 *   node scripts/typing-perf.mjs [base-url] [--profile]
 */
import { chromium, webkit } from 'playwright';
import { writeFileSync } from 'node:fs';

const base = process.argv[2]?.startsWith('http') ? process.argv[2] : 'http://127.0.0.1:58094';
const wantProfile = process.argv.includes('--profile');
const text = 'the quick brown fox jumps over the lazy dog again';

const browser = await (process.env.ENGINE === 'webkit' ? webkit : chromium).launch(process.env.PW_CHANNEL ? { channel: process.env.PW_CHANNEL } : {});
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });

const list = await (
  await fetch(`${base}/api/v1/sessions?limit=500&onlyActive=false&sinceHours=0`, {
    headers: process.env.JCM_TOKEN ? { Authorization: `Bearer ${process.env.JCM_TOKEN}` } : {},
  })
).json();
const items = list.items ?? [];
const target = [...items].sort((a, b) => (b.transcriptBytes ?? 0) - (a.transcriptBytes ?? 0))[0];
console.log(`sessions: ${items.length}, target ${target.sessionId} (${target.transcriptBytes} bytes)`);

await page.goto(`${base}/s/${target.sessionId}`, { waitUntil: 'networkidle' });
const composer = page.getByLabel('Message the agent');
await composer.waitFor({ state: 'visible', timeout: 30_000 });
await page.waitForTimeout(3000);
// EXTRA_CSS lets an experiment ask "what if this style were gone" without a rebuild.
if (process.env.EXTRA_CSS) await page.addStyleTag({ content: process.env.EXTRA_CSS });
await composer.click();
await composer.fill('');

// Main-thread time from each keydown until the next frame is painted.
await page.evaluate(() => {
  window.__keyTimes = [];
  const box = document.querySelector('textarea[aria-label="Message the agent"]');
  box.addEventListener(
    'keydown',
    () => {
      // keydown, keypress, beforeinput, input and React's synchronous render all
      // run in this one task; the timeout fires after it. Reading offsetHeight
      // there forces the style and layout the keystroke left pending, which
      // is the rest of the cost before the frame can paint.
      const start = performance.now();
      // The rendering update: rAF callbacks run at its start and the timeout
      // after it, so the gap is the style, layout and paint the keystroke caused.
      requestAnimationFrame(() => {
        const frame = performance.now();
        setTimeout(() => (window.__paintTimes ??= []).push(performance.now() - frame), 0);
      });
      setTimeout(() => {
        const sync = performance.now() - start;
        void document.body.offsetHeight;
        window.__keyTimes.push(sync);
        (window.__layoutTimes ??= []).push(performance.now() - start - sync);
      }, 0);
    },
    true,
  );
  // React renders inside its root's input listener, so the span from the input
  // event's first listener (window, capture) to its last (window, bubble) is
  // the render a keystroke costs, without timer clamping in the number.
  let inputStart = 0;
  window.addEventListener('input', () => (inputStart = performance.now()), true);
  window.addEventListener('input', () => (window.__inputTimes ??= []).push(performance.now() - inputStart));
  let keyStart = 0;
  window.addEventListener('keydown', () => (keyStart = performance.now()), true);
  window.addEventListener('keydown', () => (window.__keydownTimes ??= []).push(performance.now() - keyStart));
});

const cdp = wantProfile ? await page.context().newCDPSession(page) : null;
if (wantProfile) {
  await cdp.send('Profiler.enable');
  await cdp.send('Profiler.setSamplingInterval', { interval: 100 });
  await cdp.send('Profiler.start');
}

for (const ch of text) {
  await page.keyboard.press(ch === ' ' ? 'Space' : ch);
  await page.waitForTimeout(40);
}
await page.waitForTimeout(300);

if (wantProfile) {
  const { profile } = await cdp.send('Profiler.stop');
  writeFileSync('/tmp/typing.cpuprofile', JSON.stringify(profile));
  // Self time by function, the top offenders.
  const byId = new Map(profile.nodes.map((n) => [n.id, n]));
  const self = new Map();
  const dt = profile.timeDeltas;
  profile.samples.forEach((id, i) => {
    const n = byId.get(id);
    const f = n.callFrame;
    const key = `${f.functionName || '(anon)'} ${f.url.split('/').pop()}:${f.lineNumber}`;
    self.set(key, (self.get(key) ?? 0) + (dt[i] ?? 0) / 1000);
  });
  const top = [...self.entries()]
    .filter(([k]) => !k.startsWith('(idle)') && !k.startsWith('(program)'))
    .sort((a, b) => b[1] - a[1])
    .slice(0, 25);
  console.log('\nself time (ms):');
  for (const [k, v] of top) console.log(`  ${v.toFixed(1).padStart(7)}  ${k}`);
}

const report = (label, times) => {
  times.sort((a, b) => a - b);
  const pct = (p) => times[Math.min(times.length - 1, Math.floor(times.length * p))].toFixed(2);
  console.log(`${label} (ms), n=${times.length}: median ${pct(0.5)}  p90 ${pct(0.9)}  max ${pct(0.999)}`);
};
report('\nkeystroke script', await page.evaluate(() => window.__keyTimes));
report('keystroke style+layout', await page.evaluate(() => window.__layoutTimes));
report('input render (React)', await page.evaluate(() => window.__inputTimes));
report('keydown handlers', await page.evaluate(() => window.__keydownTimes));
report('rendering update', await page.evaluate(() => window.__paintTimes));

await composer.fill('');
await browser.close();
