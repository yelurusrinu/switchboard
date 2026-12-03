/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage, InboxRail, type InboxFilter } from './Inbox';
import type { InboxItem } from '../lib/api';

const now = new Date().toISOString();
const older = new Date(Date.now() - 3600_000).toISOString();
const waiting: InboxItem = { id: 'gmail-thread-w', source: 'gmail', title: 'Contract renewal', summary: 'sign?', sender: 'Jane', priority: 'medium', status: 'pending', read: false, sourceTime: now };
const drafts: InboxItem[] = [
  { id: 'gmail-thread-d1', source: 'gmail', conn: 'gmail', title: 'Re: pendency RH287297', summary: 'Hi Simon, can you check', sender: 'To: Simon', priority: 'medium', status: 'done', read: true, sourceTime: now, hasDraft: true },
  { id: 'outlook-conv-d2', source: 'outlook', conn: 'outlook', title: 'Quarterly numbers', summary: 'Draft note', sender: 'To: Usha', priority: 'medium', status: 'done', read: true, sourceTime: older, hasDraft: true },
];

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));

function stub(draftItems: InboxItem[] = drafts) {
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    calls.push(url);
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox'))
      return ok({ available: true, durable: true, items: [waiting], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@equal.in' }, { source: 'outlook', conn: 'outlook', connected: true, hasCredentials: true, syncing: false, account: 'me@moneyone.in' }] });
    if (url.endsWith('/inbox/drafts')) return ok({ items: draftItems, errors: {} });
    return ok({});
  }));
  return calls;
}
/** The titles of the rows in the list (the open message's own heading is not one of them). */
const rowTitles = () => screen.queryAllByTestId('inbox-row').map((r) => r.textContent ?? '').map((t) => (t.match(/Re: pendency RH287297|Quarterly numbers/) ?? [''])[0]).filter(Boolean);
const client = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

describe('Drafts in the Inbox', () => {
  it('sits right below Waiting on you, with the number of drafts from every account', async () => {
    stub();
    const onFilter = vi.fn();
    render(<QueryClientProvider client={client()}><InboxRail filter={{ view: 'waiting' }} onFilter={onFilter} onManage={() => {}} /></QueryClientProvider>);
    const rail = await screen.findByTestId('inbox-rail');
    await waitFor(() => {
      const labels = within(rail).getAllByRole('button').map((b) => b.textContent ?? '');
      const w = labels.findIndex((l) => l.startsWith('Waiting on you'));
      expect(labels[w + 1]).toBe('Drafts2');
    });
    fireEvent.click(within(rail).getByText('Drafts'));
    expect(onFilter).toHaveBeenCalledWith(expect.objectContaining({ view: 'drafts' }));
  });

  it('lists the drafts newest first, from Gmail and Outlook, and filters them by search', async () => {
    stub();
    const filter: InboxFilter = { view: 'drafts' };
    render(<QueryClientProvider client={client()}><InboxPage filter={filter} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await waitFor(() => expect(screen.getAllByTestId('inbox-row').map((r) => r.getAttribute('data-item-id'))).toEqual(['gmail-thread-d1', 'outlook-conv-d2']));
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Drafts');
    // The waiting email is not a draft.
    expect(screen.queryByText('Contract renewal')).toBeNull();
    fireEvent.change(screen.getByLabelText('Search the inbox'), { target: { value: 'quarterly' } });
    await waitFor(() => expect(screen.getAllByTestId('inbox-row').map((r) => r.getAttribute('data-item-id'))).toEqual(['outlook-conv-d2']));
  });

  it('says so when there are none', async () => {
    stub([]);
    render(<QueryClientProvider client={client()}><InboxPage filter={{ view: 'drafts' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    expect((await screen.findByTestId('drafts-empty')).textContent).toBe('No drafts waiting to be sent.');
  });

  // A draft is usually finished in Gmail's own tab, where this page cannot see it go: the list is read again as
  // the window comes back to the front, so a draft sent there leaves it (it used to stay until a 5 minute read).
  it('drops a draft that was sent in Gmail when the window comes back, and not before', async () => {
    let live = drafts;
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      calls.push(url);
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/inbox'))
        return ok({ available: true, durable: true, items: [waiting], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@equal.in' }, { source: 'outlook', conn: 'outlook', connected: true, hasCredentials: true, syncing: false, account: 'me@moneyone.in' }] });
      if (url.endsWith('/inbox/drafts')) return ok({ items: live, errors: {} });
      return ok({});
    }));
    render(<QueryClientProvider client={client()}><InboxPage filter={{ view: 'drafts' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await waitFor(() => expect(rowTitles()).toContain('Re: pendency RH287297'));
    const reads = () => calls.filter((c) => c.endsWith('/inbox/drafts')).length;
    const before = reads();
    // Sent in Gmail meanwhile. Nothing here has read again yet, so it still shows.
    live = drafts.slice(1);
    expect(rowTitles()).toContain('Re: pendency RH287297');
    // The window comes back to the front.
    fireEvent(window, new Event('focus'));
    await waitFor(() => expect(rowTitles()).not.toContain('Re: pendency RH287297'));
    expect(reads()).toBeGreaterThan(before);
    expect(rowTitles()).toContain('Quarterly numbers');
  });

  it('is read again when the tab becomes visible too', async () => {
    let live = drafts;
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      calls.push(url);
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [waiting], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@equal.in' }] });
      if (url.endsWith('/inbox/drafts')) return ok({ items: live, errors: {} });
      return ok({});
    }));
    render(<QueryClientProvider client={client()}><InboxPage filter={{ view: 'drafts' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await waitFor(() => expect(rowTitles()).toContain('Re: pendency RH287297'));
    live = [];
    document.dispatchEvent(new Event('visibilitychange'));
    await waitFor(() => expect(rowTitles()).not.toContain('Re: pendency RH287297'));
  });

  it('does not read again when the tab is being hidden', async () => {
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      calls.push(url);
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [waiting], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@equal.in' }] });
      if (url.endsWith('/inbox/drafts')) return ok({ items: drafts, errors: {} });
      return ok({});
    }));
    render(<QueryClientProvider client={client()}><InboxPage filter={{ view: 'drafts' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await waitFor(() => expect(rowTitles()).toContain('Re: pendency RH287297'));
    const reads = () => calls.filter((c) => c.endsWith('/inbox/drafts')).length;
    const before = reads();
    const spy = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    try {
      document.dispatchEvent(new Event('visibilitychange'));
      await new Promise((r) => setTimeout(r, 200));
      expect(reads()).toBe(before);
    } finally {
      spy.mockRestore();
    }
  });
});
