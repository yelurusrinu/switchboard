/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  filterModels,
  modelChangeNote,
  orderReasoningBeforeAnswers,
  SessionDetail,
} from './SessionDetail';
import type { ManagerEvent } from '../lib/useEventSocket';
import { WORKING_LABEL } from '../lib/useWorkingLabel';

/**
 * These render for real. Type checking proves the code compiles; only execution
 * proves a hook's dependencies are right, that a component does not throw on
 * first paint, and that a button is wired to the call it claims to make.
 */

function renderWithQuery(ui: React.ReactElement, seed?: { sessions?: unknown[] }) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  if (seed?.sessions) {
    client.setQueryData(['sessions'], {
      items: seed.sessions,
      nextCursor: null,
      hasMore: false,
      total: seed.sessions.length,
    });
  }
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

const snapshot = {
  sessionId: 's1',
  state: 'IDLE',
  connectionState: 'CONNECTED',
  provider: 'Claude',
  model: 'claude-sonnet-5',
  title: 'My session',
  workingDir: '/work/project',
  usage: { input: 100, output: 20, cacheReadInput: 5 },
  attention: [],
  lastSeenAt: new Date().toISOString(),
  freshness: 'LIVE',
};

/** Route fetch by URL so the component exercises its real api client. */
function mockFetch(overrides: Record<string, unknown> = {}) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = url.replace('/api/v1', '');
    const method = init?.method ?? 'GET';
    const key = `${method} ${path}`;

    if (key in overrides) {
      const value = overrides[key];
      if (value instanceof Error) throw value;
      return new Response(JSON.stringify(value), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }

    if (path === '/sessions/s1/open') {
      return new Response(JSON.stringify(snapshot), { status: 200 });
    }
    if (path === '/sessions/s1/history') {
      return new Response(
        JSON.stringify({
          sessionId: 's1',
          messages: [
            { role: 'user', content: 'earlier question' },
            { role: 'assistant', content: 'earlier answer' },
          ],
          freshness: 'LIVE',
        }),
        { status: 200 },
      );
    }
    if (path === '/sessions/s1/message') {
      return new Response(JSON.stringify({ accepted: true }), { status: 202 });
    }
    if (path === '/sessions/s1/interrupt') {
      return new Response(JSON.stringify({ interrupted: true }), { status: 200 });
    }
    return new Response(JSON.stringify({}), { status: 200 });
  });
}

let seq = 0;
function event(type: string, payload?: Record<string, unknown>): ManagerEvent {
  seq += 1;
  return { type, seq, timestamp: new Date().toISOString(), sessionId: 's1', payload };
}

