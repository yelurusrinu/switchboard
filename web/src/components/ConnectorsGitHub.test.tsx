import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConnectorsSection } from './Connectors';

afterEach(() => vi.unstubAllGlobals());

describe('GitHub connector', () => {
  it('connects with the CLI sign-in at once, and offers a token when that fails', async () => {
    const calls: { url: string; body?: string }[] = [];
    let cliOk = false;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method) calls.push({ url, body: init.body as string | undefined });
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, durable: true, items: [], sources: [
          { source: 'github', conn: 'github', connected: false, hasCredentials: true, syncing: false },
        ] }), { status: 200 });
      if (url.includes('/github/connect')) {
        const token = init?.body ? JSON.parse(init.body as string).token : undefined;
        if (cliOk || token) return new Response(JSON.stringify({ connected: true, account: 'me' }), { status: 200 });
        return new Response(JSON.stringify({ error: { message: 'the GitHub CLI is not signed in' } }), { status: 412 });
      }
      return new Response('{}', { status: 200 });
    }));
    const open = vi.fn();
    vi.stubGlobal('open', open);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ConnectorsSection /></QueryClientProvider>);
    const card = await screen.findByTestId('service-github');
    // No OAuth app to import for GitHub.
    expect(within(card).queryByText(/equal-focus/)).toBeNull();
    fireEvent.click(within(card).getByTestId('connect-github'));
    expect(await within(card).findByText(/not signed in/)).toBeTruthy();
    fireEvent.click(within(card).getByText(/personal access token/));
    fireEvent.change(within(card).getByLabelText('GitHub personal access token'), { target: { value: 'ghp_x' } });
    fireEvent.click(within(card).getByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(calls.some((c) => c.body?.includes('ghp_x'))).toBe(true));
    // Nothing to sign in to in a browser.
    expect(open).not.toHaveBeenCalled();
    cliOk = true;
  });
});
