import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';

afterEach(() => vi.unstubAllGlobals());

// jsdom has no layout, so the scroll numbers are set by hand on the real element.
function setScroll(el: HTMLElement, o: { scrollHeight: number; clientHeight: number; scrollTop: number }) {
  for (const [k, v] of Object.entries(o)) Object.defineProperty(el, k, { configurable: true, writable: true, value: v });
}

function mount() {
  const history = Array.from({ length: 12 }, (_, i) => ({ id: `m${i}`, role: i % 2 ? 'assistant' : 'user', text: `Message ${i}` }));
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/assistant/history')) return new Response(JSON.stringify({ messages: history, updatedAt: '' }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Assistant /></QueryClientProvider>);
  fireEvent.click(screen.getByTestId('assistant-launcher'));
}

describe('the pet chat scroll-down button', () => {
  it('is hidden at the latest message, shows once scrolled up, and a tap goes to the end', async () => {
    mount();
    const scroll = await screen.findByTestId('assistant-scroll');
    const scrollTo = vi.fn();
    (scroll as unknown as { scrollTo: unknown }).scrollTo = scrollTo;
    // jsdom cannot scroll, so the position is set by hand. At the end: no button, even after the
    // chat's own re-read of the position (80 ms after messages arrive).
    setScroll(scroll, { scrollHeight: 2000, clientHeight: 400, scrollTop: 1600 });
    fireEvent.scroll(scroll);
    await new Promise((r) => setTimeout(r, 250));
    expect(screen.queryByTestId('assistant-scroll-down')).toBeNull();
    // Scrolled up, far from the end.
    setScroll(scroll, { scrollHeight: 2000, clientHeight: 400, scrollTop: 100 });
    fireEvent.scroll(scroll);
    const btn = await screen.findByTestId('assistant-scroll-down');
    fireEvent.click(btn);
    expect(scrollTo).toHaveBeenCalledWith({ top: 2000, behavior: 'smooth' });
    // Back at the end: it goes away.
    setScroll(scroll, { scrollHeight: 2000, clientHeight: 400, scrollTop: 1600 });
    fireEvent.scroll(scroll);
    await waitFor(() => expect(screen.queryByTestId('assistant-scroll-down')).toBeNull());
  });

  it('stays hidden when the conversation is only a little above the end', async () => {
    mount();
    const scroll = await screen.findByTestId('assistant-scroll');
    setScroll(scroll, { scrollHeight: 1000, clientHeight: 400, scrollTop: 570 });
    fireEvent.scroll(scroll);
    await new Promise((r) => setTimeout(r, 250));
    expect(screen.queryByTestId('assistant-scroll-down')).toBeNull();
  });
});
