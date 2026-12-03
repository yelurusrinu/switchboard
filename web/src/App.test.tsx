/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

/**
 * The app shell, rendered for real. These cover the paths a user hits before any
 * agent work happens: first launch, sign-in, the dashboard, and the counters that
 * answer "which agents need me".
 *
 * WebSocket is stubbed because jsdom has none. That is honest about the limit:
 * these tests prove the shell mounts and renders, not that live wiring works.
 */

class FakeWebSocket {
  static instances: FakeWebSocket[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  sent: string[] = [];

  constructor(readonly url: string) {
    FakeWebSocket.instances.push(this);
  }

  send(data: string) {
    this.sent.push(data);
  }

  close() {
    this.onclose?.();
  }

  /** Simulate the server's handshake frame. */
  ready(capabilities: string[] = ['sessions', 'streaming']) {
    this.onopen?.();
    this.onmessage?.({
      data: JSON.stringify({ type: 'ready', user: 'test', role: 'admin', capabilities }),
    });
  }
}

const sessions = [
  {
    sessionId: 'session_alpha_1',
    serverId: 'local',
    workingDir: '/work/alpha',
    project: 'alpha',
    state: 'RUNNING',
    rawStatus: 'running',
    transcriptBytes: 2048,
    archived: false,
    watched: true,
    model: 'claude-sonnet-5',
    currentActivity: 'bash',
    attention: [],
    freshness: 'LIVE',
  },
  {
    sessionId: 'session_beta_2',
    serverId: 'local',
    title: 'Needs review',
    workingDir: '/work/beta',
    project: 'beta',
    state: 'ERROR',
    rawStatus: 'error',
    transcriptBytes: 512,
    archived: false,
    watched: true,
    attention: ['error'],
    freshness: 'LIVE',
  },
  {
    sessionId: 'session_gamma_3',
    serverId: 'local',
    workingDir: '/work/gamma',
    project: 'gamma',
    state: 'UNKNOWN',
    // An upstream status the Manager does not map must still be visible.
    rawStatus: 'some_new_jcode_status',
    transcriptBytes: 128,
    archived: false,
    watched: false,
    freshness: 'LIVE',
  },
];

function mockFetch(overrides: Record<string, unknown> = {}) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = String(url).replace('/api/v1', '');
    const key = `${init?.method ?? 'GET'} ${path.split('?')[0]}`;
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

    if (key in overrides) return json(overrides[key]);

    if (path.startsWith('/bootstrap')) {
      return json({ initialized: false, signupOpen: true, version: 'test' });
    }
    if (path === '/auth/register' || path === '/auth/login') {
      return json(
        { user: { id: 'u1', name: 'admin', email: 'admin@example.com', role: 'admin' }, token: 'fresh-token' },
        path === '/auth/register' ? 201 : 200,
      );
    }
    if (path === '/me') return json({ id: 'u1', name: 'admin', role: 'admin' });
    const openMatch = path.match(/^\/sessions\/([^/]+)\/open$/);
    if (openMatch) {
      const session = sessions.find((item) => item.sessionId === openMatch[1]);
      return json({
        ...session,
        provider: 'Claude',
        connectionState: 'CONNECTED',
        usage: { input: 0, output: 0, cacheReadInput: 0 },
        lastSeenAt: new Date().toISOString(),
      });
    }
    if (path.match(/^\/sessions\/[^/]+\/history$/)) {
      return json({ sessionId: path.split('/')[2], messages: [], freshness: 'LIVE' });
    }
    if (path.startsWith('/sessions')) {
      return json({ items: sessions, nextCursor: null, hasMore: false, total: sessions.length });
    }
    if (path === '/servers') {
      return json({
        items: [
          {
            id: 'local',
            server: 'jcode-harness-api-bridge/0.1.0',
            socketPath: '/tmp/jcode-api.sock',
            protocolVersion: 1,
            capabilities: ['sessions'],
            connectionState: 'CONNECTED',
            bridgeOwned: true,
            sessionCount: sessions.length,
          },
        ],
      });
    }
    if (path === '/groups') return json({ items: [] });
    if (path === '/projects') return json({ items: [] });
    return json({});
  });
}

function renderApp() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <App />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  window.localStorage.clear();
  FakeWebSocket.instances = [];
  vi.stubGlobal('WebSocket', FakeWebSocket as unknown as typeof WebSocket);
});

describe('the dock: Inbox before Sessions', () => {
  it('lists Voice first, then Inbox, Agents (the sessions) and Tasks, so Voice is the first shortcut', async () => {
    window.localStorage.setItem('jcode-manager.area', 'sessions');
    window.localStorage.setItem('jcode-manager.token', 'test-token');
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'GET /inbox/state': { available: true, durable: true, sources: [] },
        'GET /inbox/counts': { available: true, views: { waiting: { total: 0, unread: 0, conns: {} } } },
      }),
    );
    renderApp();
    const dock = await screen.findByTestId('area-dock');
    await waitFor(() => expect(within(dock).getAllByRole('button').length).toBeGreaterThanOrEqual(4));
    const names = within(dock).getAllByRole('button').map((b) => (b.getAttribute('aria-label') ?? '').split(/[ ,]/)[0]);
    expect(names.slice(0, 4)).toEqual(['Voice', 'Inbox', 'Agents', 'Tasks']);
  });
});

