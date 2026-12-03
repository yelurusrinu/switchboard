import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { usePetNews } from './PetNews';
import { usePetAsk } from './PetAsk';
import { setPetNews } from '../lib/petNews';
import { NotifySection } from './NotifySection';
import { InboxNotifier } from './Inbox';
import { INTERRUPTS, interruptOn, setInterrupt } from '../lib/interrupts';
import { setNotificationsEnabled } from '../lib/notifications';
import type { InboxItem } from '../lib/api';

/**
 * What may interrupt you. Each kind has its own switch; a kind switched off makes no card in the pet and no banner, and the
 * same kind switched on still does. Driven through the real pet window and the real Preferences section, so a gate that is
 * missing shows as a card that appears.
 */

const asks = [{ sessionId: 's1', title: 'EPFO Debug', question: 'Should I deactivate the IAM user now?', at: '2026-10-24T10:00:00Z' }];
const drafts = [{ itemId: 'gmail-thread-1', subject: 'Re: Kit', to: 'Mamta', at: '2026-10-24T10:00:00Z' }];
const routines = [{ id: 'r1', state: 'draft_ready', title: 'Reply to Mamta', itemId: 'gmail-thread-1', at: '2026-10-24T10:00:00Z' }];
const briefing = { day: '2026-10-24', createdAt: '2026-10-24T05:00:00Z', text: 'Good morning. Two things need you.', source: 'scheduled' };
const meeting = () => ({ id: 'outlook:a', account: 'me@x.in', title: 'HDFC weekly sync', start: new Date().toISOString(), end: new Date(Date.now() + 1800_000).toISOString(), attendees: ['Priya'] });

let hits: string[] = [];
// The pet shows one card at a time, in a fixed order, so each test gives it only the kinds it is about.
let has: Record<string, boolean> = {};
let postedToShell: Record<string, unknown>[] = [];

