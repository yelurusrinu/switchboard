import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AppSetupDialog } from './AppSetup';

afterEach(() => vi.unstubAllGlobals());

function mount(focus: boolean, posted: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/inbox/setup')) return new Response(JSON.stringify({ apps: { google: false, slack: false, microsoft: false }, focus, redirects: { google: 'http://localhost:3001/api/oauth/gmail/callback' } }), { status: 200 });
      if (url.endsWith('/inbox/credentials')) {
        posted.push(JSON.parse(String(init?.body)));
        return new Response(JSON.stringify({ imported: ['google', 'slack'], from: 'setup file', saved: 'google' }), { status: 200 });
      }
      return new Response('{}', { status: 200 });
    }),
  );
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AppSetupDialog provider="google" onClose={() => {}} />
    </QueryClientProvider>,
  );
}

describe('Setting up a sign-in app on a new install', () => {
  it('works without equal-focus: a setup file, or the details by hand', async () => {
    const posted: unknown[] = [];
    mount(false, posted);
    await screen.findByTestId('app-setup');
    // No equal-focus on this Mac: not offered.
    await waitFor(() => expect(screen.queryByTestId('setup-focus')).toBeNull());
    // A setup file from a teammate.
    const file = new File([JSON.stringify({ format: 'dispatch-setup/1', apps: { google: { clientId: 'g', clientSecret: 's' } } })], 'dispatch-setup.json', { type: 'application/json' });
    fireEvent.change(screen.getByTestId('setup-file'), { target: { files: [file] } });
    await waitFor(() => expect(posted[0]).toMatchObject({ setup: { format: 'dispatch-setup/1' } }));
    expect(await screen.findByText(/Set up: Google, Slack/)).toBeTruthy();
    // Or by hand, with the redirect to allow shown.
    fireEvent.click(screen.getByTestId('setup-manual'));
    expect(screen.getByText('http://localhost:3001/api/oauth/gmail/callback')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Client id'), { target: { value: 'id1' } });
    fireEvent.change(screen.getByLabelText('Client secret'), { target: { value: 'sec1' } });
    fireEvent.click(screen.getByTestId('setup-save'));
    await waitFor(() => expect(posted[1]).toMatchObject({ provider: 'google', clientId: 'id1', clientSecret: 'sec1' }));
  });

  it('offers equal-focus only when it is on this Mac', async () => {
    mount(true, []);
    expect(await screen.findByTestId('setup-focus')).toBeTruthy();
  });
});
