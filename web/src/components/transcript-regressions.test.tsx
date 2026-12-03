/**
 * @vitest-environment jsdom
 */
import { Profiler } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SessionDetail } from './SessionDetail';

/**
 * How many times a transcript message has rendered its markdown.
 *
 * Markdown parsing is the cost the memo exists to avoid, so it is what the
 * test below counts. Wrapping the real component rather than replacing it
 * keeps every other test in this file rendering exactly what it did before.
 */
let markdownRenders = 0;
vi.mock('@equal-work/ui', async () => {
  const actual = await vi.importActual<Record<string, unknown>>('@equal-work/ui');
  const Real = actual.MarkdownView as (props: { source: string }) => JSX.Element;
  return {
    ...actual,
    MarkdownView: (props: { source: string; className?: string }) => {
      markdownRenders += 1;
      return Real(props);
    },
  };
});
import type { ManagerEvent } from '../lib/useEventSocket';

/**
 * Regressions for the transcript bugs found by rendering the component for real.
 * Each of these was a genuine defect that typechecking and the backend e2e check
 * both passed straight through.
 */

const snapshot = {
  sessionId: 's1',
  state: 'IDLE',
  connectionState: 'CONNECTED',
  usage: { input: 0, output: 0, cacheReadInput: 0 },
  attention: [],
  lastSeenAt: new Date().toISOString(),
  freshness: 'LIVE',
};

/**
 * A history endpoint that behaves like the real one.
 *
 * `persistSent` makes a sent prompt show up in subsequent history responses,
 * which is what jcode actually does. The previous mock returned a fixed list
 * forever, so it happily agreed that a prompt could vanish and never come back:
 * that is precisely the bug it failed to catch.
 */
function mockFetch(
  messages: Array<{ role: string; content: string }>,
  { persistSent = false }: { persistSent?: boolean } = {},
) {
  const store = [...messages];
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = String(url);
    if (path.endsWith('/open')) {
      return new Response(JSON.stringify(snapshot), { status: 200 });
    }
    if (path.endsWith('/history')) {
      return new Response(JSON.stringify({ sessionId: 's1', messages: [...store], freshness: 'LIVE' }), {
        status: 200,
      });
    }
    if (path.endsWith('/message')) {
      if (persistSent) {
        const body = JSON.parse(String(init?.body ?? '{}')) as { content?: string };
        if (body.content) store.push({ role: 'user', content: body.content });
      }
      return new Response(JSON.stringify({ accepted: true }), { status: 202 });
    }
    return new Response('{}', { status: 200 });
  });
}

function event(type: string, seq: number, payload?: Record<string, unknown>): ManagerEvent {
  return { type, seq, timestamp: new Date().toISOString(), sessionId: 's1', payload };
}

function renderDetail(events: ManagerEvent[], rehydrateKey = 0) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const result = render(
    <QueryClientProvider client={client}>
      <SessionDetail sessionId="s1" events={events} rehydrateKey={rehydrateKey} />
    </QueryClientProvider>,
  );
  const rerenderWith = (next: ManagerEvent[], key = rehydrateKey) =>
    result.rerender(
      <QueryClientProvider client={client}>
        <SessionDetail sessionId="s1" events={next} rehydrateKey={key} />
      </QueryClientProvider>,
    );
  return { ...result, rerenderWith };
}

beforeEach(() => {
  window.localStorage.setItem('jcode-manager.token', 'test-token');
});

