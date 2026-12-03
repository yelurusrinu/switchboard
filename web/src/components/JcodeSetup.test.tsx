import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { JcodeSetup } from './JcodeSetup';

/**
 * The first-run setup page.
 *
 * It is the screen a new user meets before anything works, and it is reused
 * verbatim inside Settings, so it has to read as a status page as well as a
 * checklist. What matters is that it tells the truth about the machine: a
 * runtime reported as present when it is not produces a session that fails on
 * its first turn, which is a worse outcome than not offering it.
 */

/**
 * A Manager answering the setup queries.
 *
 * Routed by path rather than call order, because the component fires the jcode
 * and Claude Code queries concurrently and a positional mock would silently
 * pair answers with the wrong question.
 */
function mockFetch(
  routes: {
    installed?: boolean;
    version?: string;
    claudeAvailable?: boolean;
    claudeVersion?: string;
    codexAvailable?: boolean;
    codexVersion?: string;
    codexLoggedIn?: boolean;
    /** What POST /jcode/install/{runtime} answers with. */
    install?: Record<string, unknown>;
  },
  onCall?: (url: string) => void,
) {
  return vi.fn(async (url: string) => {
    const path = String(url);
    onCall?.(path);
    const json = (body: unknown) =>
      new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });

    if (path.includes('/claude/status')) {
      return json({
        available: routes.claudeAvailable ?? false,
        version: routes.claudeVersion,
        capabilities: {},
      });
    }
    if (path.includes('/codex/status')) {
      return json({
        available: routes.codexAvailable ?? false,
        version: routes.codexVersion,
        loggedIn: routes.codexLoggedIn,
      });
    }
    // Before the '/jcode' catch-all below, which would otherwise swallow it.
    if (path.includes('/jcode/install/')) {
      return json(routes.install ?? { runtime: 'jcode', installed: true });
    }
    if (path.includes('/jcode/auth')) {
      return json({ anyAvailable: true, providers: [{ id: 'claude', status: 'available' }] });
    }
    if (path.includes('/jcode')) {
      return json({
        installed: routes.installed ?? true,
        version: routes.version ?? '0.81.6',
        connectionState: 'CONNECTED',
      });
    }
    return json({});
  });
}

function renderSetup() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <JcodeSetup />
    </QueryClientProvider>,
  );
}

/** Open a runtime's tab. Each runtime is now a peer behind its own tab. */
async function openTab(name: RegExp) {
  await userEvent.click(await screen.findByRole('tab', { name }));
}

describe('setting up this machine', () => {
  /**
   * Claude Code is a second runtime, not a dependency.
   *
   * Someone who has it installed should learn the Manager can drive it, rather
   * than discovering the runtime choice by accident months later.
   */
  it('says when Claude Code was found', async () => {
    vi.stubGlobal('fetch', mockFetch({ claudeAvailable: true, claudeVersion: '2.0.1' }));

    renderSetup();
    await openTab(/claude code/i);

    expect(await screen.findByRole('heading', { name: /claude code/i })).toBeTruthy();
    expect(await screen.findByText(/2\.0\.1/)).toBeTruthy();
  });

  /**
   * And when it was not, without implying anything is broken.
   *
   * The Manager works perfectly well with jcode alone, so this states the
   * consequence rather than demanding an install.
   */
  it('says when Claude Code is absent, and that it is optional', async () => {
    vi.stubGlobal('fetch', mockFetch({ claudeAvailable: false }));

    renderSetup();
    await openTab(/claude code/i);

    expect(await screen.findByText(/not installed/i)).toBeTruthy();
    // Named as optional in the heading, so the checklist cannot read as blocked.
    expect(screen.getByRole('heading', { name: /claude code \(optional\)/i })).toBeTruthy();
  });

  /**
   * Nothing is claimed before the machine has answered.
   *
   * Rendering "not installed" while the question is still in flight would be a
   * guess, and the guess would be wrong on exactly the machines that have it.
   */
  it('claims nothing about Claude Code before the answer arrives', async () => {
    let release: ((value: unknown) => void) | undefined;
    const pending = new Promise((resolve) => {
      release = resolve;
    });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        const path = String(url);
        if (path.includes('/claude/status')) {
          await pending;
          return new Response(JSON.stringify({ available: true, version: '2.0.1', capabilities: {} }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        return new Response(
          JSON.stringify({ installed: true, version: '0.81.6', connectionState: 'CONNECTED', anyAvailable: true, providers: [] }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }),
    );

    renderSetup();

    // The jcode step has rendered, so this is not merely an empty page.
    expect(await screen.findByText(/install jcode/i)).toBeTruthy();

    await openTab(/claude code/i);
    expect(screen.queryByText(/not installed/i)).toBeNull();

    release?.(null);
    expect(await screen.findByText(/2\.0\.1/)).toBeTruthy();
  });
});

/**
 * Codex, which the Manager could drive for a while before this page mentioned
 * it at all. A supported runtime absent from the only page that lists runtimes
 * is indistinguishable from an unsupported one.
 */
describe('Codex', () => {
  it('says when Codex was found and signed in', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ codexAvailable: true, codexVersion: '0.146.0', codexLoggedIn: true }),
    );

    renderSetup();
    await openTab(/codex/i);

    expect(await screen.findByRole('heading', { name: /codex \(optional\)/i })).toBeTruthy();
    expect(await screen.findByText(/0\.146\.0/)).toBeTruthy();
  });

  /**
   * Installed-and-signed-out is its own state, and the one that matters most.
   *
   * Everything is present, so "not installed" would be a lie and "not set up"
   * would not say what to do. A session started in this state dies on its
   * first turn, and the only fix is a command in a terminal.
   */
  it('gives the sign-in command when Codex is installed but signed out', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ codexAvailable: true, codexVersion: '0.146.0', codexLoggedIn: false }),
    );

    renderSetup();
    await openTab(/codex/i);

    expect(await screen.findByText(/signed out/i)).toBeTruthy();
    // `CodeBlock` highlights, so the command is split across spans and only
    // the joined text of the block contains it.
    expect(document.body.textContent).toMatch(/codex login/i);
    // And it must not be mistaken for missing, which has a different fix.
    expect(screen.queryByText(/not installed/i)).toBeNull();
  });

  it('says when Codex is absent, and that it is optional', async () => {
    vi.stubGlobal('fetch', mockFetch({ codexAvailable: false }));

    renderSetup();
    await openTab(/codex/i);

    expect(await screen.findByText(/not installed/i)).toBeTruthy();
    // No sign-in command, because signing in cannot help a missing binary.
    expect(document.body.textContent).not.toMatch(/codex login/i);
  });
});