beforeEach(() => {
  seq = 0;
  window.localStorage.setItem('jcode-manager.token', 'test-token');
});

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe('SessionDetail', () => {
  // A session open in a jcode terminal window is refused by the harness. Calling
  // that "could not open" sent people hunting for a fault that does not exist;
  // it is a condition with a known remedy.
  it('explains a session that is open in a jcode window', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.includes('/open')) {
          return new Response(
            JSON.stringify({
              error: {
                code: 'SESSION_IN_USE',
                message: 'This session is open in a jcode window. Close it there to open it here.',
                requestId: 'r1',
              },
            }),
            { status: 409, headers: { 'Content-Type': 'application/json' } },
          );
        }
        return new Response(JSON.stringify({}), { status: 200 });
      }),
    );

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    expect(await screen.findByText('This session is open elsewhere')).toBeTruthy();
    expect(await screen.findByText(/retrying automatically/)).toBeTruthy();
    // Not presented as a defect in the session or the Manager.
    expect(screen.queryByText('Could not open this session')).toBeNull();
  });

  it('force-opens a session that is open elsewhere and renders it here', async () => {
    const user = userEvent.setup();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.includes('/force-open')) {
          return new Response(JSON.stringify(snapshot), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        if (url.includes('/open')) {
          return new Response(
            JSON.stringify({
              error: {
                code: 'SESSION_IN_USE',
                message: 'This session is open in a jcode window. Close it there to open it here.',
                requestId: 'r1',
              },
            }),
            { status: 409, headers: { 'Content-Type': 'application/json' } },
          );
        }
        if (url.includes('/history')) {
          return new Response(
            JSON.stringify({
              sessionId: 's1',
              messages: [{ role: 'user', content: 'force-opened history' }],
              freshness: 'LIVE',
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        return new Response(JSON.stringify({}), { status: 200 });
      }),
    );

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    await user.click(await screen.findByRole('button', { name: 'Force open here' }));

    expect(await screen.findByText('force-opened history')).toBeTruthy();
    expect(screen.queryByText('This session is open elsewhere')).toBeNull();
  });

  it('explains when jcode refuses a force takeover', async () => {
    const user = userEvent.setup();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.includes('/force-open')) {
          return new Response(
            JSON.stringify({
              error: {
                code: 'UNSUPPORTED_CAPABILITY',
                message: 'jcode refused the force takeover. Close the other jcode window manually, then retry here.',
                requestId: 'r2',
              },
            }),
            { status: 409, headers: { 'Content-Type': 'application/json' } },
          );
        }
        if (url.includes('/open')) {
          return new Response(
            JSON.stringify({
              error: {
                code: 'SESSION_IN_USE',
                message: 'This session is open in a jcode window. Close it there to open it here.',
                requestId: 'r1',
              },
            }),
            { status: 409, headers: { 'Content-Type': 'application/json' } },
          );
        }
        return new Response(JSON.stringify({}), { status: 200 });
      }),
    );

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    await user.click(await screen.findByRole('button', { name: 'Force open here' }));

    expect(await screen.findByText(/jcode refused the force takeover/)).toBeTruthy();
  });

  it('retries a session open elsewhere on its own, without waiting for a click', async () => {
    vi.useFakeTimers();
    try {
      let attempts = 0;
      vi.stubGlobal(
        'fetch',
        vi.fn(async (url: string) => {
          if (url.includes('/open')) {
            attempts += 1;
            if (attempts < 3) {
              return new Response(
                JSON.stringify({
                  error: {
                    code: 'SESSION_IN_USE',
                    message: 'This session is open in a jcode window. Close it there to open it here.',
                    requestId: `r${attempts}`,
                  },
                }),
                { status: 409, headers: { 'Content-Type': 'application/json' } },
              );
            }
            // Released by the third attempt: the terminal holding it closed.
            return new Response(JSON.stringify(snapshot), { status: 200 });
          }
          if (url.includes('/history')) {
            return new Response(
              JSON.stringify({ sessionId: 's1', messages: [], freshness: 'LIVE' }),
              { status: 200 },
            );
          }
          return new Response(JSON.stringify({}), { status: 200 });
        }),
      );

      renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

      await vi.waitFor(() => expect(screen.getByText('This session is open elsewhere')).toBeTruthy());
      expect(attempts).toBe(1);

      // No click: the retry happens on its own, on a short backoff.
      await vi.advanceTimersByTimeAsync(3000);
      expect(attempts).toBe(2);
      await vi.advanceTimersByTimeAsync(4000);
      expect(attempts).toBe(3);

      // The moment jcode releases it, the pane opens normally rather than
      // continuing to show the error the next attempt already cleared.
      await vi.waitFor(() =>
        expect(screen.queryByText('This session is open elsewhere')).toBeNull(),
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it('opens the session and renders its persisted history', async () => {
    vi.stubGlobal('fetch', mockFetch());

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // History is the authoritative transcript, so it must appear without any
    // live events at all.
    expect(await screen.findByText('earlier question')).toBeTruthy();
    expect(await screen.findByText('earlier answer')).toBeTruthy();
  });

  // The model is a chip beside Send (ROADMAP T7, D10), and the in/out/cached
  // token counts are gone from the session view (D9): usage lives in the panel.
  it('shows the model as a chip beside Send, and no token counts', async () => {
    vi.stubGlobal('fetch', mockFetch());

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    const chip = await screen.findByTestId('model-chip');
    await waitFor(() => expect(chip.textContent).toContain('sonnet-5'));
    const send = screen.getByRole('button', { name: /^send$/i });
    expect(chip.closest('span')?.parentElement?.contains(send)).toBe(true);
    const text = document.body.textContent ?? '';
    expect(text).not.toMatch(/\d[\d,]* in \/ [\d,]+ out/);
    expect(text).not.toMatch(/\d+% of context/);
  });

  // No header bar (D8): the actions are at the right of the context strip.
  it('has no session header, and keeps the session menu in the context strip', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const strip = await screen.findByTestId('context-strip');
    expect(strip.querySelector('[aria-label="Session actions"]')).toBeTruthy();
    // No title bar with a rename target, runtime mark or model button: the
    // only header left inside the session is the side panel's own.
    expect(screen.queryByTitle('Double-click to rename')).toBeNull();
    expect(screen.queryByTitle('Change the model for this session')).toBeNull();
  });

  // `# note` saves a memory through the Manager instead of sending (S5).
  it('saves "# note" as a memory instead of sending it', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/memories': { id: 'mem_1', content: 'always use pnpm', scope: 'project' },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    await user.type(screen.getByLabelText('Message the agent'), '# always use pnpm');
    expect(await screen.findByTestId('memory-hint')).toBeTruthy();
    await user.click(screen.getByTestId('remember-button'));

    expect(await screen.findByTestId('memory-saved')).toBeTruthy();
    const calls = fetchMock.mock.calls.map(([url, init]) => `${(init as RequestInit | undefined)?.method ?? 'GET'} ${String(url)}`);
    expect(calls.some((c) => c.includes('POST') && c.includes('/sessions/s1/memories'))).toBe(true);
    expect(calls.some((c) => c.includes('/sessions/s1/message'))).toBe(false);
    const body = fetchMock.mock.calls.find(([url]) => String(url).includes('/memories'))?.[1] as RequestInit;
    expect(JSON.parse(String(body.body))).toEqual({ content: 'always use pnpm', scope: 'project' });
    expect((screen.getByLabelText('Message the agent') as HTMLTextAreaElement).value).toBe('');
  });

  // A heading is a message, not a memory.
  it('sends "## Heading" as an ordinary message', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');
    await user.type(screen.getByLabelText('Message the agent'), '## Plan');
    expect(screen.queryByTestId('remember-button')).toBeNull();
    expect(screen.getByRole('button', { name: /^send$/i })).toBeTruthy();
  });

  // Fork (S1): in the session menu for jcode, reported to the parent.
  it('forks from the session menu and hands the copy to the parent', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/fork': { sessionId: 's1-copy', name: 'x (fork)', forkedFrom: 's1' },
    });
    vi.stubGlobal('fetch', fetchMock);
    const onForked = vi.fn();
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} onForked={onForked} />);
    await screen.findByText('earlier question');
    await user.click(screen.getByRole('button', { name: /session actions/i }));
    await user.click(await screen.findByText('Fork session'));
    await waitFor(() => expect(onForked).toHaveBeenCalledWith('s1-copy'));
  });

  // S3: at 80%+ of a published window, warn above the box and offer Compact.
  it('warns near the context limit and offers Compact', async () => {
    const ctx = (used: number, source: string) => ({
      context: { usedTokens: used, windowTokens: 1_000_000, windowSource: source, inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0, totalOutputTokens: 0, turns: 1, live: false },
    });
    const fetchMock = mockFetch({
      'GET /sessions/s1/insights': ctx(850_000, 'published'),
      'POST /sessions/s1/compact': { accepted: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const warning = await screen.findByTestId('context-warning');
    expect(warning.textContent).toContain('85% full');
    await user.click(within(warning).getByRole('button', { name: 'Compact' }));
    await waitFor(() => expect(fetchMock.mock.calls.some(([url, init]) => String(url).includes('/compact') && (init as RequestInit)?.method === 'POST')).toBe(true));
  });

  // The warning showed while the session was working and its Compact button was dead: disabled, with only a
  // tooltip to say why. jcode cannot compact in the middle of a turn, so the button now says so and queues the
  // compact for when the turn ends.
  describe('the warning while the session is working', () => {
    const ctx = { context: { usedTokens: 850_000, windowTokens: 1_000_000, windowSource: 'published', inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0, totalOutputTokens: 0, turns: 1, live: false } };
    const posts = (m: ReturnType<typeof mockFetch>) => m.mock.calls.filter(([url, init]) => String(url).includes('/compact') && (init as RequestInit)?.method === 'POST').length;
    const running = [event('session.turn_started'), event('session.text_delta', { text: 'working' })];
    const runningSeed = { sessions: [{ sessionId: 's1', serverId: 'local', state: 'RUNNING', stateSource: 'OBSERVED', rawStatus: 'running', transcriptBytes: 10, archived: false, watched: true, freshness: 'LIVE' }] };

    it('is clickable, says why it cannot compact now, and compacts nothing until the turn ends', async () => {
      const m = mockFetch({ 'GET /sessions/s1/insights': ctx, 'POST /sessions/s1/compact': { accepted: true } });
      vi.stubGlobal('fetch', m);
      const user = userEvent.setup();
      renderWithQuery(<SessionDetail sessionId="s1" events={running} rehydrateKey={0} />, runningSeed);
      const warning = await screen.findByTestId('context-warning');
      expect(warning.textContent).toContain('cannot compact in the middle of a turn');
      const button = within(warning).getByTestId('context-compact') as HTMLButtonElement;
      expect(button.disabled).toBe(false);
      expect(button.textContent).toBe('Compact when done');
      await user.click(button);
      expect(screen.getByTestId('context-warning-text').textContent).toContain('as soon as this turn finishes');
      expect(within(screen.getByTestId('context-warning')).getByTestId('context-compact').textContent).toContain('cancel');
      expect(posts(m)).toBe(0);
    });

    it('sends the compact once the turn has ended, exactly once', async () => {
      const m = mockFetch({ 'GET /sessions/s1/insights': ctx, 'POST /sessions/s1/compact': { accepted: true } });
      vi.stubGlobal('fetch', m);
      const user = userEvent.setup();
      const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
      client.setQueryData(['sessions'], { items: runningSeed.sessions, nextCursor: null, hasMore: false, total: 1 });
      const ui = (events: ManagerEvent[]) => <QueryClientProvider client={client}><SessionDetail sessionId="s1" events={events} rehydrateKey={0} /></QueryClientProvider>;
      const view = render(ui(running));
      await user.click(await within(await screen.findByTestId('context-warning')).findByTestId('context-compact'));
      expect(posts(m)).toBe(0);
      // The turn ends: the list says idle and the stream says so.
      client.setQueryData(['sessions'], { items: [{ ...runningSeed.sessions[0], state: 'IDLE', stateSource: 'OBSERVED' }], nextCursor: null, hasMore: false, total: 1 });
      view.rerender(ui([...running, event('session.turn_completed')]));
      await waitFor(() => expect(posts(m)).toBe(1));
      await new Promise((r) => setTimeout(r, 150));
      expect(posts(m)).toBe(1);
      // Sent once, and the wait is over: if the next turn runs and ends, nothing more is sent on its own.
      client.setQueryData(['sessions'], { items: runningSeed.sessions, nextCursor: null, hasMore: false, total: 1 });
      view.rerender(ui([...running, event('session.turn_completed'), event('session.compacted'), event('session.turn_started')]));
      await new Promise((r) => setTimeout(r, 150));
      client.setQueryData(['sessions'], { items: [{ ...runningSeed.sessions[0], state: 'IDLE', stateSource: 'OBSERVED' }], nextCursor: null, hasMore: false, total: 1 });
      view.rerender(ui([...running, event('session.turn_completed'), event('session.compacted'), event('session.turn_started'), event('session.turn_completed')]));
      await new Promise((r) => setTimeout(r, 250));
      expect(posts(m)).toBe(1);
      expect(screen.getByTestId('context-warning-text').textContent).not.toContain('as soon as this turn finishes');
    });

    it('a second click cancels the wait, and nothing is sent when the turn ends', async () => {
      const m = mockFetch({ 'GET /sessions/s1/insights': ctx, 'POST /sessions/s1/compact': { accepted: true } });
      vi.stubGlobal('fetch', m);
      const user = userEvent.setup();
      const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
      client.setQueryData(['sessions'], { items: runningSeed.sessions, nextCursor: null, hasMore: false, total: 1 });
      const ui = (events: ManagerEvent[]) => <QueryClientProvider client={client}><SessionDetail sessionId="s1" events={events} rehydrateKey={0} /></QueryClientProvider>;
      const view = render(ui(running));
      const button = () => within(screen.getByTestId('context-warning')).getByTestId('context-compact');
      await user.click(await within(await screen.findByTestId('context-warning')).findByTestId('context-compact'));
      await user.click(button());
      expect(button().textContent).toBe('Compact when done');
      client.setQueryData(['sessions'], { items: [{ ...runningSeed.sessions[0], state: 'IDLE', stateSource: 'OBSERVED' }], nextCursor: null, hasMore: false, total: 1 });
      view.rerender(ui([...running, event('session.turn_completed')]));
      await new Promise((r) => setTimeout(r, 250));
      expect(posts(m)).toBe(0);
    });

    it('when idle it is just Compact, and one click sends it', async () => {
      const m = mockFetch({ 'GET /sessions/s1/insights': ctx, 'POST /sessions/s1/compact': { accepted: true } });
      vi.stubGlobal('fetch', m);
      const user = userEvent.setup();
      renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
      const button = await within(await screen.findByTestId('context-warning')).findByTestId('context-compact');
      expect(button.textContent).toBe('Compact');
      await user.click(button);
      await waitFor(() => expect(posts(m)).toBe(1));
    });
  });

  it('lets go of "Compacting…" when the done event never arrives', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const m = mockFetch({ 'GET /sessions/s1/insights': { context: { usedTokens: 850_000, windowTokens: 1_000_000, windowSource: 'published', inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0, totalOutputTokens: 0, turns: 1, live: false } }, 'POST /sessions/s1/compact': { accepted: true } });
      vi.stubGlobal('fetch', m);
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
      const button = await within(await screen.findByTestId('context-warning')).findByTestId('context-compact');
      await user.click(button);
      await waitFor(() => expect(screen.getByTestId('context-compact').textContent).toBe('Compacting…'));
      await vi.advanceTimersByTimeAsync(121_000);
      await waitFor(() => expect(screen.getByTestId('context-warning-text').textContent).toContain('did not report back'));
      expect((screen.getByTestId('context-compact') as HTMLButtonElement).disabled).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  // Seen live: jcode had compacted in the background, the warning still showed
  // the last turn's size, and the click was refused. The banner says why.
  it('explains a refused Compact in the warning itself', async () => {
    const base = mockFetch({ 'GET /sessions/s1/insights': { context: { usedTokens: 803_000, windowTokens: 1_000_000, windowSource: 'published', inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0, totalOutputTokens: 0, turns: 1, live: false } } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (String(url).endsWith('/compact') && init?.method === 'POST')
        return new Response(JSON.stringify({ error: { code: 'OPERATION_REJECTED', message: 'jcode cannot compact this session yet: Context usage too low (2.4%) - nothing to compact.' } }), { status: 409, headers: { 'Content-Type': 'application/json' } });
      return base(url, init);
    }));
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const warning = await screen.findByTestId('context-warning');
    await user.click(within(warning).getByRole('button', { name: 'Compact' }));
    await waitFor(() => expect(screen.getByTestId('context-warning-text').textContent).toContain('Already compacted'));
    expect(screen.getByTestId('context-warning-text').textContent).toContain('2.4%');
  });

  // An observed peak is not a limit, so it never warns.
  it('does not warn against an observed peak', async () => {
    vi.stubGlobal('fetch', mockFetch({
      'GET /sessions/s1/insights': { context: { usedTokens: 900, windowTokens: 900, windowSource: 'observed', inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0, totalOutputTokens: 0, turns: 1, live: false } },
    }));
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByTestId('context-warning')).toBeNull();
  });

  it('sends a prompt and shows it immediately', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    const box = screen.getByLabelText('Message the agent');
    await user.type(box, 'my new prompt');
    await user.click(screen.getByRole('button', { name: /send|queue/i }));

    // Optimistic echo: the user should see their message without waiting for the
    // round trip, since the harness acknowledges by event rather than by reply.
    expect(await screen.findByText('my new prompt')).toBeTruthy();

    await waitFor(() => {
      const called = fetchMock.mock.calls.some(
        ([url, init]) =>
          String(url).endsWith('/sessions/s1/message') && (init as RequestInit)?.method === 'POST',
      );
      expect(called).toBe(true);
    });

    // The draft is cleared so the next prompt starts empty.
    expect((box as HTMLTextAreaElement).value).toBe('');
  });

  it('submits on Enter and inserts a newline on Shift+Enter', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    const box = screen.getByLabelText('Message the agent');
    await user.type(box, 'line one{Shift>}{Enter}{/Shift}line two');
    expect((box as HTMLTextAreaElement).value).toContain('\n');

    await user.type(box, '{Enter}');
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s1/message')),
      ).toBe(true);
    });
  });

  it('does not send an empty or whitespace-only prompt', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    const box = screen.getByLabelText('Message the agent');
    await user.type(box, '   {Enter}');

    expect(
      fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s1/message')),
    ).toBe(false);
  });

  it('renders streamed text from live events', async () => {
    vi.stubGlobal('fetch', mockFetch());

    const { rerender } = renderWithQuery(
      <SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />,
    );
    await screen.findByText('earlier question');

    const events = [
      event('session.turn_started'),
      event('session.text_delta', { text: 'Streamed ' }),
      event('session.text_delta', { text: 'reply' }),
    ];

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    rerender(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={events} rehydrateKey={0} />
      </QueryClientProvider>,
    );

    expect(await screen.findByText(/Streamed reply/)).toBeTruthy();
  });

  /**
   * A turn that never formally ended must not leave the header stuck.
   *
   * The reported session sat RUNNING for twelve hours: its last frame was a
   * failed tool call and `turn_done` never arrived. The server now retires such
   * a state once the connection has been silent, but this page derives its
   * header from the event stream and would only ever *raise* state to RUNNING
   * from the list, never lower it. So the corrected answer could arrive from
   * the server and be discarded here, and the page would still say Running
   * until it was reloaded.
   *
   * The list is authoritative about this in both directions, because it is the
   * only side that can see silence: the absence of an event is not itself an
   * event, so nothing will ever arrive here to say a turn ended.
   */
  it('accepts the list saying a turn has ended, not only that one began', async () => {
    vi.stubGlobal('fetch', mockFetch());

    const events = [
      event('session.turn_started'),
      event('session.text_delta', { text: 'working' }),
      // ...and then nothing. No turn_completed, no status_changed.
    ];

    const { rerender } = renderWithQuery(
      <SessionDetail sessionId="s1" events={events} rehydrateKey={0} />,
      {
        sessions: [
          { sessionId: 's1', serverId: 'local', state: 'RUNNING', rawStatus: 'idle',
            transcriptBytes: 10, archived: false, watched: true, freshness: 'LIVE' },
        ],
      },
    );

    await waitFor(() => expect(document.querySelector('[data-session-id]')?.getAttribute('data-state')).toBe('RUNNING'));

    // The server's stream-silence rule now reports it idle. Re-seed the list
    // the way a refetch would and re-render with the same stale events.
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(['sessions'], {
      items: [
        { sessionId: 's1', serverId: 'local', state: 'IDLE', stateSource: 'INFERRED',
          rawStatus: 'idle', transcriptBytes: 10, archived: false, watched: true,
          freshness: 'LIVE' },
      ],
      nextCursor: null,
      hasMore: false,
      total: 1,
    });
    rerender(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={events} rehydrateKey={0} />
      </QueryClientProvider>,
    );

    await waitFor(() => expect(document.querySelector('[data-session-id]')?.getAttribute('data-state')).toBe('IDLE'));
    expect(screen.queryByText('Running')).toBeNull();
  });

  // The generic error message says "See details for the raw message", and for a
  // long time there were no details on the page: the backend sent the provider's
  // raw text and the transcript dropped it. A user seeing this had no way to
  // learn what actually failed.
  it('shows the raw provider text behind a disclosure on an error', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    const events = [
      event('session.turn_started'),
      event('session.error', {
        code: 'UNKNOWN',
        message: 'The agent reported an error. See details for the raw message.',
        detail:
          '{"type":"error","error":{"type":"invalid_request_error","message":"tool_use_id not found"}}',
      }),
    ];

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={events} rehydrateKey={0} />
      </QueryClientProvider>,
    );

    await screen.findByText(/See details for the raw message/);
    // Collapsed to start: the raw text is usually a wall of JSON.
    const disclosure = await screen.findByText('Raw message');
    await user.click(disclosure);
    // And the sentence is lifted out of the envelope rather than shown as JSON.
    expect(await screen.findByText(/tool_use_id not found/)).toBeTruthy();
  });

  it('renders a tool call and reveals its output on demand', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    const events = [
      event('session.turn_started'),
      event('tool.started', { callId: 'c1', name: 'bash' }),
      event('tool.completed', { callId: 'c1', name: 'bash', output: 'command output here' }),
    ];

    renderWithQuery(<SessionDetail sessionId="s1" events={events} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    expect(await screen.findByText('bash')).toBeTruthy();
    // A collapsed call previews its first line, so it says something without
    // being opened; the full output stays out of the DOM until asked for, because
    // tool results are routinely huge.
    expect(document.querySelector('pre')).toBeNull();

    await user.click(screen.getByRole('button', { name: /bash/ }));
    await waitFor(() => {
      expect(document.querySelector('pre')?.textContent).toContain('command output here');
    });
  });

  // Interrupt lives in the session menu rather than in the header. It used to be
  // a button that appeared only while running, so the header rearranged itself
  // every time the agent started or stopped.
  it('offers interrupt in the menu while running', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' } }),
    );
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    // Not sitting in the header any more, which is the point of the move.
    expect(screen.queryByRole('button', { name: 'Interrupt' })).toBeNull();

    await user.click(await screen.findByRole('button', { name: /session actions/i }));
    const item = await screen.findByText('Interrupt this turn');
    expect(item).toBeTruthy();
    expect(item.closest('button')?.hasAttribute('disabled')).toBe(false);
  });

  // Present but inert when idle, rather than absent. A menu whose items come and
  // go teaches nothing about what the app can do, and moves the remaining items
  // under the cursor.
  it('keeps interrupt visible but disabled when there is nothing to stop', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    await user.click(screen.getByRole('button', { name: /session actions/i }));
    const item = await screen.findByText('Nothing to interrupt');
    expect(item.closest('button')?.hasAttribute('disabled')).toBe(true);
  });

  // Interrupting throws away work in progress, so a stray menu click must not
  // do it. The menu opens a question; only answering it stops the turn.
  it('asks before interrupting from the menu', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' },
      'POST /sessions/s2/interrupt': { interrupted: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    await user.click(await screen.findByRole('button', { name: /session actions/i }));
    await user.click(await screen.findByText('Interrupt this turn'));

    // The question, and nothing sent yet.
    expect(await screen.findByText(/stop this turn/i)).toBeTruthy();
    expect(
      fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s2/interrupt')),
    ).toBe(false);

    await user.click(screen.getByRole('button', { name: 'Interrupt' }));
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s2/interrupt')),
      ).toBe(true);
    });
  });

  // Escape is the key a terminal user reaches for to stop an agent. It asks
  // first, because it is also the key people press by reflex.
  it('offers to interrupt when Escape is pressed in the composer', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' },
      'POST /sessions/s2/interrupt': { interrupted: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    const box = await screen.findByPlaceholderText(/queue|prompt/i);
    await user.click(box);
    await user.keyboard('{Escape}');

    expect(await screen.findByText(/stop this turn/i)).toBeTruthy();
    expect(
      fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s2/interrupt')),
    ).toBe(false);

    await user.click(screen.getByRole('button', { name: 'Interrupt' }));
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s2/interrupt')),
      ).toBe(true);
    });
  });

  // Escape on an idle session has nothing to stop, so it must not raise a
  // dialog asking to stop nothing.
  it('does nothing on Escape when the session is idle', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    await user.click(screen.getByPlaceholderText(/send a prompt/i));
    await user.keyboard('{Escape}');

    expect(screen.queryByText(/stop this turn/i)).toBeNull();
  });

  // Escape is a keyboard gesture, so confirming it must be one too. Without
  // focus on the confirm button the user has to reach for the mouse, which
  // undoes the point of the shortcut.
  it('focuses Interrupt so Escape then Enter stops the turn', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' },
      'POST /sessions/s2/interrupt': { interrupted: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    const box = await screen.findByPlaceholderText(/queue|prompt/i);
    await user.click(box);
    await user.keyboard('{Escape}');

    const confirm = await screen.findByRole('button', { name: 'Interrupt' });
    await waitFor(() => expect(document.activeElement).toBe(confirm));

    // Enter on the focused button is what actually sends it.
    await user.keyboard('{Enter}');
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s2/interrupt')),
      ).toBe(true);
    });
  });

  // Correcting an incomplete prompt should not mean retyping it: the editor
  // opens with what the agent is working on.
  it('offers to edit the prompt being processed, seeded with its text', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' },
        'GET /sessions/s2/history': {
          sessionId: 's2',
          messages: [{ role: 'user', content: 'refactor the parser' }],
          freshness: 'LIVE',
        },
      }),
    );
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    await user.click(await screen.findByRole('button', { name: /edit this prompt/i }));

    // The original text is there to edit rather than an empty box.
    const editor = await screen.findByDisplayValue('refactor the parser');
    expect(editor).toBeTruthy();
  });

  // The edit is one action: stop the turn, then send the corrected prompt.
  it('interrupts and sends the corrected prompt', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' },
      'GET /sessions/s2/history': {
        sessionId: 's2',
        messages: [{ role: 'user', content: 'refactor the parser' }],
        freshness: 'LIVE',
      },
      'POST /sessions/s2/interrupt': { interrupted: true },
      'POST /sessions/s2/message': { accepted: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    await user.click(await screen.findByRole('button', { name: /edit this prompt/i }));
    const editor = await screen.findByDisplayValue('refactor the parser');
    await user.clear(editor);
    await user.type(editor, 'refactor the parser, keeping the old API');
    // Exactly this label: the toolbar button that opened the editor also
    // contains that phrase, and clicking it would only reopen the editor.
    await user.click(screen.getByRole('button', { name: 'Replace prompt' }));

    await waitFor(
      () => {
        expect(
          fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s2/interrupt')),
        ).toBe(true);
      },
      { timeout: 3000 },
    );
    await waitFor(
      () => {
        const sent = fetchMock.mock.calls.find(([url]) =>
          String(url).endsWith('/sessions/s2/message'),
        );
        expect(sent).toBeTruthy();
        expect(String((sent?.[1] as RequestInit)?.body)).toContain('keeping the old API');
      },
      { timeout: 3000 },
    );
  });

  // A two-row box is unreadable for the long prompts people write for agents.
  it('expands the composer into a larger editor that keeps the draft', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    const box = screen.getByPlaceholderText(/send a prompt/i);
    await user.type(box, 'a long prompt');

    await user.click(screen.getByRole('button', { name: /expand the composer/i }));

    // Both boxes hold the draft, which is the point: expanding is a change of
    // view, not a second place to type. Two matches is therefore the correct
    // result, and one would mean the editor opened empty.
    const boxes = await screen.findAllByDisplayValue('a long prompt');
    expect(boxes).toHaveLength(2);
    // The roomy one is a textarea with its own placeholder, so it is
    // identifiable rather than merely present.
    expect(screen.getByPlaceholderText(/markdown is supported/i)).toBeTruthy();
  });

  // Prompts carry structure, and showing the markers raw made a prompt read
  // worse than the reply to it.
  it('renders a user prompt as markdown', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'GET /sessions/s1/history': {
          sessionId: 's1',
          messages: [{ role: 'user', content: 'run `make test` and **stop** on failure' }],
          freshness: 'LIVE',
        },
      }),
    );
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // Formatted, not literal: the backticks and asterisks are gone from the text.
    const code = await screen.findByText('make test');
    expect(code.tagName.toLowerCase()).toBe('code');
    expect(screen.getByText('stop').tagName.toLowerCase()).toBe('strong');
  });

  // The key is pressed by reflex from wherever the eye is, which is usually the
  // transcript rather than the text box. Bound to the composer alone, Escape
  // did nothing unless the caret happened to be in it: the reported bug.
  it('offers to interrupt on Escape even when the composer is not focused', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' } }),
    );
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);
    await screen.findByRole('button', { name: /session actions/i });

    // Nothing focused: the user has been reading, not typing.
    (document.activeElement as HTMLElement | null)?.blur();
    await user.keyboard('{Escape}');

    expect(await screen.findByText(/stop this turn/i)).toBeTruthy();
  });

  // An open menu is the nearer thing to dismiss. Stopping the agent because
  // someone closed a file list would be a lot of damage from one key.
  it('closes an open picker on Escape instead of interrupting', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' },
        // An empty query is omitted from the URL, so this is the bare-`@` request.
        'GET /sessions/s2/files?limit=50': {
          items: [{ path: 'main.go', name: 'main.go' }],
        },
      }),
    );
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    const box = await screen.findByPlaceholderText(/queue|prompt/i);
    await user.click(box);
    await user.type(box, '@');
    await screen.findByText('main.go');

    await user.keyboard('{Escape}');

    // The list closed, and the agent was left alone.
    await waitFor(() => expect(screen.queryByText('main.go')).toBeNull());
    expect(screen.queryByText(/stop this turn/i)).toBeNull();

    // A second Escape, with nothing left to dismiss, does reach the agent.
    await user.keyboard('{Escape}');
    expect(await screen.findByText(/stop this turn/i)).toBeTruthy();
  });

  // Typing `@` offers the project's files, the way a terminal agent does.
  it('offers project files after an @ and inserts the chosen path', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        // An empty query is omitted from the URL, so this is the bare-`@` request.
        'GET /sessions/s1/files?limit=50': {
          items: [
            { path: 'backend/internal/api.go', name: 'api.go', dir: 'backend/internal' },
            { path: 'web/src/App.tsx', name: 'App.tsx', dir: 'web/src' },
          ],
        },
        'GET /sessions/s1/files?q=api&limit=50': {
          items: [{ path: 'backend/internal/api.go', name: 'api.go', dir: 'backend/internal' }],
        },
      }),
    );
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    const box = screen.getByPlaceholderText(/send a prompt/i);
    await user.click(box);
    await user.type(box, '@api');

    const option = await screen.findByText('api.go');
    await user.click(option);

    await waitFor(() => {
      expect((box as HTMLTextAreaElement).value).toContain('@backend/internal/api.go');
    });
  });

  it('gives every action in the session menu an icon as well as its label', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');
    await user.click(screen.getByRole('button', { name: /session actions/i }));

    for (const label of [/rename session/i, /archive session/i]) {
      const item = await screen.findByText(label);
      // The words stay: an icon alone would be a guess. The glyph is what makes
      // the menu scannable.
      const row = item.closest('button') ?? item.parentElement;
      expect(row?.querySelector('svg')).toBeTruthy();
    }
  });

  it('labels a non-live connection instead of implying the data is current', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s1/open': {
          ...snapshot,
          connectionState: 'RECONNECTING',
          freshness: 'STALE',
        },
      }),
    );

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // Honesty rule: stale must never be presented as live.
    expect(await screen.findByText(/RECONNECTING/)).toBeTruthy();
  });

  it('reports a failure to open with a retry action rather than a blank pane', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(
          JSON.stringify({
            error: {
              code: 'SESSION_NOT_FOUND',
              message: 'This session is no longer available on the jcode server.',
              requestId: 'req_x',
            },
          }),
          { status: 404 },
        ),
      ),
    );

    renderWithQuery(<SessionDetail sessionId="gone" events={[]} rehydrateKey={0} />);

    expect(await screen.findByText(/no longer available/i)).toBeTruthy();
    expect(screen.getByRole('button', { name: /retry/i })).toBeTruthy();
  });

  it('refetches history when the rehydrate key changes', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { rerender } = render(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />
      </QueryClientProvider>,
    );
    await screen.findByText('earlier question');

    const before = fetchMock.mock.calls.filter(([url]) =>
      String(url).endsWith('/history'),
    ).length;

    rerender(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={[]} rehydrateKey={1} />
      </QueryClientProvider>,
    );

    // Protocol v1 cannot replay, so a reported gap must trigger a real refetch;
    // this is the whole recovery story.
    await waitFor(() => {
      const after = fetchMock.mock.calls.filter(([url]) =>
        String(url).endsWith('/history'),
      ).length;
      expect(after).toBeGreaterThan(before);
    });
  });

  /**
   * A dropped WebSocket frame around `turn_started` left the header, the
   * composer placeholder, and the working animation all stuck reporting the
   * session's *previous* resting state (IDLE/COMPLETED) even while the
   * sidebar, which polls the session list independently, correctly showed
   * RUNNING. `rehydrateKey` already exists for exactly this "something was
   * missed" signal; it only ever refetched history, never the snapshot the
   * header and composer actually read state from.
   */
  it('refetches the snapshot too when the rehydrate key changes, so a missed event cannot leave the header stuck stale', async () => {
    let openCalls = 0;
    const fetchMock = vi.fn(async (url: string) => {
      const path = url.replace('/api/v1', '');
      if (path === '/sessions/s1/open') {
        openCalls += 1;
        // First open: stale, reports IDLE, as if the turn_started frame that
        // would have moved this connection's own state never arrived.
        // Second open (triggered by the rehydrate): the true, current state.
        const body =
          openCalls === 1
            ? { ...snapshot, state: 'IDLE', stateSource: 'OBSERVED' }
            : { ...snapshot, state: 'RUNNING', stateSource: 'OBSERVED' };
        return new Response(JSON.stringify(body), { status: 200 });
      }
      if (path === '/sessions/s1/history') {
        return new Response(
          JSON.stringify({
            sessionId: 's1',
            messages: [
              { role: 'user', content: 'earlier question' },
              { role: 'assistant', content: 'earlier answer' },
            ],
            freshness: 'LIVE',
          }),
          { status: 200 },
        );
      }
      return new Response(JSON.stringify({}), { status: 200 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { rerender } = render(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />
      </QueryClientProvider>,
    );
    await waitFor(() => expect(document.querySelector('[data-session-id]')?.getAttribute('data-state')).toBe('IDLE'));

    rerender(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={[]} rehydrateKey={1} />
      </QueryClientProvider>,
    );

    // The header badge catches up to what the sidebar already knew, without
    // needing any live event to arrive first.
    await waitFor(() => expect(document.querySelector('[data-session-id]')?.getAttribute('data-state')).toBe('RUNNING'));
    expect(openCalls).toBeGreaterThanOrEqual(2);
  });

  it('renders settled assistant text as markdown, not raw source', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'GET /sessions/s1/history': {
          sessionId: 's1',
          messages: [{ role: 'assistant', content: '## A heading\n\nAnd **bold** text.' }],
          freshness: 'LIVE',
        },
      }),
    );

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // Agents emit markdown constantly. Showing the literal ## and ** was the
    // first thing visible in a real browser screenshot.
    const heading = await screen.findByRole('heading', { name: 'A heading' });
    expect(heading).toBeTruthy();
    expect(document.querySelector('strong')?.textContent).toBe('bold');
    expect(document.body.textContent).not.toContain('## A heading');
  });

  it('renders streaming text as plain text so it does not reflow', async () => {
    vi.stubGlobal('fetch', mockFetch());

    const events = [
      event('session.turn_started'),
      event('session.text_delta', { text: '## partial head' }),
    ];
    renderWithQuery(<SessionDetail sessionId="s1" events={events} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    // Half-written markdown must not be formatted, or the output jumps on every
    // delta.
    expect(await screen.findByText(/## partial head/)).toBeTruthy();
  });

  it('shows a tool result without inventing a name', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'GET /sessions/s1/history': {
          sessionId: 's1',
          messages: [{ role: 'tool', content: 'historical output' }],
          freshness: 'LIVE',
        },
      }),
    );

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // Persisted history carries no tool name and jcode supplies none, so the row
    // must not print a plausible-looking one. The word is announced to assistive
    // technology only, since repeating "tool" down a dozen visible rows said
    // nothing.
    expect(await screen.findByText('Tool result')).toBeTruthy();
    expect(screen.queryByText(/^bash$/)).toBeNull();
    // The output is still reachable, which is the part that matters.
    expect(screen.getByRole('button', { name: /Tool result/ })).toBeTruthy();
  });

  it('does not execute HTML from agent output', async () => {
    // §100: agent content must be sanitized. A model can be induced to emit HTML,
    // and markdown renderers historically allowed raw HTML through.
    vi.stubGlobal('fetch', mockFetch({
      'GET /sessions/s1/history': {
        sessionId: 's1',
        messages: [{
          role: 'assistant',
          content: 'before <img src=x onerror="window.__pwned = true"> <script>window.__pwned = true</script> after',
        }],
        freshness: 'LIVE',
      },
    }));

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText(/before/);

    expect((window as unknown as Record<string, unknown>).__pwned).toBeUndefined();
    expect(document.querySelector('script')).toBeNull();
    // No live img element should have been created from the payload.
    expect(document.querySelector('img[src="x"]')).toBeNull();
  });

  it('does not execute HTML arriving in a live delta', async () => {
    vi.stubGlobal('fetch', mockFetch());

    const events = [
      event('session.turn_started'),
      event('session.text_delta', { text: '<script>window.__pwned2 = true</script>' }),
      event('session.turn_completed'),
    ];
    renderWithQuery(<SessionDetail sessionId="s1" events={events} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    expect((window as unknown as Record<string, unknown>).__pwned2).toBeUndefined();
    expect(document.querySelector('script')).toBeNull();
  });

  it('does not execute HTML inside tool output', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    const events = [
      event('tool.started', { callId: 'c1', name: 'bash' }),
      event('tool.completed', {
        callId: 'c1',
        name: 'bash',
        output: '<script>window.__pwned3 = true</script>',
      }),
    ];
    renderWithQuery(<SessionDetail sessionId="s1" events={events} rehydrateKey={0} />);
    await screen.findByText('bash');
    await user.click(screen.getByRole('button', { name: /bash/ }));

    // Tool output is the most likely place for hostile content: it can contain
    // whatever a command printed.
    expect((window as unknown as Record<string, unknown>).__pwned3).toBeUndefined();
    expect(document.querySelector('script')).toBeNull();
  });

  it('truncates very large tool output before it reaches the DOM', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    const huge = 'x'.repeat(200000);
    const events = [
      event('tool.started', { callId: 'c1', name: 'bash' }),
      event('tool.completed', { callId: 'c1', name: 'bash', output: huge }),
    ];
    renderWithQuery(<SessionDetail sessionId="s1" events={events} rehydrateKey={0} />);
    await screen.findByText('bash');
    await user.click(screen.getByRole('button', { name: /bash/ }));

    // §103: megabytes of command output must not be rendered.
    const pre = document.querySelector('pre');
    expect(pre?.textContent?.length ?? 0).toBeLessThan(10000);
    // The user is told how much is hidden, and can reveal more.
    expect(document.body.textContent).toMatch(/Showing [\d,]+ of [\d,]+ characters/);
    expect(screen.getByRole('button', { name: /show more/i })).toBeTruthy();
  });

  it('copies the full output even when the DOM shows a truncated slice', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    const huge = 'y'.repeat(200000);
    const written: string[] = [];
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async (text: string) => void written.push(text) },
    });

    const events = [
      event('tool.started', { callId: 'c1', name: 'bash' }),
      event('tool.completed', { callId: 'c1', name: 'bash', output: huge }),
    ];
    renderWithQuery(<SessionDetail sessionId="s1" events={events} rehydrateKey={0} />);
    await screen.findByText('bash');
    await user.click(screen.getByRole('button', { name: /bash/ }));
    await user.click(screen.getByRole('button', { name: /copy output/i }));

    // The user asked for the result, not for whatever happens to be rendered.
    expect(written[0]?.length).toBe(200000);
  });

  it('keeps the draft when the connection drops', async () => {
    // §25: a draft must survive a temporary disconnect. Losing what the user
    // typed because the socket blipped would be indefensible.
    const openResponses = [
      { ...snapshot },
      { ...snapshot, connectionState: 'RECONNECTING', freshness: 'STALE' },
    ];
    let openCall = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        const path = String(url);
        if (path.endsWith('/open')) {
          const body = openResponses[Math.min(openCall, openResponses.length - 1)];
          openCall += 1;
          return new Response(JSON.stringify(body), { status: 200 });
        }
        if (path.endsWith('/history')) {
          return new Response(
            JSON.stringify({ sessionId: 's1', messages: [], freshness: 'LIVE' }),
            { status: 200 },
          );
        }
        return new Response('{}', { status: 200 });
      }),
    );
    const user = userEvent.setup();

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { rerender } = render(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />
      </QueryClientProvider>,
    );

    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'a half-written thought');

    // A reconnect arrives as a new event, which re-renders the pane.
    rerender(
      <QueryClientProvider client={client}>
        <SessionDetail
          sessionId="s1"
          events={[event('server.reconnecting', { retryInMs: 1000 })]}
          rehydrateKey={0}
        />
      </QueryClientProvider>,
    );

    expect((screen.getByLabelText('Message the agent') as HTMLTextAreaElement).value).toBe(
      'a half-written thought',
    );
  });

  it('does not crash on an unknown event type', async () => {
    vi.stubGlobal('fetch', mockFetch());

    const events = [event('some.future.event', { anything: true })];
    renderWithQuery(<SessionDetail sessionId="s1" events={events} rehydrateKey={0} />);

    expect(await screen.findByText('earlier question')).toBeTruthy();
  });
});

