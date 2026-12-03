/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DEFAULT_WORKING_DIR, HomeComposer } from './HomeComposer';

/**
 * Starting a session by typing what you want.
 *
 * The dialog is still there for when the details matter. This is the common
 * case, and what makes it the common case is that nothing has to be filled in
 * first: a runtime and a directory both already have answers.
 */

function mockFetch(
  routes: {
    claude?: boolean;
    codex?: boolean;
    projects?: string[];
    groups?: { id: string; name: string; children?: unknown[] }[];
    /** Directory listings by requested path; '' is the root. */
    browse?: Record<string, { name: string; isRepo?: boolean }[]>;
    /** When set, a clone fails with this message instead of succeeding. */
    cloneError?: string;
    /** When set, creating a folder fails with this message. */
    folderError?: string;
  } = {},
) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = String(url);
    const json = (body: unknown) =>
      new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    if (path.includes('/claude/status')) {
      return json({ available: routes.claude ?? false, version: '2.1.252', capabilities: {} });
    }
    if (path.includes('/codex/status')) {
      return json({ available: routes.codex ?? false, version: '0.146.0', loggedIn: true });
    }
    if (path.includes('/groups')) {
      // A create returns the new group; a read returns the list.
      if (init?.method === 'POST') {
        return json({ id: 'g-new', name: JSON.parse(String(init.body)).name, children: [] });
      }
      return json({ items: routes.groups ?? [] });
    }
    if (path.includes('/folders')) {
      if (routes.folderError) {
        return new Response(JSON.stringify({ error: { message: routes.folderError } }), {
          status: 400,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      const body = JSON.parse(String(init?.body));
      const parent = String(body.parent || '') || '/home/agent';
      return json({ path: `${parent}/${body.name}`, name: body.name });
    }
    if (path.includes('/clone')) {
      if (routes.cloneError) {
        return new Response(JSON.stringify({ error: { message: routes.cloneError } }), {
          status: 400,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      const url = String(JSON.parse(String(init?.body)).url);
      const name = url.split('/').pop()!.replace(/\.git$/, '');
      return json({ path: `/home/agent/${name}`, name });
    }
    if (path.includes('/browse')) {
      // The server roots this at the user's home and echoes back where it
      // landed, so the mock answers in the same shape: absolute paths, and a
      // parent that is empty at the root.
      const at = new URL(path, 'http://x').searchParams.get('path') ?? '';
      const listing = routes.browse?.[at] ?? [];
      return json({
        path: at || '/home/agent',
        parent: at ? at.split('/').slice(0, -1).join('/') : '',
        root: '/home/agent',
        items: listing.map((entry) => ({
          name: entry.name,
          path: `${at || '/home/agent'}/${entry.name}`,
          isRepo: entry.isRepo ?? false,
        })),
      });
    }
    if (path.includes('/projects')) {
      return json({
        items: (routes.projects ?? []).map((path, index) => ({
          id: `p${index}`,
          name: path.split('/').pop(),
          path,
        })),
      });
    }
    return json({});
  });
}

function setup(props: Partial<React.ComponentProps<typeof HomeComposer>> = {}) {
  const onCreate = vi.fn();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <HomeComposer onCreate={onCreate} creating={false} {...props} />
    </QueryClientProvider>,
  );
  return { onCreate };
}

/*
 * A handle on the current mock, so a test can inspect what was requested.
 *
 * Kept in step with vi.stubGlobal by `install`, because a test that restubs
 * fetch mid-test would otherwise leave this pointing at the old spy.
 */
let fetchMock: ReturnType<typeof mockFetch>;
function install(mock: ReturnType<typeof mockFetch>) {
  fetchMock = mock;
  vi.stubGlobal('fetch', mock);
}

beforeEach(() => {
  window.localStorage.clear();
  install(mockFetch());
});

describe('starting a session from the home page', () => {
  it('is a box big enough for the task, not a one-line field', () => {
    setup();
    const box = screen.getByRole('textbox', { name: /what should the agent do/i });
    expect(box.tagName).toBe('TEXTAREA');
    // The first prompt carries the whole task; one line is the wrong shape.
    expect(Number(box.getAttribute('rows'))).toBeGreaterThanOrEqual(3);
  });

  /**
   * The defaults are the feature.
   *
   * If either of these had to be chosen first, this would be the dialog again
   * with fewer borders.
   */
  it('needs nothing but the prompt: jcode, in the scratch directory', async () => {
    const user = userEvent.setup();
    const { onCreate } = setup();

    await user.type(
      screen.getByRole('textbox', { name: /what should the agent do/i }),
      'summarise this repo',
    );
    await user.click(screen.getByRole('button', { name: /start this session/i }));

    expect(onCreate).toHaveBeenCalledWith({
      prompt: 'summarise this repo',
      runtime: 'jcode',
      workingDir: DEFAULT_WORKING_DIR,
      // Unfiled unless asked: demanding a destination before a one-line
      // question would be the dialog again.
      groupId: null,
    });
  });

  it('will not start a session with nothing to do', async () => {
    setup();
    expect(
      (screen.getByRole('button', { name: /start this session/i }) as HTMLButtonElement).disabled,
    ).toBe(true);
  });

  /** Enter sends, the same contract as every other prompt box in the app. */
  it('sends on Enter and breaks the line on Shift+Enter', async () => {
    const user = userEvent.setup();
    const { onCreate } = setup();

    const box = screen.getByRole('textbox', { name: /what should the agent do/i });
    await user.type(box, 'first{Shift>}{Enter}{/Shift}second');
    expect(onCreate).not.toHaveBeenCalled();

    await user.type(box, '{Enter}');
    expect(onCreate).toHaveBeenCalledWith(
      expect.objectContaining({ prompt: 'first\nsecond' }),
    );
  });

  describe('the runtime, chosen inside the box', () => {
    it('starts on jcode', async () => {
      setup();
      await waitFor(() =>
        expect(screen.getByRole('button', { name: /jcode/i })).toBeTruthy(),
      );
    });

    it('offers a runtime whose CLI answered, and reports it', async () => {
      install(mockFetch({ codex: true }));
      const user = userEvent.setup();
      const { onCreate } = setup();

      await user.click(await screen.findByRole('button', { name: /jcode/i }));
      await user.click(await screen.findByRole('option', { name: /codex/i }));

      await user.type(
        screen.getByRole('textbox', { name: /what should the agent do/i }),
        'run it',
      );
      await user.click(screen.getByRole('button', { name: /start this session/i }));

      expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ runtime: 'codex' }));
    });

    /**
     * A runtime whose CLI is missing produces a session that fails on its first
     * turn, so it is not offered at all.
     */
    it('does not offer a runtime this machine does not have', async () => {
      const user = userEvent.setup();
      setup();

      await user.click(await screen.findByRole('button', { name: /jcode/i }));
      expect(screen.queryByRole('option', { name: /claude code/i })).toBeNull();
      expect(screen.queryByRole('option', { name: /codex/i })).toBeNull();
    });
  });

  describe('the folder, which usually does not matter', () => {
    /**
     * Named, not a bare glyph.
     *
     * These are met once, while deciding what to run, so a lone plus beside a
     * runtime dropdown says "add something" and nothing about what. A chip
     * permanently showing "/tmp" is still avoided: it says "Folder" until the
     * folder is worth naming.
     */
    it('says what it is before anything is chosen', () => {
      setup();
      const button = screen.getByRole('button', { name: /choose a folder/i });
      // The default is named in the box, before anything is pressed: where this will run.
      expect(button.textContent?.trim()).toBe('default-agent');
      expect(button.querySelector('svg')).toBeTruthy();
    });

    it('names the folder once it is somewhere that matters', async () => {
      const user = userEvent.setup();
      const { onCreate } = setup();

      install(mockFetch({ browse: { '': [{ name: 'work' }] } }));
      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      // Through the browser, which is now the only way to choose: the typed
      // field went when every account became confined to its own workspace,
      // so the paths that can be typed are exactly the ones already listed.
      await user.click(await screen.findByRole('button', { name: /work/i }));
      await user.click(await screen.findByRole('button', { name: /use this/i }));

      // Now it names the folder, because now it is worth noticing. The last
      // segment only: "/Users/someone/Data/Projects/…" identifies nothing.
      const chosen = screen.getByRole('button', { name: /running in \/home\/agent\/work/i });
      expect(chosen.textContent?.trim()).toBe('work');

      await user.type(
        screen.getByRole('textbox', { name: /what should the agent do/i }),
        'go',
      );
      await user.click(screen.getByRole('button', { name: /start this session/i }));
      expect(onCreate).toHaveBeenCalledWith(
        expect.objectContaining({ workingDir: '/home/agent/work' }),
      );
    });

    /** The Manager's own known directories, since it is the machine that runs. */
    it('offers the projects the Manager already knows about', async () => {
      install(mockFetch({ projects: ['/srv/app'] }));
      const user = userEvent.setup();
      const { onCreate } = setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      await user.click(await screen.findByRole('button', { name: 'app' }));

      await user.type(screen.getByRole('textbox', { name: /what should the agent do/i }), 'go');
      await user.click(screen.getByRole('button', { name: /start this session/i }));
      expect(onCreate).toHaveBeenCalledWith(
        expect.objectContaining({ workingDir: '/srv/app' }),
      );
    });

    it('can go back to the default', async () => {
      const user = userEvent.setup();
      setup();

      install(mockFetch({ browse: { '': [{ name: 'elsewhere' }] } }));
      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      await user.click(await screen.findByRole('button', { name: /elsewhere/i }));
      await user.click(await screen.findByRole('button', { name: /use this/i }));
      expect(screen.getByRole('button', { name: /running in \/home\/agent\/elsewhere/i })).toBeTruthy();

      await user.click(screen.getByRole('button', { name: /running in \/home\/agent\/elsewhere/i }));
      await user.click(screen.getByRole('button', { name: /back to the default agent folder/i }));

      expect(screen.getByRole('button', { name: /choose a folder/i })).toBeTruthy();
    });
  });

  /**
   * Browsing the Manager's disk.
   *
   * The machine the session runs on is not the machine the browser is on, so
   * this is the only way to see what is actually there.
   */
  describe('finding a folder on the server', () => {
    it('lists what is there and lets one be chosen', async () => {
      install(
        mockFetch({
          browse: { '': [{ name: 'work', isRepo: true }, { name: 'notes' }] },
        }),
      );
      const user = userEvent.setup();
      const { onCreate } = setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      await user.click(await screen.findByRole('button', { name: /work/i }));
      // A single click walks into it; the folder in hand is the one named at
      // the top, and "Use this" is what commits it.
      await user.click(await screen.findByRole('button', { name: /use this/i }));

      await user.type(screen.getByRole('textbox', { name: /what should the agent do/i }), 'go');
      await user.click(screen.getByRole('button', { name: /start this session/i }));
      expect(onCreate).toHaveBeenCalledWith(
        expect.objectContaining({ workingDir: '/home/agent/work' }),
      );
    });

    it('says which folders are repositories in words, not only by colour', async () => {
      install(
        mockFetch({
          browse: { '': [{ name: 'work', isRepo: true }, { name: 'notes' }] },
        }),
      );
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      const repo = await screen.findByRole('button', { name: /work/i });
      expect(repo.textContent).toContain('repo');
      expect((await screen.findByRole('button', { name: /notes/i })).textContent).not.toContain(
        'repo',
      );
    });

    it('shows the path so it reads as a path', async () => {
      install(mockFetch({ browse: { '': [{ name: 'work' }] } }));
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      await screen.findByRole('button', { name: /work/i });

      // Truncating from the left needs dir="rtl", which on its own also moves
      // the leading slash to the end: /home/agent rendered as "home/agent/".
      // The isolate is what keeps it readable, so it is what is asserted.
      const shown = screen.getByTitle('/home/agent');
      expect(shown.getAttribute('dir')).toBe('rtl');
      expect(shown.querySelector('bdi')?.textContent).toBe('/home/agent');
    });

    it('offers no way up from the root', async () => {
      install(mockFetch({ browse: { '': [{ name: 'work' }] } }));
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      await screen.findByRole('button', { name: /work/i });
      // The server sends an empty parent at the root. Showing "up" anyway
      // would offer to leave a boundary that cannot be left.
      expect(screen.queryByRole('button', { name: /up one folder/i })).toBeNull();
    });

    it('survives a reply that carries no folders', async () => {
      // An older Manager that does not know this route answers {}. That should
      // be an empty list, not a blank composer: this crashed on `.length`.
      install(mockFetch());
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      expect(await screen.findByText(/no folders here/i)).toBeTruthy();
    });
  });

  /**
   * Making a folder.
   *
   * A fresh account's workspace is empty, so browsing showed nothing and the
   * only way to start was to clone something.
   */
  describe('creating a folder', () => {
    it('creates one where you are standing, and runs in it', async () => {
      install(mockFetch({ browse: { '': [] } }));
      const user = userEvent.setup();
      const { onCreate } = setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      await user.click(await screen.findByRole('button', { name: /new folder here/i }));
      await user.type(screen.getByRole('textbox', { name: /new folder name/i }), 'scratch');
      await user.click(screen.getByRole('button', { name: /^create$/i }));

      await user.type(screen.getByRole('textbox', { name: /what should the agent do/i }), 'go');
      await user.click(screen.getByRole('button', { name: /start this session/i }));
      // Created and chosen in one step: naming a folder means meaning to work
      // in it, and making someone then find it would be two acts for one
      // intention.
      expect(onCreate).toHaveBeenCalledWith(
        expect.objectContaining({ workingDir: '/home/agent/scratch' }),
      );
    });

    it('says why a folder could not be created', async () => {
      install(mockFetch({ browse: { '': [] }, folderError: 'A folder with that name already exists.' }));
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      await user.click(await screen.findByRole('button', { name: /new folder here/i }));
      await user.type(screen.getByRole('textbox', { name: /new folder name/i }), 'taken');
      await user.click(screen.getByRole('button', { name: /^create$/i }));

      expect((await screen.findByRole('alert')).textContent).toMatch(/already exists/i);
    });

    // An empty workspace should read as a starting point, not a dead end.
    it('says what to do when there is nothing here yet', async () => {
      install(mockFetch({ browse: { '': [] } }));
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      expect(await screen.findByText(/create one, or clone a repository/i)).toBeTruthy();
    });
  });

  /**
   * One way to choose: browsing.
   *
   * "Type a path" went when every account became confined to its own
   * workspace, because the only paths that can be typed are the ones the
   * browser already lists. "Clone a repo" went later and for a different
   * reason: a repository is how a *project* begins, not a detail of choosing
   * where an errand runs, and nobody looking for a folder thinks to open a
   * folder picker to find out they could make one from a URL. It lives in the
   * new-project flow now, offered as one of the first choices.
   */
  it('offers browsing alone, with cloning moved to where projects begin', async () => {
    const user = userEvent.setup();
    setup();

    await user.click(screen.getByRole('button', { name: /choose a folder/i }));
    expect(screen.queryByRole('button', { name: /type a path/i })).toBeNull();
    expect(screen.queryByRole('textbox', { name: /folder to run in/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /clone a repo/i })).toBeNull();
    expect(screen.queryByRole('textbox', { name: /repository url/i })).toBeNull();
    // What is left is the list of folders, which is what a folder picker is.
    expect(await screen.findByRole('button', { name: /up one folder|use this/i })).toBeTruthy();
  });

  describe('the group, which is optional', () => {
    /**
     * Named rather than a bare glyph, for the same reason as the folder: these
     * are met once, while deciding, and an unlabelled icon is a puzzle.
     */
    it('says what it is before anything is chosen', () => {
      setup();
      const button = screen.getByRole('button', { name: /choose a group/i });
      expect(button.textContent?.trim()).toBe('Group');
      expect(button.querySelector('svg')).toBeTruthy();
    });

    /**
     * And it is drawn differently from the folder beside it.
     *
     * Both were folder glyphs at first and the pair read as one thing twice. A
     * folder is where the agent runs; a tag is how the session is filed.
     */
    it('is not drawn as another folder', () => {
      setup();
      const shape = (name: RegExp) =>
        screen.getByRole('button', { name }).querySelector('svg')?.innerHTML;

      expect(shape(/choose a group/i)).toBeTruthy();
      expect(shape(/choose a group/i)).not.toBe(shape(/choose a folder/i));
    });

    it('files the session into the group that was picked', async () => {
      install(mockFetch({ groups: [{ id: 'g1', name: 'IHub' }] }));
      const user = userEvent.setup();
      const { onCreate } = setup();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      await user.click(await screen.findByRole('button', { name: 'IHub' }));

      // The chip now names the destination, so the row says where this lands.
      expect(screen.getByRole('button', { name: /filed into IHub/i }).textContent).toContain(
        'IHub',
      );

      await user.type(screen.getByRole('textbox', { name: /what should the agent do/i }), 'go');
      await user.click(screen.getByRole('button', { name: /start this session/i }));
      expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ groupId: 'g1' }));
    });

    /** Choosing a group has to be undoable without reopening the page. */
    it('can be put back to no group', async () => {
      install(mockFetch({ groups: [{ id: 'g1', name: 'IHub' }] }));
      const user = userEvent.setup();
      const { onCreate } = setup();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      await user.click(await screen.findByRole('button', { name: 'IHub' }));
      await user.click(screen.getByRole('button', { name: /filed into IHub/i }));
      await user.click(screen.getByRole('button', { name: /^no group$/i }));

      await user.type(screen.getByRole('textbox', { name: /what should the agent do/i }), 'go');
      await user.click(screen.getByRole('button', { name: /start this session/i }));
      expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ groupId: null }));
    });

    /**
     * Nested groups are reachable.
     *
     * A flat list of top-level groups would silently hide every subgroup, and
     * the sidebar nests by default.
     */
    it('offers groups nested inside others', async () => {
      install(mockFetch({ groups: [{ id: 'g1', name: 'Parent', children: [{ id: 'g2', name: 'Child' }] }] }));
      const user = userEvent.setup();
      const { onCreate } = setup();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      await user.click(await screen.findByRole('button', { name: /Child/ }));

      await user.type(screen.getByRole('textbox', { name: /what should the agent do/i }), 'go');
      await user.click(screen.getByRole('button', { name: /start this session/i }));
      expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ groupId: 'g2' }));
    });

    /**
     * REQUIREMENT: make a group from the home page.
     *
     * Left out at first, on the reasoning that naming a group is a second
     * decision stacked on the one being made. That stranded the case it
     * matters most for: a machine with no groups, where the chooser could only
     * say "go make one elsewhere".
     */
    it('can create a group without leaving the page', async () => {
      const user = userEvent.setup();
      const { onCreate } = setup();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      await user.click(await screen.findByRole('button', { name: /^make one$/i }));

      await user.type(screen.getByRole('textbox', { name: /new group name/i }), 'Fresh');
      await user.click(screen.getByRole('button', { name: /^create$/i }));

      await waitFor(() => {
        const posted = fetchMock.mock.calls.find(
          ([url, init]) => String(url).includes('/groups') && (init as RequestInit)?.method === 'POST',
        );
        expect(posted).toBeTruthy();
        expect(JSON.parse(String((posted![1] as RequestInit).body))).toMatchObject({ name: 'Fresh' });
      });

      // And the session lands in it: nobody names a group here for its own
      // sake, they name it to put this session in it.
      await user.type(screen.getByRole('textbox', { name: /what should the agent do/i }), 'go');
      await user.click(screen.getByRole('button', { name: /start this session/i }));
      expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ groupId: 'g-new' }));
    });

    it('offers New group alongside the groups that exist', async () => {
      install(mockFetch({ groups: [{ id: 'g1', name: 'IHub' }] }));
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      expect(await screen.findByRole('button', { name: 'IHub' })).toBeTruthy();
      expect(screen.getByRole('button', { name: /new group/i })).toBeTruthy();
    });

    /** A group called "" cannot be found again or told apart. */
    it('will not create a group with no name', async () => {
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      await user.click(await screen.findByRole('button', { name: /^make one$/i }));

      expect(
        (screen.getByRole('button', { name: /^create$/i }) as HTMLButtonElement).disabled,
      ).toBe(true);
    });

    /** Opening the name field by accident must cost nothing. */
    it('can back out of naming a group', async () => {
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      await user.click(await screen.findByRole('button', { name: /^make one$/i }));
      await user.click(screen.getByRole('button', { name: /^cancel$/i }));

      expect(screen.queryByRole('textbox', { name: /new group name/i })).toBeNull();
      const posted = fetchMock.mock.calls.filter(
        ([url, init]) => String(url).includes('/groups') && (init as RequestInit)?.method === 'POST',
      );
      expect(posted).toHaveLength(0);
    });

    // A machine with no groups says so rather than showing an empty strip.
    it('says when there are no groups to file into', async () => {
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      expect(await screen.findByText(/no groups yet/i)).toBeTruthy();
    });

    /** Two panels open at once would cover the composer entirely. */
    it('closes the folder chooser when the group chooser opens', async () => {
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /choose a folder/i }));
      // Asked of the chooser itself rather than of one of its three panels,
      // so this keeps testing "only one is open" no matter which panel leads.
      expect(screen.getByRole('button', { name: /close the folder chooser/i })).toBeTruthy();

      await user.click(screen.getByRole('button', { name: /choose a group/i }));
      expect(screen.queryByRole('button', { name: /close the folder chooser/i })).toBeNull();
    });
  });

  /**
   * The moving edge.
   *
   * Only the hook is checked here: jsdom does not run animations or resolve a
   * conic gradient, so whether the light actually travels is verified in a
   * real browser by home-composer-check.mjs. What this guards is that the
   * class is still applied, since the effect lives entirely in CSS keyed on it.
   */
  it('keeps the animated edge on the box', () => {
    setup();

    // The class the library's stylesheet keys on. Asserted here rather than
    // trusting the component, because losing the wrapper is exactly the kind
    // of change a refactor makes silently.
    const glow = document.body.querySelector('.ew-glow-edge');
    expect(glow, 'the composer should be wrapped in GlowEdge').toBeTruthy();

    // The surface inside it must be opaque, or the gradient floods the middle
    // of the box instead of tracing its edge. That is what `/40` did.
    const surface = glow?.firstElementChild as HTMLElement | null;
    expect(surface?.className).toContain('bg-bg');
    expect(surface?.className).not.toMatch(/bg-bg[a-z-]*\/\d/);
  });

  /**
   * The prompt survives a reload, like every other prompt box here.
   *
   * This one is the most exposed of them: it sits on the page you land on, so
   * a half-written task is one navigation away from being lost.
   */
  it('keeps a half-written prompt across a remount', async () => {
    const user = userEvent.setup();
    const { unmount } = (() => {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      return render(
        <QueryClientProvider client={client}>
          <HomeComposer onCreate={vi.fn()} creating={false} />
        </QueryClientProvider>,
      );
    })();

    await user.type(
      screen.getByRole('textbox', { name: /what should the agent do/i }),
      'half a thought',
    );
    unmount();

    setup();
    await waitFor(() =>
      expect(
        (screen.getByRole('textbox', { name: /what should the agent do/i }) as HTMLTextAreaElement)
          .value,
      ).toBe('half a thought'),
    );
  });

  it('says when starting the session failed', () => {
    setup({ error: "no such directory" });
    expect(screen.getByText(/no such directory/i)).toBeTruthy();
  });
});
