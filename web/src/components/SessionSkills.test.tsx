/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SessionDetail } from './SessionDetail';

/**
 * The composer's skill picker and the context controls, rendered for real.
 *
 * The ranking and token rules are unit tested in lib/slashCommands.test.ts. What
 * is proved here is the wiring: that typing `/` actually opens the list, that
 * choosing writes the right text into the textarea, that the keyboard reaches
 * the list before the message is sent, and that the two context actions call the
 * endpoints they claim to.
 */

function renderWithQuery(ui: React.ReactElement) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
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

const skills = [
  {
    name: 'daily-standup',
    description: 'Generate a standup summary.',
    source: 'user',
    path: '/skills/daily-standup/SKILL.md',
  },
  {
    name: 'deploy',
    description: 'Ship the service.',
    source: 'project',
    path: '/proj/.claude/skills/deploy/SKILL.md',
  },
];

/** Records every request so a test can assert what was actually called. */
let calls: Array<{ key: string; body?: string }> = [];

function mockFetch(overrides: Record<string, unknown> = {}) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = url.replace('/api/v1', '');
    const method = init?.method ?? 'GET';
    const key = `${method} ${path}`;
    calls.push({ key, body: init?.body as string | undefined });

    if (key in overrides) {
      const value = overrides[key];
      if (value instanceof Error) throw value;
      return new Response(JSON.stringify(value), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }

    if (path === '/sessions/s1/open') return new Response(JSON.stringify(snapshot), { status: 200 });
    if (path === '/sessions/s1/history') {
      return new Response(
        JSON.stringify({
          sessionId: 's1',
          messages: [{ role: 'user', content: 'earlier question' }],
          freshness: 'LIVE',
        }),
        { status: 200 },
      );
    }
    if (path === '/sessions/s1/skills') {
      return new Response(JSON.stringify({ items: skills }), { status: 200 });
    }
    return new Response(JSON.stringify({}), { status: 200 });
  });
}

beforeEach(() => {
  calls = [];
  window.localStorage.setItem('jcode-manager.token', 'test-token');
  // The picker scrolls the active row into view; jsdom has no layout for it.
  Element.prototype.scrollIntoView = vi.fn();
});

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
});

async function openSession() {
  const user = userEvent.setup();
  renderWithQuery(<SessionDetail sessionId="s1" events={[]} rehydrateKey={0} />);
  await screen.findByText('earlier question');
  return user;
}

describe('slash commands in the composer', () => {
  it('opens the skill list when a slash is typed', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    await user.click(screen.getByLabelText('Message the agent'));
    await user.keyboard('/');

    expect(await screen.findByText('/daily-standup')).toBeTruthy();
    expect(screen.getByText('/deploy')).toBeTruthy();
  });

  it('lists your templates first, asks for their blanks, and inserts the filled text', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'GET /templates': { items: [{ id: 'tpl_1', name: 'review-pr', body: 'Review {{branch}} for {{focus}}.', shared: false, uses: 3, vars: ['branch', 'focus'], createdAt: '', updatedAt: '' }] },
      }),
    );
    const user = await openSession();
    const box = screen.getByLabelText('Message the agent') as HTMLTextAreaElement;
    await user.click(box);
    await user.keyboard('please /rev');
    const option = await screen.findByRole('option', { name: /review-pr/ });
    expect(option.textContent).toContain('your template');
    await user.keyboard('{Enter}');
    await user.type(await screen.findByLabelText('branch'), 'feat/apple-pay');
    await user.type(screen.getByLabelText('focus'), 'security');
    await user.click(screen.getByTestId('template-insert'));
    await waitFor(() => expect(box.value).toBe('please Review feat/apple-pay for security.'));
    expect(calls.some((c) => c.key === 'POST /templates/tpl_1/used')).toBe(true);
  });

  it('narrows the list as more of the name is typed', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    await user.click(screen.getByLabelText('Message the agent'));
    await user.keyboard('/dep');

    expect(await screen.findByText('/deploy')).toBeTruthy();
    await waitFor(() => expect(screen.queryByText('/daily-standup')).toBeNull());
  });

  // The rule that keeps the menu out of the way of ordinary typing.
  it('does not open on a slash inside a path', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    await user.click(screen.getByLabelText('Message the agent'));
    await user.keyboard('look at web/src');

    expect(screen.queryByRole('listbox', { name: 'Skills' })).toBeNull();
  });

  it('completes the command into the composer when a skill is clicked', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    const box = screen.getByLabelText('Message the agent') as HTMLTextAreaElement;
    await user.click(box);
    await user.keyboard('/dep');
    await user.click(await screen.findByText('/deploy'));

    // Trailing space, so an argument can be typed straight away.
    expect(box.value).toBe('/deploy ');
    // And the list is gone once the choice is made.
    await waitFor(() => expect(screen.queryByRole('listbox', { name: 'Skills' })).toBeNull());
  });

  it('completes with Enter, without sending the half-typed command', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    const box = screen.getByLabelText('Message the agent') as HTMLTextAreaElement;
    await user.click(box);
    await user.keyboard('/dep');
    await screen.findByText('/deploy');
    await user.keyboard('{Enter}');

    expect(box.value).toBe('/deploy ');
    // The whole point of the menu taking Enter first.
    expect(calls.some((call) => call.key === 'POST /sessions/s1/message')).toBe(false);
  });

  it('moves the highlight with the arrow keys', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    const box = screen.getByLabelText('Message the agent') as HTMLTextAreaElement;
    await user.click(box);
    await user.keyboard('/');
    await screen.findByText('/daily-standup');

    // Down moves off the first entry, so Enter takes the second.
    await user.keyboard('{ArrowDown}{Enter}');
    expect(box.value).toBe('/deploy ');
  });

  it('closes on Escape and leaves the typed text alone', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    const box = screen.getByLabelText('Message the agent') as HTMLTextAreaElement;
    await user.click(box);
    await user.keyboard('/dep');
    await screen.findByText('/deploy');
    await user.keyboard('{Escape}');

    await waitFor(() => expect(screen.queryByRole('listbox', { name: 'Skills' })).toBeNull());
    expect(box.value).toBe('/dep');
  });

  it('sends the message normally once a skill has been chosen', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    const box = screen.getByLabelText('Message the agent');
    await user.click(box);
    await user.keyboard('/dep');
    await screen.findByText('/deploy');
    await user.keyboard('{Enter}');
    await user.keyboard('to staging{Enter}');

    await waitFor(() => {
      const sent = calls.find((call) => call.key === 'POST /sessions/s1/message');
      expect(sent).toBeTruthy();
      expect(JSON.parse(sent!.body!).content).toBe('/deploy to staging');
    });
  });

  it('says so when nothing matches, rather than showing an empty box', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    await user.click(screen.getByLabelText('Message the agent'));
    await user.keyboard('/zzzz');

    expect(await screen.findByText(/No skill matches "zzzz"/)).toBeTruthy();
  });
});

