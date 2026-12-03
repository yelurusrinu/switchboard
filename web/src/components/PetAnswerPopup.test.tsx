/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { sayInChat } from '../lib/petNotes';

beforeEach(() => window.localStorage.clear());
afterEach(() => (cleanup(), vi.unstubAllGlobals()));

// The floating pet: a question asked and then the chat closed is still
// answered, as a popup with its buttons; and what the pet showed as a popup is
// kept in the chat as its own message.
function stub(opts: { reply: string; actions?: unknown[]; delayMs?: number; kept?: unknown[] }) {
  const sizes: string[] = [];
  const saved: unknown[][] = [];
  const ran: string[] = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: (m: { action: string; size?: string }) => m.action === 'size' && sizes.push(m.size ?? '') },
      petAsk: {
        postMessage: async (m: { op: string; type?: string }) => {
          if (m.op === 'snapshot') return JSON.stringify({ page: 'Inbox', focus: 'Priya: Renewal', context: {}, suggestions: [], actions: [{ type: 'inbox.reply', description: 'Reply', confirm: true }] });
          if (m.op === 'run') return (ran.push(m.type ?? ''), 'Sent');
          return 'ok';
        },
      },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.includes('/speech/status')) return ok({ available: false });
    if (url.endsWith('/assistant/history') && (init?.method ?? 'GET') === 'GET') return ok({ messages: opts.kept ?? [] });
    if (url.endsWith('/assistant/history')) return (saved.push(JSON.parse(String(init!.body)).messages), ok({ saved: true }));
    if (url.endsWith('/assistant')) {
      if (opts.delayMs) await new Promise((r) => setTimeout(r, opts.delayMs));
      return ok({ reply: opts.reply, actions: opts.actions ?? [], tookMs: 5 });
    }
    return ok({});
  }));
  return { sizes, saved, ran };
}
const tap = (el: HTMLElement) => {
  fireEvent(el, new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
  fireEvent(el, new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
};
const renderPet = () => render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
const ask = async (q: string) => {
  fireEvent.change(await screen.findByLabelText('Ask the assistant'), { target: { value: q } });
  fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
};

describe('the pet answers after you close it', () => {
  it('shows the answer as a popup, wrapped, with the window grown to fit it', async () => {
    const long = 'The renewal is due on Friday. '.repeat(30);
    const { sizes } = stub({ reply: long, delayMs: 150 });
    renderPet();
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await ask('what is the status of the renewal');
    // Close it while it thinks.
    tap(screen.getByTestId('pet-button'));
    await waitFor(() => expect(screen.queryByTestId('pet-chat')).toBeNull());
    // The answer arrives anyway, as a popup, and the window grows for it.
    const popup = await screen.findByTestId('answer-popup');
    expect(popup.textContent).toContain('The renewal is due on Friday.');
    expect(popup.textContent).toContain('You asked: what is the status of the renewal');
    // The whole popup scrolls as one (PetCardShell), capped at the window's height.
    expect(screen.getByTestId('pet-card-scroll').className).toContain('max-h-[calc(100vh');
    expect(screen.getByTestId('pet-card-scroll').contains(screen.getByTestId('answer-popup-actions'))).toBe(true);
    await waitFor(() => expect(sizes.at(-1)).toBe('news'));
    // Closing the popup puts the pet back to its small size.
    fireEvent.click(screen.getByTestId('answer-popup-close'));
    await waitFor(() => expect(screen.queryByTestId('answer-popup')).toBeNull());
    await waitFor(() => expect(sizes.at(-1)).toBe('small'));
  });

  it('puts what needs a yes (an email to send) in the popup, with its buttons, and runs it there', async () => {
    const { ran } = stub({
      reply: 'Here is the reply to Priya.',
      actions: [{ type: 'inbox.reply', params: { id: 'gmail-thread-1', text: 'Thanks, Friday works.' }, label: 'Reply to Priya' }],
      delayMs: 100,
    });
    renderPet();
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await ask('reply to Priya that Friday works');
    tap(screen.getByTestId('pet-button'));
    const popup = await screen.findByTestId('answer-popup');
    expect(popup.textContent).toContain('Reply to Priya');
    expect(popup.querySelector('textarea')?.value).toBe('Thanks, Friday works.');
    const send = Array.from(popup.querySelectorAll('button')).find((b) => b.textContent === 'Send')!;
    expect(Array.from(popup.querySelectorAll('button')).some((b) => b.textContent === 'Skip')).toBe(true);
    fireEvent.click(send);
    await waitFor(() => expect(ran).toContain('inbox.reply'));
    await waitFor(() => expect(screen.getByTestId('answer-popup').textContent).toContain('✓'));
  });

  it('keeps the popup up while something waits for your yes, and not for a plain answer after a while', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      stub({ reply: 'A plain answer.' });
      renderPet();
      tap(screen.getByTestId('pet-button'));
      await screen.findByTestId('pet-chat');
      await ask('hello');
      tap(screen.getByTestId('pet-button'));
      await screen.findByTestId('answer-popup');
      await act(async () => void vi.advanceTimersByTime(26_000));
      await waitFor(() => expect(screen.queryByTestId('answer-popup')).toBeNull());
    } finally {
      vi.useRealTimers();
    }
  });

  it('opens the chat from the popup', async () => {
    stub({ reply: 'Done thinking.' });
    renderPet();
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await ask('hello');
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('answer-popup');
    fireEvent.click(screen.getByTestId('answer-popup-open'));
    expect(await screen.findByTestId('pet-chat')).toBeTruthy();
    expect(screen.queryByTestId('answer-popup')).toBeNull();
  });
});

