/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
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

/** Memory is a tab you turn on in the settings (kept on this Mac): turn it on, before the panel opens, then open its tab. */
function memoryOn() {
  localStorage.setItem('dispatch.session-panel-show', JSON.stringify({ memory: true, changes: false }));
}
async function openMemory() {
  await userEvent.click(await screen.findByRole('tab', { name: /^Memory/ }));
}

beforeEach(() => {
  window.localStorage.setItem('jcode-manager.token', 'test-token');
});

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe('SessionPanel', () => {
  // S3: a window from the LiteLLM table is the model's limit, so a real
  // percentage is shown, and named as published.
  // The Plan section repeated this list item for item, so it went; its one
  // extra fact, the agent's goal, sits at the top of Tasks instead.
  it('shows the agent goal above its tasks, and no separate plan', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    expect(await screen.findByText('Add a right panel')).toBeTruthy();
    expect(await screen.findByText('Write the tests')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^Plan/ })).toBeNull();
  });

  // What the agent is on right now leads, marked as running, and cannot be
  // ticked or closed from here while it is on it.
  it('puts the task being worked on first, running and locked', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    const rows = await screen.findAllByTestId('task-row');
    expect(rows[0].textContent).toContain('Ship the panel');
    expect(rows[0].querySelector('[data-testid="task-running"]')).toBeTruthy();
    expect(screen.queryByRole('checkbox', { name: /Complete Ship the panel/ })).toBeNull();
    expect(screen.getByRole('checkbox', { name: /Complete Write the tests/ })).toBeTruthy();
  });

  // The common case, and the one that prompted this: a provider that answered a
  // moment ago and is briefly rate limited. Its numbers are far closer to the
  // truth than an empty section, so they stay, with their age stated.
  it('survives an insights request that fails', async () => {
    vi.stubGlobal('fetch', mockFetch({ '/sessions/s1/insights': new Error('boom') }));
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);

    // The panel is an aid beside the transcript: it must not throw and take the
    // session view down with it.
    expect(await screen.findByTestId('session-panel')).toBeTruthy();
  });

  it('lists project memories with their category', async () => {
    vi.stubGlobal('fetch', mockFetch());
    memoryOn();
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);

    await openMemory();
    expect(await screen.findByText('Uses pnpm, not npm')).toBeTruthy();
    // Grouped by kind rather than tagged line by line, so the category is a
    // heading the eye can navigate by instead of a word repeated on every row.
    expect(await screen.findByText('Preferences')).toBeTruthy();
    expect(await screen.findByText('Facts')).toBeTruthy();
  });




  it('renders memory as markdown rather than showing its punctuation', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        '/sessions/s1/insights': {
          ...insights,
          memory: {
            items: [
              {
                id: 'm1',
                category: 'fact',
                content: 'Run `pnpm build` before **shipping**',
                accessCount: 0,
              },
            ],
            total: 1,
            byCategory: { fact: 1 },
          },
        },
      }),
    );
    memoryOn();
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openMemory();

    // Agents write paths and identifiers in backticks constantly; flat text
    // showed the backticks instead of the meaning.
    const code = await screen.findByText('pnpm build');
    expect(code.tagName).toBe('CODE');
    expect(screen.getByText('shipping').tagName).toBe('STRONG');
  });

  it('keeps a large memory store navigable', async () => {
    const many = Array.from({ length: 9 }, (_, i) => ({
      id: `f${i}`,
      category: 'fact',
      content: `Fact number ${i}`,
      accessCount: 0,
    }));
    vi.stubGlobal(
      'fetch',
      mockFetch({
        '/sessions/s1/insights': {
          ...insights,
          memory: { items: many, total: 9, byCategory: { fact: 9 } },
        },
      }),
    );
    memoryOn();
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await openMemory();

    // A preview rather than nine paragraphs: the store here holds 162 facts,
    // and dumping them made the section unreadable.
    expect(await screen.findByText('Fact number 0')).toBeTruthy();
    expect(screen.queryByText('Fact number 8')).toBeNull();

    await userEvent.click(await screen.findByRole('button', { name: /Show all 9/ }));
    expect(await screen.findByText('Fact number 8')).toBeTruthy();
  });

  // Tasks (what is waiting on you, and what the agent is on) are the thing
  // worth reading while watching a session. Everything else stays shut so the
  // panel opens as an index.
  /*
   * Ordered by how often the answer changes what you do next, so the order is
   * a decision rather than an accident and is asserted as one.
   *
   * Changes and Files sit between Session and Memory: the sequence is what is
   * it doing, what did it change, what is in those files, what does it know.
   * Reading what an agent altered on disk is a check you make about the
   * session in front of you, where memory is background that outlives it.
   */
  it('can be dismissed', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const onClose = vi.fn();
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={onClose} />);

    await userEvent.click(await screen.findByRole('button', { name: 'Hide details' }));
    expect(onClose).toHaveBeenCalled();
  });

});

/**
 * The agent's own side-panel pages.
 *
 * jcode lets a session keep long-lived markdown notes beside the conversation.
 * The motivating case is a pending tracker: an "Open now" table, a "Waiting on
 * others" table, then a log per session, maintained across days. Reading it
 * should not require opening the terminal the agent runs in.
 *
 * The fixture mirrors a real page rather than a shape invented to suit the
 * component, so the table and headings are the ones actually written.
 */