describe('the dock names its areas in the simple layout', () => {
  const start = async (simple: boolean) => {
    window.localStorage.setItem('jcode-manager.area', 'sessions');
    window.localStorage.setItem('jcode-manager.token', 'test-token');
    window.localStorage.setItem('dispatch.inbox-simple', simple ? 'on' : 'off');
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'GET /inbox/state': { available: true, durable: true, sources: [] },
        'GET /inbox/counts': { available: true, views: { waiting: { total: 0, unread: 0, conns: {} } } },
      }),
    );
    renderApp();
    const dock = await screen.findByTestId('area-dock');
    await waitFor(() => expect(within(dock).getAllByRole('button').length).toBeGreaterThanOrEqual(3));
    return dock;
  };

  it('puts Voice, Inbox, Agents, Tasks and Toolkit under their icons', async () => {
    const dock = await start(true);
    expect(within(dock).getAllByTestId('dock-word').map((w) => w.textContent).slice(0, 5)).toEqual(['Voice', 'Inbox', 'Agents', 'Tasks', 'Toolkit']);
  });

  // The selected tab's rectangle hugs its icon and word (56px), not the whole quarter of the bar it used to fill.
  it('keeps each tab, and so the selected rectangle, narrow', async () => {
    const dock = await start(true);
    const nav = dock.querySelector('nav') as HTMLElement;
    expect(nav.className).toContain('[&_button]:!w-14');
    expect(nav.className).not.toContain('[&_button]:!w-full');
  });

  // The selected tab has air above the icon and below the word: 52px tall, not the library's 40px that hugged them.
  it('keeps the dock short, with a small gap around the selected tab', async () => {
    const dock = await start(true);
    const nav = dock.querySelector('nav') as HTMLElement;
    expect(nav.className).toContain('[&_button]:!h-[46px]');
    expect(nav.className).toContain('[&>div]:!h-[46px]');
    expect(nav.className).toContain('!pt-1');
    expect(nav.className).toContain('!pb-1.5');
  });

  it('Show everything keeps icons only, as before', async () => {
    const dock = await start(false);
    expect(within(dock).queryAllByTestId('dock-word')).toHaveLength(0);
  });
});

describe('the running count in the dock', () => {
  /**
   * The count of agents working sits at the bottom right of the Agents slot, in both layouts. The needs-you count is the
   * badge at the top right, so the two never share a corner or sit on the word under the icon.
   */
  const dockChip = async (simple: boolean) => {
    window.localStorage.setItem('jcode-manager.area', 'sessions');
    window.localStorage.setItem('jcode-manager.token', 'test-token');
    window.localStorage.setItem('dispatch.inbox-simple', simple ? 'on' : 'off');
    vi.stubGlobal('fetch', mockFetch({ 'GET /inbox/state': { available: true, durable: true, sources: [] }, 'GET /inbox/counts': { available: true, views: { waiting: { total: 0, unread: 0, conns: {} } } } }));
    renderApp();
    const dock = await screen.findByTestId('area-dock');
    return within(dock).findByTestId('dock-running');
  };

  it('is at the bottom right, with the words under the icons', async () => {
    const chip = await dockChip(true);
    expect(chip.textContent).toBe('1');
    expect(chip.className).toContain('-bottom-1');
    expect(chip.className).toContain('-right-1');
    expect(chip.className).not.toContain('left-');
    expect(chip.className).not.toContain('-top-');
  });

  it('is in the same corner when the dock shows icons only', async () => {
    const chip = await dockChip(false);
    expect(chip.className).toContain('-bottom-1');
    expect(chip.className).toContain('-right-1');
    expect(chip.className).not.toContain('left-');
  });
});

