import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useState } from 'react';
import { InboxPage, InboxRail, type InboxFilter } from './Inbox';
import { digestOff } from '../lib/digest';
import type { InboxItem, View } from '../lib/api';

// These cover the full left bar: Show everything. The simple bar is in InboxSimpleRail.test.tsx.
beforeEach(() => localStorage.setItem('dispatch.inbox-simple', 'off'));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); localStorage.clear(); sessionStorage.clear(); });

const now = new Date().toISOString();
const items = [{ id: 'slack-0', source: 'slack', conn: 'slack', title: 'Question', summary: 's', sender: 'P', priority: 'medium', status: 'pending', read: false, sourceTime: now, createdAt: now, updatedAt: now, fullContent: 'Question' }] as unknown as InboxItem[];
const view = (id: string, title: string, extra: Partial<View> = {}): View => ({ id, docId: 'doc-' + id, title, brief: 'b', sources: ['mail'], position: 1, schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1, refreshing: false, createdAt: now, ...extra });
const doc = (id: string, content: string) => ({ id, title: 'T', kind: 'markdown', content, version: 1, by: 'agent', shared: false, createdAt: now, updatedAt: now });

function Both() {
  const [filter, setFilter] = useState<InboxFilter>({ view: 'waiting' });
  return (
    <>
      <InboxRail filter={filter} onFilter={setFilter} />
      <InboxPage filter={filter} onFilter={setFilter} onOpenSession={() => {}} onStartSession={async () => ''} />
    </>
  );
}

function mount(views: View[]) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/views')) return ok({ views, sources: [] });
    if (url.includes('/docs/doc-')) { const id = url.split('/docs/')[1]; return ok(doc(id, `Text of ${id}`)); }
    if (url.includes('/tasks')) return ok({ items: [] });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Both /></QueryClientProvider>);
}

