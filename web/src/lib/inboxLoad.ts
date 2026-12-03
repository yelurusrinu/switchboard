import type { QueryClient } from '@tanstack/react-query';
import { api, type InboxCounts, type InboxItem, type InboxPage, type InboxPageQuery, type InboxState } from './api';
import { inView, folderOf, splitCounts } from './inboxRules';
import { matchQuery } from './inboxQuery';
import { buildDigest } from './digest';
import type { InboxFilter } from '../components/Inbox';

/**
 * Reading the Inbox in pieces (the server's /inbox/page, /counts, /state, /brief, /items/{id}), each with a way
 * back to the whole list (GET /inbox) for a server that has no such route (an older Mac, the Android app
 * talking to one) or answers something else. The whole-list route is still there and is read only then.
 *
 * Every answer is the same shape either way, so the page does not know which one it got.
 */

/**
 * The whole list, for the fallbacks: one read is shared by every piece that asks while it is still in flight (a
 * page, the counts and the state all load together), so an older server is not read three times over. Nothing
 * is kept once it has answered: the next ask reads again.
 */
let wholeInFlight: Promise<InboxState> | null = null;
export function wholeInbox(): Promise<InboxState> {
  if (wholeInFlight) return wholeInFlight;
  const p = api.inbox();
  wholeInFlight = p;
  const clear = () => {
    if (wholeInFlight === p) wholeInFlight = null;
  };
  p.then(clear, clear);
  return p;
}

const isPage = (r: unknown): r is InboxPage => !!r && typeof r === 'object' && Array.isArray((r as InboxPage).items) && typeof (r as InboxPage).total === 'number';

const dayKey = (iso: string) => {
  const d = new Date(iso);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};

/** One page of a view; from the whole list when the server cannot page. */
export async function loadInboxPage(q: InboxPageQuery): Promise<InboxPage> {
  try {
    const r = await api.inboxPage(q);
    if (isPage(r)) return r;
  } catch {
    /* an older server: the whole list below */
  }
  const whole = await wholeInbox();
  const now = Date.now();
  const search = (q.q ?? '').trim();
  const base = (whole.items ?? []).filter(
    (i) =>
      inView(i, q.view as InboxFilter['view']) &&
      (!q.source || i.source === q.source) &&
      (!q.conn || (i.conn ?? i.source) === q.conn) &&
      (!q.folder || folderOf(i) === q.folder) &&
      (!search || matchQuery(search, i, now)),
  );
  const tabs = splitCounts(base);
  const list = base.filter((i) =>
    q.tab === 'you' ? !!i.addressed : q.tab === 'foryou' ? !!i.addressed || !!i.mentioned : q.tab === 'mentions' ? !!i.mentioned && !i.addressed : q.tab === 'other' ? !i.mentioned && !i.addressed && (!q.kind || (i.kind ?? 'other') === q.kind) : true,
  );
  if (q.view === 'awaiting') list.sort((a, b) => (a.awaitingSince ?? '').localeCompare(b.awaitingSince ?? ''));
  const days: { day: string; count: number }[] = [];
  for (const i of list) {
    const k = dayKey(i.sourceTime);
    const last = days[days.length - 1];
    if (last?.day === k) last.count++;
    else days.push({ day: k, count: 1 });
  }
  const offset = Math.max(0, q.offset ?? 0);
  const limit = q.limit ?? 100;
  return { available: whole.available, items: list.slice(offset, offset + limit), total: list.length, offset, limit, days, tabs, hidden: whole.hidden };
}

/** What the left bar counts. */
export async function loadInboxCounts(): Promise<InboxCounts> {
  try {
    const r = await api.inboxCounts();
    if (r && typeof r === 'object' && r.views && typeof r.views === 'object') return r;
  } catch {
    /* an older server */
  }
  const whole = await wholeInbox();
  const views: InboxCounts['views'] = {};
  for (const v of ['waiting', 'snoozed', 'done', 'awaiting', 'saved', 'drafts', 'meetings'] as const) {
    const vc: InboxCounts['views'][string] = (views[v] = { total: 0, unread: 0, conns: {} });
    for (const i of whole.items ?? []) {
      if (!inView(i, v)) continue;
      vc.total++;
      if (!i.read) vc.unread++;
      const conn = (vc.conns[i.conn ?? i.source] ??= { total: 0, unread: 0, folders: {} });
      conn.total++;
      if (!i.read) conn.unread++;
      const f = (conn.folders[folderOf(i)] ??= { total: 0, unread: 0 });
      f.total++;
      if (!i.read) f.unread++;
    }
  }
  return { available: whole.available, views, hidden: whole.hidden };
}

/** The accounts and their state, with no messages. */
export async function loadInboxState(): Promise<Omit<InboxState, 'items'>> {
  try {
    const r = await api.inboxStateOnly();
    if (r && typeof r === 'object' && Array.isArray(r.sources)) return r;
  } catch {
    /* an older server */
  }
  const { items: _items, ...rest } = await wholeInbox();
  return rest;
}

/** One message, as the list shows it. */
export async function loadInboxItem(id: string): Promise<InboxItem | null> {
  try {
    const r = await api.inboxItem(id);
    if (r && typeof r === 'object' && (r as InboxItem).id === id) return r;
  } catch {
    /* an older server, or no such message */
  }
  return ((await wholeInbox().catch(() => null))?.items ?? []).find((i) => i.id === id) ?? null;
}

/** The message a task came from. */
export async function loadInboxItemOfTask(taskId: string): Promise<InboxItem | null> {
  try {
    const r = await api.inboxItemOfTask(taskId);
    if (r && typeof r === 'object' && typeof (r as InboxItem).id === 'string') return r;
  } catch {
    /* none, or an older server */
  }
  return ((await wholeInbox().catch(() => null))?.items ?? []).find((i) => i.taskId === taskId || `inbox:${i.id}` === taskId) ?? null;
}

/** The morning brief's lists. */
export async function loadInboxBrief(): Promise<{ overnight: InboxItem[]; urgent: InboxItem[]; waitingOnOthers: InboxItem[] }> {
  try {
    const r = await api.inboxBrief();
    if (r && Array.isArray(r.overnight)) return r;
  } catch {
    /* an older server */
  }
  const { overnight, urgent, waitingOnOthers } = buildDigest((await wholeInbox()).items ?? [], []);
  return { overnight, urgent, waitingOnOthers };
}

/**
 * Change a message in every page already loaded, at once (done, snoozed, read, starred...), so the list answers
 * before the server does. A message that no longer belongs in a page's view leaves it, and that view's total
 * drops by one; the next refresh (the caller invalidates) puts the exact figures back.
 */
export function patchInboxPages(qc: QueryClient, change: (i: InboxItem) => InboxItem) {
  for (const [key, page] of qc.getQueriesData<InboxPage>({ queryKey: ['inbox', 'page'] })) {
    if (!page || !Array.isArray(page.items)) continue;
    const view = (key[2] as InboxPageQuery | undefined)?.view as InboxFilter['view'] | undefined;
    let removed = 0;
    const items: InboxItem[] = [];
    for (const i of page.items) {
      const next = change(i);
      if (view && next !== i && !inView(next, view)) removed++;
      else items.push(next);
    }
    if (items.length !== page.items.length || items.some((x, n) => x !== page.items[n])) {
      qc.setQueryData<InboxPage>(key, { ...page, items, total: Math.max(0, page.total - removed) });
    }
  }
}
