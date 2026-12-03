import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RoutineLine } from './RoutineLine';
import type { InboxItem } from '../lib/api';

// Creating a routine from a message hands that message to the new agent at once, and Start is there beside Create.

afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const base = {
  id: 'gmail-thread-s1', source: 'gmail', title: 'RE: Pending checks', sender: 'Kavisha <k@hdfc.bank.in>', summary: 's', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  triage: { itemId: 'gmail-thread-s1', covers: '', ask: 'checks pending', urgency: 'normal', forMe: true, suggestion: 'handover', updatedAt: now },
  space: { itemId: 'gmail-thread-s1', space: 'HDFC', issue: '' },
} as unknown as InboxItem;
const unmatched = { ...base, routine: { none: true, reason: '' } } as InboxItem;
const matched = { ...base, routine: { id: 'r7', name: 'HDFC checks', reason: 'about checks' } } as InboxItem;

type Call = { method: string; url: string; body?: string };
function mount(item: InboxItem, opts: { saved?: Record<string, unknown>; startStatus?: number; runs?: unknown[]; open?: (id: string) => void } = {}) {
  const calls: Call[] = [];
  const started: { run?: unknown } = {};
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ method, url, body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/routine/draft')) return ok({ description: 'HDFC: checks pending', instruction: '1. Check.\n2. Draft a reply for my review.', by: 'model' });
    if (url.endsWith('/routine/runs')) return ok({ runs: opts.runs ?? (started.run ? [started.run] : []) });
    if (url.endsWith('/routine/start')) {
      if (opts.startStatus) return new Response(JSON.stringify({ error: { message: 'Could not reach the agent (HDFC checks agent). Check it is still there, then try again.' } }), { status: opts.startStatus });
      started.run = { id: 'run1', routineId: 'r7', itemId: 'gmail-thread-s1', subject: 's', state: 'running', startedAt: now, seen: false, routineName: 'HDFC checks', sessionId: 'session_kit_1' };
      return ok({ started: true, routine: 'HDFC checks', agent: 'HDFC checks agent', run: started.run });
    }
    if (url.endsWith('/routines') && method === 'PUT') return ok({ routine: { id: 'new1', name: 'HDFC: checks pending', ...opts.saved } });
    if (url.endsWith('/routines') && method === 'GET') return ok({ routines: [] });
    if (url.endsWith('/inbox/spaces')) return ok({ spaces: [{ name: 'HDFC', issues: [] }] });
    if (url.includes('/sessions')) return ok({ items: [{ sessionId: 's1', title: 'HDFC checks agent' }], total: 1 });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RoutineLine item={item} onOpenSession={opts.open} /></QueryClientProvider>);
  return calls;
}
const posts = (calls: Call[], suffix: string) => calls.filter((c) => c.method === 'POST' && c.url.endsWith(suffix));

async function createAndSave() {
  fireEvent.click(await screen.findByTestId('routine-create'));
  const form = await screen.findByTestId('routine-form');
  await waitFor(() => expect(within(form).getByRole('option', { name: /HDFC checks agent/ })).toBeTruthy());
  fireEvent.click(within(form).getByRole('option', { name: /HDFC checks agent/ }));
  fireEvent.click(within(form).getByTestId('routine-save'));
}

describe('Create starts the work', () => {
  it('saving a new routine that hands to an agent also hands this message to it, then shows it started', async () => {
    const calls = mount(unmatched, { saved: { action: 'agent', agentSession: 's1' } });
    await createAndSave();
    await waitFor(() => expect(posts(calls, '/inbox/items/gmail-thread-s1/routine/start')).toHaveLength(1));
    expect(JSON.parse(posts(calls, '/routine/start')[0].body!)).toEqual({ routineId: 'new1' });
    // Started by the new routine, not chosen without running: one request does both on the server.
    expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/routine'))).toBe(false);
  });

  it('a loop routine starts too', async () => {
    const calls = mount(unmatched, { saved: { action: 'loop' } });
    await createAndSave();
    await waitFor(() => expect(posts(calls, '/routine/start')).toHaveLength(1));
  });

  it('a routine that acts on the message itself (done, ignore, snooze, task) is chosen but not run: that waits for Start', async () => {
    const calls = mount(unmatched, { saved: { action: 'done' } });
    await createAndSave();
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/routine'))).toBe(true));
    expect(posts(calls, '/routine/start')).toHaveLength(0);
  });

  it('when starting fails, the routine is still chosen for this message and the person can try again', async () => {
    const calls = mount(unmatched, { saved: { action: 'agent', agentSession: 's1' }, startStatus: 502 });
    await createAndSave();
    await waitFor(() => expect(posts(calls, '/routine/start')).toHaveLength(1));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/routine') && c.body?.includes('new1'))).toBe(true));
  });
});

