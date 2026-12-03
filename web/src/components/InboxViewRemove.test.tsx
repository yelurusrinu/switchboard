import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxRail } from './Inbox';
import type { View } from '../lib/api';

/** Every view can be removed from the bar, in either layout, and removing asks first. */
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const view = (id: string, title: string, extra: Partial<View> = {}): View => ({ id, docId: 'doc-' + id, title, brief: 'b', sources: ['mail'], position: 1, schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1, refreshing: false, createdAt: new Date().toISOString(), bookmarked: false, ...extra }) as View;

type Call = { method: string; url: string };
function mount(simple: boolean, views: View[]) {
  localStorage.setItem('dispatch.inbox-simple', simple ? 'on' : 'off');
  const calls: Call[] = [];
  let current = views;
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ method, url });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.includes('/views/') && method === 'DELETE') { const id = url.split('/views/')[1].split('?')[0]; current = current.filter((v) => v.id !== id); return ok({ deleted: true }); }
    if (url.endsWith('/views')) return ok({ views: current, sources: [{ id: 'mail', label: 'Email' }] });
    if (url.includes('/tasks')) return ok({ items: [], counts: {} });
    if (url.includes('/inbox/counts')) return ok({ views: { waiting: { total: 0 }, drafts: { total: 0 }, meetings: { total: 0 } } });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [], sources: [] });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRail filter={{ view: 'waiting' }} onFilter={() => {}} /></QueryClientProvider>);
  return calls;
}

describe('removing a view from the bar', () => {
  for (const simple of [true, false]) {
    it(`${simple ? 'the simple bar' : 'Show everything'}: every view has Remove, and it asks before anything is removed`, async () => {
      const calls = mount(simple, [view('a', 'Sales dashboard', { ownsDoc: true }), view('b', 'Pinned doc', { ownsDoc: false })]);
      const rows = await screen.findAllByTestId('rail-view');
      expect(rows).toHaveLength(2);
      const removes = screen.getAllByTestId('rail-view-remove');
      expect(removes).toHaveLength(2);
      expect(removes[0].getAttribute('aria-label')).toBe('Remove Sales dashboard');
      fireEvent.click(removes[0]);
      const dialog = await screen.findByTestId('remove-view');
      expect(dialog.textContent).toContain('Keep the page in Docs');
      expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
      fireEvent.click(within(dialog).getByTestId('remove-cancel'));
      expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
      expect(screen.getAllByTestId('rail-view')).toHaveLength(2);
    });
  }

  it('confirming removes it from the bar, with its page by default', async () => {
    const calls = mount(true, [view('a', 'Sales dashboard', { ownsDoc: true })]);
    await screen.findByTestId('rail-view');
    fireEvent.click(screen.getByTestId('rail-view-remove'));
    fireEvent.click(await screen.findByTestId('remove-confirm'));
    await waitFor(() => expect(screen.queryAllByTestId('rail-view')).toHaveLength(0));
    expect(calls.find((c) => c.method === 'DELETE')!.url).toMatch(/\/views\/a\?doc=1$/);
  });

  it('removing one view leaves the others', async () => {
    mount(false, [view('a', 'One', { ownsDoc: true }), view('b', 'Two', { ownsDoc: true })]);
    await screen.findAllByTestId('rail-view');
    fireEvent.click(screen.getAllByTestId('rail-view-remove')[0]);
    fireEvent.click(await screen.findByTestId('remove-confirm'));
    await waitFor(() => expect(screen.getAllByTestId('rail-view')).toHaveLength(1));
    expect(screen.getByTestId('rail-view').getAttribute('data-view')).toBe('b');
  });

  it('on a phone there is no hover, so the button is always showing', async () => {
    mount(true, [view('a', 'One', { ownsDoc: true })]);
    await screen.findByTestId('rail-view');
    const btn = screen.getByTestId('rail-view-remove');
    expect(btn.className).toContain('max-md:opacity-100');
    // It is a real, reachable control: not hidden from layout or from the keyboard.
    expect(btn.className.split(/\s+/)).not.toContain('hidden');
    expect(btn.getAttribute('tabindex')).toBeNull();
  });
});
