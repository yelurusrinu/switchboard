// Made-up data for pitch screenshots. A fictional company, Northwind Labs.
const now = Date.now();
const ago = (m) => new Date(now - m * 60_000).toISOString();
const S = (id, title, project, state, extra = {}) => ({
  sessionId: `session_${id}`, serverId: 'local', title, workingDir: `/Users/alex/code/${project}`, project,
  state, rawStatus: state === 'RUNNING' ? 'running' : 'idle', stateSource: 'OBSERVED', transcriptBytes: 1_200_000 + id.length * 90_000,
  createdAt: ago(600), updatedAt: ago(extra.m ?? 5), archived: false, watched: true, attention: [], freshness: 'LIVE', ...extra,
});
const sessions = [
  S('fox_1', 'Checkout: add Apple Pay', 'storefront', 'RUNNING', { groupId: 'g1', m: 1, openTasks: 3, runtime: 'jcode' }),
  S('owl_2', 'Fix flaky payments webhook test', 'payments-api', 'IDLE', { groupId: 'g1', m: 12, attention: ['question'], openTasks: 1, runtime: 'claude' }),
  S('cat_3', 'Refund flow: partial refunds', 'payments-api', 'RUNNING', { groupId: 'g1', m: 2, runtime: 'codex' }),
  S('elk_4', 'Weekly metrics email', 'growth', 'IDLE', { groupId: 'g2', m: 45 }),
  S('yak_5', 'Onboarding copy A/B test', 'growth', 'IDLE', { groupId: 'g2', m: 90, attention: ['tasks'], openTasks: 2 }),
  S('emu_6', 'Upgrade to Postgres 17', 'platform', 'IDLE', { groupId: 'g3', m: 180 }),
  S('ant_7', 'Rotate staging secrets', 'platform', 'RUNNING', { groupId: 'g3', m: 3, runtime: 'claude' }),
  S('bee_8', 'Investigate p95 latency spike', 'platform', 'IDLE', { groupId: 'g3', m: 240, attention: ['permission'] }),
  S('orca_9', 'Customer: Acme SSO request', 'storefront', 'IDLE', { m: 30, openTasks: 1 }),
  S('lynx_10', 'shell', 'storefront', 'IDLE', { runtime: 'terminal', m: 8, title: 'deploy logs' }),
];
const groups = [
  { id: 'g1', name: 'Payments', sessionIds: ['session_fox_1', 'session_owl_2', 'session_cat_3'] },
  { id: 'g2', name: 'Growth', sessionIds: ['session_elk_4', 'session_yak_5'] },
  { id: 'g3', name: 'Platform', sessionIds: ['session_emu_6', 'session_ant_7', 'session_bee_8'] },
].map((g, i) => ({ serverId: 'local', parentId: null, position: i, collapsed: false, createdAt: ago(9000), updatedAt: ago(10), ...g }));

const T = (id, title, sessionId, project, status, extra = {}) => ({
  id, sessionId, project, source: extra.source ?? 'agent', title, detail: extra.detail ?? '', owner: 'local-trust', status,
  needsYou: !!extra.needsYou, createdAt: ago(extra.m ?? 60), updatedAt: ago(extra.m ?? 30),
  sessionTitle: sessions.find((s) => s.sessionId === sessionId)?.title ?? 'Inbox', ...extra,
});
const tasks = [
  T('t1', 'Add Apple Pay button behind a feature flag', 'session_fox_1', 'storefront', 'in_progress'),
  T('t2', 'Wire merchant validation endpoint', 'session_fox_1', 'storefront', 'open'),
  T('t3', 'E2E test on Safari + iOS simulator', 'session_fox_1', 'storefront', 'open'),
  T('t4', 'Decide: retry webhook on 409, or surface to support?', 'session_owl_2', 'payments-api', 'open', { needsYou: true, source: 'question' }),
  T('t5', 'Partial refund: ledger entries + receipts', 'session_cat_3', 'payments-api', 'done'),
  T('t6', 'Review variant B copy with marketing', 'session_yak_5', 'growth', 'open', { needsYou: true }),
  T('t7', 'Ship winning variant', 'session_yak_5', 'growth', 'waiting'),
  T('t8', 'Run pg_upgrade on a staging snapshot', 'session_emu_6', 'platform', 'done'),
  T('t9', 'Reply to Priya (Acme): SSO timeline', 'inbox:gmail-thread-acme', 'Inbox', 'open', { needsYou: true, source: 'manual', sessionTitle: 'Priya Nair · Acme SSO' }),
  T('t10', 'Approve prod secret rotation window', 'session_ant_7', 'platform', 'open', { needsYou: true }),
];
const counts = { open: tasks.filter((t) => t.status === 'open').length, in_progress: 1, waiting: 1, done: 2, closed: 0, needsYou: tasks.filter((t) => t.needsYou).length };