describe('transcript regressions', () => {
  it('renders events that were already present at mount', async () => {
    // The original bug: both effects ran before history resolved, then history
    // replaced the transcript and marked those events as applied, so a turn
    // already in flight when the user opened the session was invisible.
    vi.stubGlobal('fetch', mockFetch([{ role: 'user', content: 'earlier question' }]));

    renderDetail([
      event('session.turn_started', 1),
      event('tool.started', 2, { callId: 'c1', name: 'bash' }),
      event('tool.completed', 3, { callId: 'c1', name: 'bash', output: 'output text' }),
      event('session.text_delta', 4, { text: 'the answer' }),
    ]);

    expect(await screen.findByText('earlier question')).toBeTruthy();
    expect(await screen.findByText('bash')).toBeTruthy();
    expect(await screen.findByText(/the answer/)).toBeTruthy();
  });

  it('keeps streaming text after history has loaded', async () => {
    vi.stubGlobal('fetch', mockFetch([{ role: 'user', content: 'earlier question' }]));

    const { rerenderWith } = renderDetail([]);
    await screen.findByText('earlier question');

    rerenderWith([event('session.turn_started', 1), event('session.text_delta', 2, { text: 'live text' })]);

    // History must not wipe live events, and live events must not wipe history.
    expect(await screen.findByText(/live text/)).toBeTruthy();
    expect(screen.getByText('earlier question')).toBeTruthy();
  });

  it('does not duplicate text when the component re-renders', async () => {
    vi.stubGlobal('fetch', mockFetch([]));

    const events = [event('session.turn_started', 1), event('session.text_delta', 2, { text: 'once' })];
    const { rerenderWith } = renderDetail(events);
    await screen.findByText(/once/);

    // Re-rendering with the same events must be idempotent. An accumulating
    // reducer would append the delta again on every render.
    rerenderWith([...events]);
    rerenderWith([...events]);

    await waitFor(() => {
      const matches = screen.getAllByText(/once/);
      expect(matches).toHaveLength(1);
      expect(matches[0].textContent?.match(/once/g)).toHaveLength(1);
    });
  });

  // The reported bug: "my prompt is not showing up". It appeared for about 30ms
  // and then vanished for the whole turn. The optimistic copy was dropped on
  // `turn_started` on the theory that the real transcript carried it from then
  // on, but the transcript is (history + live events): history was fetched before
  // the prompt existed, and the event stream never echoes the user's own message.
  it('keeps a sent prompt visible for the whole turn, not just until jcode accepts it', async () => {
    vi.stubGlobal('fetch', mockFetch([], { persistSent: true }));
    const user = userEvent.setup();

    const { rerenderWith } = renderDetail([]);
    const box = await screen.findByLabelText('Message the agent');

    await user.type(box, 'my prompt');
    await user.click(screen.getByRole('button', { name: /send/i }));

    expect(await screen.findByText('my prompt')).toBeTruthy();

    // jcode accepts it and starts answering. The prompt must still be on screen.
    rerenderWith([event('session.turn_started', 1)]);
    await waitFor(() => expect(screen.getAllByText('my prompt')).toHaveLength(1));

    rerenderWith([
      event('session.turn_started', 1),
      event('session.text_delta', 2, { text: 'answering' }),
    ]);
    await screen.findByText(/answering/);
    expect(screen.getAllByText('my prompt')).toHaveLength(1);
  });

  it('shows it exactly once after history catches up, not twice', async () => {
    vi.stubGlobal('fetch', mockFetch([], { persistSent: true }));
    const user = userEvent.setup();

    const { rerenderWith } = renderDetail([]);
    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'my prompt');
    await user.click(screen.getByRole('button', { name: /send/i }));
    await screen.findByText('my prompt');

    // A completed turn triggers the history refetch, which now carries the real
    // message. The optimistic copy has to retire or it is rendered twice.
    rerenderWith([event('session.turn_started', 1), event('session.turn_completed', 2)]);

    await waitFor(() => {
      expect(screen.getAllByText('my prompt')).toHaveLength(1);
    });
  });

  // Caused by the fix above: refetching history when a turn ends put the reply in
  // both the fetched history and the still-live event window, so every answer was
  // rendered twice. A real browser check caught it; jsdom now does.
  it('does not render the reply twice once history has caught up with the turn', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        const path = String(url);
        if (path.endsWith('/open')) return new Response(JSON.stringify(snapshot), { status: 200 });
        if (path.endsWith('/message')) {
          return new Response(JSON.stringify({ accepted: true }), { status: 202 });
        }
        if (path.endsWith('/history')) {
          // After the turn settles, jcode's history carries the whole exchange,
          // which the live events also still describe.
          const settled = String(init?.headers ?? '') !== '' || true;
          return new Response(
            JSON.stringify({
              sessionId: 's1',
              messages: settled
                ? [
                    { role: 'user', content: 'my prompt' },
                    { role: 'assistant', content: 'the answer' },
                  ]
                : [],
              freshness: 'LIVE',
            }),
            { status: 200 },
          );
        }
        return new Response('{}', { status: 200 });
      }),
    );

    const { rerenderWith } = renderDetail([]);
    await screen.findByText(/the answer/);

    rerenderWith([
      event('session.turn_started', 1),
      event('session.text_delta', 2, { text: 'the answer' }),
      event('session.turn_completed', 3),
    ]);

    await waitFor(() => {
      const body = document.body.innerText ?? document.body.textContent ?? '';
      expect(body.split('the answer').length - 1).toBe(1);
    });
  });

  it('renders the prompt above the reply it triggered, not below it', async () => {
    vi.stubGlobal('fetch', mockFetch([], { persistSent: true }));
    const user = userEvent.setup();

    const { rerenderWith } = renderDetail([]);
    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'my prompt');
    await user.click(screen.getByRole('button', { name: /send/i }));
    await screen.findByText('my prompt');

    rerenderWith([
      event('session.turn_started', 1),
      event('session.text_delta', 2, { text: 'the answer' }),
    ]);
    await screen.findByText(/the answer/);

    // Appending the optimistic entry after every live event put the question
    // underneath its own answer.
    const prompt = screen.getByText('my prompt');
    const answer = screen.getByText(/the answer/);
    const order = prompt.compareDocumentPosition(answer);
    expect(order & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('rebuilds from history when the rehydrate key changes', async () => {
    vi.stubGlobal('fetch', mockFetch([{ role: 'assistant', content: 'from history' }]));

    const { rerenderWith } = renderDetail([
      event('session.turn_started', 1),
      event('session.text_delta', 2, { text: 'live delta' }),
    ]);
    await screen.findByText(/live delta/);

    // A reported gap means the live stream cannot be trusted; history is
    // authoritative and must still be present after the refetch.
    rerenderWith([], 1);
    expect(await screen.findByText('from history')).toBeTruthy();
  });
});

