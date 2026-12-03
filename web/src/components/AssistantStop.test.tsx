/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';

// While the pet works on a question, its send button is Stop. Clicking it cancels the request (the server ends
// the model run with it), says "Stopped.", and gives the Ask button back.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

/** The model call hangs until the request is cancelled, like a slow answer. */
function stub() {
  const calls = { asked: 0, aborted: 0 };
  vi.stubGlobal('webkit', { messageHandlers: { petAsk: { postMessage: async () => '' }, pet: { postMessage: () => undefined } } });
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    if (String(url).includes('/speech/status')) return Promise.resolve(new Response(JSON.stringify({ available: false }), { status: 200 }));
    if (String(url).endsWith('/assistant')) {
      calls.asked++;
      return new Promise<Response>((_res, rej) => {
        init?.signal?.addEventListener('abort', () => {
          calls.aborted++;
          rej(new DOMException('Aborted', 'AbortError'));
        });
      });
    }
    return Promise.resolve(new Response('{}', { status: 200 }));
  }));
  return calls;
}

async function ask(text: string) {
  render(<QueryClientProvider client={new QueryClient()}><Assistant embedded /></QueryClientProvider>);
  const box = (await screen.findByLabelText('Ask the assistant')) as HTMLTextAreaElement;
  fireEvent.change(box, { target: { value: text } });
  fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
  return box;
}

describe('stopping the pet while it works', () => {
  it('shows Stop in place of Ask while a question is being answered', async () => {
    stub();
    await ask('what is waiting');
    expect(await screen.findByTestId('assistant-stop')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Ask' })).toBeNull();
  });

  it('Stop cancels the request, says Stopped, and brings Ask back', async () => {
    const calls = stub();
    await ask('what is waiting');
    fireEvent.click(await screen.findByTestId('assistant-stop'));
    await waitFor(() => expect(calls.aborted).toBe(1));
    expect(await screen.findByText('Stopped.')).toBeTruthy();
    expect(screen.queryByTestId('assistant-stop')).toBeNull();
    expect(screen.getByRole('button', { name: 'Ask' })).toBeTruthy();
    // A stop is not an error.
    expect(screen.queryByText(/did not work|could not/i)).toBeNull();
  });

  it('can ask again after a stop', async () => {
    const calls = stub();
    const box = await ask('first');
    fireEvent.click(await screen.findByTestId('assistant-stop'));
    await screen.findByText('Stopped.');
    fireEvent.change(box, { target: { value: 'second' } });
    fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
    await waitFor(() => expect(calls.asked).toBe(2));
    expect(await screen.findByTestId('assistant-stop')).toBeTruthy();
  });
});