describe('Pinned views in the left bar and the centre of the Inbox', () => {
  it('lists your views under the brief, in order, and opening one shows it in the centre', async () => {
    mount([view('a', 'Pipeline', { position: 1 }), view('b', 'Job search', { position: 2 })]);
    const rows = await screen.findAllByTestId('rail-view');
    expect(rows.map((r) => r.textContent)).toEqual(['Pipeline', 'Job search']);
    // The brief is first, then the views, then the folders.
    const order = [...document.querySelectorAll('[data-testid="rail-brief"], [data-testid="rail-view"]')].map((e) => e.getAttribute('data-testid'));
    expect(order).toEqual(['rail-brief', 'rail-view', 'rail-view']);
    fireEvent.click(rows[1]);
    const page = await screen.findByTestId('view-page');
    expect(page.getAttribute('data-view')).toBe('b');
    expect(await screen.findByText('Text of doc-b')).toBeTruthy();
    // The brief gives way to it, and only that row is marked as the open one.
    expect(screen.queryByTestId('morning-digest')).toBeNull();
    expect(screen.getAllByTestId('rail-view')[1].className).toContain('bg-brand-500/10');
    expect(screen.getAllByTestId('rail-view')[0].className).not.toContain('bg-brand-500/10');
    expect(screen.getByTestId('rail-brief').className).not.toContain('bg-brand-500/10');
    // Another view replaces it.
    fireEvent.click(screen.getAllByTestId('rail-view')[0]);
    await waitFor(() => expect(screen.getByTestId('view-page').getAttribute('data-view')).toBe('a'));
    expect(await screen.findByText('Text of doc-a')).toBeTruthy();
  });

  it('choosing the brief, or Waiting on you, or a message, takes the view away', async () => {
    mount([view('a', 'Pipeline')]);
    fireEvent.click(await screen.findByTestId('rail-view'));
    await screen.findByTestId('view-page');
    fireEvent.click(screen.getByTestId('rail-brief'));
    await screen.findByTestId('morning-digest');
    expect(screen.queryByTestId('view-page')).toBeNull();
    fireEvent.click(screen.getByTestId('rail-view'));
    await screen.findByTestId('view-page');
    fireEvent.click(screen.getAllByRole('button', { name: /Waiting on you/ })[0]);
    await waitFor(() => expect(screen.queryByTestId('view-page')).toBeNull());
    expect(screen.queryByTestId('morning-digest')).toBeNull();
  });

  it('opening a message (a task\'s "Open in Inbox", a link, the pet) takes the view away', async () => {
    mount([view('a', 'Pipeline')]);
    fireEvent.click(await screen.findByTestId('rail-view'));
    await screen.findByTestId('view-page');
    // The same path a task's "Open in Inbox" uses: the filter names an item.
    cleanup();
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/views')) return ok({ views: [view('a', 'Pipeline')], sources: [] });
      if (url.includes('/docs/doc-')) return ok(doc('doc-a', 'Text of doc-a'));
      if (url.includes('/tasks')) return ok({ items: [] });
      if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] });
      return ok({});
    }));
    function Host() {
      const [filter, setFilter] = useState<InboxFilter>({ view: 'waiting' });
      return (
        <>
          <button data-testid="open-item" onClick={() => setFilter({ view: 'waiting', itemId: 'slack-0' })} />
          <InboxRail filter={filter} onFilter={setFilter} />
          <InboxPage filter={filter} onFilter={setFilter} onOpenSession={() => {}} onStartSession={async () => ''} />
        </>
      );
    }
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Host /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('rail-view'));
    await screen.findByTestId('view-page');
    fireEvent.click(screen.getByTestId('open-item'));
    await waitFor(() => expect(screen.queryByTestId('view-page')).toBeNull());
    expect(screen.queryByTestId('morning-digest')).toBeNull();
  });

  it('the brief and a view are never open together', async () => {
    mount([view('a', 'Pipeline')]);
    await screen.findByTestId('morning-digest');
    fireEvent.click(await screen.findByTestId('rail-view'));
    await screen.findByTestId('view-page');
    expect(screen.queryByTestId('morning-digest')).toBeNull();
    // And the brief row is not shown as the open one while a view is.
    expect(screen.getByTestId('rail-brief').className).not.toContain('bg-brand-500/10');
    fireEvent.click(screen.getByTestId('rail-brief'));
    await screen.findByTestId('morning-digest');
    expect(screen.queryByTestId('view-page')).toBeNull();
    expect(screen.getByTestId('rail-brief').className).toContain('bg-brand-500/10');
    expect(screen.getByTestId('rail-view').className).not.toContain('bg-brand-500/10');
  });

  it('a message linked from a view opens in a drawer first, and in the reader only from "Open in Inbox", even one that is not on the loaded page', async () => {
    const far = { ...items[0], id: 'gmail-thread-far', title: 'A message far down the list', fullContent: 'far body' };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/views')) return ok({ views: [view('a', 'Pipeline')], sources: [] });
      if (url.includes('/docs/doc-')) return ok(doc('doc-a', '- [The far one](dispatch:item/gmail-thread-far) waited'));
      if (url.includes('/inbox/items/gmail-thread-far')) return ok(far);
      if (url.includes('/tasks')) return ok({ items: [] });
      if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] });
      return ok({});
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Both /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('rail-view'));
    fireEvent.click(await screen.findByText('The far one'));
    // First: the message beside the page. The view is still open behind it and the reader has not taken over.
    const peek = await screen.findByTestId('item-peek');
    expect(screen.getByTestId('view-page')).toBeTruthy();
    expect((await within(peek).findAllByText('A message far down the list')).length).toBeGreaterThan(0);
    // Then, on purpose: the Inbox.
    fireEvent.click(within(peek).getByTestId('task-open-in-inbox'));
    await waitFor(() => expect(screen.queryByTestId('view-page')).toBeNull());
    expect((await screen.findAllByText('A message far down the list')).length).toBeGreaterThan(0);
    expect(screen.queryByTestId('item-peek')).toBeNull();
  });

  it('a view that is refreshing shows a spinner, and one whose last refresh failed shows a dot', async () => {
    mount([view('a', 'Busy', { refreshing: true }), view('b', 'Broken', { lastStatus: 'failed' }), view('c', 'Fine', { lastStatus: 'ok' })]);
    const rows = await screen.findAllByTestId('rail-view');
    expect(rows[0].querySelector('[role="status"], svg.animate-spin, [aria-label]')).toBeTruthy();
    expect(rows[1].querySelector('[aria-label="The last refresh failed"]')).toBeTruthy();
    expect(rows[2].querySelector('[aria-label="The last refresh failed"]')).toBeNull();
  });

  it('with no views the bar is as it was', async () => {
    mount([]);
    await screen.findByTestId('rail-brief');
    expect(screen.queryByTestId('rail-view')).toBeNull();
  });

  it('a view opened from elsewhere (Docs → Open it there) shows in the centre', async () => {
    mount([view('a', 'Pipeline')]);
    await screen.findByTestId('rail-view');
    act(() => void window.dispatchEvent(new CustomEvent('dispatch:view-open', { detail: 'a' })));
    expect((await screen.findByTestId('view-page')).getAttribute('data-view')).toBe('a');
  });

  it('the brief is a view like any other: it can be taken off the bar, and the Preferences switch brings it back', async () => {
    mount([view('a', 'Pipeline')]);
    const brief = await screen.findByTestId('rail-brief');
    expect(brief).toBeTruthy();
    fireEvent.click(screen.getByTestId('rail-brief-remove'));
    await waitFor(() => expect(screen.queryByTestId('rail-brief')).toBeNull());
    expect(digestOff()).toBe(true);
    // The views stay.
    expect(screen.getAllByTestId('rail-view')).toHaveLength(1);
    // Switching it on again (Preferences does this) puts it back at once.
    const { setDigestOff } = await import('../lib/digest');
    act(() => setDigestOff(false));
    expect(await screen.findByTestId('rail-brief')).toBeTruthy();
    expect(digestOff()).toBe(false);
  });
});

