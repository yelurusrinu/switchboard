import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';

afterEach(() => vi.unstubAllGlobals());

function stubShell() {
  const posted: { action: string; [k: string]: unknown }[] = [];
  const asked: { op: string; type?: string; params?: unknown }[] = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: (m: { action: string }) => posted.push(m) },
      petAsk: {
        postMessage: async (m: { op: string; type?: string; params?: unknown }) => {
          asked.push(m);
          if (m.op === 'snapshot')
            return JSON.stringify({ page: 'Inbox', focus: 'Mamta: Report Status', context: { open: 'x' }, suggestions: ['What is waiting?'], actions: [{ type: 'inbox.done', description: 'Mark done', confirm: false }] });
          return 'Marked done';
        },
      },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
    if (url.includes('/assistant')) {
      const body = JSON.parse(String(init?.body ?? '{}'));
      return new Response(JSON.stringify({ reply: `About ${body.page}`, actions: [{ type: 'inbox.done', params: { id: '1' }, label: 'Mark it done' }] }), { status: 200 });
    }
    return new Response('{}', { status: 200 });
  }));
  return { posted, asked };
}

const tap = (el: HTMLElement) => {
  fireEvent(el, new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
  fireEvent(el, new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
};
const renderPet = () => render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);

describe('FloatingPet', () => {
  it('a click opens the chat about the main window page; its actions run there', async () => {
    const { posted, asked } = stubShell();
    renderPet();
    tap(screen.getByTestId('pet-button'));
    expect(await screen.findByTestId('pet-chat')).toBeTruthy();
    expect(posted).toContainEqual(expect.objectContaining({ action: 'size', size: 'chat' }));
    // It reads the main window's page and offers its suggestions.
    expect(await screen.findByText('What is waiting?')).toBeTruthy();
    expect(screen.getByTestId('assistant-looking-at').textContent).toContain('Mamta: Report Status');
    fireEvent.click(screen.getByText('What is waiting?'));
    expect(await screen.findByText('About Inbox · Mamta: Report Status')).toBeTruthy();
    // No confirmation needed for this action: it runs in the main window at once.
    await waitFor(() => expect(asked).toContainEqual({ op: 'run', type: 'inbox.done', params: { id: '1' } }));
  });

  it('starting notes is one tap in the chat; a call offer and bubbles still work', async () => {
    const { posted } = stubShell();
    renderPet();
    tap(screen.getByTestId('pet-button'));
    fireEvent.click(await screen.findByTestId('pet-record'));
    // Clicks are bracketed by drag-start and drag-end (so the shell never keeps following the mouse); those are not actions.
    expect(posted.filter((m) => m.action !== 'size' && m.action !== 'drag-start' && m.action !== 'drag-end')).toEqual([{ action: 'record' }]);
    tap(screen.getByTestId('pet-button')); // close
    const w = window as unknown as { __petState: (s: Record<string, unknown>) => void };
    act(() => w.__petState({ offer: true }));
    fireEvent.click(screen.getByRole('button', { name: 'Take notes' }));
    expect(posted.filter((m) => m.action === 'meeting')).toHaveLength(1);
    act(() => w.__petState({ recording: true, bubble: 'RTO is 4 hours (DR policy)' }));
    expect(screen.getByTestId('pet-bubble').textContent).toContain('RTO is 4 hours');
    expect(screen.getByRole('button', { name: 'Recording: Switchboard' })).toBeTruthy();
  });

  it('moves when dragged, without opening the chat', () => {
    const { posted } = stubShell();
    renderPet();
    const btn = screen.getByTestId('pet-button');
    const at = (type: string, x: number, y: number) => fireEvent(btn, new MouseEvent(type, { bubbles: true, screenX: x, screenY: y, clientX: x, clientY: y }));
    at('pointerdown', 100, 100);
    at('pointermove', 120, 90);
    at('pointerup', 120, 90);
    expect(posted.filter((m) => m.action === 'move')).toEqual([{ action: 'move', dx: 20, dy: -10 }]);
    expect(screen.queryByTestId('pet-chat')).toBeNull();
  });

  // The pet followed the cursor badly: the shell moved the window by distances reported from inside the window that
  // was itself moving, and macOS also dragged the transparent background. Now the page only says "pressed" and
  // "released", and the shell follows the real cursor.
  it('tells the shell when a drag starts and ends, so it can follow the real cursor', () => {
    const { posted } = stubShell();
    renderPet();
    const btn = screen.getByTestId('pet-button');
    const at = (type: string, x: number, y: number) => fireEvent(btn, new MouseEvent(type, { bubbles: true, screenX: x, screenY: y, clientX: x, clientY: y }));
    at('pointerdown', 100, 100);
    at('pointermove', 130, 100);
    at('pointermove', 160, 100);
    at('pointerup', 160, 100);
    const names = posted.filter((m) => m.action === 'drag-start' || m.action === 'move' || m.action === 'drag-end').map((m) => m.action);
    expect(names).toEqual(['drag-start', 'move', 'move', 'drag-end']);
  });

  it('a plain click is also bracketed (so the shell never keeps following the mouse), and still opens the chat', async () => {
    const { posted } = stubShell();
    renderPet();
    tap(screen.getByTestId('pet-button'));
    expect(await screen.findByTestId('pet-chat')).toBeTruthy();
    const names = posted.filter((m) => m.action === 'drag-start' || m.action === 'drag-end').map((m) => m.action);
    expect(names).toEqual(['drag-start', 'drag-end']);
  });

  it('a cancelled press ends the drag, or the pet would keep following the cursor', () => {
    const { posted } = stubShell();
    renderPet();
    const btn = screen.getByTestId('pet-button');
    fireEvent(btn, new MouseEvent('pointerdown', { bubbles: true, screenX: 10, screenY: 10 }));
    fireEvent(btn, new MouseEvent('pointercancel', { bubbles: true }));
    expect(posted.filter((m) => m.action === 'drag-end')).toHaveLength(1);
    // And a stray cancel with no press sends nothing.
    fireEvent(btn, new MouseEvent('pointercancel', { bubbles: true }));
    expect(posted.filter((m) => m.action === 'drag-end')).toHaveLength(1);
  });

  // On the left of the screen the shell opens popups to the pet's right and says so; the page hugs that side, so
  // the pet button stays where it was instead of the card being drawn on its left edge.
  it('lays out toward the side the shell says, and a closed pet is the same on either side', async () => {
    stubShell();
    renderPet();
    const root = screen.getByTestId('floating-pet');
    const w = window as unknown as { __petState: (s: Record<string, unknown>) => void };
    expect(root.className).toContain('items-end');
    // Closed: right-aligned whichever side, so the pet's picture never jumps.
    act(() => w.__petState({ side: 'left' }));
    expect(root.getAttribute('data-side')).toBe('left');
    expect(root.className).toContain('items-end');
    // Opened on the left: everything hugs the left edge.
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    expect(root.className).toContain('items-start');
    expect(root.className).not.toContain('items-end');
    // Opened on the right: everything hugs the right edge.
    act(() => w.__petState({ side: 'right' }));
    expect(root.className).toContain('items-end');
    expect(root.className).not.toContain('items-start');
  });

  // A card drawn in a window sized for the pet alone is cropped to a sliver beside it. The "Draft ready"
  // and routine cards were drawn but not counted when sizing the window, so they showed cut off.
  it.each([
    ['a draft ready card', '/pet/drafts', { items: [{ itemId: 'i1', at: '2026-10-28T04:00:00Z', subject: 'Re: Report', account: 'a' }] }, 'pet-draft'],
    ['a routine card', '/pet/routines', { items: [{ id: 'r1', runId: 'r1', at: '2026-10-28T04:00:00Z', state: 'failed', name: 'Quiet group', reason: 'x' }] }, 'pet-routine'],
  ])('grows the window for %s, never leaving it pet-sized', async (_n, route, body, testId) => {
    const { posted } = stubShell();
    const base = (globalThis.fetch as unknown as (u: string, i?: RequestInit) => Promise<Response>);
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => (url.includes(route) && !init?.method ? new Response(JSON.stringify(body), { status: 200 }) : base(url, init))));
    renderPet();
    expect(await screen.findByTestId(testId)).toBeTruthy();
    const sizes = posted.filter((m) => m.action === 'size');
    expect(sizes[sizes.length - 1]).toMatchObject({ size: 'news', open: true });
  });
});
