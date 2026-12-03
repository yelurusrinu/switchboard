import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';

/**
 * "Close all": with several notifications waiting, one button puts every one of them away, whatever kind. Each is only
 * hidden (as its own close does): nothing is sent, answered or declined. A request that needs your yes is not closed
 * by it, and with only one waiting there is no button (its own close is the same thing).
 */
beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

const run = (id: string, subject: string) => ({ id, routineId: 'r', itemId: `gmail-${id}`, subject, state: 'draft_ready', startedAt: '2026-11-12T05:00:00Z', seen: false, routineName: 'Invoices' });
const draft = (id: string, subject: string) => ({ itemId: `gmail-d${id}`, subject, to: 'asha@x.in', at: '2026-11-12T05:00:00Z' });
const ask = (id: string) => ({ sessionId: `s${id}`, title: `Agent ${id}`, question: 'Deactivate the user?', at: `2026-11-12T05:0${id}:00Z` });
const approval = { id: 'appr_1', clientId: 'c', client: 'Claude', tool: 'send_reply', summary: 'Reply to Asha', status: 'pending', createdAt: '' };

type Opts = { routines?: unknown[]; drafts?: unknown[]; asks?: unknown[]; approvals?: unknown[]; edits?: unknown[] };
function mount(o: Opts) {
  const calls: { url: string; method: string }[] = [];
  const gone = new Set<string>();
  vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: () => undefined }, petAsk: { postMessage: async () => 'ok' } } });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method });
    if (method === 'DELETE') gone.add(url);
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    const live = <T extends { id?: string; itemId?: string; sessionId?: string }>(xs: T[] | undefined, route: string) =>
      (xs ?? []).filter((x) => ![...gone].some((g) => g.includes(`${route}/${x.id ?? x.itemId ?? x.sessionId}`)));
    if (url.endsWith('/pet/routines')) return ok({ items: live(o.routines as never[], '/pet/routines') });
    if (url.endsWith('/pet/drafts')) return ok({ items: live(o.drafts as never[], '/pet/drafts') });
    if (url.endsWith('/pet/asks')) return ok({ items: live(o.asks as never[], '/pet/asks') });
    if (url.endsWith('/pet/draft-edits')) return ok({ items: live(o.edits as never[], '/pet/draft-edits') });
    if (url.endsWith('/mcp/approvals')) return ok({ items: o.approvals ?? [] });
    if (url.includes('/pet/briefing')) return ok({ today: null, unseen: null, settings: {} });
    if (url.includes('/speech/status')) return ok({ available: false });
    if (url.endsWith('/inbox')) return ok({ available: false });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><FloatingPet /></QueryClientProvider>);
  return calls;
}

