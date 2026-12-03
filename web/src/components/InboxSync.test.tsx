import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';

afterEach(() => (vi.unstubAllGlobals(), sessionStorage.clear()));

describe('Sync button', () => {
  it('is an icon: when it last synced is a tooltip, not text', async () => {
    localStorage.setItem('dispatch.inbox-simple', 'off'), sessionStorage.setItem('dispatch.brief-closed', '1');
    const at = new Date(Date.now() - 2 * 60_000).toISOString();
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, durable: true, items: [], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, lastSyncAt: at }] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient()}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    const btn = await screen.findByTestId('inbox-sync');
    expect(btn.textContent).toBe('');
    expect(btn.getAttribute('title')).toMatch(/^Synced 2m ago/);
  });
});
