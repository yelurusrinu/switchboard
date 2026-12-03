import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxRail } from './Inbox';
import type { View } from '../lib/api';

// These cover the full left bar: Show everything. The simple bar is in InboxSimpleRail.test.tsx.
beforeEach(() => localStorage.setItem('dispatch.inbox-simple', 'off'));
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const view = (id: string, title: string, extra: Partial<View> = {}): View => ({ id, docId: 'doc-' + id, title, brief: 'b', sources: ['mail'], position: 1, schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1, refreshing: false, createdAt: now, ...extra });
const task = (id: string, project: string) => ({ id, sessionId: 's', project, source: 'manual', title: `Task ${id}`, status: 'open', needsYou: true, createdAt: now, updatedAt: now });

type Call = { method: string; url: string; body?: string };
function mount(views: View[] = [], opts: { onFilter?: (f: unknown) => void } = {}) {
  const calls: Call[] = [];
  let current = views;
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ method: init?.method ?? 'GET', url, body: init?.body as string | undefined });
    const ok = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
    if (url.endsWith('/views')) return ok({ views: current, sources: [{ id: 'mail', label: 'Email' }, { id: 'tasks', label: 'Your tasks' }] });
    if (url.endsWith('/views/new')) return ok({ view: view('new1', 'My pipeline') }, 201);
    if (url.includes('/bookmark')) {
      const id = url.split('/views/')[1].split('/')[0];
      const on = JSON.parse((init?.body as string) ?? '{}').on;
      current = current.map((v) => (v.id === id ? { ...v, bookmarked: on } : v));
      return ok({ views: current });
    }
    if (url.includes('/tasks')) return ok({ items: [task('a', ''), task('b', 'jcode-manager')], counts: {} });
    if (url.includes('/inbox/counts')) return ok({ views: { waiting: { total: 7 }, drafts: { total: 0 }, meetings: { total: 4 } } });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [], sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] });
    return ok({});
  }));
  const onFilter = opts.onFilter ?? (() => {});
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRail filter={{ view: 'waiting' }} onFilter={onFilter as never} /></QueryClientProvider>);
  return calls;
}

/** The rail's rows and group headings, in the order they are on screen. */
const order = () => [...document.querySelectorAll('[data-testid="rail-group-bookmarked"], [data-testid="rail-group-myviews"], [data-testid="rail-fold-inbox"], [data-testid="rail-meetings"], [data-testid="rail-tasks"]')].map((e) => e.getAttribute('data-testid'));

describe('The left bar: Bookmarked, My views, Inbox, Meeting Notes, Tasks', () => {
  it('has those groups in that order, and no group called Inbox around everything', async () => {
    mount([view('a', 'Pipeline', { bookmarked: true }), view('b', 'Job search')]);
    await screen.findAllByTestId('rail-view');
    expect(order()).toEqual(['rail-group-bookmarked', 'rail-group-myviews', 'rail-fold-inbox', 'rail-meetings', 'rail-tasks']);
  });

  it('the Inbox group holds only Waiting on you to Saved; Meeting Notes and Tasks are outside it', async () => {
    mount();
    const list = await screen.findByTestId('rail-inbox-list');
    const labels = [...list.querySelectorAll('li')].map((li) => li.textContent?.replace(/\d+$/, '').trim());
    expect(labels).toEqual(['Waiting on you', 'Drafts', 'Snoozed', 'Done', 'Sent, awaiting reply', 'Saved']);
    expect(within(list).queryByText(/Meeting/)).toBeNull();
    expect(list.contains(screen.getByTestId('rail-meetings'))).toBe(false);
    expect(list.contains(screen.getByTestId('rail-tasks'))).toBe(false);
  });

  it('shutting the Inbox group leaves Meeting Notes, Tasks and your views in sight', async () => {
    mount([view('a', 'Pipeline')]);
    await screen.findByTestId('rail-view');
    fireEvent.click(screen.getByTestId('rail-fold-inbox'));
    expect((screen.getByTestId('rail-body-inbox') as HTMLElement).hidden).toBe(true);
    for (const id of ['rail-meetings', 'rail-tasks', 'rail-view']) expect(screen.getByTestId(id).closest('[hidden]'), id).toBeNull();
  });

  it('Meeting Notes opens the meetings view and carries its count', async () => {
    const seen: unknown[] = [];
    mount([], { onFilter: (f) => seen.push(f) });
    const row = await screen.findByTestId('rail-meetings');
    expect(screen.getByTestId('rail-fold-meetings').textContent).toContain('Meeting Notes');
    expect(row.textContent).toContain('Recordings and notes');
    await waitFor(() => expect(row.textContent).toContain('4'));
    fireEvent.click(row);
    expect(seen.at(-1)).toMatchObject({ view: 'meetings' });
  });

  it('Bookmarked appears only when something is bookmarked (the brief counts), and holds your bookmarked views', async () => {
    mount([view('a', 'Pipeline', { bookmarked: true }), view('b', 'Job search')]);
    await screen.findAllByTestId('rail-view');
    const bm = screen.getByTestId('rail-bookmarked-list');
    expect([...bm.querySelectorAll('[data-testid=rail-view]')].map((e) => e.textContent)).toEqual(['Pipeline']);
    const mine = screen.getByTestId('rail-myviews-list');
    expect([...mine.querySelectorAll('[data-testid=rail-view]')].map((e) => e.textContent)).toEqual(['Job search']);
  });

  it('with nothing bookmarked and the brief taken off, there is no Bookmarked heading at all', async () => {
    localStorage.setItem('dispatch.digest.off', '1');
    mount([view('b', 'Job search')]);
    await screen.findByTestId('rail-view');
    expect(screen.queryByTestId('rail-group-bookmarked')).toBeNull();
  });

  it('bookmarking moves a view up under Bookmarked, and taking it off moves it back', async () => {
    const calls = mount([view('b', 'Job search')]);
    const row = await screen.findByTestId('rail-view');
    fireEvent.click(within(row.closest('li') as HTMLElement).getByTestId('rail-view-bookmark'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/views/b/bookmark') && c.body === JSON.stringify({ on: true }))).toBe(true));
    await waitFor(() => expect(screen.getByTestId('rail-bookmarked-list').textContent).toContain('Job search'));
    expect(screen.getByTestId('rail-myviews-list').textContent).not.toContain('Job search');
    fireEvent.click(within(screen.getByTestId('rail-bookmarked-list')).getByTestId('rail-view-bookmark'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/views/b/bookmark') && c.body === JSON.stringify({ on: false }))).toBe(true));
    await waitFor(() => expect(screen.getByTestId('rail-myviews-list').textContent).toContain('Job search'));
  });

  it('a search finds a bookmarked view and a Meeting Notes row, and opens the shut Inbox group for a match in it', async () => {
    mount([view('a', 'Pipeline', { bookmarked: true })]);
    await screen.findByTestId('rail-view');
    fireEvent.click(screen.getByTestId('rail-fold-inbox'));
    window.dispatchEvent(new Event('wm-rail-find'));
    const box = await screen.findByLabelText('Find in the left bar');
    fireEvent.change(box, { target: { value: 'pipe' } });
    expect(screen.getAllByTestId('rail-view')).toHaveLength(1);
    expect(screen.queryByTestId('rail-meetings')).toBeNull();
    fireEvent.change(box, { target: { value: 'meeting' } });
    expect(screen.getByTestId('rail-meetings')).toBeTruthy();
    fireEvent.change(box, { target: { value: 'drafts' } });
    expect((screen.getByTestId('rail-body-inbox') as HTMLElement).hidden).toBe(false);
  });
});
