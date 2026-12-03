/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { WritingSection } from './WritingSection';

afterEach(() => vi.unstubAllGlobals());

function mount(proposals: { text: string }[]) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url: String(url), method: init?.method ?? 'GET', body: init?.body as string });
    if (String(url).endsWith('/writing/style-from-sent')) return new Response(JSON.stringify({ read: 30, used: 20, rules: proposals }), { status: 200 });
    if (String(url).endsWith('/inbox/style') && (init?.method ?? 'GET') === 'POST') return new Response(JSON.stringify({ rules: [{ text: 'Keep it short', at: '' }], added: 1 }), { status: 200 });
    return new Response(JSON.stringify({ rules: [] }), { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><WritingSection /></QueryClientProvider>);
  return calls;
}

describe('Find my habits (from sent mail)', () => {
  it('proposes habits and saves one only when you press Keep', async () => {
    const calls = mount([{ text: 'Keep it short' }, { text: 'Sign off with Thanks' }]);
    fireEvent.click(await screen.findByTestId('style-from-sent-run'));
    await screen.findByTestId('style-proposals');
    // Nothing was saved by finding them.
    expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/inbox/style'))).toBe(false);
    fireEvent.click(screen.getAllByTestId('style-accept')[0]);
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/inbox/style') && JSON.parse(c.body!).rules[0].text === 'Keep it short')).toBe(true));
    await waitFor(() => expect(screen.getAllByTestId('style-accept').length).toBe(1));
    fireEvent.click(screen.getByTestId('style-dismiss'));
    await waitFor(() => expect(screen.queryByTestId('style-proposals')).toBeNull());
    expect(calls.filter((c) => c.method === 'POST' && c.url.endsWith('/inbox/style')).length).toBe(1);
  });

  it('says so when there is nothing to suggest', async () => {
    mount([]);
    fireEvent.click(await screen.findByTestId('style-from-sent-run'));
    expect(await screen.findByTestId('style-from-sent-none')).toBeTruthy();
  });
});