const mail = (id, title, sender, email, folder, m, body, extra = {}) => ({
  id: `gmail-thread-${id}`, source: 'gmail', title, summary: body.slice(0, 110), sender, channel: extra.channel ?? '', folder,
  priority: extra.priority ?? 'medium', group: 'Needs Reply', status: 'pending', read: !!extra.read,
  externalUrl: 'https://mail.google.com/', sourceTime: ago(m), createdAt: ago(m), updatedAt: ago(m),
  fullContent: `--- ${new Date(now - m * 60000).toUTCString()} ---\nFrom: ${sender} <${email}>\nTo: Alex Rivera <alex@northwind.dev>\n\n${body}`, ...extra,
});
const slack = (id, title, sender, channel, m, body, extra = {}) => ({
  id: `slack-${id}`, source: 'slack', title, summary: body, sender, channel, folder: channel === 'Direct message' ? 'Direct messages' : channel,
  priority: 'medium', group: 'Needs Reply', status: 'pending', read: !!extra.read, externalUrl: 'https://slack.com/',
  sourceTime: ago(m), createdAt: ago(m), updatedAt: ago(m), fullContent: `[${new Date(now - m * 60000).toLocaleTimeString()}] ${sender}: ${body}`, ...extra,
});
const inboxItems = [
  mail('acme', 'Acme: SSO (SAML) for our 400 seats?', 'Priya Nair', 'priya@acme.example', 'Customers', 20,
    "Hi Alex,\n\nWe're ready to roll out to the whole team, but IT needs SAML SSO with Okta before we can. Is that on your roadmap, and roughly when? Happy to be a design partner.\n\nThanks,\nPriya", { priority: 'high', channel: '2 messages', taskId: 't9' }),
  mail('stripe', 'Action needed: webhook endpoint failing', 'Stripe', 'notifications@stripe.example', 'Inbox', 55,
    'Your endpoint https://api.northwind.dev/webhooks/stripe has failed 14 times in the last hour with HTTP 409.', { priority: 'high', sessionId: 'session_owl_2' }),
  slack('dm1', 'Can you look at the latency alert?', 'Sam Okafor', 'Direct message', 8, 'p95 on /search jumped to 1.8s after the 2pm deploy. Can you take a look?'),
  mail('invoice', 'Invoice #1042 from Figma', 'Figma Billing', 'billing@figma.example', 'Inbox', 140, 'Your invoice for September is ready.', { read: true }),
  slack('c1', 'Release notes for 3.2?', 'Mei Chen', '#product', 35, '@alex could you draft the release notes for 3.2 by tomorrow? The list is in the Linear cycle.'),
  mail('candidate', 'Re: Senior backend role, next steps', 'Jordan Blake', 'jordan@example.com', 'Hiring', 200, 'Thanks for the call today! Here are my availability windows for the system design round...', { read: true }),
  mail('legal', 'DPA redlines from Globex', 'Helen Park', 'helen@globex.example', 'Customers', 320, 'Attached are our redlines on the DPA. Main points are data residency (EU) and sub-processor notice period.'),
];
const inboxFull = {
  'gmail-thread-acme': { messages: [
    { id: 'm1', from: 'Priya Nair <priya@acme.example>', to: 'Alex Rivera <alex@northwind.dev>', date: ago(26 * 60), text: "Hi Alex,\n\nQuick one: does Northwind support SSO today? Our IT team is asking.\n\nPriya", sent: false },
    { id: 'm2', from: 'Priya Nair <priya@acme.example>', to: 'Alex Rivera <alex@northwind.dev>', cc: 'Dan Ruiz <dan@acme.example>', date: ago(20), text: "Hi Alex,\n\nWe're ready to roll out to the whole team (about 400 seats), but IT needs SAML SSO with Okta before we can.\n\nIs that on your roadmap, and roughly when? Happy to be a design partner and test an early version.\n\nThanks,\nPriya Nair\nHead of Operations, Acme", sent: false },
  ] },
};
const costs = { available: true, days: Array.from({ length: 14 }, (_, i) => ({ date: new Date(now - (13 - i) * 86400000).toISOString().slice(0, 10), usd: [3.1, 4.2, 2.8, 5.6, 6.1, 1.2, 0.9, 4.8, 5.2, 6.9, 7.4, 5.1, 2.2, 3.6][i], agents: ['jcode', 'claude', 'codex'] })) };