describe('Close all', () => {
  it('is not offered when only one notification is waiting', async () => {
    mount({ routines: [run('1', 'Invoice')] });
    await screen.findByTestId('pet-routine');
    expect(screen.queryByTestId('pet-close-all')).toBeNull();
  });

  it('is offered with several waiting, says how many, and closes all of them, of every kind', async () => {
    const calls = mount({ routines: [run('1', 'Invoice A'), run('2', 'Invoice B')], drafts: [draft('1', 'Re: Friday')], asks: [ask('1'), ask('2')] });
    // The agent's question comes first; behind it: 2 questions + 2 routines + 1 draft = 5 waiting.
    await screen.findByTestId('pet-ask');
    const btn = await screen.findByTestId('pet-close-all');
    expect(btn.textContent).toContain('Close all (5)');
    fireEvent.click(btn);
    await waitFor(() => expect(screen.queryByTestId('pet-ask')).toBeNull());
    // Nothing else takes its place, and the pet is back to its small size.
    await new Promise((r) => setTimeout(r, 300));
    for (const id of ['pet-ask', 'pet-routine', 'pet-draft', 'pet-close-all']) expect(screen.queryByTestId(id), id).toBeNull();
    // Each one was told to the server, as its own close does, so it does not come back at the next look.
    for (const route of ['/pet/asks/s1', '/pet/asks/s2', '/pet/routines/1', '/pet/routines/2', '/pet/drafts/gmail-d1']) {
      expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith(route)), route).toBe(true);
    }
  });

  it('counts cards, not messages: a news card for 5 new messages is one card in the count', async () => {
    // pickNews waits for the first look to be old news, then shows the messages that arrive after it.
    const item = (n: number) => ({ id: `gmail-n${n}`, source: 'gmail', title: `Mail ${n}`, summary: `Mail ${n}`, sender: 'Asha', status: 'pending', read: false, sourceTime: `2026-11-12T05:0${n}:00Z`, conn: 'gmail', triage: { ask: `Asha wants thing ${n}`, urgency: 'high', forMe: true, suggestion: 'reply', updatedAt: '' } });
    let list = [item(0)];
    const calls: string[] = [];
    vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: () => undefined }, petAsk: { postMessage: async () => 'ok' } } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`);
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (new URL(url, 'http://x').pathname.endsWith('/inbox/page')) return ok({ available: true, items: list, total: list.length, offset: 0, limit: 100, days: [], tabs: { all: list.length, you: 0, mentions: 0, other: 0, kinds: {} } });
      if (url.endsWith('/pet/routines')) return ok({ items: [run('1', 'Invoice A')] });
      if (url.includes('/pet/briefing')) return ok({ today: null, unseen: null, settings: {} });
      if (url.includes('/speech/status')) return ok({ available: false });
      return ok({});
    }));
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={qc}><FloatingPet /></QueryClientProvider>);
    await screen.findByTestId('pet-routine');
    // Five messages arrive together.
    list = [1, 2, 3, 4, 5].map(item).concat(list);
    await qc.invalidateQueries({ queryKey: ['inbox'] });
    // The routine card is on top; behind it: 1 routine + 1 news card. (The news card holds 5 messages, but it is one card.)
    const btn = await screen.findByTestId('pet-close-all', {}, { timeout: 4000 });
    expect(btn.textContent).toContain('Close all (2)');
    expect(btn.textContent).not.toContain('(6)');
  });

  it('closes the question about your draft edit too, and tells the server so it does not come back', async () => {
    const edit = { itemId: 'gmail-e1', subject: 'Re: Quote', at: '2026-11-12T05:00:00Z', observations: ['shorter'], questions: [{ q: 'Always shorter?', options: [{ label: 'Yes', rule: 'Keep it short' }, { label: 'Just once' }] }] };
    // A routine card outranks the edit question, and a draft card comes after it: so with no routine, the question
    // is on top and a draft waits behind it.
    const calls = mount({ edits: [edit], drafts: [draft('1', 'Re: Friday')] });
    await screen.findByTestId('pet-draft-edit');
    const btn = await screen.findByTestId('pet-close-all');
    expect(btn.textContent).toContain('Close all (2)');
    fireEvent.click(btn);
    await waitFor(() => expect(screen.queryByTestId('pet-draft-edit')).toBeNull());
    await new Promise((r) => setTimeout(r, 300));
    expect(screen.queryByTestId('pet-draft')).toBeNull();
    expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/draft-edits/gmail-e1'))).toBe(true);
    // Nothing was taught: only "Teach it" does that.
    expect(calls.some((c) => c.url.includes('/answer'))).toBe(false);
  });

  it('closing all does not send, answer or decline anything', async () => {
    const calls = mount({ routines: [run('1', 'A'), run('2', 'B')], drafts: [draft('1', 'C')] });
    await screen.findByTestId('pet-routine');
    fireEvent.click(await screen.findByTestId('pet-close-all'));
    await waitFor(() => expect(screen.queryByTestId('pet-routine')).toBeNull());
    const bad = calls.filter((c) => c.method !== 'GET' && c.method !== 'DELETE');
    expect(bad, JSON.stringify(bad)).toEqual([]);
    expect(calls.some((c) => c.url.includes('/message') || c.url.includes('/mcp/approvals/'))).toBe(false);
  });

  it('the notifications are kept in the chat, so closing them all never loses them', async () => {
    mount({ routines: [run('1', 'Invoice from Asha'), run('2', 'Report for Ravi')] });
    await screen.findByTestId('pet-routine');
    fireEvent.click(await screen.findByTestId('pet-close-all'));
    await waitFor(() => expect(screen.queryByTestId('pet-routine')).toBeNull());
    fireEvent(screen.getByTestId('pet-button'), new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
    fireEvent(screen.getByTestId('pet-button'), new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
    const chat = await screen.findByTestId('pet-chat');
    await waitFor(() => expect(chat.textContent).toContain('Invoice from Asha'));
    expect(chat.textContent).toContain('Report for Ravi');
  });

  it('a request that needs your yes is never closed by it, and the button is not on that card', async () => {
    const calls = mount({ approvals: [approval], routines: [run('1', 'A'), run('2', 'B')] });
    await screen.findByTestId('pet-approval');
    expect(screen.queryByTestId('pet-close-all')).toBeNull();
    expect(calls.some((c) => c.method !== 'GET')).toBe(false);
  });

  it('the bar sits outside the scrolling part, so it stays in view while a long card scrolls', async () => {
    mount({ routines: [run('1', 'A'), run('2', 'B')] });
    await screen.findByTestId('pet-routine');
    const scroll = screen.getByTestId('pet-card-scroll');
    expect(scroll.contains(screen.getByTestId('pet-close-all'))).toBe(false);
    expect(scroll.className).toContain('max-h-[calc(100vh-9.25rem)]');
  });
});