/**
 * The pane is three tabs: Tasks, Docs, Files. Memory and Changes are there when turned on in the settings. Everything that used to
 * be a folding section (Limits, Context, Session, Instructions, the agent's Notes) is gone from it.
 */
describe('SessionPanel tabs', () => {
  const tabNames = () => screen.getAllByRole('tab').map((t) => (t.textContent ?? '').trim().replace(/\d+$/, '').trim());

  it('has Tasks, Docs, Files and Info to begin with, and opens on Tasks', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await screen.findByRole('tablist', { name: /session details/i });

    expect(tabNames()).toEqual(['Tasks', 'Docs', 'Files', 'Info']);
    expect(screen.getByRole('tab', { name: /^Tasks/ }).getAttribute('aria-selected')).toBe('true');
    // The stack of folding sections is gone: Limits, Context and Session are the Info tab, Instructions and Notes are not here.
    for (const gone of ['Limits', 'Context', 'Session', 'Instructions', 'Notes']) {
      expect(screen.queryByRole('button', { name: new RegExp(`^${gone}`) })).toBeNull();
      expect(screen.queryByRole('tab', { name: new RegExp(`^${gone}`) })).toBeNull();
    }
  });

  it('shows the open-task count on the Tasks tab', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    // One task is open (the others are in progress or done), so the badge says 1.
    expect(await screen.findByRole('tab', { name: /Tasks.*1/ })).toBeTruthy();
  });

  it('switches to Docs and to Files', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('tab', { name: /^Docs/ }));
    expect(screen.getByRole('tab', { name: /^Docs/ }).getAttribute('aria-selected')).toBe('true');
    await userEvent.click(screen.getByRole('tab', { name: /^Files/ }));
    expect(screen.getByRole('tab', { name: /^Files/ }).getAttribute('aria-selected')).toBe('true');
    expect(await screen.findByTestId('session-files')).toBeTruthy();
  });

  it('turns Memory and Changes on from the settings, and keeps the choice', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const { unmount } = renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('button', { name: 'Details settings' }));
    await userEvent.click(screen.getByRole('switch', { name: /Memory/ }));
    await userEvent.click(screen.getByRole('switch', { name: /Changes/ }));
    expect(tabNames()).toEqual(['Tasks', 'Docs', 'Files', 'Info', 'Memory', 'Changes']);

    // Kept for the next session.
    unmount();
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await screen.findByRole('tablist', { name: /session details/i });
    expect(tabNames()).toEqual(['Tasks', 'Docs', 'Files', 'Info', 'Memory', 'Changes']);
  });

  it('shows what the agent remembers on the Memory tab, once it is on', async () => {
    localStorage.setItem('dispatch.session-panel-show', JSON.stringify({ memory: true, changes: false }));
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('tab', { name: /^Memory/ }));
    expect(await screen.findByText('Uses pnpm, not npm')).toBeTruthy();
  });

  it('falls back to Tasks when the tab you are on is switched off', async () => {
    localStorage.setItem('dispatch.session-panel-show', JSON.stringify({ memory: true, changes: false }));
    vi.stubGlobal('fetch', mockFetch());
    renderPanel(<SessionPanel sessionId="s1" snapshot={snapshot} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('tab', { name: /^Memory/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Details settings' }));
    await userEvent.click(screen.getByRole('switch', { name: /Memory/ }));
    expect(screen.getByRole('tab', { name: /^Tasks/ }).getAttribute('aria-selected')).toBe('true');
  });
});

describe('the details column can be resized', () => {
  beforeEach(() => {
    localStorage.clear();
    // jsdom has no pointer capture, which the handle takes when a press lands on it.
    Element.prototype.setPointerCapture = () => {};
    Element.prototype.releasePointerCapture = () => {};
  });
  const props = { sessionId: 's1', snapshot, onClose: () => {} };

  it('starts at the old width and has a handle to drag', () => {
    renderPanel(<SessionPanel {...props} />);
    expect(screen.getByTestId('session-panel').style.getPropertyValue('--panel-w')).toBe('304px');
    expect(screen.getByRole('separator', { name: /session details/i })).toBeTruthy();
  });

  it('keys change the width and it is kept for the next session', async () => {
    const user = userEvent.setup();
    const { unmount } = renderPanel(<SessionPanel {...props} />);
    const handle = screen.getByRole('separator', { name: /session details/i });
    handle.focus();
    await user.keyboard('{ArrowLeft}'); // the pane is on the right: left grows it
    const grown = screen.getByTestId('session-panel').style.getPropertyValue('--panel-w');
    expect(parseInt(grown)).toBeGreaterThan(304);
    unmount();
    renderPanel(<SessionPanel {...props} />);
    expect(screen.getByTestId('session-panel').style.getPropertyValue('--panel-w')).toBe(grown);
    expect(localStorage.getItem('dispatch.session-panel-w')).toBe(String(parseInt(grown)));
  });

  it('ignores a saved width that is nonsense', () => {
    localStorage.setItem('dispatch.session-panel-w', '12');
    renderPanel(<SessionPanel {...props} />);
    expect(screen.getByTestId('session-panel').style.getPropertyValue('--panel-w')).toBe('304px');
  });

  it('double-click puts it back', async () => {
    const user = userEvent.setup();
    localStorage.setItem('dispatch.session-panel-w', '500');
    renderPanel(<SessionPanel {...props} />);
    await user.dblClick(screen.getByRole('separator', { name: /session details/i }));
    expect(screen.getByTestId('session-panel').style.getPropertyValue('--panel-w')).toBe('304px');
  });
});
