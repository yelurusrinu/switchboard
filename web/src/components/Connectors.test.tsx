import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConnectorsSection } from './Connectors';

afterEach(() => vi.unstubAllGlobals());

const src = (source: string, conn: string, account: string, extra = {}) => ({ source, conn, connected: true, hasCredentials: true, syncing: false, account, lastSyncAt: new Date().toISOString(), lastSyncCount: 3, settings: {}, ...extra });

describe('Connectors', () => {
  it('groups accounts under one card per service, Outlook+Teams as one Microsoft 365 sign-in', async () => {
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method) calls.push(`${init.method} ${url}`);
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, durable: true, items: [], sources: [
          src('gmail', 'gmail', 'me@acme.com'), src('gmail', 'gmail~2', 'support@acme.com'),
          { source: 'slack', conn: 'slack', connected: false, hasCredentials: true, syncing: false },
          src('outlook', 'outlook', 'me@acme.onmicrosoft.com'), src('teams', 'teams', 'me@acme.onmicrosoft.com'),
          src('outlook', 'outlook~2', 'me@partner.in', { status: 'error', error: 'sign-in expired' }), src('teams', 'teams~2', 'me@partner.in'),
        ] }), { status: 200 });
      if (url.includes('/connect')) return new Response(JSON.stringify({ url: 'https://x' }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    vi.stubGlobal('open', vi.fn());
    vi.stubGlobal('confirm', vi.fn(() => true));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ConnectorsSection /></QueryClientProvider>);
    const gmail = await screen.findByTestId('service-gmail');
    expect(within(gmail).getAllByTestId('account-row')).toHaveLength(2);
    expect(gmail.textContent).toContain('2 accounts');
    const ms = screen.getByTestId('service-microsoft');
    expect(within(ms).getAllByTestId('account-row')).toHaveLength(2);
    expect(within(ms).getByTestId('account-error').textContent).toContain('sign-in expired');
    // Slack: no account yet, one Connect.
    fireEvent.click(within(screen.getByTestId('service-slack')).getByTestId('connect-slack'));
    await waitFor(() => expect(calls.some((c) => c.includes('/inbox/sources/slack/connect'))).toBe(true));
    // Add account on Gmail asks for another.
    fireEvent.click(within(gmail).getByTestId('add-account-gmail'));
    await waitFor(() => expect(calls.some((c) => c.includes('/connect?another=1'))).toBe(true));
    // Disconnect support@ from its own menu.
    fireEvent.click(within(within(gmail).getAllByTestId('account-row')[1]).getByTestId('account-menu'));
    fireEvent.click(await screen.findByRole('menuitem', { name: /Disconnect/ }));
    await waitFor(() => expect(calls.some((c) => c.startsWith('DELETE') && c.includes('gmail~2'))).toBe(true));
    // Expanding a Microsoft account shows both Outlook and Teams settings.
    fireEvent.click(within(within(ms).getAllByTestId('account-row')[0]).getAllByRole('button')[0]);
    expect(await within(ms).findByTestId('settings-outlook')).toBeTruthy();
    expect(within(ms).getByTestId('settings-teams')).toBeTruthy();
  });
});
