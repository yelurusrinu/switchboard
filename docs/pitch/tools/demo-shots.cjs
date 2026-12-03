const { chromium } = require('playwright');
const fs = require('fs'); const H = process.env.HOME + '/Library/Caches/ms-playwright/';
const F = require('./demo-fixture.cjs');
const BASE = process.argv[2];
const OUT = process.argv[3];
const leaked = [];
const json = (route, body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });

async function mock(pg) {
  await pg.routeWebSocket(/\/ws/, (ws) => { /* no live events: nothing real reaches the page */ });
  await pg.route('**/api/v1/**', (route) => {
    const u = new URL(route.request().url()); const p = u.pathname.replace('/api/v1', ''); const m = route.request().method();
    const sid = (p.match(/\/sessions\/(session_[a-z0-9_]+)/) || [])[1];
    const s = F.sessions.find((x) => x.sessionId === sid);
    if (p === '/bootstrap') return json(route, { initialized: true, localTrust: true, sso: false, version: '0.1.0' });
    if (p === '/me') return json(route, { id: 'local-trust', name: 'Alex Rivera', role: 'super_admin', createdAt: '2026-01-01T00:00:00Z' });
    if (p === '/app-version') return json(route, { status: 'current' });
    if (p === '/groups') return json(route, { items: F.groups });
    if (p === '/sessions') return json(route, { items: F.sessions, total: F.sessions.length, hasMore: false });
    if (p === '/tasks') return json(route, { counts: F.counts, items: F.tasks });
    if (p === '/costs/daily') return json(route, F.costs);
    if (p === '/jcode/status') return json(route, { installed: true, version: 'v0.89.0', connectionState: 'CONNECTED', bridgeOwned: false });
    if (p === '/jcode/auth') return json(route, { providers: [{ id: 'claude', displayName: 'Anthropic/Claude', status: 'available', authKind: 'OAuth', recommended: true }], anyAvailable: true });
    if (p === '/jcode/update') return json(route, { current: 'v0.89.0', latest: 'v0.89.0', updateAvailable: false });
    if (p === '/library/skills') return json(route, F.skills);
    if (p.startsWith('/library')) return json(route, { groups: [], items: [], total: 0 });
    if (p === '/inbox') return json(route, { available: true, durable: true, items: F.inboxItems, sources: [
      { source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'alex@northwind.dev', settings: { labels: ['INBOX', 'L1', 'L2'], names: { L1: 'Customers', L2: 'Hiring' }, muted: ['from:noreply@', 'subject:"weekly digest"'] }, status: 'connected', lastSyncAt: new Date().toISOString(), lastSyncCount: 7, connectedAt: '2026-09-01T00:00:00Z' },
      { source: 'slack', connected: true, hasCredentials: true, syncing: false, account: 'Northwind', settings: { channels: ['C1'], names: { C1: 'product' } }, status: 'connected', lastSyncAt: new Date().toISOString(), lastSyncCount: 2, connectedAt: '2026-09-01T00:00:00Z' },
    ] });
    const full = p.match(/^\/inbox\/items\/([^/]+)\/full$/);
    if (full) return json(route, F.inboxFull[decodeURIComponent(full[1])] ?? { messages: [] });
    if (p.startsWith('/inbox')) return json(route, {});
    if (sid && s) {
      if (p.endsWith('/open')) return json(route, { ...s, connectionState: 'CONNECTED', provider: 'Claude', model: 'claude-opus-5', usage: { input: 0, output: 0, cacheReadInput: 0 }, lastSeenAt: new Date().toISOString() });
      if (p.endsWith('/history')) return json(route, sid === 'session_fox_1' ? F.history : { freshness: 'LIVE', messages: [{ role: 'user', content: s.title }] });
      if (p.endsWith('/insights')) return json(route, F.insights);
      if (p.endsWith('/git')) return json(route, { repository: true, branch: 'feat/apple-pay', detached: false, ahead: 3, behind: 0, hasUpstream: true, files: [
        { path: 'src/checkout/ApplePayButton.tsx', status: 'A', added: 84, removed: 0 }, { path: 'src/checkout/CheckoutPage.tsx', status: 'M', added: 12, removed: 2 }, { path: 'src/flags.ts', status: 'M', added: 1, removed: 0 } ] });
      if (p.endsWith('/pr')) return json(route, { branch: 'feat/apple-pay', pr: null });
      if (p.endsWith('/cost')) return json(route, { available: true, usd: 1.84, tokens: 184000 });
      if (p.endsWith('/tasks')) return json(route, { items: F.tasks.filter((t) => t.sessionId === sid) });
      return json(route, {});
    }
    if (p.startsWith('/assistant')) return json(route, { reply: 'Two things need you: Priya at Acme is waiting on an SSO timeline (high priority), and Stripe says the payments webhook is failing. The Stripe one is already handed to "Fix flaky payments webhook test".', actions: [{ type: 'inbox.handover', params: { id: 'gmail-thread-acme', instruction: 'Scope SAML SSO with Okta and draft a reply with a realistic timeline.' }, label: 'Hand Acme SSO to an expert' }], tookMs: 900 });
    if (p.startsWith('/preferences')) return json(route, {});
    if (p.startsWith('/diagnostics')) return json(route, {});
    leaked.push(m + ' ' + p);
    return json(route, {}); // never falls through to the real server
  });
}