// The Skills BUTTON was removed from the composer: the row had four labelled
// controls competing for 390px, and typing `/` reaches the same list. The
// slash path is covered by 'slash commands in the composer' above, which is
// now the only way in and so the only thing worth testing.

describe('context actions', () => {
  it('compacts the session from the menu', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'POST /sessions/s1/compact': { accepted: true } }));
    const user = await openSession();

    await user.click(screen.getByRole('button', { name: /session actions/i }));
    await user.click(await screen.findByText('Compact context'));

    await waitFor(() =>
      expect(calls.some((call) => call.key === 'POST /sessions/s1/compact')).toBe(true),
    );
  });

  // "Nothing to compact" is a real harness answer, and a control that silently
  // does nothing is worse than one that explains itself.
  it('shows why a compaction was refused', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        const path = url.replace('/api/v1', '');
        if (path === '/sessions/s1/compact') {
          return new Response(
            JSON.stringify({
              error: {
                code: 'OPERATION_REJECTED',
                message: 'There is nothing to compact yet.',
                requestId: 'r1',
              },
            }),
            { status: 409, headers: { 'Content-Type': 'application/json' } },
          );
        }
        return mockFetch()(url, init);
      }),
    );
    const user = await openSession();

    await user.click(screen.getByRole('button', { name: /session actions/i }));
    await user.click(await screen.findByText('Compact context'));

    expect(await screen.findByText(/nothing to compact yet/i)).toBeTruthy();
  });

  // Destructive and not undoable, so it must not happen on one click.
  it('asks before clearing the transcript', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'POST /sessions/s1/clear': { cleared: true } }));
    const user = await openSession();

    await user.click(screen.getByRole('button', { name: /session actions/i }));
    await user.click(await screen.findByText('Clear transcript'));

    // Nothing sent yet: a dialog is in the way.
    expect(calls.some((call) => call.key === 'POST /sessions/s1/clear')).toBe(false);
    expect(await screen.findByText(/cannot be recovered/i)).toBeTruthy();

    await user.click(screen.getByRole('button', { name: 'Clear transcript' }));
    await waitFor(() =>
      expect(calls.some((call) => call.key === 'POST /sessions/s1/clear')).toBe(true),
    );
  });

  it('points at compaction as the non-destructive alternative', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    await user.click(screen.getByRole('button', { name: /session actions/i }));
    await user.click(await screen.findByText('Clear transcript'));

    expect(await screen.findByText(/Compact context instead/)).toBeTruthy();
  });

  it('keeps clearing distinct from archiving', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = await openSession();

    await user.click(screen.getByRole('button', { name: /session actions/i }));

    // Both present, because they do different things: one discards the
    // conversation, the other hides the session and keeps it.
    expect(await screen.findByText('Clear transcript')).toBeTruthy();
    expect(screen.getByText('Archive session')).toBeTruthy();
  });
});