/**
 * The tabs themselves, which answer "what can I use right now" without being
 * opened. That is the whole reason for the tick: three runtimes each one click
 * away is worse than a column, not better, unless the state is on the tab.
 */
describe('the runtime tabs', () => {
  it('shows every runtime the Manager can drive, whether or not it is ready', async () => {
    vi.stubGlobal('fetch', mockFetch({ claudeAvailable: false, codexAvailable: false }));

    renderSetup();

    const tabs = await screen.findAllByRole('tab');
    const labels = tabs.map((t) => t.textContent ?? '');
    expect(labels.some((l) => /jcode/i.test(l))).toBe(true);
    expect(labels.some((l) => /claude code/i.test(l))).toBe(true);
    expect(labels.some((l) => /codex/i.test(l))).toBe(true);
  });

  it('marks readiness on the tab, so the state is visible before opening it', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ claudeAvailable: true, codexAvailable: true, codexLoggedIn: false }),
    );

    renderSetup();

    const claudeTab = await screen.findByRole('tab', { name: /claude code/i });
    await waitFor(() =>
      expect(within(claudeTab).getByRole('img').getAttribute('data-status')).toBe('ready'),
    );

    // Signed out is not the same as missing, and the marks differ.
    const codexTab = screen.getByRole('tab', { name: /codex/i });
    expect(within(codexTab).getByRole('img').getAttribute('data-status')).toBe('blocked');
  });

  /** The mark is named, because a tooltip is unreachable by keyboard. */
  it('names what the mark means rather than relying on its colour', async () => {
    vi.stubGlobal('fetch', mockFetch({ codexAvailable: true, codexLoggedIn: false }));

    renderSetup();

    const codexTab = await screen.findByRole('tab', { name: /codex/i });
    await waitFor(() =>
      expect(within(codexTab).getByRole('img').getAttribute('aria-label')).toMatch(/signed out/i),
    );
  });
});

/**
 * Saving an API key, which is the last step of getting a machine working.
 *
 * Covered here because the two ids in `API_KEY_PROVIDERS` are not always the
 * same: jcode names an API key differently from an OAuth login to the same
 * company, so Anthropic is `claude-api` to write and `anthropic-api` to read,
 * and Gemini is `gemini` and `gemini-api`. Sending the wrong one writes a key
 * for a provider nobody asked about, and the UI would still say "Connected"
 * against the row that was read. Nothing else in the suite touches this.
 */