(async () => {
  const b = await chromium.launch({ executablePath: H + fs.readdirSync(H).find((d) => d.startsWith('chromium_headless_shell')) + '/chrome-headless-shell-mac-arm64/chrome-headless-shell' });
  const ctx = await b.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, colorScheme: 'dark' });
  await ctx.addInitScript(() => { try { localStorage.setItem('jcode-manager.pet', 'owl'); localStorage.setItem('jcode-manager.theme', 'dark'); } catch {} });
  const pg = await ctx.newPage();
  const errs = []; pg.on('pageerror', (e) => errs.push(e.message));
  await mock(pg);
  const shot = async (name) => { await pg.waitForTimeout(900); await pg.screenshot({ path: `${OUT}/${name}.png` }); console.log('shot', name); };

  await pg.goto(BASE + '/', { waitUntil: 'networkidle' }); await shot('home');
  await pg.goto(BASE + '/s/session_fox_1', { waitUntil: 'networkidle' }); await pg.waitForTimeout(1500); await shot('session');
  await pg.goto(BASE + '/inbox', { waitUntil: 'networkidle' }); await pg.waitForTimeout(1500); await shot('inbox');
  await pg.getByRole('button', { name: /Hand over to an expert/ }).first().click(); await pg.waitForTimeout(600); await shot('handover');
  await pg.keyboard.press('Escape');
  await pg.getByLabel('Search the inbox').fill('from:priya is:unread'); await pg.waitForTimeout(400); await shot('filters');
  await pg.getByLabel('Search the inbox').fill('');
  await pg.goto(BASE + '/tasks', { waitUntil: 'networkidle' }); await pg.waitForTimeout(800);
  await pg.getByRole('button', { name: /^Board$/ }).click().catch(() => {}); await shot('tasks');
  await pg.goto(BASE + '/inbox', { waitUntil: 'networkidle' }); await pg.waitForTimeout(800);
  await pg.getByTestId('assistant-launcher').click(); await pg.waitForTimeout(300);
  await pg.getByLabel('Ask the assistant').fill('What needs me today?'); await pg.keyboard.press('Enter'); await pg.waitForTimeout(1500); await shot('assistant');
  await pg.keyboard.press('Escape');
  await pg.locator('[aria-label^="Account"]').first().click(); await pg.getByRole('menuitem', { name: /Preferences/ }).click(); await pg.waitForTimeout(700); await shot('prefs-pets');
  await pg.getByTestId('pref-nav-connectors').click(); await pg.waitForTimeout(700); await shot('prefs-connectors');
  console.log('leaked (unmocked, answered with {}):', [...new Set(leaked)]); console.log('errors', errs);
  await b.close();
})();