function pet(...kinds: string[]) {
  has = Object.fromEntries(kinds.map((k) => [k, true]));
  hits = [];
  postedToShell = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: (m: Record<string, unknown>) => postedToShell.push(m) },
      petAsk: { postMessage: async (m: { op: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Home', context: {}, suggestions: [], actions: [] }) : 'ok') },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    hits.push(url.replace(/^.*\/api\/v1/, ''));
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/pet/asks')) return ok({ items: has.asks ? asks : [] });
    if (url.endsWith('/pet/drafts')) return ok({ items: has.drafts ? drafts : [] });
    if (url.endsWith('/pet/routines')) return ok({ items: has.routines ? routines : [] });
    if (url.endsWith('/pet/draft-edits')) return ok({ items: [] });
    if (url.endsWith('/pet/briefing')) return ok({ today: has.briefing ? briefing : null, unseen: has.briefing ? briefing : null, settings: {} });
    if (url.endsWith('/calendar/now')) return ok({ event: has.meetings ? meeting() : null });
    if (url.includes('/speech/status')) return ok({ available: false });
    if (url.endsWith('/inbox/page') || url.includes('/inbox/page?')) return ok({ available: false, items: [] });
    if (url.endsWith('/mcp/approvals') || url.includes('/mcp/approvals?')) return ok({ items: [] });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><FloatingPet /></QueryClientProvider>);
}

beforeEach(() => localStorage.clear());
afterEach(() => { cleanup(); vi.unstubAllGlobals(); localStorage.clear(); });

const settle = () => act(async () => void (await new Promise((r) => setTimeout(r, 120))));

describe('the pet window follows the switches', () => {
  const cards: { kind: Parameters<typeof setInterrupt>[0]; testId: string; poll: string }[] = [
    { kind: 'asks', testId: 'pet-ask', poll: '/pet/asks' },
    { kind: 'drafts', testId: 'pet-draft', poll: '/pet/drafts' },
    { kind: 'routines', testId: 'pet-routine', poll: '/pet/routines' },
    { kind: 'briefing', testId: 'pet-briefing', poll: '/pet/briefing' },
    { kind: 'meetings', testId: 'pet-meeting', poll: '/calendar/now' },
  ];
  for (const c of cards) {
    it(`"${c.kind}": the card shows while it is on`, async () => {
      pet(c.kind);
      expect(await screen.findByTestId(c.testId)).toBeTruthy();
    });
    it(`"${c.kind}": switched off, there is no card, and the pet does not even look`, async () => {
      setInterrupt(c.kind, false);
      pet(c.kind);
      await settle();
      expect(screen.queryByTestId(c.testId)).toBeNull();
      expect(hits.filter((h) => h.startsWith(c.poll))).toEqual([]);
    });
  }

  // A reminder is shown once per meeting. Switching meetings off and back on while it is still coming up must not lose it.
  it('meetings: switched off and back on before the meeting, its reminder comes back', async () => {
    pet('meetings');
    await screen.findByTestId('pet-meeting');
    act(() => setInterrupt('meetings', false));
    await waitFor(() => expect(screen.queryByTestId('pet-meeting')).toBeNull());
    act(() => setInterrupt('meetings', true));
    expect(await screen.findByTestId('pet-meeting')).toBeTruthy();
  });

  it('turning a switch off while its card is up takes the card away at once', async () => {
    pet('asks');
    await screen.findByTestId('pet-ask');
    act(() => setInterrupt('asks', false));
    await waitFor(() => expect(screen.queryByTestId('pet-ask')).toBeNull());
  });

  it('switching one kind off leaves the others alone', async () => {
    setInterrupt('asks', false);
    pet('asks', 'drafts');
    // The question is silenced; a draft, which is lower in line, now gets its turn.
    expect(await screen.findByTestId('pet-draft')).toBeTruthy();
    expect(screen.queryByTestId('pet-ask')).toBeNull();
  });

  it('the offer to take notes when a call starts: shown on, not shown off', async () => {
    pet();
    const setState = (window as unknown as { __petState?: (s: { offer: boolean }) => void }).__petState;
    await waitFor(() => expect((window as unknown as { __petState?: unknown }).__petState).toBeTruthy());
    // Meetings and the call offer share the pet; silence the meeting card so only the offer is in play.
    act(() => setInterrupt('meetings', false));
    act(() => (window as unknown as { __petState: (s: { offer: boolean }) => void }).__petState({ offer: true }));
    expect(await screen.findByTestId('pet-offer')).toBeTruthy();
    cleanup();
    localStorage.clear();
    setInterrupt('calls', false);
    setInterrupt('meetings', false);
    pet();
    await waitFor(() => expect((window as unknown as { __petState?: unknown }).__petState).toBeTruthy());
    act(() => (window as unknown as { __petState: (s: { offer: boolean }) => void }).__petState({ offer: true }));
    await settle();
    expect(screen.queryByTestId('pet-offer')).toBeNull();
    void setState;
  });
});

/** A hook's answer, shown as text, so a test can read what the pet would hold up. */
function Probe({ what }: { what: 'news' | 'ask' }) {
  const n = usePetNews();
  const a = usePetAsk();
  return (
    <>
      <p data-testid="probe">{what === 'news' ? (n.news ? `news:${n.news.item.id}` : 'none') : a.ask ? `ask:${a.ask.sessionId}` : 'none'}</p>
      {/* An answered card is held on screen for its "Sent" line: this holds it, as the card does. */}
      <button type="button" data-testid="hold" onClick={() => a.ask && a.answered(a.ask)} />
    </>
  );
}

describe('a card that is already up goes when its switch is turned off', () => {
  const waitingItem = { id: 'slack-dm-D9', source: 'slack', title: 'Invoice', summary: 'send it', sender: 'Asha', channel: 'Direct message', status: 'pending', read: false, sourceTime: '2026-11-10T05:00:00Z', conn: 'slack', triage: { ask: 'Asha wants the invoice', urgency: 'high', suggestion: 'done', stale: false } };
  const renderProbe = (what: 'news' | 'ask', list: () => unknown[]) => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (new URL(url, 'http://x').pathname.endsWith('/inbox/page')) return ok({ available: true, items: list(), total: 2, offset: 0, limit: 100, days: [], tabs: {} });
      if (url.endsWith('/pet/asks')) return ok({ items: asks });
      return ok({});
    }));
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={qc}><Probe what={what} /></QueryClientProvider>);
    return qc;
  };

  it('an agent question', async () => {
    renderProbe('ask', () => []);
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('ask:s1'));
    act(() => setInterrupt('asks', false));
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('none'));
    act(() => setInterrupt('asks', true));
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('ask:s1'));
  });

  it('an answered question held for its "Sent" line goes too', async () => {
    renderProbe('ask', () => []);
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('ask:s1'));
    fireEvent.click(screen.getByTestId('hold'));
    act(() => setInterrupt('asks', false));
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('none'));
  });

  it('a new message: the card is made while on, and none is made once off', async () => {
    let list: unknown[] = [];
    const qc = renderProbe('news', () => list);
    // The first look learns what is there; the next one is a new arrival.
    await waitFor(() => expect(qc.getQueryCache().getAll().some((q) => q.state.data)).toBe(true));
    list = [waitingItem];
    await act(async () => void (await qc.invalidateQueries({ queryKey: ['inbox'] })));
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('news:slack-dm-D9'), { timeout: 3000 });
    act(() => setInterrupt('news', false));
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('none'));
  });
});