describe('first launch', () => {
  /**
   * Sign-in is one button now.
   *
   * The email and password form this replaced, along with its "create
   * account" tab, is gone: the Manager keeps no credentials of its own, so
   * there is nothing to type here and nobody can enrol themselves.
   */
  it('offers Google and nothing to type', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'GET /bootstrap': { initialized: true, sso: true, version: 'test' } }),
    );

    renderApp();

    expect(await screen.findByRole('link', { name: /continue with google/i })).toBeTruthy();
    // The whole of the old screen, asserted as absent rather than assumed:
    // these are what a reviewer would look for to check the form really went.
    expect(screen.queryByLabelText('Password')).toBeNull();
    expect(screen.queryByLabelText('Email')).toBeNull();
    expect(screen.queryByRole('button', { name: /create account/i })).toBeNull();
  });

  /**
   * A link, not a button with an onClick.
   *
   * The provider serves its own HTML page on its own origin and sets its own
   * cookies, so this has to be a real navigation: a fetch cannot do either.
   * As an anchor it also middle-clicks, right-clicks and shows its target in
   * the status bar, and it still works if JavaScript fails to load.
   */
  it('sends the browser to the server, not through fetch', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'GET /bootstrap': { initialized: true, sso: true, version: 'test' } }),
    );

    renderApp();

    const link = await screen.findByRole('link', { name: /continue with google/i });
    const href = link.getAttribute('href') ?? '';
    expect(href.startsWith('/api/v1/auth/sso/start')).toBe(true);
    // Where to come back to survives the round trip, so a deep link still
    // lands where it was going.
    expect(href).toContain('returnTo=');
  });

  /**
   * Say who may sign in before the attempt, not after.
   *
   * Someone with a personal Google account would otherwise complete the whole
   * round trip, be refused, and have no way to tell whether they used the
   * wrong account or the tool is broken.
   */
  it('says which account to use', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'GET /bootstrap': { initialized: true, sso: true, version: 'test' } }),
    );

    renderApp();

    expect(await screen.findByText(/use your equal account/i)).toBeTruthy();
  });

  /**
   * The token comes back in the URL fragment, and must not stay there.
   *
   * A fragment is never sent to a server and never logged, which is why the
   * callback uses one. It is still in the address bar and in history until it
   * is cleared, and it is a live API credential, so a bookmarked or shared URL
   * would hand over a session.
   */
  it('takes the returned token out of the address bar', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'GET /bootstrap': { initialized: true, sso: true, version: 'test' } }),
    );
    window.history.replaceState(null, '', '/#sso_token=fresh-token');

    renderApp();

    await waitFor(() => {
      expect(window.localStorage.getItem('jcode-manager.token')).toBe('fresh-token');
    });
    expect(window.location.hash).toBe('');
  });

  /**
   * A refused sign-in says why, and leaves nothing behind.
   *
   * The reason comes back on the URL because the refusal happens during a
   * redirect, with no page of ours running to receive it.
   */
  it('reports a refused sign-in without keeping anything behind', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'GET /bootstrap': { initialized: true, sso: true, version: 'test' } }),
    );
    window.history.replaceState(
      null,
      '',
      '/?sso_error=That+account+is+not+authorized+to+use+this+Manager.',
    );

    renderApp();

    expect(await screen.findByText(/not authorized to use this manager/i)).toBeTruthy();
    expect(window.localStorage.getItem('jcode-manager.token')).toBeNull();
    // And the message is cleared, so a reload does not show a stale refusal.
    expect(window.location.search).toBe('');
  });

  /**
   * No provider configured: say so rather than offering a dead button.
   *
   * This is a local dev server or a misconfigured deployment. A button that
   * redirects into an empty domain is a worse failure than a sentence.
   */
  it('explains a Manager with no sign-in provider', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ 'GET /bootstrap': { initialized: true, sso: false, version: 'test' } }),
    );

    renderApp();

    expect(await screen.findByText(/no sign-in provider configured/i)).toBeTruthy();
    expect(screen.queryByRole('link', { name: /continue with google/i })).toBeNull();
  });

  /**
   * The desktop app asks for no password at all.
   *
   * It starts the server itself, on loopback, for the person at the machine, so
   * the server reports local trust and the sign-in screen is skipped entirely
   * rather than filled in automatically.
   */
  it('skips sign-in when the Manager wants no password', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'GET /bootstrap': { initialized: true, sso: false, version: 'test', localTrust: true },
      }),
    );

    /**
     * Watched across every commit, not just sampled at the end.
     *
     * Reaching the app is not enough on its own: the gate signals "ready" from
     * an effect, which runs after the commit that caused it, so a gate that
     * rendered the form while trusting the machine would still arrive here with
     * a clean final DOM and a sign-in screen flashed on the way. That flash is
     * the thing being removed, so it has to be observed while it would happen.
     */
    let sawSignIn = false;
    const observer = new MutationObserver(() => {
      // Any sign-in UI, not just the password field. SignIn asks the server the
      // same question again before it can draw a form, so a wrongly-gated
      // desktop launch flashes its spinner and is unmounted by the ready
      // effect before the field ever exists. Watching only for the input would
      // let exactly the regression this guards against pass, so the waiting
      // state counts as a sighting too.
      if (document.body.textContent?.includes('Checking the Manager')) sawSignIn = true;
      if (document.querySelector('input[type="password"], .signin-backdrop')) sawSignIn = true;
    });
    observer.observe(document.body, { childList: true, subtree: true });

    renderApp();

    // Straight to the app: something only the signed-in shell renders.
    expect(await screen.findByRole('button', { name: /new session/i })).toBeTruthy();
    observer.disconnect();
    expect(sawSignIn).toBe(false);
    expect(screen.queryByLabelText('Password')).toBeNull();
    // And no token was invented to get there. The server trusts the machine;
    // the client does not need a credential to hold.
    expect(window.localStorage.getItem('jcode-manager.token')).toBeNull();
  });

  it('explains a backend that is not reachable, with a retry', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new Error('connection refused'); }));

    renderApp();

    // A dead backend must be an explained state, not a blank page.
    expect(await screen.findByText(/backend is not reachable/i)).toBeTruthy();
    expect(screen.getByRole('button', { name: /retry/i })).toBeTruthy();
  });

});