describe('pasting an image', () => {
  /**
   * jcode cannot receive an image in a message, so the Manager saves it and the
   * composer references it by path. These pin down that contract.
   */
  const pngFile = () =>
    new File([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], 'shot.png', { type: 'image/png' });

  it('uploads a pasted image and puts its path in the draft', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': {
        path: '/tmp/project/.jcode-manager/pasted/pasted-20260819-120000.000.png',
        name: 'pasted-20260819-120000.000.png',
        bytes: 4,
        type: 'image/png',
      },
    });
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    // jsdom's paste event carries no clipboardData, so it is supplied directly.
    const file = pngFile();
    fireEvent.paste(box, { clipboardData: { files: [file], types: ['Files'] } });

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => String(url).includes('/sessions/s1/images')),
      ).toBe(true);
    });

    // The path is shown as a chip rather than typed into the draft: a
    // 60-character absolute path in a box meant for a sentence pushed the
    // message itself out of view. It is appended to the message at submit.
    expect(await screen.findByLabelText(/remove pasted-20260819-120000\.000\.png/i)).toBeTruthy();
    expect((box as HTMLTextAreaElement).value).toBe('');
  });

  it('keeps what was already typed', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': { path: '/tmp/p/.jcode-manager/pasted/a.png', name: 'a.png', bytes: 4, type: 'image/png' },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);
    await user.type(box, 'look at this');

    fireEvent.paste(box, { clipboardData: { files: [pngFile()], types: ['Files'] } });

    // The typed text is untouched, and the attachment sits beside it rather
    // than being appended into it.
    expect(await screen.findByLabelText(/remove a\.png/i)).toBeTruthy();
    expect((box as HTMLTextAreaElement).value).toBe('look at this');
  });

  /**
   * The path left the draft, so this is the test that it still reaches the agent.
   *
   * Moving the path out of the textarea was a presentation change and must not
   * become a behaviour change: the agent has no way to receive the bytes, so the
   * path is the whole mechanism. It is appended at submit instead of being typed
   * in, and this asserts what actually goes over the wire.
   */
  it('sends the attachment path with the message', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': {
        path: '/tmp/p/.jcode-manager/pasted/sent.png',
        name: 'sent.png',
        bytes: 4,
        type: 'image/png',
      },
      'POST /sessions/s1/message': { accepted: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);
    await user.type(box, 'what is in this');

    fireEvent.paste(box, { clipboardData: { files: [pngFile()], types: ['Files'] } });
    await screen.findByLabelText(/remove sent\.png/i);

    await user.click(screen.getByRole('button', { name: /^send$/i }));

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url]) => String(url).includes('/message'));
      expect(call).toBeTruthy();
      const body = JSON.parse(String((call?.[1] as RequestInit)?.body));
      expect(body.content).toBe('what is in this\n/tmp/p/.jcode-manager/pasted/sent.png');
    });
  });

  /**
   * A file on its own is a complete instruction: "look at this" is implied by
   * dropping it. Send used to be disabled until something was typed, which made
   * a dropped file look like it had not registered.
   */
  it('can send an attachment with no words', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': {
        path: '/tmp/p/.jcode-manager/pasted/alone.png',
        name: 'alone.png',
        bytes: 4,
        type: 'image/png',
      },
      'POST /sessions/s1/message': { accepted: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    fireEvent.paste(box, { clipboardData: { files: [pngFile()], types: ['Files'] } });
    await screen.findByLabelText(/remove alone\.png/i);

    const send = screen.getByRole('button', { name: /^send$/i });
    expect((send as HTMLButtonElement).disabled).toBe(false);
    await user.click(send);

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url]) => String(url).includes('/message'));
      expect(JSON.parse(String((call?.[1] as RequestInit)?.body)).content).toBe(
        '/tmp/p/.jcode-manager/pasted/alone.png',
      );
    });
  });

  it('leaves ordinary text pastes alone', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    fireEvent.paste(box, { clipboardData: { files: [], types: ['text/plain'] } });

    // No upload, and the browser's own paste is not prevented.
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => String(url).includes('/images')),
      ).toBe(false);
    });
  });

  it('says so when the upload fails, rather than losing the image silently', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': new Error('Images are limited to 10 MB.'),
    });
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    fireEvent.paste(box, { clipboardData: { files: [pngFile()], types: ['Files'] } });

    expect(await screen.findByText(/limited to 10 MB/i)).toBeTruthy();
  });

  /**
   * Dropping a file that is not an image.
   *
   * The drop handler read the clipboard's image filter, so dragging a source
   * file or a log onto the composer did nothing at all: no upload, no message,
   * no error. Handing the agent a file is the ordinary case for a drop, where a
   * screenshot is the ordinary case for a paste.
   */
  it('accepts a dropped file that is not an image', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': {
        path: '/tmp/p/.jcode-manager/pasted/20260831-120000.000-main.go',
        name: '20260831-120000.000-main.go',
        bytes: 12,
        type: 'text/x-go',
        image: false,
      },
    });
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    const file = new File(['package main'], 'main.go', { type: 'text/x-go' });
    fireEvent.drop(box, { dataTransfer: { files: [file], types: ['Files'] } });

    // Shown as a chip; the path joins the message at submit.
    expect(await screen.findByLabelText(/remove main\.go/i)).toBeTruthy();

    // The filename travels with the upload: the agent can do something with
    // `main.go` and nothing with a generated name.
    const call = fetchMock.mock.calls.find(([url]) => String(url).includes('/images'));
    expect(JSON.parse(String((call?.[1] as RequestInit)?.body)).name).toBe('main.go');
  });

  /**
   * A paste is not a drop. Intercepting a copied text file would break ⌘V for
   * ordinary text, so paste stays filtered to images even though drop does not.
   */
  it('still ignores a non-image on paste', async () => {
    const fetchMock = mockFetch({});
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    const file = new File(['package main'], 'main.go', { type: 'text/x-go' });
    fireEvent.paste(box, { clipboardData: { files: [file], types: ['Files'] } });

    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/images'))).toBe(false);
    expect((box as HTMLTextAreaElement).value).toBe('');
  });

  it('accepts a dropped image too', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': { path: '/tmp/p/.jcode-manager/pasted/d.png', name: 'd.png', bytes: 4, type: 'image/png' },
    });
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    fireEvent.drop(box, { dataTransfer: { files: [pngFile()], types: ['Files'] } });

    // Shown as a chip; the path joins the message at submit.
    expect(await screen.findByLabelText(/remove d\.png/i)).toBeTruthy();
  });
});

