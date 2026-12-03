import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { setInboxSimple } from '../lib/inboxSimple';
import type { InboxItem } from '../lib/api';

/**
 * The simple list: two tabs (For you, Other), one ... menu for the quiet tools, and "Always show this sender in For you" for
 * what landed in Other. Show everything brings the four tabs and the separate buttons back.
 */
const now = new Date().toISOString();
const base = { source: 'gmail', priority: 'medium', status: 'pending', read: true, sourceTime: now } as const;
const toMe = { ...base, id: 'gmail-thread-1', title: 'Contract', summary: 'sign?', sender: 'Jane', mentioned: true, kind: 'client', fullContent: '--- d ---\nFrom: Jane <jane@acme.com>\nTo: me@x.com\n\nsign?' } as InboxItem;
const hello = { ...base, id: 'gmail-thread-2', title: 'Hi Me', summary: 'hello', sender: 'Raj', addressed: true, mentioned: true, kind: 'client', fullContent: '--- d ---\nFrom: Raj <raj@acme.com>\nTo: me@x.com\n\nHi Me,' } as InboxItem;
const copied = { ...base, id: 'gmail-thread-3', title: 'FYI update', summary: 'fyi', sender: 'Priya', kind: 'client', fullContent: '--- d ---\nFrom: Priya <priya@client.com>\nTo: team@x.com\n\nfyi' } as InboxItem;
const bot = { ...base, id: 'gmail-thread-4', title: 'Alert', summary: 'alert', sender: 'Bot', kind: 'automated', fullContent: '--- d ---\nFrom: Bot <noreply@x.com>\nTo: team@x.com\n\nalert' } as InboxItem;

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
  setInboxSimple(true);
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

