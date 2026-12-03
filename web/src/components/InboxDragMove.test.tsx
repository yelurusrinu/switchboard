import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useState } from 'react';
import { InboxPage, InboxRail, type InboxFilter } from './Inbox';
import type { InboxItem } from '../lib/api';

afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const mk = (id: string, source: 'gmail' | 'slack', title: string) =>
  ({ id, source, conn: source, title, summary: 's', sender: 'Asha', priority: 'medium', status: 'pending', read: true, sourceTime: now, createdAt: now, updatedAt: now, fullContent: title, folder: source === 'gmail' ? 'Inbox' : 'Direct messages' }) as InboxItem;
const items = [mk('gmail-thread-a', 'gmail', 'Invoice for September'), mk('slack-d1', 'slack', 'Quick question')];

function Both() {
  const [filter, setFilter] = useState<InboxFilter>({ view: 'waiting' });
  return (
    <>
      <InboxRail filter={filter} onFilter={setFilter} />
      <InboxPage filter={filter} onFilter={setFilter} onOpenSession={() => {}} onStartSession={async () => ''} />
    </>
  );
}

/** A DataTransfer good enough for jsdom drags. */
function dt() {
  const data: Record<string, string> = {};
  return { setData: (k: string, v: string) => (data[k] = v), getData: (k: string) => data[k] ?? '', effectAllowed: '', dropEffect: '' };
}

describe('drag an email to a folder', () => {
  it('moves it to the Gmail label it is dropped on, with undo; chats do not drag', async () => {
    localStorage.setItem('dispatch.inbox-simple', 'off'), sessionStorage.setItem('dispatch.brief-closed', '1');
    const moves: { id: string; body: unknown }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const m = url.match(/\/inbox\/items\/([^/]+)\/move$/);
      if (m) {
        moves.push({ id: decodeURIComponent(m[1]), body: JSON.parse(String(init?.body)) });
        return new Response(JSON.stringify({ moved: 'x' }), { status: 200 });
      }
      if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, durable: true, items, sources: [
          { source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in', settings: { labels: ['INBOX', 'Label_7'], names: { Label_7: '1. HDFC' } } },
          { source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false },
        ] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Both /></QueryClientProvider>);
    const row = (await screen.findAllByTestId('inbox-row')).find((r) => r.textContent?.includes('Invoice'))!;
    const chat = screen.getAllByTestId('inbox-row').find((r) => r.textContent?.includes('Quick question'))!;
    expect(row.getAttribute('draggable')).toBe('true');
    expect(chat.getAttribute('draggable')).toBe('false');
    const label = (await screen.findByTestId('folders-gmail')).querySelector('[data-drop-folder="Label_7"]') as HTMLElement;
    expect(label.textContent).toContain('1. HDFC');
    const t = dt();
    fireEvent.dragStart(row, { dataTransfer: t });
    fireEvent.dragOver(label, { dataTransfer: t });
    expect(label.hasAttribute('data-drop-over')).toBe(true);
    fireEvent.drop(label, { dataTransfer: t });
    await waitFor(() => expect(moves).toEqual([{ id: 'gmail-thread-a', body: { to: 'Label_7', name: '1. HDFC' } }]));
    expect((await screen.findByTestId('inbox-notice')).textContent).toContain('Moved to 1. HDFC');
    // Undo puts it back in the inbox.
    fireEvent.click(screen.getByTestId('notice-undo'));
    await waitFor(() => expect(moves[1]).toEqual({ id: 'gmail-thread-a', body: { to: 'INBOX', name: 'Inbox', from: 'Label_7' } }));
    // Slack folders take no email drops.
    expect(screen.getByTestId('folders-slack').querySelector('[data-drop-folder]')).toBeNull();
  });
});
