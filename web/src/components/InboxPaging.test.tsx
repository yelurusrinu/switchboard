/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage, rangeText } from './Inbox';
import type { InboxFilter } from './Inbox';
import type { InboxItem } from '../lib/api';
import { INBOX_PAGE_SIZE } from '../lib/useInboxPage';
import { setInboxSimple } from '../lib/inboxSimple';

// The Inbox is read a page at a time from the server: the newest 100, then the next 100, with the total of the
// whole view in the header ("1-100 / 230"). Select all picks the page that is loaded. A search is asked of the
// server, so it reaches every message and not only the ones loaded. The mock below is a server that pages.

const N = 230;
// The server names a day by the person's own calendar, so the stand-in does too (UTC is a different day for hours around midnight here).
const localDay = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };
// Seconds apart, not minutes: 230 minutes back is yesterday for the first four hours after midnight, and the test is about one day.
const at = (n: number) => new Date(Date.now() - n * 1000).toISOString();
const mk = (n: number, o: Partial<InboxItem> = {}): InboxItem => ({
  id: `gmail-${n}`, source: 'gmail', title: `Subject ${String(n).padStart(3, '0')}`, summary: 's', sender: 'Priya', priority: 'medium', status: 'pending', read: true, sourceTime: at(n),
  fullContent: `From: Priya <p@x.in>\n\nBody ${n}`, ...o,
});
const all = Array.from({ length: N }, (_, i) => mk(i + 1)); // Subject 001 is the newest

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
beforeEach(() => {
  localStorage.clear();
  setInboxSimple(false); // these cover the full layout; the simple one has its own tests (InboxSimple*.test.tsx)
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
});

type Ask = { view?: string; source?: string; q?: string; offset: number; limit: number; tab?: string };

function mount(filter: InboxFilter = { view: 'waiting' }, list: InboxItem[] = all) {
  const asked: Ask[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    const u = new URL(url, 'http://x');
    if (u.pathname.endsWith('/inbox/page')) {
      const p = u.searchParams;
      const q = p.get('q');
      const a: Ask = { view: p.get('view') ?? undefined, source: p.get('source') ?? undefined, q: q ?? undefined, offset: Number(p.get('offset') ?? 0), limit: Number(p.get('limit') ?? 100), tab: p.get('tab') ?? undefined };
      asked.push(a);
      const matching = list.filter((i) => (!a.source || i.source === a.source) && (!q || i.title.toLowerCase().includes(q.toLowerCase())));
      return ok({ available: true, items: matching.slice(a.offset, a.offset + a.limit), total: matching.length, offset: a.offset, limit: a.limit, days: [{ day: localDay(), count: matching.length }], tabs: { all: matching.length, you: 0, mentions: 0, other: matching.length, kinds: { other: matching.length } } });
    }
    if (u.pathname.endsWith('/inbox/counts')) return ok({ available: true, views: { waiting: { total: list.length, unread: 0, conns: { gmail: { total: list.length, unread: 0, folders: { Inbox: { total: list.length, unread: 0 } } } } } } });
    if (u.pathname.endsWith('/inbox/state')) return ok({ available: true, durable: true, sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' }] });
    if (u.pathname.endsWith('/inbox/spaces')) return ok({ spaces: [], days: 30 });
    if (u.pathname.match(/\/inbox\/actions$/)) return ok({ actions: [], suggestions: [], matching: [] });
    return ok({});
  }));
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const ui = (f: InboxFilter) => <QueryClientProvider client={qc}><InboxPage filter={f} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>;
  const r = render(ui(filter));
  return { asked, rerender: (f: InboxFilter) => r.rerender(ui(f)) };
}
const rows = () => screen.getAllByTestId('inbox-row');
const titles = () => rows().map((r) => /Subject \d{3}/.exec(r.textContent ?? '')?.[0]);
const press = (key: string) => act(() => { fireEvent.keyDown(window, { key }); });

describe('rangeText', () => {
  it('says which of how many are showing', () => {
    expect(rangeText(0, 100, 230)).toBe('1-100 / 230');
    expect(rangeText(1, 100, 230)).toBe('101-200 / 230');
    expect(rangeText(2, 30, 230)).toBe('201-230 / 230');
  });
  it('is just the count when everything fits on one page, and 0 when empty', () => {
    expect(rangeText(0, 30, 30)).toBe('30');
    expect(rangeText(0, 0, 0)).toBe('0');
  });
});