/**
 * Model switching and steering.
 *
 * Both existed in the API and the client from the start and neither had a
 * control, so a user had to drop to the CLI for either.
 */
describe('model switching', () => {
  it('filters a long model list by every typed word, in any order', () => {
    const models = [
      'anthropic/claude-sonnet-5',
      'anthropic/claude-opus-4',
      'openai/gpt-5.5',
      'google/gemini-3-pro',
    ];
    expect(filterModels(models, 'sonnet 5')).toEqual(['anthropic/claude-sonnet-5']);
    expect(filterModels(models, '5 sonnet')).toEqual(['anthropic/claude-sonnet-5']);
    expect(filterModels(models, 'anthropic')).toHaveLength(2);
    expect(filterModels(models, '')).toEqual(models);
    expect(filterModels(models, 'nothing-here')).toEqual([]);
  });


/**
 * What changing the model actually does, said for the runtime doing it.
 *
 * This drifted while it was inline: Claude Code was corrected and Codex was
 * left being told the change happened "in jcode itself", a runtime it has
 * nothing to do with. The condition was written for one runtime where the fact
 * is about both, and nothing asserted the wording, so nothing noticed.
 */
/**
 * Reasoning belongs above the answer it produced.
 *
 * The model reasons and then replies. They arrive in that order, but the
 * transcript is (history + live events): the answer is already in the
 * refetched history while the reasoning survives only as a live event, so
 * appending puts the thinking below the conclusion it led to. Seen in the
 * running app against a real Codex turn.
 */
describe('where a turn’s reasoning sits', () => {
  const entry = (kind: string, text: string) => ({ id: `${kind}-${text}`, kind, text }) as never;

  it('lifts reasoning above the answer it preceded', () => {
    const ordered = orderReasoningBeforeAnswers([
      entry('user', 'prove it'),
      entry('assistant', 'Assume finitely many primes.'),
      entry('reasoning', "**Clarifying Euclid's proof**"),
    ]);

    expect(ordered.map((e) => e.kind)).toEqual(['user', 'reasoning', 'assistant']);
  });

  it('keeps several reasoning entries together, in their own order', () => {
    const ordered = orderReasoningBeforeAnswers([
      entry('assistant', 'the answer'),
      entry('reasoning', 'first thought'),
      entry('reasoning', 'second thought'),
    ]);

    expect(ordered.map((e) => e.text)).toEqual(['first thought', 'second thought', 'the answer']);
  });

  /** A settled conversation must not be rewritten by a later turn. */
  it('leaves earlier turns alone', () => {
    const settled = [
      entry('user', 'first question'),
      entry('assistant', 'first answer'),
      entry('user', 'second question'),
      entry('assistant', 'second answer'),
      entry('reasoning', 'thinking about the second'),
    ];

    const ordered = orderReasoningBeforeAnswers(settled);
    expect(ordered.map((e) => e.kind)).toEqual([
      'user',
      'assistant',
      'user',
      'reasoning',
      'assistant',
    ]);
  });

  it('does nothing when reasoning is already in the right place', () => {
    const already = [entry('reasoning', 'thinking'), entry('assistant', 'answer')];
    expect(orderReasoningBeforeAnswers(already)).toBe(already);
  });

  it('does nothing to a transcript with no trailing reasoning', () => {
    const plain = [entry('user', 'hi'), entry('assistant', 'hello')];
    expect(orderReasoningBeforeAnswers(plain)).toBe(plain);
  });

  /** Identity, not just equal contents: with no answer there is nothing to move. */
  it('survives a transcript that is only reasoning', () => {
    const only = [entry('reasoning', 'thinking')];
    expect(orderReasoningBeforeAnswers(only)).toBe(only);
  });
});

/**
 * The unit tests above cover the ordering function. This covers the wiring,
 * which is where it actually broke: the branch taken once a turn has settled
 * (no optimistic prompt in flight) returned early and never reordered, so in
 * the running app the reasoning still rendered below the answer.
 */
describe('reasoning placement in the rendered transcript', () => {
  it('renders reasoning above the answer once the turn has settled', async () => {
    vi.stubGlobal('fetch', mockFetch());

    // History carries the answer; reasoning survives only as a live event.
    const events = [
      event('session.reasoning_delta', { text: 'Clarifying the approach' }),
      event('session.reasoning_done'),
    ];

    renderWithQuery(<SessionDetail sessionId="s1" events={events} rehydrateKey={0} />);
    await screen.findByText(/Clarifying the approach/);

    const rendered = document.body.textContent || '';
    expect(rendered.indexOf('Clarifying the approach')).toBeLessThan(
      rendered.indexOf('earlier answer'),
    );
  });
});

describe('what changing the model does', () => {
  it('tells a subprocess runtime the change lands on the next turn', () => {
    for (const runtime of ['claude-code', 'codex']) {
      const note = modelChangeNote(runtime);
      expect(note).toMatch(/next turn/i);
      // Neither runs inside jcode, so saying so would be untrue.
      expect(note).not.toMatch(/jcode/i);
    }
  });

  it('tells a jcode session the change is made in jcode', () => {
    const note = modelChangeNote('jcode');
    expect(note).toMatch(/jcode/i);
    expect(note).toMatch(/this session only/i);
  });

  // An older server sends no runtime, and that has always meant jcode.
  it('treats an unreported runtime as jcode', () => {
    expect(modelChangeNote(undefined)).toBe(modelChangeNote('jcode'));
  });
});

  it('shows the current model as a control, and opens the picker', async () => {
    const fetchMock = mockFetch({
      'GET /sessions/s1/models': {
        models: ['anthropic/claude-sonnet-5', 'openai/gpt-5.5'],
        current: 'anthropic/claude-sonnet-5',
      },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    const trigger = await screen.findByRole('button', { name: /claude-sonnet-5/i });
    await user.click(trigger);

    expect(await screen.findByLabelText('Filter models')).toBeTruthy();
    // The list is fetched only once the picker opens, not on every session open.
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/models'))).toBe(true);
    });
    expect(await screen.findByText('openai/gpt-5.5')).toBeTruthy();
  });

  it('sends the chosen model and closes', async () => {
    const fetchMock = mockFetch({
      'GET /sessions/s1/models': { models: ['openai/gpt-5.5'], current: 'anthropic/claude-sonnet-5' },
      'POST /sessions/s1/model': { ...snapshot, model: 'openai/gpt-5.5', provider: 'OpenAI' },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await user.click(await screen.findByRole('button', { name: /claude-sonnet-5/i }));
    await user.click(await screen.findByText('openai/gpt-5.5'));

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/model'));
      expect(call).toBeTruthy();
      expect(String(call?.[1]?.body)).toContain('openai/gpt-5.5');
    });
    // The header now reflects the new model, from the reply rather than a refetch.
    expect(await screen.findByRole('button', { name: /gpt-5\.5/i })).toBeTruthy();
  });

  it('reports a model list that cannot be loaded', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /sessions/s1/models': new Error('bridge is down') }));
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await user.click(await screen.findByRole('button', { name: /claude-sonnet-5/i }));

    expect(await screen.findByText(/bridge is down/i)).toBeTruthy();
  });
});

