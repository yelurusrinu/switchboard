import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SessionSearch, splitOnQuery } from './SessionSearch';

/**
 * Searching a session's files.
 *
 * The `@` picker already ranks file names; this answers "where is this called",
 * which is a different question and needs the file contents. The endpoint is
 * jcode-only, because the subprocess runtimes have no bridge to ask.
 */

function renderSearch(props: { sessionId?: string; runtime?: string } = {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <SessionSearch sessionId={props.sessionId ?? 's1'} runtime={props.runtime} />
    </QueryClientProvider>,
  );
}

function mockSearch(matches: unknown[], onCall?: (url: string) => void) {
  return vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    onCall?.(url);
    if (url.includes('/search')) {
      return new Response(JSON.stringify({ matches, query: 'x' }), { status: 200 });
    }
    if (url.includes('/file')) {
      return new Response(
        JSON.stringify({
          path: 'src/app.ts',
          content: 'first\nsecond\nthird',
          size: 18,
          truncated: false,
        }),
        { status: 200 },
      );
    }
    return new Response(JSON.stringify({}), { status: 200 });
  });
}

const match = {
  path: 'web/src/components/SessionDetail.tsx',
  line: 1435,
  column: 21,
  preview: '  const ordered = orderReasoning(',
};

beforeEach(() => {
  window.localStorage.setItem('jcode-manager.token', 'test-token');
});

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe('SessionSearch', () => {
  it('finds matches and shows where they are', async () => {
    vi.stubGlobal('fetch', mockSearch([match]));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'orderReasoning');

    // The file name leads; the directory is secondary. A list of hits in one
    // tree is unreadable when every row starts with the same forty characters.
    expect(await screen.findByText('SessionDetail.tsx')).toBeTruthy();
    expect(screen.getByText('web/src/components')).toBeTruthy();
    expect(screen.getByText(':1435')).toBeTruthy();
  });

  /*
   * The subprocess runtimes have no bridge, and the endpoint answers 501.
   * Rendering the box anyway would offer a search that always fails.
   */
  it.each(['codex', 'claude-code'])('says plainly that %s cannot be searched', async (runtime) => {
    const fetchMock = mockSearch([match]);
    vi.stubGlobal('fetch', fetchMock);
    renderSearch({ runtime });

    expect(screen.getByText(/only available for jcode sessions/i)).toBeTruthy();
    expect(screen.queryByLabelText('Find in files')).toBeNull();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('offers the search box for a jcode session', () => {
    vi.stubGlobal('fetch', mockSearch([]));
    renderSearch({ runtime: 'jcode' });

    expect(screen.getByLabelText('Find in files')).toBeTruthy();
  });

  // An empty box is not an empty state to apologise for.
  it('searches for nothing until something is typed', async () => {
    const fetchMock = mockSearch([match]);
    vi.stubGlobal('fetch', fetchMock);
    renderSearch();

    expect(screen.getByText(/Search this session/i)).toBeTruthy();
    await new Promise((resolve) => setTimeout(resolve, 400));
    expect(fetchMock).not.toHaveBeenCalled();
  });

  /*
   * Typing "session" would otherwise issue seven repository-wide searches,
   * six of them thrown away, each a full walk on the bridge.
   */
  it('issues one search for a burst of typing, not one per keystroke', async () => {
    const urls: string[] = [];
    vi.stubGlobal('fetch', mockSearch([match], (url) => urls.push(url)));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'session');
    await screen.findByText('SessionDetail.tsx');

    const searches = urls.filter((u) => u.includes('/search'));
    expect(searches.length).toBe(1);
    expect(searches[0]).toContain('q=session');
  });

  /*
   * A monorepo answers "where is this called" with hits from three packages
   * at once. The bridge scopes the walk to a subdirectory, verified against
   * the running one: a query that exists only under backend/ returns nothing
   * when scoped to web/src.
   */
  it('scopes the search to a folder when one is given', async () => {
    const urls: string[] = [];
    vi.stubGlobal('fetch', mockSearch([match], (url) => urls.push(url)));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Limit to a folder'), 'backend');
    await user.type(screen.getByLabelText('Find in files'), 'TranscriptBytes');
    await screen.findByText('SessionDetail.tsx');

    const search = urls.find((u) => u.includes('/search')) ?? '';
    expect(search).toContain('path=backend');
  });

  // Empty means the whole working directory, so no path is sent at all.
  it('searches everywhere when no folder is given', async () => {
    const urls: string[] = [];
    vi.stubGlobal('fetch', mockSearch([match], (url) => urls.push(url)));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'TranscriptBytes');
    await screen.findByText('SessionDetail.tsx');

    const search = urls.find((u) => u.includes('/search')) ?? '';
    expect(search).not.toContain('path=');
  });

  /*
   * Narrowing the folder without changing the query must re-run the search.
   * With the scope missing from the cache key, the first result set is served
   * again and the panel shows hits from a folder it was just told to exclude.
   */
  it('re-searches when only the folder changes', async () => {
    let scoped = false;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.includes('/search')) {
          scoped = url.includes('path=web%2Fsrc') || url.includes('path=web/src');
          return new Response(
            JSON.stringify({ matches: scoped ? [] : [match], query: 'x' }),
            { status: 200 },
          );
        }
        return new Response(JSON.stringify({}), { status: 200 });
      }),
    );
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'TranscriptBytes');
    await screen.findByText('SessionDetail.tsx');

    // Same query, narrower folder: the stale hit must go.
    await user.type(screen.getByLabelText('Limit to a folder'), 'web/src');
    await waitFor(() => expect(screen.queryByText('SessionDetail.tsx')).toBeNull());
    expect(await screen.findByText(/No matches for/)).toBeTruthy();
  });

  /*
   * Without the folder in the sentence, a scoped search that finds nothing
   * reads as though the text is nowhere in the project at all.
   */
  it('names the folder when a scoped search finds nothing', async () => {
    vi.stubGlobal('fetch', mockSearch([]));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Limit to a folder'), 'web/src');
    await user.type(screen.getByLabelText('Find in files'), 'absent');

    expect(await screen.findByText(/No matches for .*absent.* in web\/src\./)).toBeTruthy();
  });

  it('reports no matches once the search has actually run', async () => {
    vi.stubGlobal('fetch', mockSearch([]));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'nothingatall');
    expect(await screen.findByText(/No matches for/)).toBeTruthy();
  });

  it('says so when the search itself fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(JSON.stringify({ error: {} }), { status: 500 })),
    );
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'anything');
    expect(await screen.findByText(/could not be run/i)).toBeTruthy();
  });

  // A result list is small; the files behind it are not.
  it('reads a file only once its result is opened', async () => {
    const urls: string[] = [];
    vi.stubGlobal('fetch', mockSearch([match], (url) => urls.push(url)));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'orderReasoning');
    await screen.findByText('SessionDetail.tsx');
    expect(urls.some((u) => u.includes('/file'))).toBe(false);

    await user.click(screen.getByText('SessionDetail.tsx'));
    await waitFor(() => expect(urls.some((u) => u.includes('/file'))).toBe(true));
  });

  it('shows the file with line numbers when a result is opened', async () => {
    vi.stubGlobal('fetch', mockSearch([match]));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'orderReasoning');
    await user.click(await screen.findByText('SessionDetail.tsx'));

    expect(await screen.findByText('second')).toBeTruthy();
    expect(screen.getByText('2')).toBeTruthy();
  });

  /*
   * A viewer that silently shows part of a large file as though it were the
   * whole file is worse than one that says so.
   */
  it('says when a file was too large to read in full', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.includes('/search')) {
          return new Response(JSON.stringify({ matches: [match], query: 'x' }), { status: 200 });
        }
        return new Response(
          JSON.stringify({ path: 'big.log', content: 'start', size: 9e6, truncated: true }),
          { status: 200 },
        );
      }),
    );
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'orderReasoning');
    await user.click(await screen.findByText('SessionDetail.tsx'));

    expect(await screen.findByText(/too large to read in full/i)).toBeTruthy();
  });

  it('says when the file behind a result cannot be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.includes('/search')) {
          return new Response(JSON.stringify({ matches: [match], query: 'x' }), { status: 200 });
        }
        return new Response(JSON.stringify({ error: {} }), { status: 404 });
      }),
    );
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'orderReasoning');
    await user.click(await screen.findByText('SessionDetail.tsx'));

    expect(await screen.findByText(/could not be read/i)).toBeTruthy();
  });

  /*
   * Two matches on one line differ only by column, so path+line is not a key.
   * React does not throw on a duplicate key, it warns and then reuses state
   * between the rows, so the console is what actually catches this.
   */
  it('gives two matches on the same line distinct keys', async () => {
    const errors: string[] = [];
    vi.spyOn(console, 'error').mockImplementation((...args) => {
      errors.push(args.map(String).join(' '));
    });
    vi.stubGlobal('fetch', mockSearch([match, { ...match, column: 44 }]));
    const user = userEvent.setup();
    renderSearch();

    await user.type(screen.getByLabelText('Find in files'), 'orderReasoning');
    await waitFor(() => expect(screen.getAllByText('SessionDetail.tsx').length).toBe(2));

    expect(errors.filter((e) => /same key|duplicate key/i.test(e))).toEqual([]);
  });
});

