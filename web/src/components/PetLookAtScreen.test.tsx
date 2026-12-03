import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';

beforeEach(() => window.localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

// The pet's "Look at my screen": off until switched on; asks macOS first; reads
// the front window only when a question is sent; says that it did.
function stub(opts: { allowed: boolean; grant?: boolean; look?: Record<string, unknown>; allowedNow?: () => boolean }) {
  const ops: string[] = [];
  const bodies: Record<string, unknown>[] = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: () => undefined },
      petAsk: {
        postMessage: async (m: { op: string }) => {
          ops.push(m.op);
          if (m.op === 'snapshot') return JSON.stringify({ page: 'Home', context: {}, suggestions: [], actions: [] });
          if (m.op === 'screen-status') return { allowed: opts.allowedNow ? opts.allowedNow() : opts.allowed };
          if (m.op === 'screen-permission') return { allowed: !!opts.grant };
          if (m.op === 'screen-settings') return 'ok';
          if (m.op === 'screen-look') return opts.look ?? { ok: true, app: 'Safari', title: 'Build failed', text: 'error: linker command failed' };
          return 'ok';
        },
      },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
    if (url.includes('/assistant/history')) return new Response(JSON.stringify({ messages: [] }), { status: 200 });
    if (url.endsWith('/assistant')) {
      bodies.push(JSON.parse(String(init?.body ?? '{}')));
      return new Response(JSON.stringify({ reply: 'It is a linker error.', actions: [] }), { status: 200 });
    }
    return new Response('{}', { status: 200 });
  }));
  return { ops, bodies };
}

const tap = (el: HTMLElement) => {
  fireEvent(el, new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
  fireEvent(el, new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
};
const open = async () => {
  render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
  tap(screen.getByTestId('pet-button'));
  await screen.findByTestId('pet-chat');
};
const ask = async (q: string) => {
  fireEvent.change(await screen.findByLabelText('Ask the assistant'), { target: { value: q } });
  fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
};

describe('Look at my screen (the pet)', () => {
  it('is off by default: a question reads nothing from the screen', async () => {
    const { ops, bodies } = stub({ allowed: true });
    await open();
    expect(screen.getByTestId('look-at-screen').getAttribute('aria-checked')).toBe('false');
    await ask('hello');
    await waitFor(() => expect(bodies.length).toBe(1));
    expect(ops).not.toContain('screen-look');
    expect(bodies[0].screen).toBeUndefined();
  });

  it('when on, reads the window as the question is sent, sends it, and says so', async () => {
    const { ops, bodies } = stub({ allowed: true });
    await open();
    fireEvent.click(screen.getByTestId('look-at-screen'));
    await waitFor(() => expect(screen.getByTestId('look-at-screen').getAttribute('aria-checked')).toBe('true'));
    // Turning it on reads nothing yet.
    expect(ops).not.toContain('screen-look');
    await ask('what does this error mean');
    await waitFor(() => expect(bodies.length).toBe(1));
    expect(ops.filter((o) => o === 'screen-look').length).toBe(1);
    expect(bodies[0].screen).toEqual({ app: 'Safari', title: 'Build failed', text: 'error: linker command failed' });
    expect((await screen.findByTestId('looked-at-screen')).textContent).toContain('Safari · Build failed');
    // Each question reads again: nothing is kept between them.
    await ask('and now?');
    await waitFor(() => expect(bodies.length).toBe(2));
    expect(ops.filter((o) => o === 'screen-look').length).toBe(2);
  });

  it('asks macOS for permission first, and stays off if it is refused', async () => {
    const { ops, bodies } = stub({ allowed: false, grant: false });
    await open();
    fireEvent.click(screen.getByTestId('look-at-screen'));
    expect((await screen.findByTestId('screen-note')).textContent).toContain('Screen Recording');
    expect(ops).toContain('screen-permission');
    expect(screen.getByTestId('look-at-screen').getAttribute('aria-checked')).toBe('false');
    await ask('hello');
    await waitFor(() => expect(bodies.length).toBe(1));
    expect(bodies[0].screen).toBeUndefined();
  });

  it('still answers when the screen could not be read, and says why', async () => {
    const { bodies } = stub({ allowed: true, look: { ok: false, needsPermission: true } });
    await open();
    fireEvent.click(screen.getByTestId('look-at-screen'));
    await waitFor(() => expect(screen.getByTestId('look-at-screen').getAttribute('aria-checked')).toBe('true'));
    await ask('what is this');
    await waitFor(() => expect(bodies.length).toBe(1));
    expect(bodies[0].screen).toBeUndefined();
    expect((await screen.findByTestId('screen-note')).textContent).toContain('Screen Recording');
  });

  it('is not offered outside the Mac app', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 200 })));
    render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
    expect(screen.queryByTestId('look-at-screen')).toBeNull();
  });

  it('does not open System Settings by itself; it offers a button, and turns on when you come back with the permission', async () => {
    let granted = false;
    const { ops } = stub({ allowed: false, grant: false, allowedNow: () => granted });
    await open();
    fireEvent.click(screen.getByTestId('look-at-screen'));
    expect((await screen.findByTestId('screen-note')).textContent).toContain('Screen Recording');
    // Asking macOS is fine, opening Settings is only on the button.
    expect(ops).not.toContain('screen-settings');
    fireEvent.click(screen.getByTestId('screen-open-settings'));
    await waitFor(() => expect(ops).toContain('screen-settings'));
    // The person switches it on in Settings and returns to the pet.
    granted = true;
    fireEvent(window, new Event('focus'));
    await waitFor(() => expect(screen.getByTestId('look-at-screen').getAttribute('aria-checked')).toBe('true'));
    expect(screen.queryByTestId('screen-note')).toBeNull();
  });
});