describe('dashboard', () => {
  beforeEach(() => {
    window.localStorage.setItem('jcode-manager.token', 'test-token');
  });

  /**
   * There is no ownership filter to send any more.
   *
   * This drove a "Show only mine" menu item and asserted the request carried
   * `owner=me`. Both are gone: sessions are private to whoever created them,
   * enforced on the list *and* on every route that takes a session id, so the
   * server decides what this account may see and the client does not ask.
   *
   * Asserting the absence rather than deleting the test, because a filter
   * reappearing in the query would mean the client had gone back to choosing
   * what it sees — which is exactly the arrangement that made the old version
   * a presentation choice rather than a boundary.
   */
  it('does not ask the server to filter by owner', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);

    renderApp();
    await screen.findByText('By project');

    const urls = fetchMock.mock.calls.map(([url]) => String(url));
    expect(urls.some((url) => url.includes('owner='))).toBe(false);
  });

  it('groups sessions by project folder by default', async () => {
    vi.stubGlobal('fetch', mockFetch());

    renderApp();

    // With no hand-made groups, the tree buckets everything by working directory,
    // which is the arrangement a developer already thinks in.
    await screen.findByText('By project');
    for (const project of ['alpha', 'beta', 'gamma']) {
      // Match the bucket itself, not a row's "Actions for …" menu, which also
      // carries the project name in its accessible label.
      expect(document.querySelector(`[data-project-bucket="${project}"]`)).toBeTruthy();
    }
  });

  it('reveals a project bucket\'s sessions when it is expanded', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');

    // Every bucket starts closed, so the sidebar arrives as an index of
    // projects rather than one project's sessions filling it. Scoped to the
    // sidebar: the overview in the main pane lists sessions too, and an
    // unscoped query silently asserts about both.
    const sidebar = screen.getByRole('complementary', { name: 'Sessions' });
    expect(within(sidebar).queryAllByRole('listitem')).toHaveLength(0);

    const gamma = document.querySelector('[data-project-bucket="gamma"]') as HTMLElement;
    expect(gamma.getAttribute('aria-expanded')).toBe('false');

    await user.click(gamma);
    await waitFor(() => expect(gamma.getAttribute('aria-expanded')).toBe('true'));

    // Expanding shows that bucket's sessions, which is the whole point of it.
    const rows = await within(sidebar).findAllByRole('listitem');
    expect(rows.length).toBeGreaterThan(0);
  });

  it('answers "which agents need me" and how many are working', async () => {
    vi.stubGlobal('fetch', mockFetch());

    renderApp();

    // The running count moved from the titlebar, to a summary sentence, and
    // now to the list header beside the pager. The requirement is unchanged and
    // deliberately not about placement: how many agents are working must be
    // legible without opening anything.
    //
    // Read from the label rather than the digits, because the row renders "1",
    // "·" and "45 / 64" as separate nodes for layout, and three bare numbers
    // are not something a screen reader can make sense of either.
    expect(
      await screen.findByLabelText(/^1 running, \d+ of \d+ sessions$/),
    ).toBeTruthy();
    // The requirement is unchanged: attention must be surfaced in the header and
    // reachable in one click. The presentation moved from a sentence to a count
    // on the bell, because a sentence does not scale past a couple of agents and
    // never said which ones wanted you.
    const bell = await screen.findByRole('button', { name: /needs your attention/i });
    expect(bell).toBeTruthy();
    expect(bell.textContent).toContain('1');
  });

  it('opens a panel naming the agents that want you, and why', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await user.click(await screen.findByRole('button', { name: /needs your attention/i }));

    const panel = await screen.findByRole('dialog', { name: /notifications/i });
    // The list is the notification, not a pointer to where one might be found.
    expect(panel.textContent).toContain('Needs review');
    expect(panel.textContent).toMatch(/hit an error/i);
  });

  it('keeps the desktop-notification setting inside that panel', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await user.click(await screen.findByRole('button', { name: /needs your attention/i }));

    // It used to be a second bell-ish icon in the header: two controls for one
    // idea. Being told things and how you are told belong together.
    const panel = await screen.findByRole('dialog', { name: /notifications/i });
    expect(panel.textContent).toMatch(/desktop notifications/i);
    expect(screen.queryByRole('button', { name: /^notify me$/i })).toBeNull();
  });

  it('closes the panel on Escape', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await user.click(await screen.findByRole('button', { name: /needs your attention/i }));
    await screen.findByRole('dialog', { name: /notifications/i });

    // A popover that can only be closed by clicking its trigger again is one
    // people leave open by accident.
    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: /notifications/i })).toBeNull();
    });
  });

  it('shows an unmapped upstream status verbatim rather than hiding it', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');
    await user.click(document.querySelector('[data-project-bucket="gamma"]') as HTMLElement);

    // Flattening this to "Unknown" would hide a jcode change from the user.
    expect(await screen.findByText('some_new_jcode_status')).toBeTruthy();
  });

  it('subscribes over the socket once it is ready', async () => {
    vi.stubGlobal('fetch', mockFetch());

    renderApp();
    await screen.findByText('By project');

    await waitFor(() => expect(FakeWebSocket.instances.length).toBeGreaterThan(0));
    const socket = FakeWebSocket.instances[0];
    // The token travels in the query string because a browser cannot set headers
    // on a WebSocket upgrade.
    expect(socket.url).toContain('token=test-token');

    act(() => socket.ready());
    await waitFor(() => {
      expect(socket.sent.some((frame) => frame.includes('subscribe_all'))).toBe(true);
    });
  });

  it('reads the Inbox lists again when the server says a tool changed the Inbox', async () => {
    // A draft the pet saved is made by a tool on the server; without this the Inbox showed it only at its next
    // scheduled refresh. Counted on the shared query client: the inbox lists were invalidated by the frame.
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const invalidated: unknown[][] = [];
    const real = client.invalidateQueries.bind(client);
    client.invalidateQueries = ((f?: { queryKey?: unknown[] }) => (f?.queryKey && invalidated.push(f.queryKey), real(f as never))) as typeof client.invalidateQueries;
    render(<QueryClientProvider client={client}><App /></QueryClientProvider>);
    await screen.findByText('By project');
    await waitFor(() => expect(FakeWebSocket.instances.length).toBeGreaterThan(0));
    const socket = FakeWebSocket.instances[0];
    act(() => socket.ready());
    const before = invalidated.length;
    act(() => socket.onmessage?.({ data: JSON.stringify({ type: 'events', events: [{ type: 'session.updated', sessionId: 's' }] }) }));
    expect(invalidated.slice(before).some((k) => k[0] === 'inbox-drafts')).toBe(false);
    act(() => socket.onmessage?.({ data: JSON.stringify({ type: 'events', events: [{ type: 'inbox.changed', sessionId: '' }] }) }));
    expect(invalidated.slice(before).map((k) => k[0])).toEqual(expect.arrayContaining(['inbox', 'inbox-drafts', 'inbox-full']));
  });

  it('opens a session when one is selected', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');
    // Buckets start closed, so one has to be opened before a session is
    // reachable. That is the real path a user takes.
    const bucket = document.querySelector('[data-project-bucket]') as HTMLElement;
    await user.click(bucket);
    const rows = await screen.findAllByRole('listitem');
    await user.click(rows[0]);

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => String(url).includes('/sessions/session_alpha_1/open')),
      ).toBe(true);
    });
  });

  it('focuses the composer after a session row is clicked', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');
    await user.click(document.querySelector('[data-project-bucket]') as HTMLElement);
    const rows = await screen.findAllByRole('listitem');

    await user.click(rows[0]);

    const composer = await screen.findByLabelText('Message the agent');
    await waitFor(() => expect(document.activeElement).toBe(composer));
  });

  it('New session opens no popup: it goes to the first page, with the box ready and refusing an empty task', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');

    await user.click(screen.getAllByRole('button', { name: /new session/i })[0]);

    // No dialog. The message box on the first page is the new session.
    expect(screen.queryByRole('dialog')).toBeNull();
    const box = await screen.findByRole('textbox', { name: /what should the agent do/i });
    await waitFor(() => expect(document.activeElement).toBe(box));
    // Nothing to do, nothing to send; a task enables it. (A session with no prompt does nothing when it opens.)
    expect(screen.getByRole('button', { name: /start this session/i })).toHaveProperty('disabled', true);
    await user.type(box, 'do the thing');
    expect(screen.getByRole('button', { name: /start this session/i })).toHaveProperty('disabled', false);
  });

  /**
   * A half-written first prompt survives leaving the page: it is the longest prompt of a session, and it is draft-backed.
   */
  it('keeps a half-written first prompt when you leave the first page and come back', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');
    await user.click(screen.getAllByRole('button', { name: /new session/i })[0]);
    const box = await screen.findByRole('textbox', { name: /what should the agent do/i });
    await user.type(box, 'refactor the billing module');
    expect(box).toHaveProperty('value', 'refactor the billing module');
    cleanup();

    // A fresh mount (a reload, or coming back) finds the text.
    renderApp();
    await screen.findByText('By project');
    expect(await screen.findByRole('textbox', { name: /what should the agent do/i })).toHaveProperty(
      'value',
      'refactor the billing module',
    );
  });

  it('signs out and forgets the token', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');

    // Behind the avatar now: it used to sit in the header at the same weight as
    // New session, so "make something" and "throw me out" were adjacent.
    await user.click(await screen.findByRole('button', { name: /account/i }));
    await user.click(await screen.findByRole('menuitem', { name: /sign out/i }));

    await waitFor(() => {
      expect(window.localStorage.getItem('jcode-manager.token')).toBeNull();
    });
  });

  it('reports a failure to list sessions with a retry', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        const path = String(url);
        if (path.includes('/sessions')) {
          return new Response(
            JSON.stringify({
              error: {
                code: 'SERVER_NOT_FOUND',
                message: 'The jcode server is not currently reachable.',
                requestId: 'r',
              },
            }),
            { status: 503 },
          );
        }
        return new Response(JSON.stringify({ items: [] }), { status: 200 });
      }),
    );

    renderApp();

    expect(await screen.findByText(/could not load sessions/i)).toBeTruthy();
    expect(await screen.findByText(/not currently reachable/i)).toBeTruthy();
  });
});