describe('steering', () => {
  // Steer and Send act on the same draft, so they belong together. Steer used to
  // sit on its own row below the composer under a sentence of prose, which put a
  // paragraph between two buttons that are a choice between each other.
  it('puts Steer beside Send rather than on its own row', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' } }),
    );
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    const steer = await screen.findByRole('button', { name: /process now|^process$/i });
    const send = screen.getByRole('button', { name: /^queue$/i });
    // Same row. Asserted on a common ancestor rather than a shared parent,
    // because Tooltip wraps its child in a span of its own: what matters is
    // that one container holds both, not that they are literal siblings.
    const row = send.parentElement;
    expect(row).not.toBeNull();
    expect(row?.contains(steer)).toBe(true);
    // And that container is not the whole footer, which would make "same row"
    // true of any two controls anywhere in it.
    //
    // Three: the model chip, then Steer and Send, the two things you can do
    // with the draft. Correcting the prompt already being processed acts on a
    // transcript message rather than on the draft, so it lives there instead.
    expect(row?.querySelectorAll('button').length).toBe(3);

    // The old explanatory sentence is gone from the page body; the distinction
    // now lives on the control itself.
    expect(screen.queryByText(/queuing behind it/i)).toBeNull();
    expect(steer.getAttribute('aria-label')).toMatch(/instead of queuing/i);
  });

  it('offers steer only while the agent is running', async () => {
    vi.stubGlobal('fetch', mockFetch());

    const { rerender } = renderWithQuery(
      <SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />,
    );
    await screen.findByPlaceholderText(/send a prompt/i);
    expect(screen.queryByRole('button', { name: /process now|^process$/i })).toBeNull();

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    rerender(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={[event('session.turn_started')]} rehydrateKey={0} />
      </QueryClientProvider>,
    );

    expect(await screen.findByRole('button', { name: /process now|^process$/i })).toBeTruthy();
  });

  it('sends the draft as a steer and clears the composer', async () => {
    const fetchMock = mockFetch({ 'POST /sessions/s1/steer': { accepted: true } });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail sessionId="s1" events={[event('session.turn_started')]} rehydrateKey={0} />,
    );

    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'use the other file');
    await user.click(screen.getByRole('button', { name: /process now|^process$/i }));

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/steer'));
      expect(call).toBeTruthy();
      expect(String(call?.[1]?.body)).toContain('use the other file');
    });
    await waitFor(() => expect((box as HTMLTextAreaElement).value).toBe(''));
  });

  /**
   * A processed message appears at once.
   *
   * Reported as "I enter the message and Process, it's not showing up". The
   * cause was a deliberate omission: no optimistic echo on this path, on the
   * theory that the agent's own stream carries the message back. It does not —
   * the live stream carries assistant output and never the user's own message
   * — so the text vanished from the composer and appeared nowhere until the
   * history refetch at the end of the turn.
   */
  it('shows a processed message in the transcript immediately', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'POST /sessions/s1/steer': { accepted: true } }));
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail sessionId="s1" events={[event('session.turn_started')]} rehydrateKey={0} />,
    );

    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'check the other branch too');
    await user.click(screen.getByRole('button', { name: /process now|^process$/i }));

    // On screen, not merely sent: the request succeeding is what the old code
    // did too, and the message was still invisible.
    expect(await screen.findByText('check the other branch too')).toBeTruthy();
  });

  /**
   * Enter agrees with the primary button.
   *
   * Process is primary while a turn runs, so Enter has to process too. The two
   * most common ways to send the same text doing different things with it is
   * the one way this row can genuinely mislead: you would be queuing when you
   * meant to redirect, and only find out when the agent finished the work you
   * were trying to stop.
   */
  it('processes on Enter while a turn is running', async () => {
    const fetchMock = mockFetch({ 'POST /sessions/s1/steer': { accepted: true } });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail sessionId="s1" events={[event('session.turn_started')]} rehydrateKey={0} />,
    );

    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'actually use the other file{Enter}');

    await waitFor(() => {
      const steered = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/steer'));
      expect(steered).toBeTruthy();
      expect(String(steered?.[1]?.body)).toContain('actually use the other file');
    });
    // And it did not also send: one keystroke, one action. The path is
    // `/message`, singular; asserting on `/messages` matched nothing and so
    // passed no matter what this did.
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/message'))).toBe(false);
  });

  /**
   * Enter still sends when nothing is running.
   *
   * The steer path is conditional, and a condition that is really "always" is
   * the easy way to get this wrong: it would send every idle message through
   * an endpoint that needs a turn to redirect.
   */
  it('sends on Enter when the agent is idle', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'start on the parser{Enter}');

    await waitFor(() =>
      expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/message'))).toBe(true),
    );
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/steer'))).toBe(false);
  });

  /**
   * Process outranks Queue while a turn runs.
   *
   * Mid-turn the action worth having is redirecting the agent now. Asserted as
   * "carries brand colour the other does not", ignoring the focus ring every
   * variant shares, so restyling does not fail this but flattening the pair
   * does.
   */
  it('makes Process the primary action, ahead of Queue', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(
      <SessionDetail sessionId="s1" events={[event('session.turn_started')]} rehydrateKey={0} />,
    );

    const process = await screen.findByRole('button', { name: /process now|^process$/i });
    const queue = screen.getByRole('button', { name: /^queue$/i });
    const resting = (el: Element) =>
      el.className
        .split(/\s+/)
        .filter((c) => !c.startsWith('focus'))
        .join(' ');

    expect(resting(process)).toMatch(/bg-brand-500(?!\/)/);
    expect(resting(queue)).not.toMatch(/bg-brand-500(?!\/)/);
    // Queue first, Process second: the emphasis moved, not the position, so a
    // button does not change meaning under a pointer already resting on it.
    expect(queue.compareDocumentPosition(process) & 4).toBeTruthy();
  });

  it('reports a steer the harness refused', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'POST /sessions/s1/steer': new Error('no turn in flight') }));
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail sessionId="s1" events={[event('session.turn_started')]} rehydrateKey={0} />,
    );

    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'stop that');
    await user.click(screen.getByRole('button', { name: /process now|^process$/i }));

    expect(await screen.findByText(/no turn in flight/i)).toBeTruthy();
  });
});

/**
 * Clipboard paths that a synthetic `clipboardData.files` never exercised.
 *
 * The reported problem was that pasting a screenshot did nothing. The upload
 * itself worked; what did not was reaching it. Two gaps: the handler only ran
 * when the composer already had focus, and a screenshot copied from an
 * application arrives on `clipboardData.items`, not `files`.
 */
describe('pasting a screenshot', () => {
  const png = () =>
    new File([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], 'shot.png', { type: 'image/png' });

  /** A clipboard that exposes the image only through `items`, as browsers do. */
  const itemsOnlyClipboard = (file: File) => ({
    files: [] as File[],
    items: [{ kind: 'file', type: file.type, getAsFile: () => file }],
    types: ['Files'],
  });

  it('accepts an image that arrives only on clipboardData.items', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': {
        path: '/tmp/p/.jcode-manager/pasted/items.png',
        name: 'items.png',
        bytes: 4,
        type: 'image/png',
      },
    });
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    fireEvent.paste(box, { clipboardData: itemsOnlyClipboard(png()) });

    // Shown as a chip; the path joins the message at submit.
    expect(await screen.findByLabelText(/remove items\.png/i)).toBeTruthy();
  });

  it('uploads once when the image is on both files and items', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': {
        path: '/tmp/p/.jcode-manager/pasted/both.png',
        name: 'both.png',
        bytes: 4,
        type: 'image/png',
      },
    });
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);

    const file = png();
    fireEvent.paste(box, {
      clipboardData: {
        files: [file],
        items: [{ kind: 'file', type: file.type, getAsFile: () => file }],
        types: ['Files'],
      },
    });

    // Shown as a chip; the path joins the message at submit.
    expect(await screen.findByLabelText(/remove both\.png/i)).toBeTruthy();
    const uploads = fetchMock.mock.calls.filter(([url]) => String(url).includes('/images'));
    expect(uploads).toHaveLength(1);
  });

  it('accepts ⌘V when the composer does not have focus', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': {
        path: '/tmp/p/.jcode-manager/pasted/unfocused.png',
        name: 'unfocused.png',
        bytes: 4,
        type: 'image/png',
      },
    });
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByPlaceholderText(/send a prompt/i);

    // Pasted at the document, which is where the event lands when the user has
    // not clicked into the text box first. This is the reported case.
    const event = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(event, 'clipboardData', { value: itemsOnlyClipboard(png()) });
    window.dispatchEvent(event);

    // Shown as a chip; the path joins the message at submit.
    expect(await screen.findByLabelText(/remove unfocused\.png/i)).toBeTruthy();
  });

  it('leaves a text paste alone, so ordinary typing is unaffected', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByPlaceholderText(/send a prompt/i);

    const event = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(event, 'clipboardData', {
      value: { files: [], items: [{ kind: 'string', type: 'text/plain' }], types: ['text/plain'] },
    });
    window.dispatchEvent(event);

    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/images'))).toBe(false);
    });
    // And the browser's own paste is not cancelled.
    expect(event.defaultPrevented).toBe(false);
  });

  it('shows a thumbnail and can take it back off again', async () => {
    // jsdom has no object URLs; the preview needs one, and its absence must not
    // break the upload, so both paths are worth pinning.
    const created: string[] = [];
    const revoked: string[] = [];
    Object.defineProperty(URL, 'createObjectURL', {
      configurable: true,
      value: (file: File) => {
        const url = `blob:mock/${created.length}-${file.name}`;
        created.push(url);
        return url;
      },
    });
    Object.defineProperty(URL, 'revokeObjectURL', {
      configurable: true,
      value: (url: string) => revoked.push(url),
    });

    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s1/images': {
          path: '/tmp/p/.jcode-manager/pasted/thumb.png',
          name: 'thumb.png',
          bytes: 4,
          type: 'image/png',
        },
      }),
    );
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = await screen.findByPlaceholderText(/send a prompt/i);
    fireEvent.paste(box, { clipboardData: itemsOnlyClipboard(png()) });

    const remove = await screen.findByRole('button', { name: /Remove .*thumb\.png/ });
    // The attachment sits with the message: in the same box, after the text and
    // before the toolbar, not in a bar above the box.
    const strip = screen.getByTestId('composer-attachments');
    const shell = strip.closest('[data-composer-shell]')!;
    expect(shell.contains(box)).toBe(true);
    expect(box.compareDocumentPosition(strip) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(strip.querySelectorAll('[data-testid=composer-attachment]')).toHaveLength(1);
    // The chip names the file. The thumbnail itself now lives in the chip's
    // tooltip, which only exists while hovered, so what is asserted here is the
    // durable part: the attachment is listed and can be taken back off.
    expect(screen.getByText('thumb.png')).toBeTruthy();

    await user.click(remove);

    await waitFor(() => {
      expect(screen.queryByText('thumb.png')).toBeNull();
    });
    // The blob is released rather than leaked, and the draft never held the
    // path in the first place.
    expect((box as HTMLTextAreaElement).value).toBe('');
    expect(revoked).toHaveLength(1);

    // @ts-expect-error restoring the jsdom default
    delete URL.createObjectURL;
    // @ts-expect-error restoring the jsdom default
    delete URL.revokeObjectURL;
  });
});

