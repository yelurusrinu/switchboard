/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';
import { copyText } from '../lib/copyText';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  delete (window as unknown as { webkit?: unknown }).webkit;
});

function chatWithOneAnswer() {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/assistant/history'))
      return new Response(JSON.stringify({ messages: [{ role: 'user', text: 'list the voice changes' }, { role: 'assistant', text: '- Hint with **names**\n- Read against the app' }] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient()}><Assistant embedded /></QueryClientProvider>);
}

describe('copying chat messages', () => {
  it('each answer and question has a Copy button that puts its text on the clipboard', async () => {
    const write = vi.fn(async () => undefined);
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: write } });
    chatWithOneAnswer();
    await screen.findByText('Read against the app');
    const buttons = screen.getAllByTestId('chat-copy');
    expect(buttons).toHaveLength(2);
    fireEvent.click(buttons[1]);
    await waitFor(() => expect(write).toHaveBeenCalledWith('- Hint with **names**\n- Read against the app'));
    expect((await screen.findByText('Copied')).textContent).toBe('Copied');
  });

  it('in the Mac pet, copies through the app (the native pasteboard)', async () => {
    const post = vi.fn(async () => 'ok');
    (window as unknown as { webkit: unknown }).webkit = { messageHandlers: { petAsk: { postMessage: post } } };
    expect(await copyText('hello')).toBe(true);
    expect(post).toHaveBeenCalledWith({ op: 'copy', text: 'hello' });
  });
});
