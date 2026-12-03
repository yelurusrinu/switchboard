/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SessionPanel } from './SessionPanel';

/**
 * The side panel shows facts that jcode's protocol does not provide, read from
 * its state directory and its usage CLI. The rules that matter are honesty
 * rules: a percentage only when the denominator is real, a rate-limited
 * provider distinguished from an exhausted one, and every section degrading to
 * absence rather than to an error.
 */

function renderPanel(ui: React.ReactElement) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

const snapshot = {
  sessionId: 's1',
  state: 'IDLE' as const,
  connectionState: 'CONNECTED' as const,
  provider: 'Claude',
  model: 'claude-sonnet-4-6',
  workingDir: '/work/project',
  usage: { input: 50_000, output: 10_000, cacheReadInput: 40_000 },
  attention: [],
  lastSeenAt: new Date().toISOString(),
  freshness: 'LIVE' as const,
};

const insights = {
  todos: {
    items: [
      { id: '1', content: 'Ship the panel', status: 'completed', priority: 'high' },
      { id: '2', content: 'Write the tests', status: 'in_progress', priority: 'high' },
    ],
    plan: { userIntention: 'Add a right panel', understanding: 'clear' },
    completed: 1,
    total: 2,
  },
  memory: {
    items: [
      { id: 'm1', category: 'fact', content: 'Uses pnpm, not npm', accessCount: 2 },
      { id: 'm2', category: 'preference', content: 'Prefers concise answers', accessCount: 0 },
    ],
    total: 2,
    byCategory: { fact: 1, preference: 1 },
  },
  context: {
    model: 'claude-sonnet-4-6',
    provider: 'Claude',
    usedTokens: 100_000,
    inputTokens: 50_000,
    outputTokens: 10_000,
    cacheReadTokens: 40_000,
    cacheWriteTokens: 0,
    totalOutputTokens: 25_000,
    turns: 12,
    windowTokens: 200_000,
    windowSource: 'observed',
    live: false,
  },
};

const usage = {
  providers: [
    {
      provider: 'Anthropic (Claude)',
      limits: [
        { name: '5-hour window', usagePercent: 27, resetIn: '27m' },
        { name: '7-day window', usagePercent: 15, resetIn: '5d 11h' },
      ],
    },
  ],
  fetchedAt: new Date().toISOString(),
};

const now = new Date().toISOString();
const tasks = {
  items: [
    { id: 't1', sessionId: 's1', project: 'p', source: 'plan', title: 'Write the tests', status: 'open', needsYou: true, createdAt: now, updatedAt: now },
    { id: 't2', sessionId: 's1', project: 'p', source: 'plan', title: 'Ship the panel', status: 'in_progress', needsYou: false, createdAt: now, updatedAt: now },
    { id: 't3', sessionId: 's1', project: 'p', source: 'plan', title: 'Sketch it', status: 'done', needsYou: false, createdAt: now, updatedAt: now },
  ],
  counts: { open: 2, done: 1, needsYou: 1 },
};

function mockFetch(overrides: Record<string, unknown> = {}) {
  return vi.fn(async (url: string) => {
    const path = url.replace('/api/v1', '');
    if (path in overrides) {
      const value = overrides[path];
      if (value instanceof Error) throw value;
      return new Response(JSON.stringify(value), { status: 200 });
    }
    if (path.startsWith('/sessions/s1/insights')) {
      return new Response(JSON.stringify(insights), { status: 200 });
    }
    if (path === '/usage') {
      return new Response(JSON.stringify(usage), { status: 200 });
    }
    if (path.startsWith('/tasks')) {
      return new Response(JSON.stringify(tasks), { status: 200 });
    }
    return new Response(JSON.stringify({}), { status: 200 });
  });
}


/** The Info tab holds Context, Limits and Session; opening it is how a reader gets to them. */
async function openInfo() {
  const tab = await screen.findByRole('tab', { name: /^Info/ });
  if (tab.getAttribute('aria-selected') !== 'true') await userEvent.click(tab);
  return tab;
}

