/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render as rtlRender, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactElement } from 'react';
import { ContinueProject, NewProject, composePrompt } from './StartProject';

/**
 * Starting a project, and continuing one.
 *
 * The two paths are deliberately asymmetric and that asymmetry is what these
 * tests are mostly about: the new-project path must ask, and the continue path
 * must not. A regression in either direction is invisible to a type checker
 * and obvious to a user.
 *
 * The interview is stubbed at the fetch boundary rather than mocked at the
 * module boundary, so the request shape is exercised too: an endpoint renamed
 * on the server should fail here and not only in production.
 */

function render(ui: ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return rtlRender(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

/** Replies keyed by the path fragment of the request. First match wins. */
function mockApi(routes: Record<string, unknown>) {
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    void init;
    const url = typeof input === 'string' ? input : input.toString();
    for (const [fragment, body] of Object.entries(routes)) {
      if (url.includes(fragment)) {
        return new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
    }
    return new Response(JSON.stringify({ items: [] }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    });
  });
}

const INTERVIEW = {
  name: 'estate-crm',
  questions: [
    { id: 'kind', label: 'What kind of system?', options: ['Web app', 'Mobile app'] },
    { id: 'scale', label: 'Expected scale?', options: ['Under 10 users', 'Thousands'] },
  ],
};

beforeEach(() => {
  window.localStorage.clear();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('NewProject', () => {
  /**
   * The interview is the point of this path.
   *
   * An agent handed one sentence about a CRM invents the answers to a dozen
   * questions nobody asked it, and the cost of guessing wrong is a week of
   * building the wrong thing rather than one bad turn.
   */
  it('asks the agent what to ask, and shows the questions', async () => {
    vi.stubGlobal('fetch', mockApi({ '/interview': INTERVIEW }));
    const user = userEvent.setup();
    render(<NewProject onStart={vi.fn()} starting={false} onBack={vi.fn()} />);

    await user.type(
      screen.getByRole('textbox', { name: /what do you want to build/i }),
      'a CRM for an estate agency',
    );
    await user.click(screen.getByRole('button', { name: /next/i }));

    expect(await screen.findByText('What kind of system?')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Under 10 users' })).toBeTruthy();
  });

  /**
   * The agent's proposed name arrives ~13 seconds after the field appears.
   *
   * Overwriting what someone typed in the meantime is the rudest possible
   * moment to be helpful.
   */
  it('proposes a folder name but never overwrites one you typed', async () => {
    let release: (value: unknown) => void = () => {};
    const pending = new Promise((resolve) => {
      release = resolve;
    });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = input.toString();
        if (url.includes('/interview')) {
          await pending;
          return new Response(JSON.stringify(INTERVIEW), { status: 200 });
        }
        return new Response(JSON.stringify({ items: [] }), { status: 200 });
      }),
    );

    const user = userEvent.setup();
    render(<NewProject onStart={vi.fn()} starting={false} onBack={vi.fn()} />);

    await user.type(
      screen.getByRole('textbox', { name: /what do you want to build/i }),
      'a CRM',
    );
    await user.click(screen.getByRole('button', { name: /next/i }));

    // Typed while the agent is still thinking.
    const field = await screen.findByLabelText(/project name/i);
    await user.type(field, 'my-own-name');

    release(null);
    await waitFor(() => expect(screen.queryByText(/working out what to ask/i)).toBeNull());

    expect((field as HTMLInputElement).value).toBe('my-own-name');
  });

  it('takes the agent name when you have not typed one', async () => {
    vi.stubGlobal('fetch', mockApi({ '/interview': INTERVIEW }));
    const user = userEvent.setup();
    render(<NewProject onStart={vi.fn()} starting={false} onBack={vi.fn()} />);

    await user.type(
      screen.getByRole('textbox', { name: /what do you want to build/i }),
      'a CRM',
    );
    await user.click(screen.getByRole('button', { name: /next/i }));

    await waitFor(() =>
      expect((screen.getByLabelText(/project name/i) as HTMLInputElement).value).toBe(
        'estate-crm',
      ),
    );
  });

  /**
   * No questions is a normal outcome, not a failure.
   *
   * The agent may be missing, unauthenticated or slow, and the server answers
   * that with an empty question list rather than an error precisely so this
   * screen has one path to render instead of two.
   */
  it('carries on when the agent has nothing to ask', async () => {
    vi.stubGlobal(
      'fetch',
      mockApi({ '/interview': { name: 'warehouse-dashboard', questions: [] } }),
    );
    const user = userEvent.setup();
    render(<NewProject onStart={vi.fn()} starting={false} onBack={vi.fn()} />);

    await user.type(
      screen.getByRole('textbox', { name: /what do you want to build/i }),
      'a warehouse dashboard',
    );
    await user.click(screen.getByRole('button', { name: /next/i }));

    expect(await screen.findByText(/no questions this time/i)).toBeTruthy();
    // And the thing you came to do is still available.
    expect(screen.getByRole('button', { name: /start building/i })).toBeTruthy();
  });

  /**
   * Creating the folder, writing the brief, and starting the agent.
   *
   * The order matters and so does what is sent: the prompt must carry the
   * answers, and the session must start in the folder that was just made
   * rather than in whatever default the old composer used.
   */
  it('makes the folder, writes the brief, and starts in it', async () => {
    const fetchMock = mockApi({
      '/interview': INTERVIEW,
      '/folders': { path: '/ws/alice/estate-crm', name: 'estate-crm' },
      '/projects/brief': { written: true },
    });
    vi.stubGlobal('fetch', fetchMock);

    const onStart = vi.fn();
    const user = userEvent.setup();
    render(<NewProject onStart={onStart} starting={false} onBack={vi.fn()} />);

    await user.type(
      screen.getByRole('textbox', { name: /what do you want to build/i }),
      'a CRM for an estate agency',
    );
    await user.click(screen.getByRole('button', { name: /next/i }));

    await user.click(await screen.findByRole('button', { name: 'Web app' }));
    await user.click(screen.getByRole('button', { name: /start building/i }));

    await waitFor(() => expect(onStart).toHaveBeenCalled());

    const started = onStart.mock.calls[0][0];
    expect(started.workingDir).toBe('/ws/alice/estate-crm');
    // A project is a session, so the session carries the project's name.
    // Without this the sidebar shows "palmtree" and the project is unfindable.
    expect(started.name).toBe('estate-crm');
    // The answer is in the prompt, as language rather than as a form dump.
    expect(started.prompt).toMatch(/What kind of system: Web app/);
    expect(started.prompt).toMatch(/a CRM for an estate agency/);

    // And the brief was written into the folder that was just created.
    const briefCall = fetchMock.mock.calls.find((call) =>
      String(call[0]).includes('/projects/brief'),
    );
    expect(briefCall).toBeTruthy();
    expect(JSON.parse(String(briefCall?.[1]?.body))).toMatchObject({
      path: '/ws/alice/estate-crm',
      answers: [{ label: 'What kind of system?', answer: 'Web app' }],
    });
  });

  /**
   * A brief that could not be written is not a reason to refuse to start.
   *
   * Failing the whole thing over a documentation file would be losing the
   * project for the note about it.
   */
  it('starts anyway when the brief cannot be written', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = input.toString();
        if (url.includes('/interview')) {
          return new Response(JSON.stringify({ name: 'x', questions: [] }), { status: 200 });
        }
        if (url.includes('/folders')) {
          return new Response(JSON.stringify({ path: '/ws/alice/x', name: 'x' }), { status: 200 });
        }
        if (url.includes('/projects/brief')) {
          return new Response(
            JSON.stringify({ error: { code: 'FILESYSTEM_ERROR', message: 'nope' } }),
            { status: 500 },
          );
        }
        return new Response(JSON.stringify({ items: [] }), { status: 200 });
      }),
    );

    const onStart = vi.fn();
    const user = userEvent.setup();
    render(<NewProject onStart={onStart} starting={false} onBack={vi.fn()} />);

    await user.type(screen.getByRole('textbox', { name: /what do you want to build/i }), 'a thing');
    await user.click(screen.getByRole('button', { name: /next/i }));
    await user.click(await screen.findByRole('button', { name: /start building/i }));

    await waitFor(() => expect(onStart).toHaveBeenCalled());
  });

  /**
   * Cloning is a way a new project begins, not a tab in a folder picker.
   *
   * It used to live three levels deep inside the composer, which is why it
   * felt complicated: you had to already be choosing a folder to discover that
   * you could make one from a repository.
   */
  it('clones into the new project when asked to', async () => {
    const fetchMock = mockApi({
      '/interview': { name: 'their-repo', questions: [] },
      '/clone': { path: '/ws/alice/their-repo', name: 'their-repo' },
      '/projects/brief': { written: false, reason: 'exists' },
    });
    vi.stubGlobal('fetch', fetchMock);

    const onStart = vi.fn();
    const user = userEvent.setup();
    render(<NewProject onStart={onStart} starting={false} onBack={vi.fn()} />);

    await user.type(
      screen.getByRole('textbox', { name: /what do you want to build/i }),
      'add billing to this',
    );
    await user.click(screen.getByRole('button', { name: /from a git repo/i }));
    await user.type(
      screen.getByRole('textbox', { name: /repository url/i }),
      'https://github.com/org/their-repo.git',
    );
    await user.click(screen.getByRole('button', { name: /next/i }));
    await user.click(await screen.findByRole('button', { name: /start building/i }));

    await waitFor(() => expect(onStart).toHaveBeenCalled());
    expect(fetchMock.mock.calls.some((call) => String(call[0]).includes('/clone'))).toBe(true);
    expect(onStart.mock.calls[0][0].workingDir).toBe('/ws/alice/their-repo');
  });

  /**
   * The skip is visible while the questions are still being written.
   *
   * Someone who knows exactly what they want must never be made to wait for
   * help they did not ask for.
   */
  it('lets you skip the questions while they are still loading', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = input.toString();
        if (url.includes('/interview')) {
          // Never resolves within the test: the wait is the condition.
          return new Promise<Response>(() => {});
        }
        if (url.includes('/folders')) {
          return new Response(JSON.stringify({ path: '/ws/alice/thing', name: 'thing' }), {
            status: 200,
          });
        }
        return new Response(JSON.stringify({ items: [] }), { status: 200 });
      }),
    );

    const onStart = vi.fn();
    const user = userEvent.setup();
    render(<NewProject onStart={onStart} starting={false} onBack={vi.fn()} />);

    await user.type(screen.getByRole('textbox', { name: /what do you want to build/i }), 'a thing');
    await user.click(screen.getByRole('button', { name: /next/i }));

    await user.type(await screen.findByLabelText(/project name/i), 'thing');
    await user.click(screen.getByRole('button', { name: /skip the questions/i }));

    await waitFor(() => expect(onStart).toHaveBeenCalled());
  });
});

