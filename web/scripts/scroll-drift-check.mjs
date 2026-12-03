/**
 * Virtual scrolling must not drift on a very large transcript.
 *
 *   node scripts/scroll-drift-check.mjs http://127.0.0.1:<port>
 *
 * Picks the largest transcript this Manager actually holds (53.8 MB on this
 * machine), opens it the way a person does by clicking its sidebar row, and
 * scrolls repeatedly while tracking whether the row under the cursor stays
 * put. Drift is measured in pixels rather than judged by eye.
 *
 * Was committed as `_j.mjs`, a name that said nothing about any of that.
 */
import { chromium } from 'playwright';
const b = await chromium.launch();
const p = await b.newPage({ viewport: { width: 1400, height: 1000 } });
await p.goto(process.argv[2]); await p.waitForTimeout(2500);
const big = await p.evaluate(async () => {
  const r = await fetch('/api/v1/sessions?limit=100', { credentials: 'include' });
  const items = (await r.json()).items ?? [];
  const top = items.sort((a,b)=>(b.transcriptBytes??0)-(a.transcriptBytes??0))[0];
  return { id: top.sessionId, mb: ((top.transcriptBytes??0)/1e6).toFixed(1) };
});
console.log(`largest transcript: ${big.mb} MB`);
// Click its sidebar row rather than deep-linking, which is how a user gets there.
const row = p.locator(`[data-session-id="${big.id}"]`);
if (await row.count()) { await row.first().click(); }
else {
  const btns = p.getByRole('button').filter({ hasText: /MB/ });
  const n = await btns.count();
  let clicked = false;
  for (let i = 0; i < n; i++) {
    const t = await btns.nth(i).textContent();
    if (t && /2[0-9] MB|3[0-9] MB/.test(t)) { await btns.nth(i).click(); clicked = true; break; }
  }
  if (!clicked) { console.log('could not reach a large transcript'); await b.close(); process.exit(0); }
}
await p.waitForTimeout(20000);
const sc = p.locator('[data-transcript-scroll]');
if (!(await sc.count())) { console.log('transcript did not render'); await b.close(); process.exit(0); }
const info = await sc.evaluate(el => ({
  rows: el.querySelectorAll('[data-index]').length,
  total: Math.round(parseFloat(el.firstElementChild.style.height)||0),
}));
console.log(`rendered ${info.rows} rows, total ${info.total}px`);

const box = await sc.boundingBox();
await p.mouse.move(box.x + box.width/2, box.y + box.height/2);
const anchor = () => sc.evaluate((el) => {
  const mid = el.getBoundingClientRect().top + el.clientHeight/2;
  for (const r of el.querySelectorAll('[data-index]')) {
    const b = r.getBoundingClientRect();
    if (b.top <= mid && b.bottom >= mid) return { index: r.dataset.index, top: Math.round(b.top) };
  }
  return null;
});
const rowTop = (i) => sc.evaluate((el, idx) => {
  const r = el.querySelector(`[data-index="${idx}"]`);
  return r ? Math.round(r.getBoundingClientRect().top) : null;
}, i);

let worst = 0;
for (let pass = 0; pass < 12; pass++) {
  await p.mouse.wheel(0, -700);
  await p.waitForTimeout(50);
  const a = await anchor();
  if (!a) continue;
  const readings = [];
  for (let i = 0; i < 6; i++) { await p.waitForTimeout(90); readings.push(await rowTop(a.index)); }
  const valid = readings.filter(r => r !== null);
  if (valid.length < 2) continue;
  const drift = Math.max(...valid) - Math.min(...valid);
  if (drift > worst) worst = drift;
  if (drift > 2) console.log(`pass ${pass}: row ${a.index} DRIFT ${drift}px  ${JSON.stringify(readings)}`);
}
console.log(`worst drift across 12 passes: ${worst}px`);
await b.close();