beforeEach(() => {
  window.localStorage.setItem('jcode-manager.token', 'test-token');
});

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe('SessionPanel Info tab (Context, Limits, Session)', () => {
  it('is a tab beside Tasks, Docs and Files, and Tasks is still the one open first', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    const tabs = (await screen.findAllByRole('tab')).map((t) => (t.textContent ?? '').replace(/\d+$/, ''));
    expect(tabs).toEqual(['Tasks', 'Docs', 'Files', 'Info']);
    expect((await screen.findByRole('tab', { name: /^Tasks/ })).getAttribute('aria-selected')).toBe('true');
    expect(screen.queryByTestId('session-info')).toBeNull();
  });

  it('shows the three blocks, and the cost row sits with the context', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openInfo();
    expect(await screen.findByTestId('info-context')).toBeTruthy();
    expect(screen.getByTestId('info-limits')).toBeTruthy();
    expect(screen.getByTestId('info-session')).toBeTruthy();
    expect(screen.getByTestId('info-session').textContent).toContain('/work/project');
  });

  it('reports the context a finished session actually holds', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openInfo();

    // The harness only emits token_usage during a turn, so this number comes
    // from jcode's session file. Without it the panel said "no tokens used" for
    // a session with hundreds of messages.
    expect(await screen.findAllByText('100K')).toBeTruthy();
    expect(await screen.findByText(/in context/)).toBeTruthy();
  });

  it('never claims a percentage against an observed peak', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openInfo();

    // Hand-kept per-model constants were wrong on this machine: real sessions
    // reached 804K on a model the table called 200K ("402%"). Without a
    // published window the panel states what it measured and says so.
    expect(await screen.findByText(/limit is not known/)).toBeTruthy();
    expect(screen.queryByText(/% of/)).toBeNull();
  });

  // S3: a window from the LiteLLM table is the model's limit, so a real
  // percentage is shown, and named as published.
  it('shows a percentage of a published window', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        '/sessions/s1/insights': {
          ...insights,
          context: { ...insights.context, usedTokens: 850_000, windowTokens: 1_000_000, windowSource: 'published' },
        },
      }),
    );
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openInfo();
    expect((await screen.findByTestId('context-window')).textContent).toBe('85% of 1.0M window.');
    expect(screen.getByText(/published limit/)).toBeTruthy();
  });

  it('says so plainly when a session recorded no usage at all', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ '/sessions/s1/insights': { ...insights, context: undefined } }),
    );
    renderPanel(<SessionPanel sessionId="s1" snapshot={undefined} onClose={() => {}} />);
    await openInfo();

    expect(await screen.findByText(/has not recorded any token usage/)).toBeTruthy();
  });

  it('shows provider limits with their reset times', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);

    await openInfo();

    expect(await screen.findByText('5-hour window')).toBeTruthy();
    expect(await screen.findByText('resets in 27m')).toBeTruthy();
    // The worst window also rides on the collapsed header, so "am I close to a
    // limit" is answerable without opening the section.
    expect((await screen.findAllByText('27%')).length).toBeGreaterThanOrEqual(2);
  });

  it('distinguishes a provider that did not report from one at zero usage', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        '/usage': {
          providers: [
            { provider: 'Anthropic (Claude)', limits: [], error: 'Usage API error (429)' },
          ],
        },
      }),
    );
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openInfo();

    // A rate-limited usage API must never render as a full remaining allowance.
    // It also must not read as a fault to chase: this is Anthropic answering 429
    // to a second call within a couple of minutes, and it clears itself.
    expect(await screen.findByText(/rate limiting usage checks/i)).toBeTruthy();
  });

  // The common case, and the one that prompted this: a provider that answered a
  // moment ago and is briefly rate limited. Its numbers are far closer to the
  // truth than an empty section, so they stay, with their age stated.
  it('keeps a rate-limited provider\u2019s last known numbers, and says how old they are', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        '/usage': {
          providers: [
            {
              provider: 'Anthropic (Claude)',
              limits: [{ name: '5-hour window', usagePercent: 33 }],
              error: 'Usage API error (429 Too Many Requests)',
              staleSince: new Date(Date.now() - 4 * 60_000).toISOString(),
            },
          ],
        },
      }),
    );
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openInfo();

    // The header badge shows the peak whether or not the body renders, so a
    // count of matches proves nothing: an earlier version of this assertion
    // passed with the numbers hidden behind the error. The bar itself is the
    // thing being claimed, so look for that.
    expect(await screen.findByText(/last checked 4 min ago/i)).toBeTruthy();
    const panel = await screen.findByTestId('session-panel');
    expect(panel.querySelector('[role="progressbar"]')).toBeTruthy();
    expect(await screen.findByText('5-hour window')).toBeTruthy();
  });

  it('offers the session id for copying, since it is needed outside the app', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });

    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openInfo();
    await userEvent.click(await screen.findByTitle('Copy session id'));

    await waitFor(() => expect(writeText).toHaveBeenCalledWith('s1'));
  });

  it('uses live counts once a running turn exceeds what the file recorded', async () => {
    vi.stubGlobal('fetch', mockFetch());
    // A turn has streamed past the recorded 100,000.
    const live = { ...snapshot, usage: { input: 20_000, output: 500, cacheReadInput: 130_000 } };
    renderPanel(<SessionPanel sessionId="s1" snapshot={live} onClose={() => {}} />);
    await openInfo();

    expect(await screen.findAllByText('150K')).toBeTruthy();
  });

  it('keeps the recorded context when a fresh turn reports less than the file', async () => {
    vi.stubGlobal('fetch', mockFetch());
    // The first event of a new turn describes that turn, not the whole context.
    // Taking it blindly made a 477K session read as a few hundred tokens.
    const earlyTurn = { ...snapshot, usage: { input: 300, output: 0, cacheReadInput: 0 } };
    renderPanel(<SessionPanel sessionId="s1" snapshot={earlyTurn} onClose={() => {}} />);
    await openInfo();

    expect(await screen.findAllByText('100K')).toBeTruthy();
  });

});
