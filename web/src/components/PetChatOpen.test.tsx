import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';

/**
 * While you are in the pet's chat, a card for the same thing is not shown beside it. What is only
 * information (a routine that ended, a draft that is ready, the morning briefing) is put in the chat,
 * once, and its card is dropped, so closing the chat does not bring it back as a bubble you already read.
 * What needs your answer (an approval, an agent's question) is NOT swallowed: it waits and shows.
 */

beforeEach(() => localStorage.clear());

// Beside the pet = outside the chat. The same card may be a message inside the chat (with its buttons).
const besideThePet = (testId: string) => Array.from(document.querySelectorAll(`[data-testid="${testId}"]`)).filter((el) => !el.closest('[data-testid="pet-chat"]'));
afterEach(() => vi.unstubAllGlobals());

const tap = (el: HTMLElement) => {
  fireEvent(el, new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
  fireEvent(el, new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
};

const run = { id: 'run1', routineId: 'r', itemId: 'gmail-1', subject: 'Invoice from Asha', state: 'draft_ready', startedAt: '2026-11-10T05:00:00Z', seen: false, routineName: 'Invoices' };
const draft = { itemId: 'gmail-2', subject: 'Re: Friday', to: 'asha@x.in', at: '2026-11-10T05:00:00Z' };
const ask = { sessionId: 's1', title: 'EPFO Debug', question: 'Deactivate the IAM user?', at: '2026-11-10T05:00:00Z' };

function mount(opts: { routines?: unknown[]; drafts?: unknown[]; asks?: unknown[]; approvals?: unknown[] }) {
  const calls: { url: string; method: string }[] = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: () => undefined },
      petAsk: { postMessage: async (m: { op: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Home', context: {}, suggestions: [], actions: [] }) : 'ok') },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET' });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/pet/routines')) return ok({ items: opts.routines ?? [] });
    if (url.endsWith('/pet/drafts')) return ok({ items: opts.drafts ?? [] });
    if (url.endsWith('/pet/asks')) return ok({ items: opts.asks ?? [] });
    if (url.endsWith('/mcp/approvals')) return ok({ items: opts.approvals ?? [] });
    if (url.includes('/pet/briefing')) return ok({ today: null, unseen: null, settings: {} });
    if (url.includes('/speech/status')) return ok({ available: false });
    if (url.endsWith('/inbox')) return ok({ available: false });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><FloatingPet /></QueryClientProvider>);
  return calls;
}

describe('the pet chat is open: no card for the same thing', () => {
  it('a routine that ended goes into the chat, and its card does not come back when the chat is closed', async () => {
    const calls = mount({ routines: [run] });
    // The chat is opened first (you are already talking to the pet), then the routine ends.
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/routines/run1'))).toBe(true));
    expect(besideThePet('pet-routine')).toHaveLength(0);
    // The chat has it, as a message.
    expect((await screen.findByTestId('pet-chat')).textContent).toContain('Invoice from Asha');
  });

  it('a draft that is ready is kept in the chat and its card dropped', async () => {
    const calls = mount({ drafts: [draft] });
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/drafts/gmail-2'))).toBe(true));
    expect(besideThePet('pet-draft')).toHaveLength(0);
    expect((await screen.findByTestId('pet-chat')).textContent).toContain('Re: Friday');
  });

  it('a card that is up when you open the chat does not come back when you close it', async () => {
    mount({ routines: [run] });
    expect(await screen.findByTestId('pet-routine')).toBeTruthy();
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    tap(screen.getByTestId('pet-button'));
    await waitFor(() => expect(screen.queryByTestId('pet-chat')).toBeNull());
    await new Promise((r) => setTimeout(r, 200));
    expect(screen.queryByTestId('pet-routine')).toBeNull();
  });

  it('with the chat closed, the same routine does show its card (nothing is lost by the rule)', async () => {
    mount({ routines: [run] });
    expect(await screen.findByTestId('pet-routine')).toBeTruthy();
  });

  it('an approval is not swallowed by the chat: it still needs your yes, and shows when the chat closes', async () => {
    const calls = mount({ approvals: [{ id: 'appr_1', clientId: 'c', client: 'Claude', tool: 'send_reply', summary: 'Reply to Asha', status: 'pending', createdAt: '' }] });
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await new Promise((r) => setTimeout(r, 200));
    expect(calls.some((c) => c.method !== 'GET' && c.url.includes('/mcp/approvals'))).toBe(false);
    tap(screen.getByTestId('pet-button'));
    expect(await screen.findByTestId('pet-approval')).toBeTruthy();
  });

  it('an agent\'s question is not lost: it is in the chat with its buttons (and no longer pops up when the chat closes)', async () => {
    mount({ asks: [ask] });
    tap(screen.getByTestId('pet-button'));
    const chat = await screen.findByTestId('pet-chat');
    await waitFor(() => expect(chat.querySelector('[data-testid="pet-chat-card"] [data-testid="pet-ask"]')).toBeTruthy());
    expect(besideThePet('pet-ask')).toHaveLength(0);
  });
});

describe('the pet chat shows the same card, with its buttons, and no bubble while it is open', () => {
  it('a question put in the chat has its answer buttons there, and does not come back beside the pet when the chat closes', async () => {
    const calls = mount({ asks: [{ ...ask, options: ['Yes', 'No'] }] });
    expect(await screen.findByTestId('pet-ask')).toBeTruthy();
    tap(screen.getByTestId('pet-button'));
    const chat = await screen.findByTestId('pet-chat');
    // The same card is a message in the chat, with its buttons: not only the words.
    await waitFor(() => expect(chat.querySelector('[data-testid="pet-chat-card"] [data-testid="pet-ask"]')).toBeTruthy());
    // It was put away on the server (the chat has it), so closing the chat does not bring a bubble back.
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.includes('/pet/asks'))).toBe(true));
    tap(screen.getByTestId('pet-button'));
    await waitFor(() => expect(screen.queryByTestId('pet-chat')).toBeNull());
    await new Promise((r) => setTimeout(r, 200));
    expect(screen.queryByTestId('pet-ask')).toBeNull();
  });

  it('a routine that ended is a card with its buttons in the chat', async () => {
    mount({ routines: [run] });
    tap(screen.getByTestId('pet-button'));
    const chat = await screen.findByTestId('pet-chat');
    await waitFor(() => expect(chat.querySelector('[data-testid="pet-chat-card"] [data-testid="pet-routine"]')).toBeTruthy());
    // Inside the chat: no tail pointing at the pet.
    expect(chat.querySelector('[data-testid="pet-chat-card"] [data-testid="pet-card-tail"]')).toBeNull();
  });

  it('an approval waiting for you has its Approve and Decline in the chat', async () => {
    mount({ approvals: [{ id: 'appr_1', clientId: 'c', client: 'Claude', tool: 'send_reply', summary: 'Reply to Asha', status: 'pending', createdAt: '' }] });
    tap(screen.getByTestId('pet-button'));
    const chat = await screen.findByTestId('pet-chat');
    await waitFor(() => expect(chat.querySelector('[data-testid="pet-chat-card"] [data-testid="pet-approval"]')).toBeTruthy());
    // Still not beside the pet while the chat is open.
    expect(document.querySelectorAll('[data-testid="pet-approval"]').length).toBe(1);
  });

  it('a bubble from the Mac shell never shows over the open chat: it goes in the chat only', async () => {
    mount({});
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    const w = window as unknown as { __petState: (s: { bubble?: string | null }) => void };
    // Watched from the moment it arrives: even for one instant it must not be drawn (the chat's own clean-up would hide a late one).
    let seen = false;
    const watch = new MutationObserver(() => { if (document.querySelector('[data-testid="pet-bubble"]')) seen = true; });
    watch.observe(document.body, { childList: true, subtree: true });
    act(() => w.__petState({ bubble: 'Copilot: ask about the budget' }));
    await new Promise((r) => setTimeout(r, 100));
    watch.disconnect();
    expect(seen).toBe(false);
    expect(screen.queryByTestId('pet-bubble')).toBeNull();
    expect((await screen.findByTestId('pet-chat')).textContent).toContain('ask about the budget');
    // Closed: nothing is left to come back as a bubble.
    tap(screen.getByTestId('pet-button'));
    await waitFor(() => expect(screen.queryByTestId('pet-chat')).toBeNull());
    await new Promise((r) => setTimeout(r, 100));
    expect(screen.queryByTestId('pet-bubble')).toBeNull();
  });
});
