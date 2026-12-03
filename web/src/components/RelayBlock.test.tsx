import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RelayBlock } from './RelayBlock';

afterEach(() => vi.unstubAllGlobals());

function setup(initial: Record<string, unknown>) {
  let state = initial;
  const calls: { method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (String(url).endsWith('/devices/relay')) {
      calls.push({ method: init?.method ?? 'GET', body: init?.body as string | undefined });
      if (init?.method === 'PUT') state = { url: JSON.parse(String(init.body)).url, configured: true, connected: true, address: 'https://x/r/1' };
      if (init?.method === 'DELETE') state = { url: '', configured: false, connected: false };
      return new Response(JSON.stringify(init?.method === 'DELETE' ? { removed: true } : state), { status: 200 });
    }
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RelayBlock /></QueryClientProvider>);
  return calls;
}

describe('RelayBlock', () => {
  it('connects with an address and key, shows it connected, and can be removed', async () => {
    const calls = setup({ url: '', configured: false, connected: false });
    fireEvent.change(await screen.findByLabelText('Relay address'), { target: { value: 'https://manager.example.com' } });
    fireEvent.change(screen.getByLabelText('Relay access key'), { target: { value: 'secret-key' } });
    fireEvent.click(screen.getByTestId('relay-save'));
    expect((await screen.findByTestId('relay-state')).textContent).toContain('Connected');
    expect(calls.find((c) => c.method === 'PUT')?.body).toBe(JSON.stringify({ url: 'https://manager.example.com', key: 'secret-key' }));
    // The key is not shown again anywhere.
    expect(document.body.textContent).not.toContain('secret-key');
    fireEvent.click(screen.getByTestId('relay-remove'));
    await waitFor(() => expect(screen.getByLabelText('Relay address')).toBeTruthy());
    expect(calls.some((c) => c.method === 'DELETE')).toBe(true);
  });

  it('says why it is not connected', async () => {
    setup({ url: 'https://manager.example.com', configured: true, connected: false, error: 'the relay did not accept the access key' });
    expect(await screen.findByText('the relay did not accept the access key')).toBeTruthy();
    expect(screen.getByTestId('relay-state').textContent).toContain('Connecting');
  });
});
