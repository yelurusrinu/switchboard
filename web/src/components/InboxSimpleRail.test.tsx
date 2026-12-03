import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useState } from 'react';
import { InboxRail, type InboxFilter } from './Inbox';
import { setInboxSimple } from '../lib/inboxSimple';
import { DEFAULT_ORDER, RAIL_ORDER_KEY } from '../lib/railOrder';

/**
 * The simple left bar: every navigation item in view with no fold, some loose at the top and the rest in one group
 * ("Conversations"), in the order you arranged. Today's brief is one of "My views". No Bookmarked group, no Tasks. Show
 * everything puts the full bar back.
 */
const sources = [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' }];
beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  setInboxSimple(true);
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [], sources });
    if (url.includes('/inbox/counts')) return ok({ views: { waiting: { total: 263 }, awaiting: { total: 344 }, snoozed: { total: 3 }, done: { total: 9 }, drafts: { total: 2 }, saved: { total: 1 }, meetings: { total: 5 } }, hidden: {} });
    if (url.includes('/tasks')) return ok({ items: [] });
    if (url.includes('/views')) return ok({ views: [{ id: 'v1', title: 'HDFC watch', bookmarked: true }, { id: 'v2', title: 'Weekly money', bookmarked: false }] });
    return ok({});
  }));
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

function Rail({ start = { view: 'waiting' } as InboxFilter }) {
  const [filter, setFilter] = useState<InboxFilter>(start);
  return (
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <InboxRail filter={filter} onFilter={setFilter} onManage={() => {}} />
      <output data-testid="now">{filter.view}</output>
    </QueryClientProvider>
  );
}
const names = (el: HTMLElement) => within(el).getAllByRole('listitem').filter((li) => li.dataset.testid?.startsWith('rail-item-')).map((li) => li.dataset.testid!.replace('rail-item-', ''));
const top = async () => names(await screen.findByTestId('rail-top-list'));
const group = async () => names(await screen.findByTestId('rail-group-list'));

/** A drag from one row onto another (or onto a list's empty end), as the browser fires it. */
function drag(from: HTMLElement, onto: HTMLElement) {
  const data: Record<string, string> = {};
  const dataTransfer = { setData: (k: string, v: string) => (data[k] = v), getData: (k: string) => data[k], effectAllowed: '', dropEffect: '' };
  fireEvent.dragStart(from, { dataTransfer });
  fireEvent.dragOver(onto, { dataTransfer });
  fireEvent.drop(onto, { dataTransfer });
  fireEvent.dragEnd(from, { dataTransfer });
}

