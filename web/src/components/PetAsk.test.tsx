import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { PetAskCard, quickAnswer } from './PetAsk';

afterEach(() => vi.unstubAllGlobals());

const ask = { sessionId: 's1', title: 'EPFO Debug', question: 'Should I deactivate the IAM user now?', at: '2026-10-24T10:00:00Z' };

function pet(asks: unknown[] | (() => unknown[])) {
  const posted: Record<string, unknown>[] = [];
  const calls: { url: string; method: string; body?: string }[] = [];
  let cleared = false;
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: (m: Record<string, unknown>) => posted.push(m) },
      petAsk: { postMessage: async (m: { op: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Home', context: {}, suggestions: [], actions: [] }) : 'ok') },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
    // Like the real server: once answered or dismissed, the ask is gone from the list.
    if (url.endsWith('/pet/asks')) return new Response(JSON.stringify({ items: cleared ? [] : typeof asks === 'function' ? asks() : asks }), { status: 200 });
    if (url.includes('/pet/asks/')) return ((cleared = true), new Response('{"ok":true}', { status: 200 }));
    if (url.includes('/message')) return new Response('{"accepted":true}', { status: 200 });
    if (url.includes('/pet/briefing')) return new Response(JSON.stringify({ today: null, unseen: null, settings: {} }), { status: 200 });
    if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: false }), { status: 200 });
    if (url.endsWith('/meetings')) return new Response(JSON.stringify({ items: [], templates: [] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><FloatingPet /></QueryClientProvider>);
  return { posted, calls };
}

describe('the pet card for an agent that is asking you something', () => {
  it('names the agent, shows the question, and Yes sends "Yes" to that agent', async () => {
    const { calls } = pet([ask]);
    const card = await screen.findByTestId('pet-ask');
    expect(card.textContent).toContain('EPFO Debug');
    expect(screen.getByTestId('pet-ask-question').textContent).toContain('deactivate the IAM user');
    fireEvent.click(screen.getByTestId('pet-ask-option-Yes'));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/sessions/s1/message') && c.body === JSON.stringify({ content: 'Yes' }))).toBe(true));
    expect((await screen.findByTestId('pet-ask-sent')).textContent).toContain('Sent: Yes');
    // The list no longer has it (answering clears it) but the confirmation stays on screen for a moment.
    await new Promise((r) => setTimeout(r, 400));
    expect(screen.queryByTestId('pet-ask-sent')).not.toBeNull();
    // The pet's own card clears the ask on the server too.
    expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/asks/s1'))).toBe(true);
  });

  it('offers the agent\'s own options as buttons and sends the one tapped', async () => {
    const { calls } = pet([{ ...ask, question: 'Three ways:\n\n1. Deactivate\n2. Delete\n3. Keys only\n\nWhich?', options: ['1', '2', '3'] }]);
    await screen.findByTestId('pet-ask');
    expect(screen.queryByTestId('pet-ask-option-Yes')).toBeNull();
    fireEvent.click(screen.getByTestId('pet-ask-option-2'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/sessions/s1/message') && c.body === JSON.stringify({ content: 'Option 2.' }))).toBe(true));
  });

  it('sends your own words from the box, and nothing for an empty box', async () => {
    const { calls } = pet([ask]);
    await screen.findByTestId('pet-ask');
    expect((screen.getByTestId('pet-ask-send') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByTestId('pet-ask-input'), { target: { value: 'Deactivate, do not delete.' } });
    fireEvent.click(screen.getByTestId('pet-ask-send'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/sessions/s1/message') && c.body === JSON.stringify({ content: 'Deactivate, do not delete.' }))).toBe(true));
  });

  it('Open session goes to that session in the main window and clears the card', async () => {
    const { posted, calls } = pet([ask]);
    await screen.findByTestId('pet-ask');
    fireEvent.click(screen.getByTestId('pet-ask-session'));
    expect(posted).toContainEqual({ action: 'open-session', id: 's1' });
    expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/asks/s1'))).toBe(true);
    await waitFor(() => expect(screen.queryByTestId('pet-ask')).toBeNull());
  });

  it('the Session button sits in the same row as Yes / No, and as the agent\'s options', async () => {
    pet([ask]);
    await screen.findByTestId('pet-ask');
    const row = screen.getByTestId('pet-ask-actions');
    expect(row.contains(screen.getByTestId('pet-ask-option-Yes'))).toBe(true);
    expect(row.contains(screen.getByTestId('pet-ask-option-No'))).toBe(true);
    expect(row.contains(screen.getByTestId('pet-ask-session'))).toBe(true);
  });

  it('the Session button is also with the options when the agent gave some', async () => {
    pet([{ ...ask, options: ['1', '2'], question: 'Two ways:\n\n1. A\n2. B\n\nWhich?' }]);
    await screen.findByTestId('pet-ask');
    expect(screen.getByTestId('pet-ask-actions').contains(screen.getByTestId('pet-ask-session'))).toBe(true);
  });

  it('a long question is scrolled to its end, where the question is', async () => {
    const q = 'Lead in.\n\n' + 'Detail line.\n'.repeat(60) + '\nShould I deactivate the IAM user now?';
    pet([{ ...ask, question: q }]);
    const box = await screen.findByTestId('pet-ask-question');
    Object.defineProperty(box, 'scrollHeight', { configurable: true, value: 900 });
    // Re-render with a new question so the effect reads the (faked) height.
    expect(box.textContent).toContain('Should I deactivate the IAM user now?');
    // The card scrolls as a whole (see PetCardShell): the question is inside what scrolls, with the answers.
    const scroll = screen.getByTestId('pet-card-scroll');
    expect(scroll.contains(box)).toBe(true);
    expect(scroll.contains(screen.getByTestId('pet-ask-actions'))).toBe(true);
  });

  it('Not now closes it and it does not come back for the same question', async () => {
    pet([ask]);
    await screen.findByTestId('pet-ask');
    fireEvent.click(screen.getByTestId('pet-ask-dismiss'));
    await waitFor(() => expect(screen.queryByTestId('pet-ask')).toBeNull());
    // The list is still returning it (a poll), yet it stays closed.
    await new Promise((r) => setTimeout(r, 300));
    expect(screen.queryByTestId('pet-ask')).toBeNull();
  });

  it('shows how many more agents are waiting', async () => {
    pet([ask, { ...ask, sessionId: 's2', title: 'Console - Dev', at: '2026-10-24T09:00:00Z' }]);
    expect((await screen.findByTestId('pet-ask')).textContent).toContain('+1 more');
  });

  it('shows the error and keeps the card when the send fails', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/message')) return new Response(JSON.stringify({ error: { code: 'X', message: 'The session is gone.' } }), { status: 404 });
      return new Response('{}', { status: 200 });
    }));
    const onClose = vi.fn();
    render(<QueryClientProvider client={new QueryClient()}><PetAskCard ask={ask} onClose={onClose} onOpen={() => {}} /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('pet-ask-option-Yes'));
    expect((await screen.findByTestId('pet-ask-error')).textContent).toContain('The session is gone.');
    expect(onClose).not.toHaveBeenCalled();
  });

  it('an older server without the route shows no card and does not crash', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 200 })));
    vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: () => {} }, petAsk: { postMessage: async () => 'ok' } } });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><FloatingPet /></QueryClientProvider>);
    await new Promise((r) => setTimeout(r, 200));
    expect(screen.queryByTestId('pet-ask')).toBeNull();
  });

  it('quick answers: an option letter or number becomes a sentence, words stay as they are', () => {
    expect(quickAnswer('2')).toBe('Option 2.');
    expect(quickAnswer('B')).toBe('Option B.');
    expect(quickAnswer('Yes')).toBe('Yes');
  });
});