describe('new messages: the pet card and the banner share one switch', () => {
  const item = (id: string): InboxItem => ({ id, source: 'slack', title: `Message ${id}`, summary: '', sender: 'Srijan', channel: 'Direct message', status: 'pending', read: false, sourceTime: '2026-11-10T05:00:00Z', conn: 'slack' } as unknown as InboxItem);
  let list: InboxItem[] = [];
  let banners: string[] = [];

  async function arrives() {
    banners = [];
    list = [item('a')];
    class FakeNotification {
      static permission = 'granted';
      onclick: (() => void) | null = null;
      constructor(title: string) { banners.push(title); }
      close() {}
    }
    Object.defineProperty(window, 'Notification', { value: FakeNotification, configurable: true });
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (new URL(url, 'http://x').pathname.endsWith('/inbox/page')) return ok({ available: true, items: list, total: list.length, offset: 0, limit: 100, days: [], tabs: {} });
      return ok({});
    }));
    setNotificationsEnabled(true);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={qc}><InboxNotifier onOpen={() => undefined} /></QueryClientProvider>);
    await waitFor(() => expect(qc.getQueryCache().getAll().some((q) => q.state.data)).toBe(true));
    list = [item('b'), item('a')];
    await qc.invalidateQueries({ queryKey: ['inbox'] });
    await new Promise((r) => setTimeout(r, 60));
    return banners;
  }

  it('a banner while it is on', async () => {
    expect((await arrives()).length).toBe(1);
  });
  it('no banner once it is off', async () => {
    setInterrupt('news', false);
    expect(await arrives()).toEqual([]);
  });

  // Where system banners are not allowed (a phone, or banners refused) the same news is a toast inside the app.
  it('the in-app toast shows while it is on, and not once it is off', async () => {
    const run = async () => {
      list = [item('a')];
      // The toast is the fallback for when the pet is not the messenger (its news off, or no pet) and banners are refused.
      setPetNews(false);
      Object.defineProperty(window, 'Notification', { value: class { static permission = 'denied'; }, configurable: true });
      vi.stubGlobal('fetch', vi.fn(async (url: string) => {
        const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
        if (new URL(url, 'http://x').pathname.endsWith('/inbox/page')) return ok({ available: true, items: list, total: list.length, offset: 0, limit: 100, days: [], tabs: {} });
        return ok({});
      }));
      setNotificationsEnabled(true);
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      render(<QueryClientProvider client={qc}><InboxNotifier onOpen={() => undefined} /></QueryClientProvider>);
      await waitFor(() => expect(qc.getQueryCache().getAll().some((q) => q.state.data)).toBe(true));
      list = [item('b'), item('a')];
      await act(async () => void (await qc.invalidateQueries({ queryKey: ['inbox'] })));
      await new Promise((r) => setTimeout(r, 80));
    };
    await run();
    expect(screen.queryByTestId('inbox-toast')).not.toBeNull();
    cleanup();
    localStorage.clear();
    setInterrupt('news', false);
    await run();
    expect(screen.queryByTestId('inbox-toast')).toBeNull();
  });
});

describe('Preferences: a switch for each kind', () => {
  const mount = () => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><NotifySection /></QueryClientProvider>);

  beforeEach(() => vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ available: true, items: [], sources: [] }), { status: 200 }))));

  it('lists every kind with a switch that is on, and no switch for approvals', () => {
    mount();
    const box = screen.getByTestId('interrupts');
    for (const i of INTERRUPTS) expect(within(box).getByRole('switch', { name: i.label }).getAttribute('aria-checked')).toBe('true');
    expect(within(box).queryByRole('switch', { name: /approv/i })).toBeNull();
    expect(box.textContent).toContain('always shows');
  });

  // Text is never under 12px.
  it('no text in the switches is smaller than 12px', () => {
    mount();
    const sizes = [...screen.getByTestId('interrupts').querySelectorAll('*')]
      .map((e) => /text-\[(\d+(?:\.\d+)?)px\]/.exec(String(e.getAttribute('class')))?.[1])
      .filter(Boolean)
      .map(Number);
    expect(sizes.length).toBeGreaterThan(3);
    expect(Math.min(...sizes)).toBeGreaterThanOrEqual(12);
  });

  it('a switch changes the setting, and flips back', () => {
    mount();
    const sw = screen.getByTestId('interrupt-done');
    fireEvent.click(sw);
    expect(interruptOn('done')).toBe(false);
    expect(sw.getAttribute('aria-checked')).toBe('false');
    expect(interruptOn('asks')).toBe(true);
    fireEvent.click(sw);
    expect(interruptOn('done')).toBe(true);
  });

  it('Quiet mode turns every kind off, then says how to turn them back on', () => {
    mount();
    fireEvent.click(screen.getByTestId('interrupts-quiet'));
    for (const i of INTERRUPTS) expect(interruptOn(i.kind)).toBe(false);
    expect(screen.getByTestId('interrupts-quiet').textContent).toBe('Turn everything back on');
    fireEvent.click(screen.getByTestId('interrupts-quiet'));
    for (const i of INTERRUPTS) expect(interruptOn(i.kind)).toBe(true);
  });
});
