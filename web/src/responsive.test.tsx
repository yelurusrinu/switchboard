/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { setViewportWidth } from './test/setup';

/**
 * The phone layout.
 *
 * The Manager is a two-column tool: a 320px session list beside a transcript.
 * On a 360px phone that leaves forty pixels for the thing you opened the app to
 * read, so at narrow widths the two panes become one pane with history.
 *
 * jsdom does no layout, so nothing here measures a pixel. What it can see is
 * which regions are in the document and which are hidden, and that is the part
 * that is structure rather than styling: CSS can hide a pane, but it cannot make
 * "back" mean something.
 */

const PHONE = 360;
const DESKTOP = 1280;

class FakeWebSocket {
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  constructor(readonly url: string) {}
  send() {}
  close() {
    this.onclose?.();
  }
}

const sessions = [
  {
    sessionId: 'session_alpha_1',
    serverId: 'local',
    title: 'Alpha work',
    workingDir: '/work/alpha',
    project: 'alpha',
    state: 'RUNNING',
    rawStatus: 'running',
    transcriptBytes: 2048,
    archived: false,
    watched: true,
    freshness: 'LIVE',
  },
];

function mockFetch() {
  return vi.fn(async (url: string) => {
    const path = String(url).replace('/api/v1', '');
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      });

    if (path.startsWith('/bootstrap')) {
      return json({ initialized: true, signupOpen: true, version: 'test' });
    }
    if (path === '/me') return json({ id: 'u1', name: 'admin', role: 'admin' });
    if (path.startsWith('/sessions/')) {
      // Snapshot and history for the opened session.
      if (path.includes('/history')) return json({ items: [], hasMore: false });
      return json({
        sessionId: 'session_alpha_1',
        state: 'RUNNING',
        connectionState: 'CONNECTED',
        model: 'claude-sonnet-5',
        archived: false,
      });
    }
    if (path.startsWith('/sessions')) {
      return json({ items: sessions, nextCursor: null, hasMore: false, total: 1 });
    }
    if (path === '/servers') {
      return json({
        items: [
          {
            id: 'local',
            server: 'jcode-harness-api-bridge/0.1.0',
            protocolVersion: 1,
            capabilities: ['sessions'],
            connectionState: 'CONNECTED',
            bridgeOwned: true,
            sessionCount: 1,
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

/** The session list region, whether or not it is currently shown. */
function sessionList(): HTMLElement {
  return screen.getByRole('complementary', { name: 'Sessions' });
}

function isHidden(element: HTMLElement): boolean {
  // Tailwind's `hidden` is display:none, which jsdom does not compute, so the
  // class is the observable. `flex` and `hidden` are never both emitted for
  // exactly this reason: which one won would otherwise be a guess.
  return element.className.split(/\s+/).includes('hidden');
}

beforeEach(() => {
  window.localStorage.clear();
  window.localStorage.setItem('jcode-manager.token', 'test-token');
  vi.stubGlobal('WebSocket', FakeWebSocket as unknown as typeof WebSocket);
  vi.stubGlobal('fetch', mockFetch());
});

describe('on a phone', () => {
  beforeEach(() => setViewportWidth(PHONE));

  it('shows the session list, using the whole width', async () => {
    renderApp();
    await screen.findByText('Alpha work');
    expect(isHidden(sessionList())).toBe(false);
  });

  it('replaces the list with the session rather than squeezing it beside one', async () => {
    // The failure this prevents: a 320px sidebar and a transcript sharing 360px.
    const user = userEvent.setup();
    renderApp();

    await user.click(await screen.findByText('Alpha work'));

    await waitFor(() => expect(isHidden(sessionList())).toBe(true));
  });

  it('offers a way back, because the list is no longer on screen to click', async () => {
    const user = userEvent.setup();
    renderApp();

    await user.click(await screen.findByText('Alpha work'));

    const back = await screen.findByLabelText('Back to sessions');
    await user.click(back);

    await waitFor(() => expect(isHidden(sessionList())).toBe(false));
    expect(screen.queryByLabelText('Back to sessions')).toBeNull();
  });

  it('keeps the details panel closed, so it does not cover the transcript', async () => {
    // The panel is a sheet over the conversation at this width rather than a
    // column beside it, so defaulting to open would hide the thing the session
    // was opened to read.
    const user = userEvent.setup();
    renderApp();

    await user.click(await screen.findByText('Alpha work'));
    await screen.findByLabelText('Back to sessions');

    expect(screen.queryByTestId('session-panel')).toBeNull();
  });

  it('still honours an explicit choice to open the panel', async () => {
    // Someone who opened it on a phone meant it. The default is a default, not
    // a rule.
    window.localStorage.setItem('jcode-manager.panelOpen', 'true');
    const user = userEvent.setup();
    renderApp();

    await user.click(await screen.findByText('Alpha work'));

    expect(await screen.findByTestId('session-panel')).toBeTruthy();
  });

  it('gives the back control a thumb-sized target', async () => {
    const user = userEvent.setup();
    renderApp();
    await user.click(await screen.findByText('Alpha work'));

    const back = await screen.findByLabelText('Back to sessions');
    // Stated in pixels rather than `h-10`, because the library sets the root
    // font to 15px and rem-based sizes come out smaller than their names: h-10
    // measures 38, which looks right and is under the 40 a touch target needs.
    //
    // jsdom cannot measure, so the class is the observable here and the real
    // geometry is checked by scripts/mobile-check.mjs. Matched as whole class
    // tokens: `\b` does not work against a bracket, so the first version of
    // this assertion could never have passed whatever the class said.
    const classes = back.className.split(/\s+/);
    expect(classes).toContain('h-[40px]');
    expect(classes).toContain('w-[40px]');
  });
});

describe('on a desktop', () => {
  beforeEach(() => setViewportWidth(DESKTOP));

  it('keeps both panes, which is the layout the tool is shaped for', async () => {
    const user = userEvent.setup();
    renderApp();

    await user.click(await screen.findByText('Alpha work'));

    // The list stays. This is the regression that would matter most: the phone
    // layout leaking upward would collapse the desktop app to one pane.
    await waitFor(() => expect(isHidden(sessionList())).toBe(false));
  });

  it('offers no Back control, because the list never left', async () => {
    const user = userEvent.setup();
    renderApp();

    await user.click(await screen.findByText('Alpha work'));
    await screen.findByTestId('session-panel');

    expect(screen.queryByLabelText('Back to sessions')).toBeNull();
  });

  it('opens the details panel by default', async () => {
    const user = userEvent.setup();
    renderApp();

    await user.click(await screen.findByText('Alpha work'));

    expect(await screen.findByTestId('session-panel')).toBeTruthy();
  });
});
