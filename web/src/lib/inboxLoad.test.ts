import { afterEach, describe, expect, it, vi } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { loadInboxCounts, loadInboxItem, loadInboxItemOfTask, loadInboxPage, patchInboxPages, wholeInbox } from './inboxLoad';
import type { InboxItem, InboxPage } from './api';

// A server with no paging (an older Mac) answers only GET /inbox with every message. The page must work the same:
// the pieces are cut from that one list, with the same rules the server applies.

afterEach(() => vi.unstubAllGlobals());

const day = (n: number) => new Date(Date.UTC(2026, 9, 28 - n, 10, 0, 0)).toISOString();
const mk = (id: string, o: Partial<InboxItem> = {}): InboxItem => ({
  id, source: 'gmail', conn: 'gmail', title: id, summary: '', sender: 'P', priority: 'medium', status: 'pending', read: false, sourceTime: day(0), fullContent: 'From: P <p@x.in>\n\nbody', ...o,
});
const list: InboxItem[] = [
  mk('a1', { sourceTime: day(0), addressed: true }),
  mk('a2', { sourceTime: day(0), mentioned: true }),
  mk('a3', { sourceTime: day(1), kind: 'automated' }),
  mk('a4', { sourceTime: day(2), read: true, folder: 'Important' }),
  mk('d1', { status: 'done', sourceTime: day(3) }),
  mk('s1', { source: 'slack', conn: 'slack', channel: 'Direct message', title: 'chat' }),
  mk('b1', { conn: 'gmail~2', title: 'support thing' }),
];

function oldServer() {
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    calls.push(url.replace(/^.*\/api\/v1/, ''));
    const u = new URL(url, 'http://x');
    if (u.pathname.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, items: list, sources: [], hidden: { mentions: 0, other: 0 } }), { status: 200 });
    return new Response(JSON.stringify({ error: { message: 'not found' } }), { status: 404 });
  }));
  return calls;
}
const ids = (p: InboxPage) => p.items.map((i) => i.id);

describe('an older server with no paging', () => {
  it('cuts a page from the whole list: the view, the account, the tab and the order', async () => {
    oldServer();
    expect(ids(await loadInboxPage({ view: 'waiting' })).sort()).toEqual(['a1', 'a2', 'a3', 'a4', 'b1', 's1']);
    expect(ids(await loadInboxPage({ view: 'done' }))).toEqual(['d1']);
    expect(ids(await loadInboxPage({ view: 'waiting', conn: 'gmail~2' }))).toEqual(['b1']);
    expect(ids(await loadInboxPage({ view: 'waiting', source: 'slack' }))).toEqual(['s1']);
    expect(ids(await loadInboxPage({ view: 'waiting', tab: 'you' }))).toEqual(['a1']);
    expect(ids(await loadInboxPage({ view: 'waiting', tab: 'mentions' }))).toEqual(['a2']);
    expect(ids(await loadInboxPage({ view: 'waiting', folder: 'Important' }))).toEqual(['a4']);
    // Newest first.
    const p = await loadInboxPage({ view: 'waiting', conn: 'gmail' });
    expect(p.items.map((i) => i.sourceTime)).toEqual([...p.items.map((i) => i.sourceTime)].sort().reverse());
  });

  it('pages: a limit and offset, with the total of the whole view and the days', async () => {
    oldServer();
    const p1 = await loadInboxPage({ view: 'waiting', limit: 2, offset: 0 });
    const p2 = await loadInboxPage({ view: 'waiting', limit: 2, offset: 2 });
    expect(p1.items).toHaveLength(2);
    expect(p2.items).toHaveLength(2);
    expect(p1.total).toBe(6);
    expect(p1.items.map((i) => i.id)).not.toEqual(p2.items.map((i) => i.id));
    expect(p1.days.reduce((n, d) => n + d.count, 0)).toBe(6);
    expect(p1.tabs.all).toBe(6);
    expect(p1.tabs.you).toBe(1);
  });

  it('searches the whole view', async () => {
    oldServer();
    expect(ids(await loadInboxPage({ view: 'waiting', q: 'support' }))).toEqual(['b1']);
  });

  it('counts per view, account and folder', async () => {
    oldServer();
    const c = await loadInboxCounts();
    expect(c.views.waiting.total).toBe(6);
    expect(c.views.waiting.unread).toBe(5);
    expect(c.views.done.total).toBe(1);
    expect(c.views.waiting.conns['gmail~2'].total).toBe(1);
    expect(c.views.waiting.conns.gmail.folders.Important.total).toBe(1);
    expect(c.views.waiting.conns.gmail.folders.Inbox.total).toBe(3);
    expect(c.views.waiting.conns.slack.folders['Direct messages'].total).toBe(1);
  });

  it('finds one message by id and by the task it made', async () => {
    oldServer();
    expect((await loadInboxItem('b1'))?.id).toBe('b1');
    expect(await loadInboxItem('nope')).toBeNull();
    expect(await loadInboxItemOfTask('none')).toBeNull();
  });

  it('reads the whole list once for pieces that ask together', async () => {
    const calls = oldServer();
    await Promise.all([loadInboxPage({ view: 'waiting' }), loadInboxCounts(), wholeInbox()]);
    expect(calls.filter((c) => c === '/inbox')).toHaveLength(1);
  });
});

describe('a server that pages answers for itself', () => {
  it('uses the page answer and never reads the whole list', async () => {
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      calls.push(url.replace(/^.*\/api\/v1/, ''));
      return new Response(JSON.stringify({ available: true, items: [mk('x1')], total: 500, offset: 0, limit: 100, days: [], tabs: { all: 500, you: 0, mentions: 0, other: 500, kinds: {} } }), { status: 200 });
    }));
    const p = await loadInboxPage({ view: 'waiting' });
    expect(p.total).toBe(500);
    expect(calls.some((c) => c === '/inbox')).toBe(false);
  });
});

describe('changing a message in the pages that are loaded', () => {
  const page = (items: InboxItem[], total: number): InboxPage => ({ available: true, items, total, offset: 0, limit: 100, days: [], tabs: { all: total, you: 0, mentions: 0, other: 0, kinds: {} } });
  const seed = () => {
    const qc = new QueryClient();
    qc.setQueryData(['inbox', 'page', { view: 'waiting' }], page([mk('a1'), mk('a2')], 230));
    qc.setQueryData(['inbox', 'page', { view: 'done' }], page([mk('d1', { status: 'done' })], 40));
    return qc;
  };
  const get = (qc: QueryClient, view: string) => qc.getQueryData<InboxPage>(['inbox', 'page', { view }])!;

  it('marking one done takes it out of Waiting and lowers the total by one', () => {
    const qc = seed();
    patchInboxPages(qc, (i) => (i.id === 'a1' ? { ...i, status: 'done' } : i));
    expect(get(qc, 'waiting').items.map((i) => i.id)).toEqual(['a2']);
    expect(get(qc, 'waiting').total).toBe(229);
  });

  it('a change that keeps it in the view just edits the row', () => {
    const qc = seed();
    patchInboxPages(qc, (i) => (i.id === 'a2' ? { ...i, read: true } : i));
    expect(get(qc, 'waiting').items.map((i) => [i.id, i.read])).toEqual([['a1', false], ['a2', true]]);
    expect(get(qc, 'waiting').total).toBe(230);
  });

  it('a page that does not hold the message is left alone', () => {
    const qc = seed();
    const before = get(qc, 'done');
    patchInboxPages(qc, (i) => (i.id === 'a1' ? { ...i, status: 'done' } : i));
    expect(get(qc, 'done')).toBe(before);
  });
});