/**
 * Compact and Clear on the composer row.
 *
 * Both already existed in the header's overflow menu. You reach for them because
 * the conversation in front of you has grown too long or gone the wrong way,
 * which is a thought you have while typing, so they belong where the typing
 * happens.
 */
// Compact and Clear were removed from the composer row and remain in the
// header's overflow menu, which is where session administration lives. The
// capability rule that hides them for runtimes without support is still
// asserted in 'a session whose runtime cannot do everything' below.


/**
 * The suggested reply.
 *
 * The rule itself is unit-tested in lib/suggestReply.test.ts. What can only be
 * wrong here is the wiring: that it reads the last assistant message, appears as
 * a placeholder rather than filling the box, and that Tab takes it.
 */
describe('suggested reply in the composer', () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem('jcode-manager.token', 'test-token');
  });

  const offer = (text: string) => [
    event('session.turn_started'),
    event('session.text_delta', { text }),
    event('session.turn_completed'),
  ];

  it('offers the reply an agent invited, and Tab accepts it', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={offer('The config looks fine. Want me to check the other path too?')}
        rehydrateKey={0}
      />,
    );

    const box = await screen.findByPlaceholderText(/Yes, check the other path too/i);
    await user.click(box);
    await user.keyboard('{Tab}');

    // Filled, not sent: a suggestion is a starting point, not a decision.
    expect((box as HTMLTextAreaElement).value).toBe('Yes, check the other path too.');
  });

  it('says nothing when the agent invited nothing', async () => {
    vi.stubGlobal('fetch', mockFetch());

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={offer('Fixed and committed. All tests pass.')}
        rehydrateKey={0}
      />,
    );

    expect(await screen.findByPlaceholderText(/send a prompt/i)).toBeTruthy();
  });
});

/**
 * Up-arrow prompt recall.
 *
 * The unit tests cover the history itself; these cover the part that can only be
 * wrong in the component: that the keystroke is bound at all, and that binding it
 * has not broken ordinary caret movement in a multi-line prompt.
 */
describe('prompt history in the composer', () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem('jcode-manager.token', 'test-token');
  });

  it('recalls the previous prompt when Up is pressed at the start', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = (await screen.findByLabelText('Message the agent')) as HTMLTextAreaElement;

    await user.type(box, 'first prompt');
    await user.click(screen.getByRole('button', { name: /^send/i }));
    await waitFor(() => expect(box.value).toBe(''));

    box.focus();
    await user.keyboard('{ArrowUp}');

    await waitFor(() => expect(box.value).toBe('first prompt'));
  });

  it('walks further back, then forward again to the half-typed text', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = (await screen.findByLabelText('Message the agent')) as HTMLTextAreaElement;

    for (const text of ['one', 'two']) {
      await user.type(box, text);
      await user.click(screen.getByRole('button', { name: /^send/i }));
      await waitFor(() => expect(box.value).toBe(''));
    }

    // Something in progress, which must come back rather than being destroyed.
    await user.type(box, 'wip');
    // Typing leaves the caret at the end. History only takes Up from the very
    // start, so that a multi-line prompt stays editable; put the caret there the
    // way a user would with Home or a click.
    box.setSelectionRange(0, 0);

    /**
     * No caret nudging between steps, deliberately.
     *
     * An earlier version of this test set the selection itself before each press
     * and waited for it afterwards, which hid a real bug: the component moved the
     * caret in a requestAnimationFrame that could run before React committed the
     * new value, leaving the caret clamped to the old text. A user hits that as
     * "sometimes up-arrow does nothing". Pressing the keys the way a person does,
     * and letting the component place its own caret, is what proves it fixed.
     */
    const step = async (key: '{ArrowUp}' | '{ArrowDown}', expected: string) => {
      await user.keyboard(key);
      await waitFor(() => expect(box.value).toBe(expected));
      // The component must leave the caret at the end, ready to edit.
      expect(box.selectionStart).toBe(expected.length);
    };

    await step('{ArrowUp}', 'two');
    await step('{ArrowUp}', 'one');
    await step('{ArrowDown}', 'two');
    await step('{ArrowDown}', 'wip');
  });

  /**
   * Found by making a flaky test strict.
   *
   * The recall parks the caret at the end so the prompt is ready to edit, which
   * meant the next Up failed its own "caret at start" check: you could step back
   * exactly once and no further. The old test hid it by resetting the caret
   * itself between presses, which no user does.
   */
  it('keeps stepping back on repeated Up, without touching the caret', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = (await screen.findByLabelText('Message the agent')) as HTMLTextAreaElement;

    for (const text of ['oldest', 'middle', 'newest']) {
      await user.type(box, text);
      await user.click(screen.getByRole('button', { name: /^send/i }));
      await waitFor(() => expect(box.value).toBe(''));
    }

    box.focus();
    await user.keyboard('{ArrowUp}');
    await waitFor(() => expect(box.value).toBe('newest'));
    // No caret fiddling here: this is the press that used to do nothing.
    await user.keyboard('{ArrowUp}');
    await waitFor(() => expect(box.value).toBe('middle'));
    await user.keyboard('{ArrowUp}');
    await waitFor(() => expect(box.value).toBe('oldest'));
  });

  // Hijacking Up unconditionally would make editing anything longer than one line
  // impossible, which is a far worse bug than the missing feature.
  it('leaves the caret alone when Up is pressed mid-prompt', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = (await screen.findByLabelText('Message the agent')) as HTMLTextAreaElement;

    await user.type(box, 'sent earlier');
    await user.click(screen.getByRole('button', { name: /^send/i }));
    await waitFor(() => expect(box.value).toBe(''));

    await user.type(box, 'line one{Shift>}{Enter}{/Shift}line two');
    const typed = box.value;
    // Caret in the middle of the second line, not at position 0.
    box.setSelectionRange(typed.length - 3, typed.length - 3);
    await user.keyboard('{ArrowUp}');

    // The draft is untouched: history did not steal the keystroke.
    expect(box.value).toBe(typed);
  });

  it('does nothing on Up when there is no history yet', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    const box = (await screen.findByLabelText('Message the agent')) as HTMLTextAreaElement;

    await user.type(box, 'half typed');
    box.setSelectionRange(0, 0);
    await user.keyboard('{ArrowUp}');

    expect(box.value).toBe('half typed');
  });
});

/**
 * A session that has not started yet.
 *
 * jcode does not persist or attach a session until it holds content, so one
 * created without a first prompt cannot be opened. That is not a failure, and
 * the pane used to report it as one: "Could not open this session", with a retry
 * that could never succeed and no way to send the message that would fix it.
 */
describe('a session waiting for its first message', () => {
  const notStarted = () =>
    vi.fn(async (url: string) => {
      if (String(url).endsWith('/open')) {
        return new Response(
          JSON.stringify({
            error: {
              code: 'SESSION_NOT_STARTED',
              message: 'This session has not started yet. Send a message to begin it.',
              requestId: 'r',
            },
          }),
          { status: 409 },
        );
      }
      if (String(url).endsWith('/message')) {
        return new Response(JSON.stringify({ accepted: true }), { status: 202 });
      }
      return new Response('{}', { status: 200 });
    });

  it('says it is waiting rather than reporting a failure', async () => {
    vi.stubGlobal('fetch', notStarted());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    expect(await screen.findByText(/has not started yet/i)).toBeTruthy();
    // A retry would never succeed: only sending something starts the session.
    expect(screen.queryByRole('button', { name: /retry/i })).toBeNull();
    expect(screen.queryByText(/could not open/i)).toBeNull();
  });

  it('keeps the real composer, so paste and history still work', async () => {
    vi.stubGlobal('fetch', notStarted());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // An earlier attempt rendered a separate minimal composer here, which
    // silently lost image paste, drag-and-drop and prompt recall.
    expect(await screen.findByLabelText('Message the agent')).toBeTruthy();
    expect(screen.getByRole('button', { name: /^send/i })).toBeTruthy();
  });

  it('shows the sent prompt instead of insisting nothing has happened', async () => {
    vi.stubGlobal('fetch', notStarted());
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'first words');
    await user.click(screen.getByRole('button', { name: /^send/i }));

    // The optimistic echo has to win over the placeholder, or the user watches
    // their message vanish.
    expect(await screen.findByText('first words')).toBeTruthy();
    await waitFor(() => {
      expect(screen.queryByText(/has not started yet/i)).toBeNull();
    });
  });
});

// The progress line has to be stricter than the state badge.
//
// The session list marks a session RUNNING when jcode wrote to it within the
// last ninety seconds, which is the only evidence available there but is still a
// deduction, and is also true for a minute or so after a turn ends. A badge
// reading "Running (inferred)" is honest because it says so; a counter reading
// "Thinking… 47s" is not, because it claims to be watching something happen.
describe('the working indicator', () => {
  it('stays silent for a running state that was only inferred', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s2/open': {
          ...snapshot,
          sessionId: 's2',
          state: 'RUNNING',
          stateSource: 'INFERRED',
        },
      }),
    );
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    // The composer still says a message would queue, because it might; it just
    // does not pretend to be timing a turn.
    const composer = await screen.findByLabelText('Message the agent');
    await waitFor(() =>
      expect(composer.getAttribute('placeholder')).toBe(
        'The agent may still be working. Your message will queue.',
      ),
    );
    expect(screen.queryByText(/\d+s$/)).toBeNull();
  });

  /**
   * One steady word, not a rotating vocabulary.
   *
   * This used to cycle twenty verbs — "Pondering", "Marinating", "Spelunking" —
   * every 2.6 seconds regardless of what the agent was doing. Because the word
   * changed on a timer rather than on anything real, it reported nothing, and
   * reading "Spelunking… 8s" invites you to work out what it means, conclude it
   * means nothing, and then distrust the number beside it. The elapsed counter
   * is the part that was ever true.
   */
  it('says one steady word rather than cycling through synonyms', async () => {
    vi.useFakeTimers();
    try {
      vi.stubGlobal(
        'fetch',
        mockFetch({
          'POST /sessions/s2/open': {
            ...snapshot,
            sessionId: 's2',
            state: 'RUNNING',
            stateSource: 'OBSERVED',
          },
        }),
      );
      renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

      const composer = await vi.waitFor(() => screen.getByLabelText('Message the agent'));
      // Asserted against the exported constant, not a copy of the string: a
      // literal here would keep passing after someone reworded the label.
      const starts = new RegExp(`^${WORKING_LABEL}…`);
      await vi.waitFor(() => expect(composer.getAttribute('placeholder')).toMatch(starts));

      // Well past several rotations of the old 2.6s cycle. The word must not
      // have changed; only the count moves.
      await vi.advanceTimersByTimeAsync(15000);
      expect(composer.getAttribute('placeholder')).toMatch(starts);
    } finally {
      vi.useRealTimers();
    }
  });

  it('runs when the server observed the state itself', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s2/open': {
          ...snapshot,
          sessionId: 's2',
          state: 'RUNNING',
          stateSource: 'OBSERVED',
        },
      }),
    );
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    const composer = await screen.findByLabelText('Message the agent');
    await waitFor(() =>
      expect(composer.getAttribute('placeholder')).toMatch(/\(\d+s\) · your message will queue$/),
    );
  });

  it('shows the running owl in the context row, between folder/branch and the controls', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s2/open': {
          ...snapshot,
          sessionId: 's2',
          state: 'RUNNING',
          stateSource: 'OBSERVED',
        },
      }),
    );

    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    const composer = await screen.findByLabelText('Message the agent');
    const animation = await screen.findByTestId('working-animation');
    // The owl runs there now, in place of the robot strip.
    expect(animation.querySelector('[data-testid="running-pet"] svg.pet-sprite')).not.toBeNull();
    // Same row as the folder chip, inside the composer's footer: no row of its own.
    const strip = animation.closest('[data-testid="context-strip"]');
    expect(strip).not.toBeNull();
    expect(strip?.querySelector('[aria-label^="Folder"]')).not.toBeNull();
    expect(composer.closest('footer')?.contains(animation)).toBe(true);
  });

  it('keeps the detail header and robot aligned with a running sidebar row', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s2/open': {
          ...snapshot,
          sessionId: 's2',
          state: 'IDLE',
          stateSource: 'OBSERVED',
        },
      }),
    );

    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />, {
      sessions: [
        {
          sessionId: 's2',
          serverId: 'local',
          displayName: 'Running from list',
          state: 'RUNNING',
          rawStatus: 'idle',
          stateSource: 'INFERRED',
          transcriptBytes: 10,
          archived: false,
          watched: true,
          freshness: 'LIVE',
        },
      ],
    });

    await waitFor(() => expect(document.querySelector('[data-session-id]')?.getAttribute('data-state')).toBe('RUNNING'));
    const animation = await screen.findByTestId('working-animation');
    expect(document.body.contains(animation)).toBe(true);
  });

  it('runs when this connection saw the turn start', async () => {
    // An inferred snapshot plus an observed turn_started: the event is direct
    // evidence and outranks the deduction.
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s2/open': {
          ...snapshot,
          sessionId: 's2',
          state: 'IDLE',
          stateSource: 'INFERRED',
        },
      }),
    );
    renderWithQuery(
      <SessionDetail
        sessionId="s2"
        events={[{ seq: 1, type: 'session.turn_started', sessionId: 's2', payload: {} } as never]}
        rehydrateKey={0}
      />,
    );

    const composer = await screen.findByLabelText('Message the agent');
    await waitFor(() =>
      expect(composer.getAttribute('placeholder')).toMatch(/\(\d+s\) · your message will queue$/),
    );
  });
});

