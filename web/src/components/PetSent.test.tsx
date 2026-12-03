import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { sentStatus } from './SentTab';

afterEach(() => vi.unstubAllGlobals());

const base = { id: 'ps1', sessionId: 's1', title: 'OB - Data', text: 'Check the collection-app logs for RH152338', sentAt: new Date().toISOString(), state: 'IDLE', working: false, waiting: false, replied: false };

function pet(items: unknown[] | (() => unknown[])) {
  const posted: Record<string, unknown>[] = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: (m: Record<string, unknown>) => posted.push(m) },
      petAsk: { postMessage: async (m: { op: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Home', context: {}, suggestions: [], actions: [] }) : 'ok') },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/pet/sent')) return new Response(JSON.stringify({ items: typeof items === 'function' ? items() : items }), { status: 200 });
    if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
    if (url.endsWith('/meetings')) return new Response(JSON.stringify({ items: [], templates: [] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><FloatingPet /></QueryClientProvider>);
  fireEvent(screen.getByTestId('pet-button'), new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
  fireEvent(screen.getByTestId('pet-button'), new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
  return posted;
}

describe('the pet Sent tab', () => {
  it('says working, waiting, answered and unanswered in words', () => {
    expect(sentStatus({ ...base, working: true } as never).label).toBe('Working on it');
    expect(sentStatus({ ...base, waiting: true } as never).label).toBe('Waiting for you');
    expect(sentStatus({ ...base, replied: true, reply: 'x' } as never).label).toBe('Answered');
    expect(sentStatus(base as never).label).toBe('Sent, no answer yet');
    expect(sentStatus({ ...base, gone: true } as never).key).toBe('gone');
  });

  it('tabs are icons with names for the screen reader and tooltip', async () => {
    pet([]);
    await screen.findByTestId('pet-chat');
    for (const [id, name] of [['chat', 'Chat'], ['recording', 'Recording'], ['sent', 'Sent to agents']]) {
      const t = screen.getByTestId(`pet-tab-${id}`);
      expect(t.getAttribute('aria-label')).toBe(name);
      expect(t.getAttribute('title')).toBe(name);
      expect(t.textContent).toBe('');
    }
  });

  it('lists what was sent with its state and the agent\'s answer, and opens the session in the main window', async () => {
    const posted = pet([
      { ...base, replied: true, reply: 'The link expired after 7 days.' },
      { ...base, id: 'ps2', sessionId: 's2', title: 'Console - Dev', working: true, state: 'RUNNING', text: 'Fix the build' },
    ]);
    await screen.findByTestId('pet-chat');
    fireEvent.click(screen.getByTestId('pet-tab-sent'));
    const rows = await screen.findAllByTestId('sent-item');
    expect(rows.map((r) => r.getAttribute('data-status'))).toEqual(['replied', 'working']);
    expect(screen.getByTestId('sent-reply').textContent).toBe('The link expired after 7 days.');
    expect(rows[0].textContent).toContain('You asked: Check the collection-app logs');
    fireEvent.click(rows[1]);
    expect(posted).toContainEqual({ action: 'open-session', id: 's2' });
  });

  it('shows an empty state, and a dot on the tab when an agent has answered since you looked', async () => {
    let answered = false;
    pet(() => (answered ? [{ ...base, replied: true, reply: 'Done.' }] : [{ ...base, working: true }]));
    await screen.findByTestId('pet-chat');
    // Open the tab once: this is "seen".
    fireEvent.click(screen.getByTestId('pet-tab-sent'));
    await screen.findByTestId('sent-item');
    fireEvent.click(screen.getByTestId('pet-tab-chat'));
    // Nothing changed since it was seen: no "new" dot (the pulsing "working" one is separate).
    expect(screen.queryByTestId('sent-new-dot')).toBeNull();
    answered = true;
    await waitFor(() => expect(screen.queryByTestId('sent-new-dot')).not.toBeNull(), { timeout: 8000 });
    // Looking at the tab clears it.
    fireEvent.click(screen.getByTestId('pet-tab-sent'));
    await screen.findByTestId('sent-reply');
    fireEvent.click(screen.getByTestId('pet-tab-chat'));
    await waitFor(() => expect(screen.queryByTestId('sent-new-dot')).toBeNull());
  }, 15000);

  it('an older server without the route is an empty list, not a crash', async () => {
    pet([]);
    await screen.findByTestId('pet-chat');
    fireEvent.click(screen.getByTestId('pet-tab-sent'));
    expect(await screen.findByTestId('sent-empty')).toBeTruthy();
  });
});