describe('connecting a provider with an API key', () => {
  /** Captures the request so the id actually sent can be asserted on. */
  function setupWithCapture() {
    const calls: { url: string; method?: string; body?: string }[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        const path = String(url);
        calls.push({ url: path, method: init?.method, body: init?.body as string });
        const json = (body: unknown) =>
          new Response(JSON.stringify(body), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });

        if (path.includes('/api-key')) return json({ configured: true });
        if (path.includes('/claude/status')) return json({ available: false, capabilities: {} });
        if (path.includes('/jcode/auth')) {
          return json({
            anyAvailable: true,
            providers: [{ id: 'anthropic-api', status: 'not_configured' }],
          });
        }
        return json({ installed: true, version: '0.81.6', connectionState: 'CONNECTED' });
      }),
    );
    return calls;
  }

  it('sends the harness id, not the one it reads status from', async () => {
    const calls = setupWithCapture();

    renderSetup();

    const field = await screen.findByLabelText(/anthropic api api key/i);
    await userEvent.type(field, 'sk-ant-secret');
    // Every unconfigured provider has its own Save, so the click is scoped to
    // this row's form rather than to the first match on the page.
    const form = field.closest('form');
    expect(form).toBeTruthy();
    await userEvent.click(within(form!).getByRole('button', { name: /^save$/i }));

    await waitFor(() => {
      const saved = calls.find((c) => c.url.includes('/api-key') && c.method === 'POST');
      expect(saved).toBeTruthy();
      // `claude-api` is what jcode calls the key; `anthropic-api` is only the
      // row this reads status from and must never be written to.
      expect(saved!.url).toContain('/providers/claude-api/api-key');
      expect(saved!.url).not.toContain('anthropic-api');
      expect(JSON.parse(saved!.body!)).toEqual({ apiKey: 'sk-ant-secret' });
    });
  });

  /**
   * A key is a secret, so the field must not display it.
   *
   * These get typed in front of other people, and a settings page is exactly
   * where someone leaves a screen share running.
   */
  it('does not show the key while it is typed', async () => {
    setupWithCapture();

    renderSetup();

    const field = await screen.findByLabelText(/anthropic api api key/i);
    expect(field).toHaveProperty('type', 'password');
  });
});

/**
 * The install step, and the commands it tells people to run.
 *
 * These are the instructions a new user follows literally, so being wrong here
 * costs them a support round trip: a page that claims jcode is installed when
 * it is not sends them looking for the fault somewhere else entirely, and a
 * login command that the CLI does not accept fails with a usage error that
 * looks like their mistake.
 */
describe('telling the truth about this machine', () => {
  function withStatus(installed: boolean) {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        const path = String(url);
        const json = (body: unknown) =>
          new Response(JSON.stringify(body), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        if (path.includes('/claude/status')) return json({ available: false, capabilities: {} });
        if (path.includes('/jcode/auth')) {
          return json({ anyAvailable: false, providers: [] });
        }
        return json(
          installed
            ? { installed: true, version: '0.81.6', connectionState: 'CONNECTED' }
            : { installed: false },
        );
      }),
    );
  }

  it('offers the install command when jcode is missing', async () => {
    withStatus(false);

    renderSetup();

    expect(await screen.findByText(/isn't on this machine's/i)).toBeTruthy();
    // The provider step is not reachable yet, so it must not be shown as if
    // it were the next thing to do.
    expect(screen.queryByText(/connect a provider/i)).toBeNull();
  });

  it('says jcode is installed only when it is', async () => {
    withStatus(true);

    renderSetup();

    expect(await screen.findByText(/0\.81\.6/)).toBeTruthy();
    expect(screen.queryByText(/isn't on this machine's/i)).toBeNull();
  });

  /**
   * The subscription logins are shown as literal terminal commands.
   *
   * `jcode login --help` lists `claude` and `openai` among its providers, and
   * these strings have to match: `anthropic` would be rejected as an invalid
   * value even though it names the same company.
   */
  it('names the login commands the CLI actually accepts', async () => {
    withStatus(true);

    renderSetup();

    expect(await screen.findByText('jcode login claude')).toBeTruthy();
    expect(screen.getByText('jcode login openai')).toBeTruthy();
  });
});

/*
 * Installing from the Manager rather than from a terminal.
 *
 * Pasting a command is fine on a laptop, where the terminal is already in
 * front of you. On a server it is an SSH detour for something the Manager can
 * do on the host it is already running on, and it is why a fresh instance
 * showed a setup screen that could not be finished from the browser.
 */
