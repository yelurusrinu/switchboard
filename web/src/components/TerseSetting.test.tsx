import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TerseSetting } from './SettingsDialog';

function mount(terse: boolean) {
  const calls: { method: string; body: string }[] = [];
  let current = terse;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET';
      if (String(url).endsWith('/reply-style')) {
        if (method === 'PUT') {
          calls.push({ method, body: String(init?.body) });
          current = JSON.parse(String(init?.body)).terse;
        }
        return new Response(JSON.stringify({ expressive: false, terse: current, appliesTo: ['claude-code'] }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      return new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } });
    }),
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <TerseSetting />
    </QueryClientProvider>,
  );
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

describe('Save tokens setting', () => {
  it('shows the saved state and says what stays exact', async () => {
    mount(true);
    const toggle = await screen.findByTestId('terse-switch');
    expect(toggle.getAttribute('aria-checked')).toBe('true');
    expect(toggle.textContent).toMatch(/never shortened/i);
    expect(toggle.textContent).toMatch(/warnings stay in full/i);
  });

  it('turns on with only the terse field, then back off', async () => {
    const calls = mount(false);
    const toggle = await screen.findByTestId('terse-switch');
    expect(toggle.getAttribute('aria-checked')).toBe('false');
    await userEvent.click(toggle);
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(JSON.parse(calls[0].body)).toEqual({ terse: true });
    await waitFor(() => expect(screen.getByTestId('terse-switch').getAttribute('aria-checked')).toBe('true'));
    await userEvent.click(screen.getByTestId('terse-switch'));
    await waitFor(() => expect(calls).toHaveLength(2));
    expect(JSON.parse(calls[1].body)).toEqual({ terse: false });
  });

  it('shows nothing until the value is known', () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(() => {})));
    render(
      <QueryClientProvider client={new QueryClient()}>
        <TerseSetting />
      </QueryClientProvider>,
    );
    expect(screen.queryByTestId('terse-switch')).toBeNull();
  });
});