/**
 * Command palette and notifications.
 *
 * These are the two things that let a user stop watching the sidebar: a way to
 * reach any session by name, and a way to be told when one wants them.
 */
describe('command palette', () => {
  beforeEach(() => {
    window.localStorage.setItem('jcode-manager.token', 'test-token');
  });

  it('opens from the header button and lists sessions by name', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, signupOpen: true, version: 'test' } }));
    const user = userEvent.setup();

    renderApp();
    await user.click(await screen.findByRole('button', { name: /search sessions, agents and files/i }));

    const palette = await screen.findByPlaceholderText(/jump to a session/i);
    expect(palette).toBeTruthy();

    // Scoped to the palette. The overview in the main pane lists sessions by
    // the same names, so an unscoped query passes even when the palette is
    // empty, which is the opposite of what this test is for.
    const list = palette.closest('div[class]')?.parentElement as HTMLElement;
    expect(within(list).getByText('Needs review')).toBeTruthy();
  });

  it('opens on ⌘K and selecting a session opens it in the detail pane', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, signupOpen: true, version: 'test' } }));
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');

    await user.keyboard('{Meta>}k{/Meta}');
    const input = await screen.findByPlaceholderText(/jump to a session/i);
    // Typing narrows the palette to one hit, so the click below cannot land on
    // the overview's copy of the same name.
    await user.type(input, 'Needs');

    const list = input.closest('div[class]')?.parentElement as HTMLElement;
    await user.click(await within(list).findByText('Needs review'));

    // Selection is routed, which is the observable contract the URL relies on.
    await waitFor(() => {
      expect(window.location.pathname).toContain('session_beta_2');
    });
  });

  it('offers actions as well as sessions', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, signupOpen: true, version: 'test' } }));
    const user = userEvent.setup();

    renderApp();
    await screen.findByText('By project');
    await user.keyboard('{Meta>}k{/Meta}');

    const input = await screen.findByPlaceholderText(/jump to a session/i);
    await user.type(input, 'new session');
    // The header button and the palette row share a label, so the assertion is
    // scoped to the palette's own list.
    await waitFor(() => {
      expect(document.querySelector('[data-cmd-flat="0"]')?.textContent).toMatch(/new session/i);
    });
  });
});

