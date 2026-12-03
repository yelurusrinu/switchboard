/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant, fromStored, toStored, type ChatMessage } from './Assistant';

afterEach(() => (cleanup(), vi.unstubAllGlobals()));

/** A server that keeps the chat, like /assistant/history does. */
function server() {
  let kept: unknown[] = [];
  const asked: string[] = [];
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push(`${method} ${url}`);
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/assistant/history') && method === 'GET') return ok({ messages: kept });
    if (url.endsWith('/assistant/history') && method === 'PUT') return ((kept = JSON.parse(String(init!.body)).messages), ok({ saved: true }));
    if (url.endsWith('/assistant/reset')) return ((kept = []), ok({ reset: true }));
    if (url.endsWith('/assistant')) {
      const q = JSON.parse(String(init!.body)).question as string;
      asked.push(q);
      return ok({ reply: `Answer to: ${q}`, actions: [], tookMs: 3 });
    }
    return ok({});
  }));
  return { kept: () => kept, asked, calls };
}

const mount = () => render(<QueryClientProvider client={new QueryClient()}><Assistant /></QueryClientProvider>);

describe('the assistant keeps its chat', () => {
  it('comes back after the window is closed and opened again (a restart)', async () => {
    const s = server();
    mount();
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    const box = await screen.findByLabelText('Ask the assistant');
    fireEvent.change(box, { target: { value: 'what is waiting on me?' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    expect(await screen.findByText('Answer to: what is waiting on me?')).toBeTruthy();
    // Kept on the server, both turns, without the page's live actions.
    await waitFor(() => expect(s.kept()).toMatchObject([
      { role: 'user', text: 'what is waiting on me?' },
      { role: 'assistant', text: 'Answer to: what is waiting on me?' },
    ]));
    expect(JSON.stringify(s.kept())).not.toContain('"actions"');

    // Gone from the screen (as on quitting), then opened again.
    cleanup();
    mount();
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    expect(await screen.findByText('what is waiting on me?')).toBeTruthy();
    expect(screen.getByText('Answer to: what is waiting on me?')).toBeTruthy();
    // And it carries on from there.
    const box2 = screen.getByLabelText('Ask the assistant');
    fireEvent.change(box2, { target: { value: 'and after that?' } });
    fireEvent.keyDown(box2, { key: 'Enter' });
    await waitFor(() => expect(s.kept()).toHaveLength(4));
  });

  it('Start fresh empties it, and it stays empty after reopening', async () => {
    const s = server();
    mount();
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    const box = await screen.findByLabelText('Ask the assistant');
    fireEvent.change(box, { target: { value: 'hello' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await screen.findByText('Answer to: hello');
    fireEvent.click(screen.getByRole('button', { name: 'Start fresh' }));
    await waitFor(() => expect(s.calls.some((c) => c.endsWith('/assistant/reset'))).toBe(true));
    await waitFor(() => expect(s.kept()).toEqual([]));
    cleanup();
    mount();
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    await screen.findByLabelText('Ask the assistant');
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByText('hello')).toBeNull();
  });
});

describe('what is kept', () => {
  it('drops live actions and pending questions, and a running proposal comes back waiting', () => {
    const msgs: ChatMessage[] = [
      { role: 'user', text: 'mark it done', asked: { id: 3, providerId: 'inbox', page: 'Inbox', focus: 'Re: pendency', actions: [{ type: 'inbox.done', description: 'x', run: async () => 'ok' }] } },
      { role: 'assistant', text: 'Shall I?', proposals: [{ type: 'inbox.done', params: { ids: ['a'] }, label: 'Mark done', state: 'running' }] },
      { role: 'user', text: 'still thinking', pending: true },
    ];
    const kept = toStored(msgs);
    expect(kept).toHaveLength(2);
    expect(JSON.stringify(kept)).not.toContain('description');
    const back = fromStored(JSON.parse(JSON.stringify(kept)));
    expect(back[0].asked).toEqual({ id: 3, providerId: 'inbox', page: 'Inbox', focus: 'Re: pendency', actions: [] });
    expect(back[1].proposals?.[0].state).toBe('pending');
    // Anything else is ignored.
    expect(fromStored([null, 5, { role: 'x', text: 'y' }, { role: 'user' }] as unknown[])).toEqual([]);
  });
});