/**
 * A prompt sent while a turn is running is refused by jcode and held by the
 * Manager, invisibly, until the turn ends. Before this, the only sign it
 * happened was a single line in the transcript, which scrolled away and left
 * no way to see what was waiting, force it through sooner, or take it back.
 */
describe('the queue icon and popup', () => {
  it('shows no queue icon before anything is queued', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    expect(screen.queryByTestId('queue-count-button')).toBeNull();
  });

  it('appears with the right count after a message_queued event, and opens a popup listing it', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    const { rerender } = renderWithQuery(
      <SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />,
    );
    await screen.findByText('earlier question');

    rerender(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <SessionDetail
          sessionId="s1"
          events={[event('session.message_queued', { id: 'q1', content: 'held while busy', depth: 1 })]}
          rehydrateKey={0}
        />
      </QueryClientProvider>,
    );

    const button = await screen.findByTestId('queue-count-button');
    expect(button.textContent).toContain('1');

    await user.click(button);
    expect(await screen.findByText('held while busy')).toBeTruthy();
  });

  it('deletes a queued message without sending it', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[event('session.message_queued', { id: 'q1', content: 'to delete', depth: 1 })]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    await user.click(await screen.findByTestId('queue-count-button'));
    await screen.findByText('to delete');
    await user.click(screen.getByRole('button', { name: /delete/i }));

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([url, init]) =>
            String(url).endsWith('/sessions/s1/queue/q1') &&
            (init as RequestInit)?.method === 'DELETE',
        ),
      ).toBe(true);
    });

    // Removed from view once the server confirms it, not just optimistically
    // forever: a failed delete must not leave a phantom entry the user
    // believes is gone.
    await waitFor(() => expect(screen.queryByText('to delete')).toBeNull());
  });

  it('force-pushes a queued message: interrupts, sends it, and clears it from the queue', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/queue/q1/force': { sent: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[event('session.message_queued', { id: 'q1', content: 'force me', depth: 1 })]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    await user.click(await screen.findByTestId('queue-count-button'));
    await screen.findByText('force me');
    await user.click(screen.getByRole('button', { name: /force push/i }));

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([url, init]) =>
            String(url).endsWith('/sessions/s1/queue/q1/force') &&
            (init as RequestInit)?.method === 'POST',
        ),
      ).toBe(true);
    });

    await waitFor(() => expect(screen.queryByText('force me')).toBeNull());
  });

  /**
   * Correcting a prompt that has not gone yet.
   *
   * The one kind of message still worth fixing: it has not reached the agent, so
   * a wrong path costs nothing to correct, whereas the same mistake noticed
   * after sending costs a whole turn. Before this the only route was to delete
   * and retype, which loses the text and sends the replacement to the back of
   * the queue.
   */
  it('edits a queued message in place rather than resending it', async () => {
    const fetchMock = mockFetch({
      'PATCH /sessions/s1/queue/q1': { edited: true },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[event('session.message_queued', { id: 'q1', content: 'teh typo', depth: 1 })]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    await user.click(await screen.findByTestId('queue-count-button'));
    await screen.findByText('teh typo');
    await user.click(screen.getByRole('button', { name: /^edit$/i }));

    // Seeded with the held text, so this is a correction rather than a retype.
    const box = await screen.findByRole('textbox', { name: /queued prompt/i });
    expect((box as HTMLTextAreaElement).value).toBe('teh typo');

    await user.clear(box);
    await user.type(box, 'the typo, fixed');
    await user.click(screen.getByRole('button', { name: /^save$/i }));

    await waitFor(() => {
      const patch = fetchMock.mock.calls.find(
        ([url, init]) =>
          String(url).endsWith('/sessions/s1/queue/q1') &&
          (init as RequestInit)?.method === 'PATCH',
      );
      expect(patch).toBeTruthy();
      expect(JSON.parse(String((patch![1] as RequestInit).body))).toEqual({
        content: 'the typo, fixed',
      });
    });

    // Nothing was sent: editing a held prompt must not start a turn. A resend
    // would also have put the correction at the back of the queue.
    expect(
      fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s1/message')),
    ).toBe(false);

    // Still queued, now showing the corrected text.
    await user.click(await screen.findByTestId('queue-count-button'));
    await screen.findByText('the typo, fixed');
  });

  it('shows an edit another window made, without waiting for a refetch', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[
          event('session.message_queued', { id: 'q1', content: 'before', depth: 1 }),
          // Neither queued nor dequeued says this happened: the entry did not
          // join or leave the queue, only its text changed.
          event('session.message_edited', { id: 'q1', content: 'after' }),
        ]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    await user.click(await screen.findByTestId('queue-count-button'));
    await screen.findByText('after');
    expect(screen.queryByText('before')).toBeNull();
  });

  it('clears the queue and its count when jcode reports the message left on its own', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[
          event('session.message_queued', { id: 'q1', content: 'will be sent', depth: 1 }),
          event('session.message_dequeued', { id: 'q1', reason: 'sent' }),
        ]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    await waitFor(() => {
      expect(screen.queryByTestId('queue-count-button')).toBeNull();
    });
  });
});

/**
 * A message typed while the agent is already working used to be sent to
 * jcode straight away, every time, and rely on jcode's own refusal
 * ("Already processing a message") to catch the mistake after the fact.
 * That round trip is pure overhead when this client already knows a turn is
 * running: it should hold the message itself and only push it once the
 * turn it would have collided with is actually done.
 */
describe('holding sends locally while a turn is running', () => {
  it('does not call the message API while a turn is already running, and queues it instead', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[event('session.turn_started')]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    const box = screen.getByLabelText('Message the agent');
    await user.type(box, 'typed while busy');
    await user.click(screen.getByRole('button', { name: /send|queue/i }));

    // Held, not sent: no request to jcode for it while the turn runs.
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([url, init]) =>
            String(url).endsWith('/sessions/s1/message') &&
            (init as RequestInit)?.method === 'POST' &&
            String((init as RequestInit)?.body).includes('typed while busy'),
        ),
      ).toBe(false);
    });

    // Visible in the queue in the meantime, exactly like a jcode-refused one.
    const button = await screen.findByTestId('queue-count-button');
    expect(button.textContent).toContain('1');
  });

  it('pushes the oldest held message the moment the turn finishes', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    const { rerender } = renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[event('session.turn_started')]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    const box = screen.getByLabelText('Message the agent');
    await user.type(box, 'goes out once free');
    await user.click(screen.getByRole('button', { name: /send|queue/i }));
    await screen.findByTestId('queue-count-button');

    rerender(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <SessionDetail
          sessionId="s1"
          events={[event('session.turn_started'), event('session.turn_completed')]}
          rehydrateKey={0}
        />
      </QueryClientProvider>,
    );

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([url, init]) =>
            String(url).endsWith('/sessions/s1/message') &&
            (init as RequestInit)?.method === 'POST' &&
            String((init as RequestInit)?.body).includes('goes out once free'),
        ),
      ).toBe(true);
    });
  });

  it('sends straight away when the agent is idle, with no detour through the queue', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    const box = screen.getByLabelText('Message the agent');
    await user.type(box, 'sent while idle');
    await user.click(screen.getByRole('button', { name: /send|queue/i }));

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([url, init]) =>
            String(url).endsWith('/sessions/s1/message') &&
            (init as RequestInit)?.method === 'POST' &&
            String((init as RequestInit)?.body).includes('sent while idle'),
        ),
      ).toBe(true);
    });
    expect(screen.queryByTestId('queue-count-button')).toBeNull();
  });

  it('force-pushes a locally held message that jcode has not even seen yet', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[event('session.turn_started')]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    const box = screen.getByLabelText('Message the agent');
    await user.type(box, 'force me before jcode sees it');
    await user.click(screen.getByRole('button', { name: /send|queue/i }));
    await user.click(await screen.findByTestId('queue-count-button'));
    await screen.findByText('force me before jcode sees it');
    await user.click(screen.getByRole('button', { name: /force push/i }));

    // Interrupt first, then the send: force-push on a not-yet-sent message
    // still has to stop the running turn before it can go out.
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => String(url).endsWith('/sessions/s1/interrupt')),
      ).toBe(true);
    });
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([url, init]) =>
            String(url).endsWith('/sessions/s1/message') &&
            (init as RequestInit)?.method === 'POST' &&
            String((init as RequestInit)?.body).includes('force me before jcode sees it'),
        ),
      ).toBe(true);
    });
  });

  it('deletes a locally held message before it is ever sent', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderWithQuery(
      <SessionDetail
        sessionId="s1"
        events={[event('session.turn_started')]}
        rehydrateKey={0}
      />,
    );
    await screen.findByText('earlier question');

    const box = screen.getByLabelText('Message the agent');
    await user.type(box, 'never should be sent');
    await user.click(screen.getByRole('button', { name: /send|queue/i }));
    await user.click(await screen.findByTestId('queue-count-button'));
    await screen.findByText('never should be sent');
    await user.click(screen.getByRole('button', { name: /delete/i }));

    await waitFor(() => expect(screen.queryByText('never should be sent')).toBeNull());

    // Never reached the API, deleted or otherwise: there was nothing on the
    // backend to delete, it never left this tab.
    expect(
      fetchMock.mock.calls.some(
        ([url, init]) =>
          String(url).endsWith('/sessions/s1/message') &&
          (init as RequestInit)?.method === 'POST' &&
          String((init as RequestInit)?.body).includes('never should be sent'),
      ),
    ).toBe(false);
  });
});

/**
 * Where the edit affordance lives.
 *
 * It began in the composer row, beside Send and Steer. That row acts on the
 * draft, so a button that edits a message already in the transcript read as
 * though it would edit whatever had been typed, and it sat next to an empty
 * text box that had nothing to do with it. These pin it to the message.
 */
describe('editing the prompt being processed', () => {
  const runningWithPrompt = {
    'POST /sessions/s2/open': { ...snapshot, sessionId: 's2', state: 'RUNNING' },
    'GET /sessions/s2/history': {
      sessionId: 's2',
      messages: [
        { role: 'user', content: 'first prompt' },
        { role: 'assistant', content: 'first answer' },
        { role: 'user', content: 'the prompt being worked on' },
      ],
      freshness: 'LIVE',
    },
  };

  it('offers the edit on the message itself, not in the composer row', async () => {
    vi.stubGlobal('fetch', mockFetch(runningWithPrompt));
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    const edit = await screen.findByRole('button', { name: /edit this prompt/i });
    const send = screen.getByRole('button', { name: /^queue$/i });

    // Not in the row that acts on the draft.
    expect(send.parentElement?.contains(edit)).toBe(false);

    // And grouped with the text it corrects, which is what makes the control's
    // target obvious without reading its label. Not the *nearest* div any more:
    // the controls are a row of icon buttons beside the bubble rather than a
    // text link inside it, so the assertion is on the message group that holds
    // both.
    const group = edit.closest('.group');
    expect(group?.textContent).toContain('the prompt being worked on');
  });

  it('offers edit as an icon rather than a line of text', async () => {
    vi.stubGlobal('fetch', mockFetch(runningWithPrompt));
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    const edit = await screen.findByRole('button', { name: /edit this prompt/i });
    // "Edit prompt" as words took a whole line under the bubble and read as
    // part of the conversation rather than as a control.
    expect(edit.textContent?.trim()).toBe('');
    // Waited for, not read once. Iconify resolves an icon after the button has
    // mounted, so the svg lands a tick later; reading immediately passed alone
    // and failed in the full suite, purely on timing.
    await waitFor(() => expect(edit.querySelector('svg')).toBeTruthy());
  });

  /**
   * There is deliberately no copy control on a message any more.
   *
   * It was hidden with opacity, so it kept its height in a virtualized
   * transcript and scrolling jittered as rows were measured. Selecting text is
   * the ordinary way to copy part of an answer, and usually the part is what
   * you want rather than the whole message.
   */
  it('does not put a copy control on messages', async () => {
    vi.stubGlobal('fetch', mockFetch(runningWithPrompt));
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    await screen.findByRole('button', { name: /edit this prompt/i });
    expect(screen.queryByRole('button', { name: /copy this prompt/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /copy this reply/i })).toBeNull();
  });

  it('offers it only on the message being processed, not on answered ones', async () => {
    vi.stubGlobal('fetch', mockFetch(runningWithPrompt));
    renderWithQuery(<SessionDetail sessionId="s2" events={[]} rehydrateKey={0} />);

    await screen.findByRole('button', { name: /edit this prompt/i });
    // One, not one per user message: an earlier prompt has already been
    // answered, and editing it would imply the transcript can be rewritten.
    expect(screen.getAllByRole('button', { name: /edit this prompt/i })).toHaveLength(1);
  });

  it('offers nothing to edit while the session is idle', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'GET /sessions/s1/history': {
          sessionId: 's1',
          messages: [{ role: 'user', content: 'an answered prompt' }],
          freshness: 'LIVE',
        },
      }),
    );
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // Waited for, so this is an absence after the transcript rendered rather
    // than an absence because nothing had loaded yet.
    await screen.findByText('an answered prompt');
    expect(screen.queryByRole('button', { name: /edit this prompt/i })).toBeNull();
  });
});

/**
 * The expanded editor must be able to dictate.
 *
 * The mic began as a composer-only control, so opening the roomier editor for
 * the long prompt you actually wanted to speak silently took dictation away,
 * which is the wrong way round: the longer the prompt, the more speaking helps.
 */