describe('Start beside Create', () => {
  it('shows only while nothing has started, then shows progress and a link, and never offers Start again', async () => {
    const open = vi.fn();
    const calls = mount(matched, { open });
    const start = await screen.findByTestId('routine-start-now');
    expect(start.textContent).toBe('Start');
    fireEvent.click(start);
    await waitFor(() => expect(posts(calls, '/routine/start')).toHaveLength(1));
    expect(JSON.parse(posts(calls, '/routine/start')[0].body!)).toEqual({ routineId: 'r7' });
    // Progress, from the run: working, who, since when, and the way to the agent.
    const run = await screen.findByTestId('routine-run');
    expect(run.getAttribute('data-state')).toBe('running');
    expect(within(run).getByTestId('routine-run-state').textContent).toContain('HDFC checks: Working on it');
    // A spinner is showing (the component announces itself as a status), and the words are read out too.
    expect(within(run).getAllByRole('status').length).toBeGreaterThanOrEqual(1);
    expect(within(run).getByTestId('routine-run-state').getAttribute('role')).toBe('status');
    expect(run.textContent).toContain('since');
    // Start is gone and stays gone.
    expect(screen.queryByTestId('routine-start-now')).toBeNull();
    fireEvent.click(within(run).getByTestId('routine-run-open'));
    expect(open).toHaveBeenCalledWith('session_kit_1');
    expect(screen.queryByTestId('routine-start-now')).toBeNull();
  });

  it('is not offered when the routine already has a run on this message, whatever state it is in', async () => {
    for (const state of ['running', 'draft_ready', 'reported', 'applied', 'no_draft', 'failed', 'timed_out']) {
      const run = { id: 'r', routineId: 'r7', itemId: 'gmail-thread-s1', subject: 's', state, startedAt: now, seen: false, routineName: 'HDFC checks', sessionId: 'session_kit_1' };
      mount(matched, { runs: [run] });
      expect(await screen.findByTestId('routine-run')).toBeTruthy();
      expect(screen.queryByTestId('routine-start-now'), state).toBeNull();
      cleanup();
    }
  });

  it('says in words where each run stands: working with a spinner, done with a check, failed in red', async () => {
    const mk = (state: string, extra: Record<string, unknown> = {}) => ({ id: state, routineId: 'r7', itemId: 'gmail-thread-s1', subject: 's', state, startedAt: now, seen: false, routineName: 'HDFC checks', sessionId: 'session_kit_1', ...extra });
    mount(matched, { runs: [mk('draft_ready')] });
    expect((await screen.findByTestId('routine-run-state')).textContent).toContain('Done: a draft is on the mail');
    cleanup();
    mount(matched, { runs: [mk('failed', { note: 'Could not reach the agent (Kit).' })] });
    const bad = await screen.findByTestId('routine-run-state');
    expect(bad.textContent).toContain('Could not reach the agent (Kit).');
    expect(bad.className).toContain('text-danger');
    cleanup();
    mount(matched, { runs: [mk('timed_out')] });
    expect((await screen.findByTestId('routine-run-state')).textContent).toContain('never finished');
  });

  it('a loop run links to the loop, not to a session', async () => {
    const open = vi.fn();
    mount(matched, { open, runs: [{ id: 'l', routineId: 'r7', itemId: 'gmail-thread-s1', subject: 's', state: 'reported', startedAt: now, seen: false, routineName: 'Review loop', sessionId: 'session_first', loopId: 'loop-9' }] });
    const link = await screen.findByTestId('routine-run-open');
    expect(link.textContent).toBe('Open loop');
    fireEvent.click(link);
    expect(open).toHaveBeenCalledWith('loop:loop-9');
  });

  it('no link when the app gave no way to open one, and none when the run has no agent', async () => {
    mount(matched, { runs: [{ id: 'a', routineId: 'r7', itemId: 'gmail-thread-s1', subject: 's', state: 'running', startedAt: now, seen: false, routineName: 'HDFC checks', sessionId: 'session_kit_1' }] });
    await screen.findByTestId('routine-run');
    expect(screen.queryByTestId('routine-run-open')).toBeNull();
    cleanup();
    mount(matched, { open: vi.fn(), runs: [{ id: 'a', routineId: 'r7', itemId: 'gmail-thread-s1', subject: 's', state: 'applied', note: 'Marked done', startedAt: now, seen: false, routineName: 'Mark done' }] });
    expect((await screen.findByTestId('routine-run-state')).textContent).toContain('Marked done');
    expect(screen.queryByTestId('routine-run-open')).toBeNull();
  });

  it('is not there when no routine matched (there is nothing to start): Create is the way in', async () => {
    mount(unmatched);
    await screen.findByTestId('routine-create');
    expect(screen.queryByTestId('routine-start-now')).toBeNull();
  });

  it('a start that fails says why, shows no progress, and Start stays for another try', async () => {
    const calls = mount(matched, { startStatus: 502 });
    fireEvent.click(await screen.findByTestId('routine-start-now'));
    expect((await screen.findByTestId('routine-start-now-error')).textContent).toContain('Could not reach the agent');
    expect(screen.getByTestId('routine-start-now')).toBeTruthy();
    expect(screen.queryByTestId('routine-run')).toBeNull();
    expect(posts(calls, '/routine/start')).toHaveLength(1);
  });

  it('while a run is working the line keeps asking, and stops once it is over', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let state = 'running';
      const calls: string[] = [];
      vi.stubGlobal('fetch', vi.fn(async (url: string) => {
        calls.push(url);
        const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
        if (url.endsWith('/routine/runs')) return ok({ runs: [{ id: 'r', routineId: 'r7', itemId: 'gmail-thread-s1', subject: 's', state, startedAt: now, seen: false, routineName: 'HDFC checks', sessionId: 'session_kit_1' }] });
        return ok({});
      }));
      render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RoutineLine item={matched} /></QueryClientProvider>);
      expect((await screen.findByTestId('routine-run-state')).textContent).toContain('Working on it');
      state = 'draft_ready';
      await vi.advanceTimersByTimeAsync(3500);
      await waitFor(() => expect(screen.getByTestId('routine-run-state').textContent).toContain('a draft is on the mail'));
      const asked = calls.filter((u) => u.endsWith('/routine/runs')).length;
      await vi.advanceTimersByTimeAsync(10_000);
      expect(calls.filter((u) => u.endsWith('/routine/runs')).length).toBe(asked); // finished: no more asking
    } finally {
      vi.useRealTimers();
    }
  });
});