describe('installing a runtime from the setup screen', () => {
  it('offers to install jcode, and still shows what it will run', async () => {
    vi.stubGlobal('fetch', mockFetch({ installed: false }));
    renderSetup();

    expect(await screen.findByRole('button', { name: /Install jcode/ })).toBeTruthy();
    // Installing software silently is not something to do to someone: seeing
    // the command is what makes the button approvable rather than a leap.
    expect(screen.getByText(/runs/)).toBeTruthy();
  });

  it('asks the server for a runtime by name, never for a command', async () => {
    const urls: string[] = [];
    vi.stubGlobal('fetch', mockFetch({ installed: false }, (url) => urls.push(url)));
    const user = userEvent.setup();
    renderSetup();

    await user.click(await screen.findByRole('button', { name: /Install jcode/ }));

    await waitFor(() => {
      expect(urls.some((u) => u.includes('/jcode/install/jcode'))).toBe(true);
    });
  });

  /*
   * The two failures people actually hit are "npm not found" and a permission
   * error on the global prefix. Both are plain in the installer's own output
   * and invisible from a status code, so the output is shown.
   */
  it('shows the installer output when it fails', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        installed: false,
        install: {
          runtime: 'jcode',
          installed: false,
          error: 'The install failed: exit status 1',
          log: 'npm ERR! code EACCES\nnpm ERR! syscall mkdir',
        },
      }),
    );
    const user = userEvent.setup();
    renderSetup();

    await user.click(await screen.findByRole('button', { name: /Install jcode/ }));

    expect(await screen.findByText(/The install failed/)).toBeTruthy();
    expect(screen.getByText(/npm ERR! code EACCES/)).toBeTruthy();
  });

  it('still offers the command for anyone who would rather run it', async () => {
    vi.stubGlobal('fetch', mockFetch({ installed: false }));
    renderSetup();

    expect(await screen.findByText(/Run it myself instead/)).toBeTruthy();
  });
});

/*
 * Signing in to Claude or Codex is a button, not a terminal command: on this
 * Mac it runs `jcode login` in the background (which opens the browser and
 * finishes by itself) and the row turns ready when jcode reports it signed in.
 * On a server it opens the sign-in link here and takes the address back.
 */
describe('provider sign-in buttons', () => {
  function route(opts: { local: 'ok' | 'remote'; signedInAfter: number }) {
    const calls: string[] = [];
    let authReads = 0;
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url);
      calls.push(`${init?.method ?? 'GET'} ${path.replace(/^.*\/api\/v1/, '')}`);
      const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
      if (path.includes('/login/local')) return opts.local === 'ok' ? json({ provider: 'claude', label: 'Claude', started: true }, 202) : json({ error: { code: 'OPERATION_REJECTED', message: 'not here' } }, 409);
      if (path.includes('/login/complete')) return json({ provider: 'claude', signedIn: true });
      if (path.match(/\/providers\/claude\/login$/)) return json({ provider: 'claude', label: 'Claude', authUrl: 'https://claude.ai/oauth/authorize?x=1' });
      if (path.includes('/jcode/auth')) {
        authReads++;
        const inNow = authReads > opts.signedInAfter;
        return json({ anyAvailable: inNow, providers: [{ id: 'claude', status: inNow ? 'available' : 'unavailable' }, { id: 'openai', status: 'unavailable' }] });
      }
      if (path.includes('/claude/status') || path.includes('/codex/status')) return json({ available: false });
      if (path.includes('/jcode')) return json({ installed: true, version: '0.81.6', connectionState: 'CONNECTED' });
      return json({});
    });
    vi.stubGlobal('fetch', fetchMock);
    return calls;
  }

  it('on this Mac: one press runs the sign-in and the row turns ready by itself', async () => {
    const calls = route({ local: 'ok', signedInAfter: 2 });
    renderSetup();
    const button = await screen.findByTestId('provider-signin-claude');
    expect(button.textContent).toContain('Sign in to Claude');
    // No terminal command in the way (it is behind "Or run it in a terminal").
    expect(screen.queryByText(/then recheck above/)).toBeNull();
    await userEvent.click(button);
    expect(calls).toContain('POST /jcode/providers/claude/login/local');
    expect(await screen.findByText(/Finish signing in in your browser/)).toBeTruthy();
    await waitFor(() => expect(within(screen.getByTestId('provider-login-claude')).queryByTestId('provider-signin-claude')).toBeNull(), { timeout: 8000 });
    vi.unstubAllGlobals();
  }, 15000);

  it('on a server: opens the sign-in link here and takes the address back', async () => {
    const calls = route({ local: 'remote', signedInAfter: 99 });
    const open = vi.fn();
    vi.stubGlobal('open', open);
    renderSetup();
    await userEvent.click(await screen.findByTestId('provider-signin-claude'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('https://claude.ai/oauth/authorize?x=1', '_blank', 'noopener'));
    await userEvent.type(screen.getByLabelText('Claude sign-in address'), 'http://localhost:1/callback?code=abc');
    await userEvent.click(screen.getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(calls).toContain('POST /jcode/providers/claude/login/complete'));
    vi.unstubAllGlobals();
  });
});
