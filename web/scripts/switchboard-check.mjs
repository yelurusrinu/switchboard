import { chromium } from 'playwright';
setTimeout(() => { console.log('HARD TIMEOUT'); process.exit(2); }, 600000);
// Usage: node scripts/switchboard-check.mjs [base-url]; SHOTS=dir also saves a screenshot of every page.
const B = process.argv[2] || 'http://127.0.0.1:7777';
const OUT = process.env.SHOTS || '';
const TABS = ['Talk','Organisation','People & comms','Knowledge','Context map','Briefing','Understood','Systems','Metrics','Shift report'];
const results = [];
const before = (await (await fetch(B + '/api/v1/voice/config')).json()).pack;
const b = await chromium.launch({ channel: 'chrome' });
async function setPack(p) { await fetch(B + '/api/v1/voice/config', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ pack: p }) }); }
async function run(pack, phone) {
  await setPack(pack);
  const ctx = await b.newContext({ viewport: phone ? { width: 390, height: 844 } : { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  const p = await ctx.newPage();
  let errs = [];
  p.on('console', (m) => { if (m.type() === 'error') errs.push('console: ' + m.text().slice(0, 200)); });
  p.on('pageerror', (e) => errs.push('pageerror: ' + String(e).slice(0, 200)));
  p.on('response', (r) => { if (r.status() >= 400 && r.url().includes('/api/')) errs.push(`http ${r.status()} ${r.url().replace(B, '')}`); });
  await p.goto(B + '/', { waitUntil: 'networkidle' });
  if (phone) {
    const v = p.getByRole('button', { name: /^Voice$/ });
    if (await v.count()) await v.first().click().catch(() => {});
  } else await p.getByRole('button', { name: /^Voice$/ }).first().click();
  await p.waitForTimeout(1200);
  for (const t of TABS) {
    errs = [];
    const scope = phone ? p.getByTestId('voice-phone-tabs') : p.getByTestId('voice-rail');
    const btn = scope.getByRole('button', { name: t, exact: true });
    if (!(await btn.count())) { results.push({ pack, phone, tab: t, ok: false, errs: ['tab button not found'] }); continue; }
    await btn.first().click();
    await p.waitForTimeout(1500);
    const text = (await p.locator('main').first().innerText().catch(() => '')).slice(0, 4000);
    const empty = text.trim().length < 40;
    const overflow = await p.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1);
    const file = `${pack}-${phone ? 'phone' : 'desk'}-${t.replace(/[^a-z]+/gi, '_')}.png`;
    if (OUT) await p.screenshot({ path: `${OUT}/${file}` });
    results.push({ pack, phone, tab: t, ok: !errs.length && !empty && !overflow, empty, overflow, errs: [...errs], file, chars: text.length });
  }
  if (!phone) {
    for (const area of ['Inbox', 'Agents', 'Tasks', 'Toolkit']) {
      errs = [];
      await p.getByRole('navigation', { name: 'Areas' }).getByRole('button', { name: area, exact: true }).click();
      await p.waitForTimeout(1800);
      const file = `${pack}-desk-area-${area}.png`;
      if (OUT) await p.screenshot({ path: `${OUT}/${file}` });
      results.push({ pack, phone, tab: 'area:' + area, ok: !errs.length, errs: [...errs], file });
    }
  }
  await ctx.close();
}
for (const pack of ['software', 'factory', 'field_service']) { await run(pack, false); await run(pack, true); }
await setPack(before || 'software');
for (const r of results) if (!r.ok) console.log('PROBLEM', r.pack, r.phone ? 'phone' : 'desk', r.tab, r.empty ? 'EMPTY' : '', r.overflow ? 'OVERFLOW' : '', r.errs.join(' | '));
console.log('checked', results.length, 'ok', results.filter((r) => r.ok).length);
await b.close(); process.exit(results.every((r) => r.ok) ? 0 : 1);