describe('notifications toggle', () => {
  beforeEach(() => {
    window.localStorage.setItem('jcode-manager.token', 'test-token');
  });

  /**
   * The toggle lives inside the notifications panel now, so reaching it means
   * opening the bell first. That is the point of the change: the setting for how
   * you are told sits with the thing that tells you, rather than being a second
   * icon in the header doing something adjacent.
   */
  const openToggle = async (user: ReturnType<typeof userEvent.setup>) => {
    await user.click(await screen.findByRole('button', { name: /needs your attention/i }));
    return screen.findByRole('button', { name: /desktop notifications/i });
  };

  afterEach(() => {
    delete (window as unknown as { Notification?: unknown }).Notification;
  });

  it('turns on after the browser grants permission', async () => {
    (window as unknown as { Notification: unknown }).Notification = {
      permission: 'default',
      requestPermission: async () => 'granted',
    };
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, signupOpen: true, version: 'test' } }));
    const user = userEvent.setup();

    renderApp();
    await user.click(await openToggle(user));

    expect(await screen.findByRole('button', { name: /notifications on/i })).toBeTruthy();
    expect(window.localStorage.getItem('jcode-manager.notifications')).toBe('on');
  });

  it('says so when the browser blocks them, instead of a toggle that does nothing', async () => {
    (window as unknown as { Notification: unknown }).Notification = {
      permission: 'denied',
      requestPermission: async () => 'denied',
    };
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, signupOpen: true, version: 'test' } }));
    const user = userEvent.setup();

    renderApp();
    await user.click(await openToggle(user));

    expect(await screen.findByText(/blocked notifications/i)).toBeTruthy();
  });

  it('explains a browser with no notification support at all', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, signupOpen: true, version: 'test' } }));
    const user = userEvent.setup();

    renderApp();
    await user.click(await openToggle(user));

    expect(await screen.findByText(/does not support notifications/i)).toBeTruthy();
  });
});

/**
 * Starting a session, or picking up an existing one.
 *
 * "New session" used to be the only way in, so resuming meant widening the
 * sidebar's recency filter and scrolling a capped list. The two are offered as
 * siblings because that is what they are: two ways to arrive at a session.
 */
describe('new or resume', () => {
  beforeEach(() => {
    window.localStorage.setItem('jcode-manager.token', 'test-token');
  });

  it('starts a new session from the message box, with Resume and Import beside it', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, version: 'test' } }));
    const user = userEvent.setup();

    renderApp();
    await user.click(await screen.findByRole('button', { name: /new session/i }));

    expect(screen.queryByRole('dialog')).toBeNull();
    expect(await screen.findByRole('textbox', { name: /what should the agent do/i })).toBeTruthy();
    // Resuming and importing still exist, one tap under the box.
    expect(screen.getByRole('button', { name: /resume a session/i })).toBeTruthy();
    expect(screen.getByRole('button', { name: /import one/i })).toBeTruthy();
  });

  it('Resume opens the session picker, with no create button', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, version: 'test' } }));
    const user = userEvent.setup();

    renderApp();
    await user.click(await screen.findByRole('button', { name: /new session/i }));
    await user.click(await screen.findByRole('button', { name: /resume a session/i }));

    expect(await screen.findByLabelText('Search sessions to resume')).toBeTruthy();
    // Picking from the list is the action; a confirm button would be ceremony.
    expect(screen.queryByRole('button', { name: /create session/i })).toBeNull();
    expect(screen.queryByLabelText(/working directory/i)).toBeNull();
  });
});

