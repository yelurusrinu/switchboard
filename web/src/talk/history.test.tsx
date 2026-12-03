import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TalkPage } from './TalkPage';

const now = Date.now();
const iso = (minAgo: number) => new Date(now - minAgo * 60000).toISOString();
const turns = [
  { role: 'user', text: 'Is P-3 safe to run?', at: iso(5) },
  { role: 'agent', text: 'Bearing is hot, stop it.', at: iso(5) },
];

function mount(history: () => Response) {
  Element.prototype.scrollTo = () => {};
  vi.stubGlobal('WebSocket', class { static OPEN = 1; static CONNECTING = 0; });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const u = String(url);
    if (u.includes('/voice/history/')) return new Response(JSON.stringify({ session: 's1', turns }), { status: 200 });
    if (u.includes('/voice/history')) return history();
    if (u.includes('/voice/config')) return new Response(JSON.stringify({ hasKey: true, pack: 'factory' }), { status: 200 });
    if (u.includes('/voice/briefing')) return new Response(JSON.stringify({ briefing: { degraded: [], lowStock: [], open: [], pending: [] } }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <TalkPage />
    </QueryClientProvider>,
  );
}
const list = (lastAt: string) => () =>
  new Response(JSON.stringify({ sessions: [{ session: 's1', startedAt: lastAt, lastAt, preview: 'Is P-3 safe to run?', turns: 2 }] }), { status: 200 });

afterEach(() => vi.unstubAllGlobals());

describe('voice history', () => {
  it('lists past sessions and opens a transcript read-only', async () => {
    mount(list(iso(120)));
    fireEvent.click(await screen.findByLabelText('History'));
    fireEvent.click(await screen.findByText('Is P-3 safe to run?'));
    expect(await screen.findByText('Bearing is hot, stop it.')).toBeTruthy();
    expect(screen.getByTestId('history-turns').querySelector('input,textarea')).toBeNull();
  });

  it('shows the transcript of a session under 30 minutes old above Start', async () => {
    mount(list(iso(5)));
    expect(await screen.findByTestId('recent-transcript')).toBeTruthy();
    expect(await screen.findByText('Bearing is hot, stop it.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Start' })).toBeTruthy();
  });

  it('does not show an older session on the page', async () => {
    mount(list(iso(120)));
    await screen.findByLabelText('History');
    expect(screen.queryByTestId('recent-transcript')).toBeNull();
  });

  it('hides History when the endpoint is not deployed (404)', async () => {
    mount(() => new Response('not found', { status: 404 }));
    await screen.findByText(/Ask anything|What kind|Factory|plant/i, undefined, { timeout: 3000 }).catch(() => {});
    await new Promise((r) => setTimeout(r, 100));
    expect(screen.queryByLabelText('History')).toBeNull();
  });

  it('says so when there are no conversations', async () => {
    mount(() => new Response(JSON.stringify({ sessions: [] }), { status: 200 }));
    fireEvent.click(await screen.findByLabelText('History'));
    expect(await screen.findByText(/No conversations yet/)).toBeTruthy();
  });

  it('shows an error when history fails', async () => {
    mount(() => new Response('boom', { status: 500 }));
    fireEvent.click(await screen.findByLabelText('History'));
    expect((await screen.findByRole('alert')).textContent).toMatch(/Could not load history/);
  });
});
