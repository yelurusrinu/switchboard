import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { ExpertStatus } from './Handover';

// The reader's action row at a narrow width (a Slack message handed to an agent): every button on one row, no shortcut
// letters printed on the buttons (they are in the tooltips), "Inbox" not "Move to inbox", and Reassign as an icon.
beforeEach(() => {
  localStorage.setItem('dispatch.inbox-simple', 'on');
  vi.stubGlobal('ResizeObserver', class { constructor(private cb: () => void) {} observe() { this.cb(); } disconnect() {} unobserve() {} });
});
afterEach(() => (vi.unstubAllGlobals(), vi.restoreAllMocks(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const item = { id: 'slack-1', source: 'slack', conn: 'slack', title: 'Question', summary: 's', sender: 'Shreyash Agrawal', priority: 'high', status: 'done', read: true, sourceTime: now, createdAt: now, updatedAt: now, sessionId: 'sess-1', fullContent: '[x] hi' } as unknown as InboxItem;
type InboxItem = import('../lib/api').InboxItem;

describe('the reader action row', () => {
  it('is one row, with no shortcut letters on the buttons and Inbox for Move to inbox', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/sessions')) return new Response(JSON.stringify({ items: [{ sessionId: 'sess-1', name: 'A long agent name that wraps onto two lines', state: 'IDLE' }] }), { status: 200 });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [item], sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'done', itemId: 'slack-1' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    const bar = await screen.findByRole('toolbar', { name: 'Actions' });
    await waitFor(() => expect(screen.getByTestId('act-done')).toBeTruthy());
    expect(bar.className).not.toContain('flex-wrap');
    expect(screen.getByTestId('act-done').textContent).toBe('Inbox');
    expect(screen.getByTestId('act-done').getAttribute('title')).toBe('Move to inbox (e)');
    for (const id of ['act-done', 'act-snooze']) expect(screen.getByTestId(id).querySelector('kbd')).toBeNull();
  });

  it('shows Reassign as an icon button with its words as the label', () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ items: [] }), { status: 200 })));
    render(<QueryClientProvider client={new QueryClient()}><ExpertStatus sessionId="s" compact onOpen={() => {}} onHandOverAgain={() => {}} /></QueryClientProvider>);
    const b = screen.getByTestId('expert-reassign');
    expect(b.textContent).toBe('');
    expect(b.getAttribute('aria-label')).toBe('Reassign to another agent');
    expect(b.querySelector('svg, [data-icon], span')).toBeTruthy();
  });
});