/**
 * Tabs in Sessions (ROADMAP T1): opening fills one preview slot that the next
 * open replaces; pinning keeps a tab; ⌘W closes; pinned tabs survive a reload.
 */
describe('session tabs', () => {
  beforeEach(() => {
    window.localStorage.setItem('jcode-manager.token', 'test-token');
    window.history.replaceState(null, '', '/');
  });

  it('previews, pins, closes with ⌘W, and restores pinned tabs', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, signupOpen: true, version: 'test' } }));
    const user = userEvent.setup();
    const first = renderApp();
    const strip = await screen.findByTestId('tab-strip');
    expect(within(strip).getByTestId('tab-home').getAttribute('aria-selected')).toBe('true');

    // Opening a session puts it in the preview slot.
    act(() => {
      window.history.pushState(null, '', '/s/session_beta_2');
      window.dispatchEvent(new PopStateEvent('popstate', { state: { navIndex: 1 } }));
    });
    const preview = await within(strip).findByTestId('tab-preview');
    expect(preview.textContent).toContain('Needs review');

    // Pin it, then open another: the pinned one stays, the new one previews.
    await user.click(within(strip).getByRole('button', { name: 'Pin Needs review' }));
    await waitFor(() => expect(within(strip).getAllByTestId('tab-pinned')).toHaveLength(1));
    act(() => {
      window.history.pushState(null, '', '/s/session_alpha_1');
      window.dispatchEvent(new PopStateEvent('popstate', { state: { navIndex: 2 } }));
    });
    await waitFor(() => expect(within(strip).getByTestId('tab-preview').getAttribute('data-session-tab')).toBe('session_alpha_1'));

    // ⌘W closes the active (preview) tab and lands on its neighbour.
    await user.keyboard('{Meta>}w{/Meta}');
    await waitFor(() => expect(within(strip).queryByTestId('tab-preview')).toBeNull());
    await waitFor(() => expect(window.location.pathname).toContain('session_beta_2'));

    // The pinned tab is remembered across a relaunch.
    first.unmount();
    window.history.replaceState(null, '', '/');
    renderApp();
    const again = await screen.findByTestId('tab-strip');
    expect((await within(again).findAllByTestId('tab-pinned'))[0].getAttribute('data-session-tab')).toBe('session_beta_2');
  });
  it('opens a session page as its own tab from a /s/<id>/<page> link (T3)', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /bootstrap': { initialized: true, signupOpen: true, version: 'test' } }));
    window.history.replaceState(null, '', '/s/session_beta_2/changes');
    renderApp();
    const page = await screen.findByTestId('session-page');
    expect(page.getAttribute('data-page')).toBe('changes');
    const strip = await screen.findByTestId('tab-strip');
    const tab = within(strip).getByTestId('tab-preview');
    expect(tab.textContent).toContain('Changes · Needs review');
    // The title link goes back to the conversation.
    await userEvent.click(within(page).getByRole('button', { name: 'Needs review' }));
    await waitFor(() => expect(window.location.pathname).toBe('/s/session_beta_2'));
  });
});

/*
 * jcode missing on first launch: it is installed quietly, behind a short
 * "Getting things ready", with no setup page to read. The page only shows if
 * the install fails.
 */