function mount(items: InboxItem[], failedSync = false) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
    const ok = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
    if (url.endsWith('/inbox')) {
      return ok({ available: true, durable: true, items, sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com', ...(failedSync ? { status: 'error', error: 'token expired' } : {}) }] });
    }
    if (url.includes('/always-for-you')) return ok({ sender: 'priya@client.com', on: JSON.parse(init?.body as string).on, senders: [] });
    return ok({ sent: true, recorded: true });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  return calls;
}
// The two tabs of the list (the layout switch beside them is a tablist of its own, with its own tabs).
const tabNames = () => within(screen.getByRole('tablist', { name: 'Split' })).getAllByRole('tab').filter((t) => !t.closest('[data-testid=layout-switch]')).map((t) => t.textContent ?? '');

describe('the simple list header', () => {
  it('has two tabs, For you and Other, with their counts', async () => {
    mount([toMe, hello, copied, bot]);
    await screen.findAllByTestId('inbox-row');
    expect(tabNames()).toEqual(['For you2', 'Other2']);
    expect(screen.getByTestId('split-foryou').getAttribute('aria-selected')).toBe('true');
  });

  it('For you lists what is for you, Other the rest, and nothing is lost between them', async () => {
    mount([toMe, hello, copied, bot]);
    await waitFor(() => expect(screen.getAllByTestId('inbox-row')).toHaveLength(2));
    expect(screen.getAllByTestId('inbox-row').map((r) => r.textContent).join('|')).toMatch(/Contract.*Hi Me|Hi Me.*Contract/);
    fireEvent.click(screen.getByTestId('split-other'));
    // The old rows stay up until the new ones arrive, so wait for the content, not the count.
    await waitFor(() => expect(screen.getAllByTestId('inbox-row').map((r) => r.textContent).join('|')).toMatch(/FYI/));
    expect(screen.getAllByTestId('inbox-row')).toHaveLength(2);
    expect(screen.getAllByTestId('inbox-row').map((r) => r.textContent).join('|')).not.toMatch(/Contract|Hi Me/);
  });

  it('a tab kept from the full layout (You) shows as For you, and Show everything brings it back', async () => {
    localStorage.setItem('inbox.split', JSON.stringify({ tab: 'you' }));
    mount([toMe, hello, copied]);
    await screen.findAllByTestId('inbox-row');
    expect(screen.getByTestId('split-foryou').getAttribute('aria-selected')).toBe('true');
    cleanup();
    setInboxSimple(false);
    mount([toMe, hello, copied]);
    await screen.findAllByTestId('inbox-row');
    expect(tabNames().map((n) => n.replace(/\d+$/, ''))).toEqual(['All', 'You', 'Mentions', 'Other']);
  });

  it('has undo and redo in the header, not in the menu, and sync and focus under the vertical-dots menu', async () => {
    mount([toMe, copied]);
    await screen.findAllByTestId('inbox-row');
    const header = screen.getByLabelText('Messages').querySelector('header')!;
    expect(within(header).getByTestId('undo-redo')).toBeTruthy();
    expect(screen.queryByTestId('inbox-sync')).toBeNull();
    expect(screen.queryByTestId('focus-options')).toBeNull();
    const more = screen.getByTestId('list-more');
    expect(more.querySelector('[data-testid=vdots]')).toBeTruthy();
    fireEvent.click(more);
    const menu = await screen.findByTestId('list-more-menu');
    for (const id of ['more-sync', 'more-focus-1']) expect(within(menu).getByTestId(id), id).toBeTruthy();
    for (const id of ['more-undo', 'more-redo', 'more-layout-list']) expect(within(menu).queryByTestId(id), id).toBeNull();
  });

  it('shows no message count beside the title', async () => {
    mount([toMe, hello, copied]);
    await screen.findAllByTestId('inbox-row');
    expect(screen.queryByTestId('list-count')).toBeNull();
    expect(screen.getByLabelText('Messages').querySelector('h1')!.textContent).toBe('Waiting on you');
  });

  it('has List, Grouped and Map in the row of the tabs, called Grouped (not Grouped by client)', async () => {
    mount([toMe, copied]);
    await screen.findAllByTestId('inbox-row');
    const row = screen.getByRole('tablist', { name: 'Split' });
    const sw = within(row).getByTestId('layout-switch');
    expect(within(sw).getAllByRole('tab').map((t) => t.getAttribute('aria-label'))).toEqual(['List', 'Grouped', 'Map']);
    // Each is an icon and its word.
    expect(within(sw).getAllByRole('tab').map((t) => t.textContent)).toEqual(['List', 'Grouped', 'Map']);
    for (const t of within(sw).getAllByRole('tab')) expect(t.querySelector('svg')).not.toBeNull();
    expect(screen.getByTestId('layout-grouped').getAttribute('title')).toBe('Grouped: by client, project and issue (m)');
    expect(screen.queryByText('Grouped by client')).toBeNull();
    // Not repeated in the header.
    expect(screen.getByLabelText('Messages').querySelector('header [data-testid=layout-switch]')).toBeNull();
  });

  it('falls back to icons alone when the words do not fit the row, and keeps their names', async () => {
    const real = globalThis.ResizeObserver;
    let notify: () => void = () => {};
    globalThis.ResizeObserver = class { constructor(cb: () => void) { notify = cb; } observe() {} unobserve() {} disconnect() {} } as unknown as typeof ResizeObserver;
    // jsdom lays nothing out, so say what the browser would: the tab row is `rowWidth` wide, and with the words on its content
    // is 460 wide (so it overflows a narrow row), with the icons alone only 300.
    let rowWidth = 340;
    const isRow = (el: HTMLElement) => el.hasAttribute('data-layout-row') && !!el.querySelector('[data-testid=layout-switch]');
    const words = () => document.querySelector('[data-testid=layout-switch]')?.getAttribute('data-words') === 'true';
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const w = isRow(this) ? rowWidth : 0;
      return { width: w, height: 0, top: 0, left: 0, right: w, bottom: 0, x: 0, y: 0, toJSON: () => ({}) } as DOMRect;
    });
    const sw = vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockImplementation(function (this: HTMLElement) { return isRow(this) ? (words() ? 460 : 300) : 0; });
    const cw = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) { return isRow(this) ? rowWidth : 0; });
    try {
      mount([toMe, copied]);
      await screen.findAllByTestId('inbox-row');
      act(() => notify());
      const sw0 = screen.getByTestId('layout-switch');
      await waitFor(() => expect(sw0.getAttribute('data-words')).toBe('false'));
      expect(within(sw0).getAllByRole('tab').map((t) => t.textContent)).toEqual(['', '', '']);
      expect(within(sw0).getAllByRole('tab').map((t) => t.getAttribute('aria-label'))).toEqual(['List', 'Grouped', 'Map']);
      // Room again (the list dragged wider): the words come back, and stay.
      rowWidth = 520;
      act(() => notify());
      await waitFor(() => expect(sw0.getAttribute('data-words')).toBe('true'));
      expect(within(sw0).getAllByRole('tab').map((t) => t.textContent)).toEqual(['List', 'Grouped', 'Map']);
    } finally {
      rect.mockRestore();
      sw.mockRestore();
      cw.mockRestore();
      globalThis.ResizeObserver = real;
    }
  });

  it('also falls back when the content grows later (the counts arrive) without the row changing width', async () => {
    const real = globalThis.ResizeObserver;
    globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} } as unknown as typeof ResizeObserver;
    let content = 300;
    const isRow = (el: HTMLElement) => el.hasAttribute('data-layout-row') && !!el.querySelector('[data-testid=layout-switch]');
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const w = isRow(this) ? 400 : 0;
      return { width: w, height: 0, top: 0, left: 0, right: w, bottom: 0, x: 0, y: 0, toJSON: () => ({}) } as DOMRect;
    });
    const sw = vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockImplementation(function (this: HTMLElement) { return isRow(this) ? content : 0; });
    const cw = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) { return isRow(this) ? 400 : 0; });
    try {
      mount([toMe, copied]);
      await screen.findAllByTestId('inbox-row');
      expect(screen.getByTestId('layout-switch').getAttribute('data-words')).toBe('true');
      // The page changes (a different count in a tab), the row stays 400 wide, and now the words no longer fit.
      content = 470;
      fireEvent.click(screen.getByTestId('split-other'));
      await waitFor(() => expect(screen.getByTestId('layout-switch').getAttribute('data-words')).toBe('false'));
    } finally {
      rect.mockRestore();
      sw.mockRestore();
      cw.mockRestore();
      globalThis.ResizeObserver = real;
    }
  });

  it('choosing Grouped in the tab row changes the layout', async () => {
    mount([toMe, copied]);
    await screen.findAllByTestId('inbox-row');
    fireEvent.click(screen.getByTestId('layout-grouped'));
    expect(screen.getByTestId('layout-grouped').getAttribute('aria-selected')).toBe('true');
    expect(localStorage.getItem('inbox.layout')).toBe('grouped');
  });

  it('Sync now in the menu syncs', async () => {
    const calls = mount([toMe]);
    await screen.findAllByTestId('inbox-row');
    fireEvent.click(screen.getByTestId('list-more'));
    fireEvent.click(await screen.findByTestId('more-sync'));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/inbox/sync'))).toBe(true));
  });

  it('a sync that failed still shows on the menu button, so hiding Sync does not hide a problem', async () => {
    mount([toMe], true);
    await screen.findAllByTestId('inbox-row');
    const btn = screen.getByTestId('list-more');
    await waitFor(() => expect(btn.getAttribute('aria-label')).toBe('More: sync failed'));
    expect(btn.getAttribute('title')).toContain('token expired');
  });

  it('Show everything keeps the separate buttons, the count and the layout switch in the header', async () => {
    setInboxSimple(false);
    mount([toMe, copied]);
    await screen.findAllByTestId('inbox-row');
    expect(screen.getByTestId('undo-redo')).toBeTruthy();
    expect(screen.getByTestId('inbox-sync')).toBeTruthy();
    expect(screen.getByTestId('list-count')).toBeTruthy();
    expect(screen.getByLabelText('Messages').querySelector('header [data-testid=layout-switch]')).toBeTruthy();
    expect(screen.queryByTestId('list-more')).toBeNull();
  });
});

