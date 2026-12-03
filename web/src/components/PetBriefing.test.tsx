/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { PetMemorySection } from './PetMemorySection';

// The morning briefing as the person meets it: the pet shows it once, it waits behind
// anything that needs an answer, it is kept in the chat, closing it marks it seen, and
// the settings change what the server does.

const brief = { day: '2026-10-23', text: 'Good morning, B.\n\n- Standup at 10:00\n- 2 urgent in your Inbox', source: 'morning', createdAt: '2026-10-23T03:30:00Z', seen: false };
let unseen: typeof brief | null = brief;
let settings = { on: true, time: '09:00' };
let calls: { url: string; method: string; body?: unknown }[] = [];
let sizes: string[] = [];
let waitingAnswer = false;

function stub() {
  calls = [];
  sizes = [];
  vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: (m: { action: string; size?: string }) => m.action === 'size' && sizes.push(m.size ?? '') }, petAsk: { postMessage: async (m: { op: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Inbox', focus: '', context: {}, suggestions: [], actions: [] }) : 'ok') } } });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ url, method, body });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/pet/briefing') && method === 'GET') return ok({ today: unseen, unseen, settings });
    if (url.endsWith('/pet/briefing') && method === 'POST') { unseen = { ...brief, source: 'asked', createdAt: '2026-10-23T05:00:00Z', text: 'Here you go.' }; return ok(unseen); }
    if (url.endsWith('/pet/briefing/seen')) { unseen = null; return ok({ seen: true }); }
    if (url.endsWith('/pet/briefing/settings')) { settings = { ...settings, ...body }; return ok(settings); }
    if (url.includes('/speech/status')) return ok({ available: false });
    if (url.endsWith('/assistant/history')) return ok(method === 'GET' ? { messages: [] } : { saved: true });
    if (url.endsWith('/assistant') && method === 'POST') {
      if (waitingAnswer) await new Promise((r) => setTimeout(r, 200));
      return ok({ reply: 'The answer.', actions: [], tookMs: 1 });
    }
    if (url.endsWith('/inbox')) return ok({ available: true, items: [], sources: [] });
    if (url.includes('/calendar/now')) return ok({ event: null });
    return ok({});
  }));
}
const wrap = (ui: React.ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);
const tap = (el: HTMLElement) => {
  fireEvent(el, new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
  fireEvent(el, new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
};

beforeEach(() => {
  window.localStorage.clear();
  unseen = brief;
  settings = { on: true, time: '09:00' };
  waitingAnswer = false;
});
afterEach(() => (cleanup(), vi.unstubAllGlobals(), vi.useRealTimers()));

describe('the pet shows the morning briefing', () => {
  it('as a card, with the window grown to fit it, and keeps it in the chat', async () => {
    stub();
    wrap(<FloatingPet />);
    const card = await screen.findByTestId('pet-briefing');
    expect(card.textContent).toContain('Good morning');
    expect(screen.getByTestId('pet-briefing-text').textContent).toContain('Standup at 10:00');
    await waitFor(() => expect(sizes.at(-1)).toBe('news'));
    // Kept in the chat as the pet's own message, so closing the card never loses it.
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    await waitFor(() => expect(screen.getByTestId('pet-chat').textContent).toContain('Standup at 10:00'));
  });

  it('closing it tells the server it was seen, and it does not come back', async () => {
    stub();
    wrap(<FloatingPet />);
    fireEvent.click(await screen.findByTestId('pet-briefing-close'));
    await waitFor(() => expect(screen.queryByTestId('pet-briefing')).toBeNull());
    expect(calls.some((c) => c.url.endsWith('/pet/briefing/seen') && (c.body as { day: string }).day === '2026-10-23')).toBe(true);
    await waitFor(() => expect(sizes.at(-1)).toBe('small'));
  });

  it('Open chat marks it seen and opens the chat', async () => {
    stub();
    wrap(<FloatingPet />);
    fireEvent.click(await screen.findByTestId('pet-briefing-chat'));
    await screen.findByTestId('pet-chat');
    expect(calls.some((c) => c.url.endsWith('/pet/briefing/seen'))).toBe(true);
    expect(screen.queryByTestId('pet-briefing')).toBeNull();
  });

  it('shows nothing when there is no new briefing', async () => {
    unseen = null;
    stub();
    wrap(<FloatingPet />);
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/pet/briefing'))).toBe(true));
    expect(screen.queryByTestId('pet-briefing')).toBeNull();
  });

  it('waits behind an answer to your own question, then appears', async () => {
    stub();
    waitingAnswer = true;
    // Hold the briefing back until the page has asked, so the question is in flight first.
    const real = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
    const orig = real.getMockImplementation() as (u: string, i?: RequestInit) => Promise<Response>;
    let release: () => void = () => {};
    const gate = new Promise<void>((r) => (release = r));
    real.mockImplementation(async (u: string, i?: RequestInit) => {
      if (String(u).endsWith('/pet/briefing') && (i?.method ?? 'GET') === 'GET') await gate;
      return orig(u, i);
    });
    wrap(<FloatingPet />);
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    fireEvent.change(await screen.findByLabelText('Ask the assistant'), { target: { value: 'what is on?' } });
    fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
    tap(screen.getByTestId('pet-button'));
    await waitFor(() => expect(screen.queryByTestId('pet-chat')).toBeNull());
    act(() => release());
    // The answer comes first, as its popup; the briefing does not cover it.
    await screen.findByTestId('answer-popup');
    expect(screen.queryByTestId('pet-briefing')).toBeNull();
    fireEvent.click(screen.getByTestId('answer-popup-close'));
    await screen.findByTestId('pet-briefing');
  });
});

describe('the briefing settings', () => {
  it('switch it off, change the time, and ask for one now', async () => {
    stub();
    wrap(<PetMemorySection />);
    const box = await screen.findByTestId('pet-briefing-settings');
    expect((screen.getByTestId('briefing-on') as HTMLInputElement).checked).toBe(true);
    expect((screen.getByTestId('briefing-time') as HTMLInputElement).value).toBe('09:00');
    fireEvent.click(screen.getByTestId('briefing-on'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/settings') && (c.body as { on: boolean }).on === false)).toBe(true));
    await waitFor(() => expect((screen.getByTestId('briefing-time') as HTMLInputElement).disabled).toBe(true));
    fireEvent.click(screen.getByTestId('briefing-on'));
    await waitFor(() => expect((screen.getByTestId('briefing-time') as HTMLInputElement).disabled).toBe(false));
    const time = screen.getByTestId('briefing-time');
    fireEvent.change(time, { target: { value: '07:45' } });
    fireEvent.blur(time);
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/settings') && (c.body as { time: string }).time === '07:45')).toBe(true));
    fireEvent.click(screen.getByTestId('briefing-now'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/pet/briefing') && c.method === 'POST')).toBe(true));
    await waitFor(() => expect(box.textContent).toContain('Made. Your pet shows it now.'));
  });
});
