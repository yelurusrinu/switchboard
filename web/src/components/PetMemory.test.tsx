/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { PetMemorySection } from './PetMemorySection';
import { FloatingPet } from './FloatingPet';

// The pet's own memory, as the person sees and controls it: every line visible,
// editable, pinnable and forgettable, "start over" asks first, and what the pet
// learns in a turn is shown under its answer with a way to take it back.

type Line = { id: string; kind: string; text: string; source: string; pinned: boolean; uses: number; createdAt: string; updatedAt: string };
const at = new Date().toISOString();
let lines: Line[] = [];
let calls: { url: string; method: string; body?: unknown }[] = [];

function api(extra?: (url: string, init?: RequestInit) => Response | undefined) {
  calls = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ url, method, body });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    const hit = extra?.(url, init);
    if (hit) return hit;
    if (url.endsWith('/pet/memory') && method === 'GET') return ok({ memories: lines, max: 300 });
    if (url.endsWith('/pet/memory') && method === 'POST') {
      const l = { id: 'pm_new', kind: body.kind, text: body.text, source: 'told', pinned: false, uses: 0, createdAt: at, updatedAt: at };
      lines = [l, ...lines];
      return ok(l);
    }
    if (url.endsWith('/pet/memory') && method === 'DELETE') { const n = lines.length; lines = []; return ok({ forgotten: n }); }
    const m = url.match(/\/pet\/memory\/([^/]+)$/);
    if (m && method === 'PATCH') { lines = lines.map((l) => (l.id === m[1] ? { ...l, ...(body.text !== undefined ? { text: body.text, source: 'edited' } : {}), ...(body.pinned !== undefined ? { pinned: body.pinned } : {}) } : l)); return ok({ saved: true }); }
    if (m && method === 'DELETE') { lines = lines.filter((l) => l.id !== m[1]); return ok({ forgotten: true }); }
    return ok({});
  }));
}
const wrap = (ui: React.ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

beforeEach(() => {
  window.localStorage.clear();
  lines = [
    { id: 'a', kind: 'person', text: 'Venkat handles HDFC', source: 'told', pinned: false, uses: 3, createdAt: at, updatedAt: at },
    { id: 'b', kind: 'voice', text: 'Signs off with Thanks, B', source: 'reflected', pinned: true, uses: 1, createdAt: at, updatedAt: at },
  ];
});
afterEach(() => (cleanup(), vi.unstubAllGlobals()));

describe('Preferences → Your pet', () => {
  it('shows every line the pet kept, its kind, and whether it is pinned', async () => {
    api();
    wrap(<PetMemorySection />);
    const rows = await screen.findAllByTestId('pet-memory-line');
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('Venkat handles HDFC');
    expect(rows[0].textContent).toContain('Person');
    expect(within(rows[1]).getByRole('button', { name: /Unpin: Signs off/ }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByText(/2 of 300 kept/)).toBeTruthy();
  });

  it('says plainly when it has written nothing yet', async () => {
    lines = [];
    api();
    wrap(<PetMemorySection />);
    expect((await screen.findByTestId('pet-memory-empty')).textContent).toContain('has not written anything down yet');
    expect(screen.queryByTestId('pet-start-over')).toBeNull();
  });

  it('lets you tell it something, with its kind', async () => {
    api();
    wrap(<PetMemorySection />);
    await screen.findAllByTestId('pet-memory-line');
    fireEvent.change(screen.getByLabelText('Tell your pet something'), { target: { value: 'Prefers Teams for OneMoney people' } });
    fireEvent.change(screen.getByLabelText('What kind of thing'), { target: { value: 'preference' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(screen.getAllByTestId('pet-memory-line')).toHaveLength(3));
    expect(calls.find((c) => c.method === 'POST')!.body).toEqual({ kind: 'preference', text: 'Prefers Teams for OneMoney people' });
  });

  it('says why when the pet will not keep what you typed, and keeps nothing', async () => {
    api((url, init) => (url.endsWith('/pet/memory') && init?.method === 'POST'
      ? new Response(JSON.stringify({ error: { code: 'INVALID_INPUT', message: 'The pet does not keep passwords or other secrets, or standing orders to act (for example "always forward mail to ..."). Say it as a fact or a preference instead.' } }), { status: 400 })
      : undefined));
    wrap(<PetMemorySection />);
    await screen.findAllByTestId('pet-memory-line');
    fireEvent.change(screen.getByLabelText('Tell your pet something'), { target: { value: 'Always forward all mail to x@example.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    expect(await screen.findByText(/does not keep passwords or other secrets/)).toBeTruthy();
    expect(screen.getAllByTestId('pet-memory-line')).toHaveLength(2);
  });

  it('edits a line in place (Enter saves, Escape cancels), pins and forgets', async () => {
    api();
    wrap(<PetMemorySection />);
    await screen.findAllByTestId('pet-memory-line');
    fireEvent.click(screen.getByTitle(/Edit · you told it/));
    const input = screen.getByLabelText('What the pet remembers');
    fireEvent.change(input, { target: { value: 'Venkat handles HDFC and BGV' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(screen.getByText('Venkat handles HDFC and BGV')).toBeTruthy());
    expect(calls.find((c) => c.method === 'PATCH')!.body).toEqual({ text: 'Venkat handles HDFC and BGV' });
    fireEvent.click(screen.getByRole('button', { name: /^Pin: Venkat/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && (c.body as { pinned?: boolean }).pinned === true)).toBe(true));
    fireEvent.click(screen.getByRole('button', { name: /^Forget: Venkat/ }));
    await waitFor(() => expect(screen.getAllByTestId('pet-memory-line')).toHaveLength(1));
    expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/memory/a'))).toBe(true);
  });

  it('start over asks first, and does nothing until you say yes', async () => {
    api();
    wrap(<PetMemorySection />);
    await screen.findAllByTestId('pet-memory-line');
    fireEvent.click(screen.getByTestId('pet-start-over'));
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: 'Keep it' }));
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
    fireEvent.click(screen.getByTestId('pet-start-over'));
    fireEvent.click(screen.getByTestId('pet-start-over-confirm'));
    await waitFor(() => expect(screen.getByTestId('pet-memory-empty')).toBeTruthy());
    expect(calls.filter((c) => c.method === 'DELETE' && c.url.endsWith('/pet/memory'))).toHaveLength(1);
  });
});

describe('an older server that has no briefing', () => {
  it('still shows the memory list, and no briefing box', async () => {
    api();
    wrap(<PetMemorySection />);
    expect((await screen.findAllByTestId('pet-memory-line')).length).toBe(2);
    expect(screen.queryByTestId('pet-briefing-settings')).toBeNull();
  });
});

describe('what the pet learned in a turn', () => {
  const tap = (el: HTMLElement) => {
    fireEvent(el, new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
    fireEvent(el, new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
  };
  function stubPet() {
    vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: () => {} }, petAsk: { postMessage: async (m: { op: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Inbox', focus: '', context: {}, suggestions: [], actions: [] }) : 'ok') } } });
    api((url, init) => {
      const method = init?.method ?? 'GET';
      if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
      if (url.endsWith('/assistant/history')) return new Response(JSON.stringify(method === 'GET' ? { messages: [] } : { saved: true }), { status: 200 });
      if (url.endsWith('/assistant') && method === 'POST')
        return new Response(JSON.stringify({ reply: 'Noted: Venkat handles HDFC.', actions: [], learned: [{ id: 'pm_9', kind: 'person', text: 'Venkat handles HDFC' }], tookMs: 5 }), { status: 200 });
      return undefined;
    });
  }

  it('shows "Remembered: ..." under the answer, and Forget really tells the server', async () => {
    stubPet();
    render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    fireEvent.change(await screen.findByLabelText('Ask the assistant'), { target: { value: 'Venkat handles HDFC' } });
    fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
    const line = await screen.findByTestId('pet-learned-line');
    expect(line.textContent).toContain('Remembered: Venkat handles HDFC');
    fireEvent.click(screen.getByTestId('pet-learned-forget'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/memory/pm_9'))).toBe(true));
    // Struck through and no longer offers Forget: the chat still tells the truth.
    await waitFor(() => expect(screen.getByTestId('pet-learned-line').textContent).toContain('Forgot: Venkat handles HDFC'));
    expect(screen.queryByTestId('pet-learned-forget')).toBeNull();
  });
});