describe('ContinueProject', () => {
  /**
   * The continue path asks nothing.
   *
   * A folder with code in it has already answered what kind of system it is
   * and how it deploys, by being that system. Asking again would be a form
   * that reads its answers off the screen behind it.
   */
  it('goes straight to a prompt with no interview', async () => {
    vi.stubGlobal(
      'fetch',
      mockApi({
        '/projects': {
          items: [
            { id: 'p1', serverId: 'local', name: 'api', path: '/ws/alice/api', favorite: false },
          ],
        },
      }),
    );

    const user = userEvent.setup();
    render(
      <ContinueProject
        onStart={vi.fn()}
        onOpenSession={vi.fn()}
        onBack={vi.fn()}
        starting={false}
      />,
    );

    await user.click(await screen.findByRole('button', { name: /api/ }));

    expect(await screen.findByRole('textbox', { name: /what should the agent do/i })).toBeTruthy();
    expect(screen.queryByText(/worth deciding now/i)).toBeNull();
  });

  /**
   * Resume lists this project's sessions and nothing else.
   *
   * This is the whole reason Continue is its own door. The sidebar's list is
   * global, recency-sorted and capped at a page, so finding last month's
   * session in one repository meant widening a filter and scrolling past
   * everything else on the machine.
   */
  it('scopes resume to the project you picked', async () => {
    const fetchMock = mockApi({
      '/projects': {
        items: [
          { id: 'p1', serverId: 'local', name: 'api', path: '/ws/alice/api', favorite: false },
        ],
      },
      '/sessions': {
        items: [
          {
            sessionId: 'session_ant_1',
            serverId: 'local',
            state: 'IDLE',
            rawStatus: 'idle',
            transcriptBytes: 10,
            archived: false,
            watched: false,
            freshness: 'LIVE',
            displayName: 'Last week',
          },
        ],
      },
    });
    vi.stubGlobal('fetch', fetchMock);

    const onOpenSession = vi.fn();
    const user = userEvent.setup();
    render(
      <ContinueProject
        onStart={vi.fn()}
        onOpenSession={onOpenSession}
        onBack={vi.fn()}
        starting={false}
      />,
    );

    await user.click(await screen.findByRole('button', { name: /api/ }));
    await user.click(screen.getByRole('button', { name: /resume a session/i }));

    await user.click(await screen.findByRole('button', { name: /last week/i }));
    expect(onOpenSession).toHaveBeenCalledWith('session_ant_1');

    // The request was scoped, not global.
    const listed = fetchMock.mock.calls
      .map((call) => String(call[0]))
      .find((url) => url.includes('/sessions?'));
    expect(listed).toMatch(/project=api/);
  });

  it('starts a new session in the project directory', async () => {
    vi.stubGlobal(
      'fetch',
      mockApi({
        '/projects': {
          items: [
            { id: 'p1', serverId: 'local', name: 'api', path: '/ws/alice/api', favorite: false },
          ],
        },
      }),
    );

    const onStart = vi.fn();
    const user = userEvent.setup();
    render(
      <ContinueProject
        onStart={onStart}
        onOpenSession={vi.fn()}
        onBack={vi.fn()}
        starting={false}
      />,
    );

    await user.click(await screen.findByRole('button', { name: /api/ }));
    await user.type(
      screen.getByRole('textbox', { name: /what should the agent do/i }),
      'fix the failing test',
    );
    await user.click(screen.getByRole('button', { name: /start this session/i }));

    expect(onStart).toHaveBeenCalledWith(
      expect.objectContaining({
        workingDir: '/ws/alice/api',
        prompt: 'fix the failing test',
        // Named for the project, the same as the new-project door: a session
        // started in a known project should not read as an animal name.
        name: 'api',
      }),
    );
  });

  /**
   * The projects table records every directory an agent ever ran in.
   *
   * That includes the Manager's own scratch directories, which on a real
   * machine outnumbered the actual projects six to one and pushed them off the
   * screen entirely.
   */
  it('hides the scratch directories nobody chose', async () => {
    vi.stubGlobal(
      'fetch',
      mockApi({
        '/projects': {
          items: [
            { id: 'p1', serverId: 'local', name: 'api', path: '/ws/alice/api', favorite: false },
            {
              id: 'p2',
              serverId: 'local',
              name: 'jcm-ev-ZGnfKr',
              path: '/Users/alice/.jcode/scratch/jcm-ev-ZGnfKr',
              favorite: false,
            },
          ],
        },
      }),
    );

    render(
      <ContinueProject
        onStart={vi.fn()}
        onOpenSession={vi.fn()}
        onBack={vi.fn()}
        starting={false}
      />,
    );

    expect(await screen.findByRole('button', { name: /api/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /jcm-ev/ })).toBeNull();
  });
});

describe('composePrompt', () => {
  /**
   * The answers become language, not a form dump.
   *
   * The agent reads this as its instruction: "kind: Web app" is data, "What
   * kind of system: Web app" is a sentence it can act on.
   */
  it('folds the answers into the brief', () => {
    const prompt = composePrompt('Build a CRM', [
      { label: 'Expected scale?', answer: 'Under 10 users' },
    ]);

    expect(prompt).toMatch(/^Build a CRM/);
    expect(prompt).toMatch(/Expected scale: Under 10 users/);
    // The question mark belongs to the question, not to the statement.
    expect(prompt).not.toMatch(/Expected scale\?: /);
  });

  /**
   * Plan before code.
   *
   * Without this the agent treats four answers as a complete specification and
   * starts scaffolding, when what a new project needs first is a plan its
   * author can disagree with.
   */
  it('asks for a plan before the building starts', () => {
    expect(composePrompt('Build a CRM', [])).toMatch(/laying out what you plan to build/i);
  });
});