describe('an empty For you', () => {
  it('says where the rest is and goes to Other, so it never looks like nothing is waiting', async () => {
    mount([copied, bot]);
    const note = await screen.findByTestId('empty-foryou');
    expect(note.textContent).toContain('Nothing for you right now');
    expect(note.textContent).toContain('2 messages are in Other');
    fireEvent.click(screen.getByTestId('empty-foryou-other'));
    await waitFor(() => expect(screen.getAllByTestId('inbox-row')).toHaveLength(2));
    expect(screen.getByTestId('split-other').getAttribute('aria-selected')).toBe('true');
  });

  it('says plain "Nothing is waiting on you" when Other is empty too', async () => {
    mount([]);
    expect(await screen.findByTestId('empty-waiting')).toBeTruthy();
    expect(screen.queryByTestId('empty-foryou')).toBeNull();
  });
});

describe('always show a sender in For you', () => {
  async function openCopied() {
    fireEvent.click(await screen.findByTestId('split-other'));
    const row = await waitFor(() => {
      const r = screen.getAllByTestId('inbox-row').find((x) => x.textContent?.includes('FYI'));
      if (!r) throw new Error('Other has not loaded');
      return r;
    });
    fireEvent.click(row);
    fireEvent.click(await screen.findByTestId('act-more'));
    return screen.findByTestId('reader-more');
  }

  it('is offered on mail in Other and posts the choice', async () => {
    const calls = mount([toMe, copied]);
    const menu = await openCopied();
    const row = within(menu).getByTestId('more-always');
    expect(row.textContent).toContain('Always show Priya in For you');
    fireEvent.click(row);
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/items/gmail-thread-3/always-for-you') && c.body === '{"on":true}')).toBe(true));
  });

  it('is not offered on mail that is already for you', async () => {
    mount([toMe, copied]);
    fireEvent.click((await screen.findAllByTestId('inbox-row'))[0]);
    fireEvent.click(await screen.findByTestId('act-more'));
    expect(within(await screen.findByTestId('reader-more')).queryByTestId('more-always')).toBeNull();
  });

  it('offers to stop for a sender that is pinned, and posts that', async () => {
    const calls = mount([toMe, { ...copied, mentioned: true, alwaysForYou: true } as InboxItem]);
    fireEvent.click((await screen.findAllByTestId('inbox-row')).find((r) => r.textContent?.includes('FYI update'))!);
    fireEvent.click(await screen.findByTestId('act-more'));
    const row = within(await screen.findByTestId('reader-more')).getByTestId('more-always');
    expect(row.textContent).toContain('Stop always showing Priya');
    fireEvent.click(row);
    await waitFor(() => expect(calls.some((c) => c.url.includes('/always-for-you') && c.body === '{"on":false}')).toBe(true));
  });
});