describe('the simple left bar', () => {
  it('has every item in view with no fold: four at the top, the rest in one group', async () => {
    render(<Rail />);
    expect(await top()).toEqual(['waiting', 'snoozed', 'awaiting', 'done']);
    expect(await group()).toEqual(['drafts', 'saved', 'meetings']);
    expect(screen.queryByTestId('rail-more')).toBeNull();
  });

  it('names the group for what is in it: everything that arrives, not just mail', async () => {
    render(<Rail />);
    const head = await screen.findByTestId('rail-group-conversations');
    expect(head.textContent).toContain('Conversations');
    expect(head.textContent).not.toContain('Mail');
  });

  it('has no Bookmarked group, no Tasks, and no bookmark button on a view', async () => {
    render(<Rail />);
    await screen.findByTestId('rail-top-list');
    for (const id of ['rail-group-bookmarked', 'rail-bookmarked-list', 'rail-tasks', 'rail-task-folders-list', 'rail-view-bookmark']) expect(screen.queryByTestId(id), id).toBeNull();
    expect(screen.queryByText('Bookmarked')).toBeNull();
    expect(screen.queryByText('All tasks')).toBeNull();
  });

  it("puts Today's brief first under My views, with the views you made (bookmarked or not)", async () => {
    render(<Rail />);
    const list = await screen.findByTestId('rail-myviews-list');
    await within(list).findByText('HDFC watch');
    const rows = within(list).getAllByRole('button').map((b) => (b.textContent ?? '').trim()).filter(Boolean);
    expect(rows[0]).toContain("Today's brief");
    expect(rows).toEqual(expect.arrayContaining(['HDFC watch', 'Weekly money']));
    expect(screen.queryByTestId('rail-group-bookmarked')).toBeNull();
  });

  it('shows the counts', async () => {
    render(<Rail />);
    expect(await screen.findByText('263')).toBeTruthy();
    expect(screen.getByText('344')).toBeTruthy();
  });

  it('opens a view, and Later is the snoozed list', async () => {
    render(<Rail />);
    fireEvent.click(within(await screen.findByTestId('rail-item-snoozed')).getByRole('button'));
    expect(screen.getByTestId('now').textContent).toBe('snoozed');
    fireEvent.click(within(screen.getByTestId('rail-item-awaiting')).getByRole('button'));
    expect(screen.getByTestId('now').textContent).toBe('awaiting');
  });

  it('Drafts and Saved can be dragged to the top, and Waiting on others and Done into the group', async () => {
    render(<Rail />);
    await screen.findByTestId('rail-top-list');
    drag(screen.getByTestId('rail-item-drafts'), screen.getByTestId('rail-item-waiting'));
    drag(screen.getByTestId('rail-item-saved'), screen.getByTestId('rail-item-snoozed'));
    drag(screen.getByTestId('rail-item-awaiting'), screen.getByTestId('rail-item-meetings'));
    drag(screen.getByTestId('rail-item-done'), screen.getByTestId('rail-group-list'));
    expect(await top()).toEqual(['drafts', 'waiting', 'saved', 'snoozed']);
    expect(await group()).toEqual(['awaiting', 'meetings', 'done']);
  });

  it('keeps the arrangement after a reload, and nothing is lost or doubled', async () => {
    const { unmount } = render(<Rail />);
    await screen.findByTestId('rail-top-list');
    drag(screen.getByTestId('rail-item-drafts'), screen.getByTestId('rail-item-waiting'));
    unmount();
    render(<Rail />);
    expect(await top()).toEqual(['drafts', 'waiting', 'snoozed', 'awaiting', 'done']);
    expect(await group()).toEqual(['saved', 'meetings']);
    expect(JSON.parse(localStorage.getItem(RAIL_ORDER_KEY)!).top).toContain('drafts');
  });

  it('Alt and the arrow keys move a row (the keyboard way to reorder)', async () => {
    render(<Rail />);
    const done = within(await screen.findByTestId('rail-item-done')).getByRole('button');
    fireEvent.keyDown(done, { key: 'ArrowUp', altKey: true });
    expect(await top()).toEqual(['waiting', 'snoozed', 'done', 'awaiting']);
    fireEvent.keyDown(within(screen.getByTestId('rail-item-done')).getByRole('button'), { key: 'ArrowDown', altKey: true });
    expect(await top()).toEqual(['waiting', 'snoozed', 'awaiting', 'done']);
  });

  it('a stored arrangement that is out of date is repaired: unknown ids dropped, new items placed', async () => {
    localStorage.setItem(RAIL_ORDER_KEY, JSON.stringify({ top: ['saved', 'gone', 'saved', 'waiting'], group: ['done'] }));
    render(<Rail />);
    const t = await top();
    const g = await group();
    expect(t.slice(0, 2)).toEqual(['saved', 'waiting']);
    expect([...t, ...g].sort()).toEqual([...DEFAULT_ORDER.top, ...DEFAULT_ORDER.group].sort());
  });

  it('only one row is selected at a time: the brief, a view, or a list, never two', async () => {
    render(<Rail />);
    await screen.findByTestId('rail-top-list');
    const lit = () => [...document.querySelectorAll('[data-testid=inbox-rail] button.bg-brand-500\\/10')].map((b) => (b.textContent ?? '').replace(/\d+$/, '').trim());
    // A list open: just that list.
    expect(lit()).toEqual(['Waiting on you']);
    // Today's brief open: the brief, and Waiting on you lets go.
    act(() => void window.dispatchEvent(new CustomEvent('dispatch:brief-shown', { detail: true })));
    expect(lit()).toEqual(["Today's brief"]);
    expect(within(screen.getByTestId('rail-item-waiting')).getByRole('button').className).not.toContain('bg-brand-500/10');
    // The brief goes: the list is selected again.
    act(() => void window.dispatchEvent(new CustomEvent('dispatch:brief-shown', { detail: false })));
    expect(lit()).toEqual(['Waiting on you']);
    // One of your views open: that view and nothing else.
    await screen.findByText('HDFC watch');
    act(() => void window.dispatchEvent(new CustomEvent('dispatch:view-shown', { detail: 'v2' })));
    expect(lit()).toEqual(['Weekly money']);
  });

  it('Show everything puts the full bar back, with Tasks and the Bookmarked group', async () => {
    setInboxSimple(false);
    render(<Rail />);
    expect(await screen.findByTestId('rail-tasks')).toBeTruthy();
    expect(screen.queryByTestId('rail-top-list')).toBeNull();
    expect(screen.getByText('Sent, awaiting reply')).toBeTruthy();
  });
});
