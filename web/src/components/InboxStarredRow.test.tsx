/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';
import { setInboxSimple } from '../lib/inboxSimple';

// A starred message (or a saved chat) shows its star in the list, not only inside the message, in the
// plain list and in the grouped list (they draw the same row).

const now = new Date().toISOString();
const item = (id: string, source: InboxItem['source'], title: string, o: Partial<InboxItem> = {}): InboxItem => ({
  id, source, title, summary: title, sender: 'Priya Rao', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  fullContent: `From: Priya <priya@example.com>\n\nBody of ${title}.`, ...o,
});
const items = [
  item('gmail-1', 'gmail', 'Starred quote', { starred: true, space: { itemId: 'gmail-1', space: 'HDFC', issue: 'BGV' } }),
  item('gmail-2', 'gmail', 'Plain invoice', { space: { itemId: 'gmail-2', space: 'HDFC', issue: 'BGV' } }),
  item('slack-1', 'slack', 'Saved chat', { starred: true }),
];

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => {
  localStorage.clear();
  setInboxSimple(false); // these cover the full layout; the simple one has its own tests (InboxSimple*.test.tsx)
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items, sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' }] });
    if (url.endsWith('/inbox/spaces')) return ok({ spaces: [], days: 30 });
    if (url.match(/\/inbox\/actions(\?|$)/)) return ok({ actions: [], suggestions: [], matching: [] });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
});

// Only inside the list rows: the open message also shows its title in the reader.
const row = (title: string) => screen.getAllByTestId('inbox-row').find((r) => r.textContent?.includes(title))!;

describe('a starred message in the list', () => {
  it('shows a star on a starred email and a saved chat, and none on a plain one', async () => {
    await screen.findAllByText('Starred quote');
    expect(within(row('Starred quote')).getByLabelText('Starred')).toBeTruthy();
    expect(within(row('Saved chat')).getByLabelText('Saved')).toBeTruthy();
    expect(within(row('Plain invoice')).queryByTestId('row-starred')).toBeNull();
  });

  it('shows it in the grouped list too', async () => {
    await screen.findAllByText('Starred quote');
    fireEvent.click(screen.getByTestId('layout-grouped'));
    await screen.findAllByTestId('group');
    expect(within(row('Starred quote')).getByTestId('row-starred')).toBeTruthy();
    expect(within(row('Plain invoice')).queryByTestId('row-starred')).toBeNull();
  });
});