describe('Opening a connector while a view is open', () => {
  const gmailItem = { ...items[0], id: 'gmail-thread-1', source: 'gmail', conn: 'gmail', title: 'Hello from Gmail', status: 'pending' };
  const doneItem = { ...items[0], id: 'gmail-thread-2', source: 'gmail', conn: 'gmail', title: 'Old and done', status: 'done' };
  function mountWith(views: View[], extra: Partial<Record<string, unknown>> = {}) {
    const pages: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.includes('/inbox/page')) pages.push(url);
      // The list of folders ends at /folders; the messages in one are under /folders/<id>.
      if (/\/folders\/[^/]+/.test(url)) return ok({ items: [] });
      if (url.endsWith('/folders')) return ok({ folders: [{ id: 'STARRED', name: 'Starred', system: true }] });
      if (url.includes('/chats') || url.includes('/threads')) return ok({ items: [] });
      if (url.endsWith('/views')) return ok({ views, sources: [] });
      if (url.includes('/docs/doc-')) return ok(doc(url.split('/docs/')[1], 'Text of the view'));
      if (url.includes('/tasks')) return ok({ items: [] });
      if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [gmailItem, doneItem], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' }], ...extra });
      return ok({});
    }));
    let current: InboxFilter = { view: 'waiting' };
    function Harness({ start }: { start: InboxFilter }) {
      const [filter, setFilter] = useState<InboxFilter>(start);
      current = filter;
      return (<><InboxRail filter={filter} onFilter={setFilter} /><InboxPage filter={filter} onFilter={setFilter} onOpenSession={() => {}} onStartSession={async () => ''} /></>);
    }
    return { render: (start: InboxFilter = { view: 'waiting' }) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Harness start={start} /></QueryClientProvider>), filter: () => current, pages };
  }

  it('the view closes and the connector shows Waiting on you', async () => {
    const m = mountWith([view('a', 'Pipeline')]);
    m.render();
    fireEvent.click(await screen.findByTestId('rail-view'));
    expect(await screen.findByTestId('view-page')).toBeTruthy();
    fireEvent.click(await screen.findByTestId('rail-connector'));
    await waitFor(() => expect(screen.queryByTestId('view-page')).toBeNull());
    expect(m.filter()).toMatchObject({ view: 'waiting', source: 'gmail' });
  });

  it('from Done, a connector opens on Waiting on you, not on Done', async () => {
    const m = mountWith([]);
    m.render({ view: 'done' });
    fireEvent.click(await screen.findByTestId('rail-connector'));
    await waitFor(() => expect(m.filter().source).toBe('gmail'));
    expect(m.filter().view).toBe('waiting');
  });

  it('a folder of the connector does the same, and keeps its folder', async () => {
    const m = mountWith([view('a', 'Pipeline')]);
    m.render({ view: 'drafts' });
    fireEvent.click(await screen.findByTestId('rail-view'));
    await screen.findByTestId('view-page');
    const folder = await screen.findByText('Inbox', { selector: '[data-testid="inbox-rail"] li ul li button span' });
    fireEvent.click(folder);
    await waitFor(() => expect(screen.queryByTestId('view-page')).toBeNull());
    expect(m.filter()).toMatchObject({ view: 'waiting', source: 'gmail', folder: 'Inbox' });
  });

  it('More folders, a starred folder and a chat list do the same', async () => {
    const m = mountWith([view('a', 'Pipeline')], { sources: [
      { source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com', settings: { pinned: ['Label_7'], names: { Label_7: 'Clients' } } },
      { source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false, account: 'team' },
    ] });
    m.render({ view: 'done' });
    const open = async () => { fireEvent.click((await screen.findAllByTestId('rail-view'))[0]); await screen.findByTestId('view-page'); };
    // A starred folder.
    await open();
    fireEvent.click(await screen.findByTestId('pinned-Label_7'));
    await waitFor(() => expect(screen.queryByTestId('view-page')).toBeNull());
    expect(m.filter()).toMatchObject({ view: 'waiting', source: 'gmail', mailbox: { id: 'Label_7' } });
    // A folder under More folders.
    await open();
    fireEvent.click(within(await screen.findByTestId('more-folders-gmail')).getByText('More folders'));
    fireEvent.click(await screen.findByText('Starred'));
    await waitFor(() => expect(screen.queryByTestId('view-page')).toBeNull());
    expect(m.filter()).toMatchObject({ view: 'waiting', source: 'gmail', mailbox: { id: 'STARRED' } });
    // A chat list.
    await open();
    fireEvent.click(await within(await screen.findByTestId('chat-entries-slack')).findByText(/All conversations/));
    await waitFor(() => expect(screen.queryByTestId('view-page')).toBeNull());
    expect(m.filter()).toMatchObject({ view: 'waiting', source: 'slack', chats: { mode: 'chats' } });
  });

  it('a view that is not open is left alone by a connector click (nothing else changes)', async () => {
    const m = mountWith([view('a', 'Pipeline')]);
    m.render();
    await screen.findAllByTestId('rail-connector');
    fireEvent.click(screen.getByTestId('rail-connector'));
    await waitFor(() => expect(m.filter().source).toBe('gmail'));
    expect(screen.queryByTestId('view-page')).toBeNull();
  });
});