/**
 * Marking the match inside the preview.
 *
 * Case-insensitive because the search is: highlighting only exact-case
 * occurrences leaves a row that plainly matched with nothing marked.
 */
describe('splitOnQuery', () => {
  it('splits around the match', () => {
    expect(splitOnQuery('a needle here', 'needle')).toEqual([
      { text: 'a ', hit: false },
      { text: 'needle', hit: true },
      { text: ' here', hit: false },
    ]);
  });

  it('marks every occurrence', () => {
    expect(splitOnQuery('x x', 'x').filter((p) => p.hit).length).toBe(2);
  });

  it('matches regardless of case, and keeps the text as written', () => {
    const parts = splitOnQuery('The Needle', 'needle');
    expect(parts.find((p) => p.hit)?.text).toBe('Needle');
  });

  it('leaves a line with no match in one piece', () => {
    expect(splitOnQuery('nothing here', 'absent')).toEqual([{ text: 'nothing here', hit: false }]);
  });

  it('treats an empty query as no match rather than matching everywhere', () => {
    expect(splitOnQuery('some text', '')).toEqual([{ text: 'some text', hit: false }]);
  });

  // Regex metacharacters are searched for literally: indexOf, not RegExp.
  it('handles a query with regex characters in it', () => {
    const parts = splitOnQuery('call foo(a) now', 'foo(a)');
    expect(parts.find((p) => p.hit)?.text).toBe('foo(a)');
  });

  it('reassembles into exactly the original text', () => {
    const text = 'The needle and the NEEDLE';
    expect(
      splitOnQuery(text, 'needle')
        .map((p) => p.text)
        .join(''),
    ).toBe(text);
  });
});