describe('jcode installs itself', () => {
  beforeEach(() => window.localStorage.setItem('jcode-manager.token', 'test-token'));

  it('installs jcode without showing setup, then opens the app', async () => {
    let installed = false;
    const calls: string[] = [];
    const base = mockFetch({ 'GET /bootstrap': { initialized: true, sso: false, version: 'test', localTrust: true } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url).replace('/api/v1', '');
      calls.push(`${init?.method ?? 'GET'} ${path}`);
      const json = (b: unknown) => new Response(JSON.stringify(b), { status: 200, headers: { 'Content-Type': 'application/json' } });
      if (path === '/jcode/install/jcode') return ((installed = true), json({ runtime: 'jcode', installed: true }));
      if (path === '/jcode/status') return json({ installed, version: installed ? '0.90.0' : undefined, connectionState: installed ? 'CONNECTED' : 'DISCONNECTED' });
      if (path === '/jcode/auth') return json({ anyAvailable: true, providers: [{ id: 'claude', status: 'available' }] });
      return base(url, init);
    }));
    renderApp();
    expect(await screen.findByTestId('silent-install')).toBeTruthy();
    expect(screen.queryByText('Set up jcode')).toBeNull();
    await waitFor(() => expect(calls).toContain('POST /jcode/install/jcode'));
    await waitFor(() => expect(screen.queryByTestId('silent-install')).toBeNull(), { timeout: 5000 });
    expect(screen.queryByText('Set up jcode')).toBeNull();
    vi.unstubAllGlobals();
  });

  it('does not stay on the first page when the install request never answers but jcode is there', async () => {
    let there = false;
    const base = mockFetch({ 'GET /bootstrap': { initialized: true, sso: false, version: 'test', localTrust: true } });
    vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
      const path = String(url).replace('/api/v1', '');
      const json = (b: unknown) => Promise.resolve(new Response(JSON.stringify(b), { status: 200, headers: { 'Content-Type': 'application/json' } }));
      if (path === '/jcode/install/jcode') {
        setTimeout(() => (there = true), 500);
        return new Promise<Response>(() => {}); // never answers
      }
      if (path === '/jcode/status') return json({ installed: there, version: there ? '0.90.0' : undefined, connectionState: there ? 'CONNECTED' : 'DISCONNECTED' });
      if (path === '/jcode/auth') return json({ anyAvailable: true, providers: [{ id: 'claude', status: 'available' }] });
      return Promise.resolve(base(url, init));
    }));
    renderApp();
    expect(await screen.findByTestId('silent-install')).toBeTruthy();
    await waitFor(() => expect(screen.queryByTestId('silent-install')).toBeNull(), { timeout: 9000 });
    vi.unstubAllGlobals();
  }, 15000);

  it('on the phone, never checks or installs jcode: it opens the app (jcode is the Mac\'s)', async () => {
    const { resetShellCache, setServerUrl, clearServerUrl } = await import('./lib/server');
    (window as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__ = {};
    const ua = Object.getOwnPropertyDescriptor(navigator, 'userAgent');
    Object.defineProperty(navigator, 'userAgent', { configurable: true, value: 'Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36' });
    resetShellCache();
    setServerUrl('http://192.168.1.20:7790');
    const calls: string[] = [];
    const base = mockFetch({ 'GET /bootstrap': { initialized: true, sso: false, version: 'test', localTrust: true } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url).replace(/^.*\/api\/v1/, '');
      calls.push(`${init?.method ?? 'GET'} ${path}`);
      const json = (b: unknown) => new Response(JSON.stringify(b), { status: 200, headers: { 'Content-Type': 'application/json' } });
      if (path === '/devices/me') return json({ phone: true, paired: true });
      if (path === '/health') return json({ status: 'ok', version: 'test' });
      return base(String(url).replace(/^https?:\/\/[^/]+/, ''), init);
    }));
    try {
      renderApp();
      await waitFor(() => expect(screen.queryByText('Checking jcode')).toBeNull());
      await waitFor(() => expect(calls.length).toBeGreaterThan(2));
      await new Promise((r) => setTimeout(r, 300));
      expect(screen.queryByTestId('silent-install')).toBeNull();
      expect(screen.queryByText('Set up jcode')).toBeNull();
      expect(calls.filter((c) => c.includes('/jcode/'))).toEqual([]);
    } finally {
      delete (window as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__;
      if (ua) Object.defineProperty(navigator, 'userAgent', ua);
      else delete (navigator as { userAgent?: string }).userAgent;
      resetShellCache();
      clearServerUrl();
      vi.unstubAllGlobals();
    }
  });

  it('shows the setup page only when the quiet install fails', async () => {
    const base = mockFetch({ 'GET /bootstrap': { initialized: true, sso: false, version: 'test', localTrust: true } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url).replace('/api/v1', '');
      const json = (b: unknown) => new Response(JSON.stringify(b), { status: 200, headers: { 'Content-Type': 'application/json' } });
      if (path === '/jcode/install/jcode') return json({ runtime: 'jcode', installed: false, error: 'no network' });
      if (path === '/jcode/status') return json({ installed: false, connectionState: 'DISCONNECTED' });
      return base(url, init);
    }));
    renderApp();
    expect(await screen.findByText('Set up jcode', {}, { timeout: 5000 })).toBeTruthy();
    vi.unstubAllGlobals();
  });
});

describe('left pane', () => {
  beforeEach(() => {
    window.localStorage.setItem('jcode-manager.token', 'test-token');
    window.localStorage.removeItem('dispatch.rail-collapsed');
  });

  // The toggle beside back/forward folds the left pane to its top row: the
  // controls in that row (toggle, search, bell, avatar) stay; the rest goes.
  it('collapses to its top row and back, remembered, with ⌘\\ too', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    renderApp();
    await screen.findByText('By project');
    const body = screen.getByTestId('rail-body');
    expect(body.className).toBe('contents');

    await user.click(screen.getByRole('button', { name: 'Hide the left pane' }));
    expect(body.className).toBe('hidden');
    expect(window.localStorage.getItem('dispatch.rail-collapsed')).toBe('1');
    // The top row's controls are still there.
    expect(screen.getByRole('button', { name: 'Show the left pane' })).toBeTruthy();
    expect(screen.getByRole('button', { name: /Search sessions/ })).toBeTruthy();

    await user.keyboard('{Meta>}\\{/Meta}');
    expect(body.className).toBe('contents');
    expect(window.localStorage.getItem('dispatch.rail-collapsed')).toBe('0');
  });
});