describe('dictation in the expanded editor', () => {
  const withSpeech = { 'GET /speech/status': { available: true, url: 'http://localhost:1234' } };

  it('offers dictation inside the expanded editor', async () => {
    vi.stubGlobal('fetch', mockFetch(withSpeech));
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    await user.click(await screen.findByRole('button', { name: /expand/i }));
    await screen.findByRole('textbox', { name: 'Prompt' });

    expect(
      await screen.findByRole('button', { name: /dictate into the expanded editor/i }),
    ).toBeTruthy();
  });

  it('does not probe the speech server for editors nobody has opened', async () => {
    const fetchMock = mockFetch(withSpeech);
    vi.stubGlobal('fetch', fetchMock);
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    await screen.findByText('earlier answer');
    // Once, for the composer's own mic. The two editors are mounted closed for
    // the life of the view, and probing from each would put three requests on
    // every session open to decide about buttons nobody can see.
    await waitFor(() => {
      const probes = fetchMock.mock.calls.filter(([url]) =>
        String(url).includes('/speech/status'),
      );
      expect(probes.length).toBe(1);
    });
  });

  it('hides the editor mic when no speech server answered', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /speech/status': { available: false, url: '' } }));
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    await user.click(await screen.findByRole('button', { name: /expand/i }));
    await screen.findByRole('textbox', { name: 'Prompt' });
    // A mic that can only ever fail is worse than no mic.
    expect(screen.queryByRole('button', { name: /dictate into the expanded editor/i })).toBeNull();
  });
});

/**
 * Double-space to dictate, space to send.
 *
 * Talking instead of typing loses its point if you have to reach for the mouse
 * to start. These pin the gesture and, more importantly, pin the guard on it:
 * two spaces after a full stop is ordinary typing, and taking that keystroke
 * mid-sentence would corrupt prose as it was being written.
 */
describe('the double-space dictation gesture', () => {
  /**
   * A fake recorder, because jsdom has neither MediaRecorder nor a microphone.
   *
   * Deliberately not a stub that resolves instantly: the gesture's whole
   * difficulty is that transcription is asynchronous, so the text arrives well
   * after the keystroke that asked for it.
   */
  function stubRecording() {
    const stopped: (() => void)[] = [];
    class FakeRecorder {
      state = 'inactive';
      mimeType = 'audio/webm';
      ondataavailable: ((event: { data: Blob }) => void) | null = null;
      onstop: (() => void) | null = null;
      start() {
        this.state = 'recording';
      }
      stop() {
        this.state = 'inactive';
        // Over the 1024-byte floor, or the hook treats it as an empty tap.
        this.ondataavailable?.({ data: new Blob(['x'.repeat(4096)]) });
        if (this.onstop) stopped.push(this.onstop);
        this.onstop?.();
      }
    }
    vi.stubGlobal('MediaRecorder', FakeRecorder);
    vi.stubGlobal('navigator', {
      ...navigator,
      mediaDevices: { getUserMedia: async () => ({ getTracks: () => [] }) },
    });
    return stopped;
  }

  const speechRoutes = {
    'GET /speech/status': { available: true, url: 'http://localhost:1234' },
    'POST /speech/transcribe': { text: 'spoken words' },
  };

  it('starts recording on two quick spaces in an empty composer', async () => {
    stubRecording();
    vi.stubGlobal('fetch', mockFetch(speechRoutes));
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // Waited for, so the availability probe has answered: the gesture is only
    // offered when a speech server is actually there.
    await screen.findByRole('button', { name: /dictate a prompt/i });
    const composer = screen.getByRole('textbox', { name: /message the agent/i });
    await user.click(composer);
    await user.keyboard('  ');

    // The recording state is what the mic button reports.
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /stop recording/i })).toBeTruthy();
    });

    /**
     * Settled before the test ends, on purpose.
     *
     * Transcription is asynchronous and the draft is persisted, so a test that
     * walked away here had its dictated text written to localStorage *after*
     * cleanup wiped it, and the next test opened with that draft already in
     * the box. The failure looked like the gesture firing mid-sentence, which
     * is a real bug, so leaving this to race would hide the very thing the
     * next test is checking.
     */
    await user.keyboard(' ');
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /dictate a prompt/i })).toBeTruthy();
    });
  });

  it('leaves a double space alone once something has been typed', async () => {
    stubRecording();
    vi.stubGlobal('fetch', mockFetch(speechRoutes));
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    await screen.findByRole('button', { name: /dictate a prompt/i });
    const composer = screen.getByRole('textbox', { name: /message the agent/i });
    await user.click(composer);
    // A full stop then two spaces, which is how a great many people type.
    await user.keyboard('Fix the parser.  Then run the tests.');

    // Nothing started recording, and the text is intact rather than eaten.
    expect(screen.queryByRole('button', { name: /stop recording/i })).toBeNull();
    expect((composer as HTMLTextAreaElement).value).toBe('Fix the parser.  Then run the tests.');
  });

  it('does not take the keystroke when no speech server answered', async () => {
    stubRecording();
    vi.stubGlobal('fetch', mockFetch({ 'GET /speech/status': { available: false, url: '' } }));
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    await screen.findByText('earlier answer');
    const composer = screen.getByRole('textbox', { name: /message the agent/i });
    await user.click(composer);
    await user.keyboard('  ');

    // The spaces are just spaces. Swallowing them with no mic to show for it
    // would be a keystroke silently going nowhere.
    expect((composer as HTMLTextAreaElement).value).toBe('  ');
  });

  it('puts the dictated text in the composer to review instead of sending it', async () => {
    stubRecording();
    const fetchMock = mockFetch(speechRoutes);
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    await screen.findByRole('button', { name: /dictate a prompt/i });
    const composer = screen.getByRole('textbox', { name: /message the agent/i });
    await user.click(composer);
    await user.keyboard('  ');
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /stop recording/i })).toBeTruthy();
    });

    // One space: stop recording, and stop there.
    await user.keyboard(' ');

    // The words land in the box, where they can be read and corrected. Speech
    // recognition mishears things, and a gesture that sent on the user's behalf
    // gave them no chance to catch it before the agent acted on it.
    await waitFor(
      () => {
        expect((composer as HTMLTextAreaElement).value).toContain('spoken words');
      },
      { timeout: 3000 },
    );

    const sent = fetchMock.mock.calls.find(([url]) =>
      String(url).endsWith('/sessions/s1/message'),
    );
    expect(sent).toBeUndefined();
  });
});

/**
 * Two runtimes, one session page.
 *
 * Claude Code is reached through the same /sessions/{id} URL and rendered by
 * this same component, so the page has to ask what the runtime can do rather
 * than assume jcode. The capabilities travel with the snapshot.
 *
 * Hidden rather than disabled: a dead Compact button with no explanation reads
 * as a bug in the app, while its absence reads as a difference between agents.
 */
describe('a session whose runtime cannot do everything', () => {
  const claudeSnapshot = {
    ...snapshot,
    state: 'RUNNING',
    runtime: 'claude-code',
    provider: 'Claude Code',
    capabilities: {
      steer: false,
      queue: false,
      compact: false,
      clear: false,
      insights: false,
      interrupt: true,
      resume: true,
    },
  };

  it('hides the controls that runtime has no answer for', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s1/open': claudeSnapshot,
        'GET /sessions/s1/history': {
          sessionId: 's1',
          messages: [{ role: 'user', content: 'a claude prompt' }],
          freshness: 'LIVE',
        },
      }),
    );
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('a claude prompt');

    // Compacting and clearing are jcode operations with no Claude Code
    // equivalent; steering needs a turn to redirect, and a Claude Code turn is
    // a subprocess.
    expect(screen.queryByRole('button', { name: /compact context/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /clear transcript/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /process now|^process$/i })).toBeNull();
  });

  it('still offers them to jcode, which is the default when nothing is said', async () => {
    // A snapshot without capabilities means jcode: an older server must keep
    // its current behaviour rather than lose every control at once.
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /sessions/s1/open': { ...snapshot, state: 'RUNNING' },
        'GET /sessions/s1/history': {
          sessionId: 's1',
          messages: [{ role: 'user', content: 'a jcode prompt' }],
          freshness: 'LIVE',
        },
      }),
    );
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('a jcode prompt');

    expect(screen.getByRole('button', { name: /process now|^process$/i })).toBeTruthy();

    // Compact and Clear moved to the header menu, so the capability rule is
    // now asserted where they actually render. Checking the composer would
    // pass for the wrong reason: they are absent there for every runtime.
    await userEvent.click(screen.getByRole('button', { name: /session actions/i }));
    expect(await screen.findByText(/compact context/i)).toBeTruthy();
    expect(screen.getByText(/clear transcript/i)).toBeTruthy();
  });
});

/**
 * The real composer, and where its text actually goes.
 *
 * Elsewhere the draft hook is tested directly, which proves the hook. This
 * proves the wiring: that this component uses it, keyed by this session, and
 * clears it when the message is sent. The two together are what the
 * requirement asks for, and either alone can pass while the app still loses
 * what someone typed.
 */
describe('the composer does not lose what was typed', () => {
  it('writes the draft to storage as it is typed, keyed by session', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    await user.type(screen.getByLabelText('Message the agent'), 'unsent words');

    // Read from storage, which is the only thing that survives the process.
    await waitFor(() =>
      expect(window.localStorage.getItem('jcode-manager.draft.s1')).toBe('unsent words'),
    );
  });

  it('clears the stored draft once the message is sent', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByText('earlier question');

    await user.type(screen.getByLabelText('Message the agent'), 'about to send');
    await waitFor(() =>
      expect(window.localStorage.getItem('jcode-manager.draft.s1')).toBe('about to send'),
    );

    await user.click(screen.getByRole('button', { name: /send|queue/i }));

    // Left behind, it would reappear the next time this session is opened as a
    // message the user already sent.
    await waitFor(() => expect(window.localStorage.getItem('jcode-manager.draft.s1')).toBeNull());
  });

  it('shows a draft left by a previous run', async () => {
    window.localStorage.setItem('jcode-manager.draft.s1', 'from before the crash');
    vi.stubGlobal('fetch', mockFetch());

    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    /**
     * Awaited, because the composer renders after the session's own data
     * arrives rather than in the very first paint.
     *
     * The distinction that matters is not the tick: it is that the box is
     * never shown empty and then filled, which would read as the app typing on
     * the user's behalf. The draft hook reads storage in its initialiser, so
     * the first render of the composer already carries the text.
     */
    const box = await screen.findByLabelText('Message the agent');
    expect(box).toHaveProperty('value', 'from before the crash');
  });
});

/**
 * The composer's own controls.
 *
 * These cover the frame rather than the text: what is reachable from the row,
 * where Expand lives, and whether a dragged height survives a reload. The
 * removals are asserted too, because "we took the button away" is a claim that
 * rots silently — a stray re-add would otherwise go unnoticed.
 */
describe('the message box controls', () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem('jcode-manager.token', 'test-token');
  });

  it('keeps Skills, Compact and Clear out of the composer row', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByLabelText('Message the agent');

    // Skills is reachable by typing `/`, and Compact and Clear live in the
    // header menu. None of the three belongs in a row that has to fit on a
    // phone.
    expect(screen.queryByRole('button', { name: /^skills$/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /compact context/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /clear transcript/i })).toBeNull();
  });

  it('offers Expand as an icon button rather than a labelled one', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByLabelText('Message the agent');

    const expand = screen.getByRole('button', {
      name: /expand the composer into a larger editor/i,
    });
    // Icon-only: the accessible name carries the meaning, so the visible text
    // must be empty. Asserting the name alone would pass for a labelled
    // button too, which is the arrangement this replaced.
    expect(expand.textContent).toBe('');
  });

  it('attaches a file chosen from the picker', async () => {
    const fetchMock = mockFetch({
      'POST /sessions/s1/images': { path: '/tmp/uploads/notes.txt' },
    });
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByLabelText('Message the agent');

    await user.click(screen.getByRole('button', { name: /attach a file or folder/i }));
    const input = document.querySelector(
      'input[type="file"]:not([webkitdirectory])',
    ) as HTMLInputElement;
    await user.upload(input, new File(['hello'], 'notes.txt', { type: 'text/plain' }));

    // The chip is the visible proof the upload landed; the path is carried
    // beside the draft rather than typed into it.
    expect(await screen.findByText('notes.txt')).toBeTruthy();
  });

  it('offers a folder picker, which needs its own input', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
    await screen.findByLabelText('Message the agent');

    await user.click(screen.getByRole('button', { name: /attach a file or folder/i }));
    expect(screen.getByRole('menuitem', { name: /folder/i })).toBeTruthy();

    // webkitdirectory cannot coexist with plain file selection on one element,
    // so a second input is not an implementation detail to hide: without it
    // the Folder entry would silently open a file picker.
    expect(document.querySelector('input[type="file"][webkitdirectory]')).toBeTruthy();
  });

  it('applies a height the user dragged to previously', async () => {
    window.localStorage.setItem('jcode.composerHeight', '240');
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    const box = await screen.findByLabelText('Message the agent');
    expect((box as HTMLTextAreaElement).style.height).toBe('240px');
  });

  it('ignores a stored height that would swallow the window', async () => {
    // A viewport-relative cap, so a height saved on a large monitor cannot
    // leave a laptop with a composer and no transcript.
    window.localStorage.setItem('jcode.composerHeight', '99999');
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    const box = await screen.findByLabelText('Message the agent');
    const applied = Number.parseInt((box as HTMLTextAreaElement).style.height, 10);
    expect(applied).toBeLessThanOrEqual(Math.round(window.innerHeight * 0.6));
  });

  it('starts at its default height when nothing was ever dragged', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);

    // No inline height at all, rather than a computed one: the row count owns
    // the size until someone drags it, and writing a pixel value here would
    // silently freeze the box for every user who never touches the grip.
    const box = await screen.findByLabelText('Message the agent');
    expect((box as HTMLTextAreaElement).style.height).toBe('');
  });
});