describe('what the pet showed is kept in its chat', () => {
  it('adds a popup to the history as an assistant message, once, and keeps it', async () => {
    const { saved } = stub({ reply: 'x', kept: [{ role: 'user', text: 'earlier', asked: { id: 1, providerId: 'app', page: 'Inbox' } }, { role: 'assistant', text: 'earlier answer', asked: { id: 1, providerId: 'app', page: 'Inbox' } }] });
    renderPet();
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await screen.findByText('earlier answer');
    act(() => sayInChat({ id: 'news:gmail-thread-9', text: '**Priya**\n\nThe contract needs a signature by Friday.' }));
    // The same popup again does not add a second copy.
    act(() => sayInChat({ id: 'news:gmail-thread-9', text: '**Priya**\n\nThe contract needs a signature by Friday.' }));
    await waitFor(() => expect(screen.getAllByText(/needs a signature by Friday/).length).toBe(1));
    // It sits after what was already there, and is saved with the chat.
    await waitFor(() => {
      const last = saved.at(-1) as { role: string; text: string; note?: string }[] | undefined;
      expect(last?.map((m) => m.role)).toEqual(['user', 'assistant', 'assistant']);
      expect(last?.at(-1)?.note).toBe('news:gmail-thread-9');
    });
  });

  it('keeps a bubble the shell showed (a call offer, a copilot answer)', async () => {
    const { saved } = stub({ reply: 'x' });
    renderPet();
    await act(async () => void (window as unknown as { __petState: (s: { bubble: string }) => void }).__petState({ bubble: 'Suggested answer: ask about the timeline.' }));
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await screen.findByText(/Suggested answer: ask about the timeline\./);
    await waitFor(() => expect((saved.at(-1) as { text: string }[] | undefined)?.some((m) => m.text.includes('Suggested answer'))).toBe(true));
  });
});

// The pet window is too short for an answer and a meeting card together: the
// answer to your own question comes first, and the meeting card waits behind it.
describe('an answer popup comes before other cards', () => {
  it('holds the meeting card while the answer shows, and brings it back after', async () => {
    const soon = new Date(Date.now() + 2 * 60_000).toISOString();
    stub({ reply: 'Here is your answer.' });
    const base = globalThis.fetch as (url: string, init?: RequestInit) => Promise<Response>;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => (url.includes('/calendar/now') ? new Response(JSON.stringify({ event: { id: 'e1', title: 'Standup', start: soon, end: soon, attendees: [] } }), { status: 200 }) : base(url, init))));
    renderPet();
    await screen.findByTestId('pet-meeting');
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await ask('what is the plan');
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('answer-popup');
    expect(screen.queryByTestId('pet-meeting')).toBeNull();
    fireEvent.click(screen.getByTestId('answer-popup-close'));
    await waitFor(() => expect(screen.getByTestId('pet-meeting')).toBeTruthy());
  });
});
