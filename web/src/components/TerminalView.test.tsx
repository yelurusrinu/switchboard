/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

// xterm draws on a canvas jsdom does not have; the header is what is tested.
vi.mock('@xterm/xterm', () => ({
  // Any method is a no-op that returns a disposable.
  Terminal: function Terminal() {
    return new Proxy({ cols: 80, rows: 24, options: {} } as Record<string, unknown>, {
      get: (target, key) => (key in target ? target[key as string] : () => ({ dispose() {} })),
    });
  },
}));
vi.mock('@xterm/addon-fit', () => ({ FitAddon: class { fit() {} } }));
vi.mock('@xterm/xterm/css/xterm.css', () => ({}));

import { TerminalView } from './TerminalView';

afterEach(() => vi.unstubAllGlobals());

describe('TerminalView as a session (T5)', () => {
  it('renames through the session endpoint and shows open tasks', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string | undefined });
      if (url.includes('/tasks')) {
        return new Response(JSON.stringify({ items: [{ id: 't1', sessionId: 's1', title: 'check build', status: 'open', source: 'user' }] }), { status: 200 });
      }
      return new Response(JSON.stringify({ renamed: true }), { status: 200 });
    }));
    vi.stubGlobal('WebSocket', class { close() {} addEventListener() {} set onopen(_: unknown) {} set onmessage(_: unknown) {} set onclose(_: unknown) {} set binaryType(_: unknown) {} });
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <TerminalView sessionId="s1" title="e2e" workingDir="/ws/e2e" confined mechanism="sandbox-exec" />
      </QueryClientProvider>,
    );

    expect(await screen.findByRole('button', { name: 'Tasks' })).toBeTruthy();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Tasks' }).textContent).toContain('1'));

    fireEvent.click(screen.getByText('e2e'));
    const input = screen.getByLabelText('Terminal name');
    fireEvent.change(input, { target: { value: 'build shell' } });
    fireEvent.submit(input.closest('form')!);
    await waitFor(() => expect(calls.some((c) => c.url.includes('/sessions/s1/rename') && c.body?.includes('build shell'))).toBe(true));
  });
});