describe('the Inbox a page at a time', () => {
  it('asks the server for the newest page only, and shows the range of the whole', async () => {
    const m = mount();
    await screen.findAllByTestId('inbox-row');
    expect(rows()).toHaveLength(INBOX_PAGE_SIZE);
    expect(titles()[0]).toBe('Subject 001');
    expect(titles()[INBOX_PAGE_SIZE - 1]).toBe('Subject 100');
    expect(screen.getByTestId('list-count').textContent).toBe(`1-100 / ${N}`);
    expect(m.asked[0]).toMatchObject({ view: 'waiting', offset: 0, limit: INBOX_PAGE_SIZE });
    // No request ever asked for more than a page.
    expect(m.asked.every((a) => a.limit <= INBOX_PAGE_SIZE)).toBe(true);
  });

  it('Older shows the next 100 and the range moves; Newer goes back', async () => {
    const m = mount();
    await screen.findAllByTestId('inbox-row');
    fireEvent.click(screen.getByTestId('page-next'));
    await waitFor(() => expect(titles()[0]).toBe('Subject 101'));
    expect(rows()).toHaveLength(INBOX_PAGE_SIZE);
    expect(screen.getByTestId('list-count').textContent).toBe(`101-200 / ${N}`);
    expect(m.asked.some((a) => a.offset === 100)).toBe(true);
    fireEvent.click(screen.getByTestId('page-next'));
    await waitFor(() => expect(titles()[0]).toBe('Subject 201'));
    expect(rows()).toHaveLength(N - 200);
    expect(screen.getByTestId('list-count').textContent).toBe(`201-${N} / ${N}`);
    expect((screen.getByTestId('page-next') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByTestId('page-prev'));
    await waitFor(() => expect(titles()[0]).toBe('Subject 101'));
  });

  it('a list that fits on one page has no pager and shows a plain count', async () => {
    mount({ view: 'waiting' }, all.slice(0, 30));
    await screen.findAllByTestId('inbox-row');
    expect(rows()).toHaveLength(30);
    expect(screen.queryByTestId('page-bar')).toBeNull();
    expect(screen.getByTestId('list-count').textContent).toBe('30');
  });

  it('select all picks the rows loaded (this page), and says how many', async () => {
    mount();
    await screen.findAllByTestId('inbox-row');
    // No row of its own for this any more: ⌘A starts it.
    expect(screen.queryByRole('checkbox', { name: /Select these/ })).toBeNull();
    fireEvent.keyDown(window, { key: 'a', metaKey: true });
    await waitFor(() => expect(screen.getByRole('checkbox', { name: 'Clear selection' })).toBeTruthy());
    expect(rows().every((r) => r.getAttribute('data-picked') === 'true')).toBe(true);
    expect(screen.getByTestId('bulk-bar').textContent).toContain(`${INBOX_PAGE_SIZE} selected`);
    // Not the whole view of 230.
    expect(screen.getByTestId('bulk-bar').textContent).not.toContain(`${N} selected`);
  });

  it('a search is asked of the server, so it reaches messages that are not loaded', async () => {
    const m = mount();
    await screen.findAllByTestId('inbox-row');
    // Subject 215 is on the third page: not loaded.
    expect(titles()).not.toContain('Subject 215');
    fireEvent.change(screen.getByLabelText('Search the inbox'), { target: { value: 'Subject 215' } });
    await waitFor(() => expect(titles()).toEqual(['Subject 215']));
    expect(m.asked.some((a) => a.q === 'Subject 215')).toBe(true);
  });

  it('a new view or filter starts again at the first page', async () => {
    const m = mount();
    await screen.findAllByTestId('inbox-row');
    fireEvent.click(screen.getByTestId('page-next'));
    await waitFor(() => expect(titles()[0]).toBe('Subject 101'));
    m.rerender({ view: 'waiting', source: 'gmail' });
    await waitFor(() => expect(titles()[0]).toBe('Subject 001'));
    expect(screen.getByTestId('list-count').textContent).toBe(`1-100 / ${N}`);
  });

  it('the grouped list is paged the same way', async () => {
    const spaced = all.map((i, n) => ({ ...i, space: { itemId: i.id, space: n % 2 ? 'HDFC' : 'Infra', issue: n % 4 < 2 ? 'BGV' : 'Billing' } }));
    mount({ view: 'waiting' }, spaced);
    await screen.findAllByTestId('inbox-row');
    fireEvent.click(screen.getByTestId('layout-grouped'));
    await screen.findAllByTestId('group');
    expect(rows()).toHaveLength(INBOX_PAGE_SIZE);
    expect(screen.getByTestId('list-count').textContent).toBe(`1-100 / ${N}`);
    fireEvent.click(screen.getByTestId('page-next'));
    await waitFor(() => expect(screen.getByTestId('list-count').textContent).toBe(`101-200 / ${N}`));
    expect(rows()).toHaveLength(INBOX_PAGE_SIZE);
  });

  it('a day heading says how many fall on that day across the whole view, not just this page', async () => {
    mount();
    await screen.findAllByTestId('inbox-row');
    const heading = screen.getByTestId('day-count');
    expect(heading.textContent).toBe(String(N));
    expect(within(heading.parentElement!).getByText('Today')).toBeTruthy();
  });

  it('j walks the rows on this page', async () => {
    mount();
    await screen.findAllByTestId('inbox-row');
    for (let i = 0; i < 3; i++) press('j');
    const open = rows().find((r) => r.getAttribute('aria-selected') === 'true');
    expect(open?.textContent).toContain('Subject 004');
  });
});