/**
 * Typing must not re-render the transcript.
 *
 * A CPU profile taken while typing into a long session was dominated by
 * react-markdown and remark-gfm: every visible row re-rendered on every
 * keystroke and re-parsed its markdown, which is the jitter felt in the
 * composer. TranscriptEntry is memoised so that work happens once per message.
 *
 * Counted through MarkdownView, the expensive part, rather than through DOM
 * identity. An earlier version of this test compared node references and
 * passed with the memo removed: React reuses the same DOM nodes across a
 * re-render, so identity says nothing about whether the work was redone.
 */
describe('typing does not rebuild the transcript', () => {
  it('does not re-parse message markdown while the composer changes', async () => {
    vi.stubGlobal('fetch', mockFetch([{ role: 'user', content: 'earlier question' }]));
    const user = userEvent.setup();
    renderDetail([]);

    await screen.findByText(/earlier question/i);

    const before = markdownRenders;
    const box = await screen.findByLabelText('Message the agent');
    await user.type(box, 'hello there');

    // Eleven keystrokes. Without the memo each one re-renders every visible
    // row, so this climbs by roughly eleven per message on screen.
    expect(markdownRenders - before).toBe(0);
  });
});

/**
 * Typing must not re-render the session screen at all.
 *
 * The composer was a controlled textarea, so every keystroke re-rendered all of
 * SessionDetail to hand the browser back the character it had already drawn.
 * It is now uncontrolled, and the screen renders only when the draft changes
 * between empty, whitespace, and text. Counted with React's Profiler, which
 * reports every commit of the tree beneath it.
 */
describe('typing does not re-render the session screen', () => {
  it('commits once when text first appears, then not again per key', async () => {
    vi.stubGlobal('fetch', mockFetch([{ role: 'user', content: 'earlier question' }]));
    const user = userEvent.setup();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let commits = 0;
    render(
      <QueryClientProvider client={client}>
        <Profiler id="detail" onRender={() => (commits += 1)}>
          <SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />
        </Profiler>
      </QueryClientProvider>,
    );
    await screen.findByText(/earlier question/i);
    const box = (await screen.findByLabelText('Message the agent')) as HTMLTextAreaElement;
    await user.click(box);
    // Let the click's own focus handling settle before counting.
    await new Promise((resolve) => setTimeout(resolve, 50));

    const before = commits;
    await user.type(box, 'hello there, a longer sentence');

    expect(box.value).toBe('hello there, a longer sentence');
    // Empty -> text is one legitimate render (the send button enables). A
    // controlled textarea would commit once per key: 30 here.
    expect(commits - before).toBeLessThanOrEqual(2);
    expect(window.localStorage.getItem('jcode-manager.draft.s1')).toBe('hello there, a longer sentence');
  });
});