const history = { freshness: 'LIVE', messages: [
  { role: 'user', content: 'Add Apple Pay to checkout. Keep it behind the `apple_pay` flag, use our existing Stripe PaymentIntents flow, and add an e2e test.' },
  { role: 'assistant', content: "Plan:\n1. Add the Payment Request button on the checkout page behind `apple_pay`\n2. Create the merchant-validation endpoint\n3. Reuse `createPaymentIntent` so refunds and webhooks keep working\n4. E2E test on Safari\n\nStarting with the button." },
  { role: 'tool', content: '$ rg "createPaymentIntent" src/\nsrc/checkout/payment.ts:42:export async function createPaymentIntent(cart: Cart)\nsrc/checkout/CheckoutPage.tsx:118:  const intent = await createPaymentIntent(cart)' },
  { role: 'assistant', content: "Found the existing flow. `CheckoutPage.tsx` already creates the intent, so the Apple Pay button can share it. Adding `ApplePayButton.tsx` and wiring the flag." },
  { role: 'tool', content: 'Edited src/checkout/ApplePayButton.tsx (+84)\nEdited src/checkout/CheckoutPage.tsx (+12 -2)\nEdited src/flags.ts (+1)' },
  { role: 'assistant', content: 'The button renders only when `apple_pay` is on and the browser supports it. Next: the merchant validation endpoint.' },
] };
const insights = {
  todos: { items: [
    { id: '1', content: 'Add Apple Pay button behind the apple_pay flag', status: 'completed', priority: 'high' },
    { id: '2', content: 'Merchant validation endpoint', status: 'in_progress', priority: 'high' },
    { id: '3', content: 'Reuse createPaymentIntent for the charge', status: 'pending', priority: 'high' },
    { id: '4', content: 'E2E test on Safari', status: 'pending', priority: 'medium' },
  ], plan: { userIntention: 'Apple Pay at checkout, flagged, tested', understanding: 'clear' }, completed: 1, total: 4, updatedAt: ago(2) },
  memory: { items: [], total: 0, byCategory: {} },
  sidePanel: { pages: [] },
  context: { model: 'claude-opus-5', provider: 'Claude', usedTokens: 184000, windowTokens: 1000000, windowSource: 'published', turns: 42, live: true },
};
const skills = { groups: [
  { folder: '/Users/alex/.jcode/skills', label: '~/.jcode/skills', source: 'user', total: 5, items: [
    { name: 'release-notes', description: 'Draft release notes from merged PRs and the Linear cycle' },
    { name: 'incident-review', description: 'Timeline, impact and follow-ups from logs and Slack' },
    { name: 'pr-review', description: 'Review a pull request for correctness, tests and risk' },
    { name: 'customer-reply', description: 'Draft a reply to a customer email in our voice' },
    { name: 'db-migration', description: 'Plan and dry-run a schema migration safely' },
  ] },
], pageSize: 20, total: 5 };

module.exports = { sessions, groups, tasks, counts, inboxItems, inboxFull, costs, history, insights, skills };
