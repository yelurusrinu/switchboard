/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ResumeSessionPicker } from './ResumeSessionPicker';

/**
 * Resuming an existing session.
 *
 * The sidebar could already open any session, but only ones it happened to be
 * showing: it defaults to a recent window and caps at a page, which on a real
 * machine was 500 of 1,500. Finding anything older meant widening a filter and
 * scrolling. These pin the part that makes this different from browsing.
 */

const SESSIONS = [
  {
    sessionId: 'session_alpha_1',
    serverId: 'local',
    title: 'Refactor the parser',
    workingDir: '/work/alpha',
    project: 'alpha',
    state: 'IDLE',
    rawStatus: 'idle',
    transcriptBytes: 4096,
    archived: false,
    watched: false,
    freshness: 'LIVE',
  },
  {
    sessionId: 'session_beta_2',
    serverId: 'local',
    title: 'Old archived work',
    workingDir: '/work/beta',
    project: 'beta',
    state: 'IDLE',
    rawStatus: 'idle',
    transcriptBytes: 2048,
    archived: true,
    watched: false,
    freshness: 'LIVE',
  },
];

let lastUrl = '';

function mockFetch(items = SESSIONS) {
  return vi.fn(async (url: string) => {
    lastUrl = String(url);
    return new Response(
      JSON.stringify({ items, nextCursor: null, hasMore: false, total: items.length }),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    );
  });
}

function renderPicker(onResume = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ResumeSessionPicker onResume={onResume} />
    </QueryClientProvider>,
  );
  return onResume;
}

beforeEach(() => {
  lastUrl = '';
  window.localStorage.setItem('jcode-manager.token', 'test-token');
});

describe('ResumeSessionPicker', () => {
  it('lists sessions to pick from', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPicker();

    expect(await screen.findByText('Refactor the parser')).toBeTruthy();
    // The working directory is shown too: two sessions can share a name, and the
    // path is what tells them apart.
    expect(screen.getByText('/work/alpha')).toBeTruthy();
  });

  it('asks for every session, not the sidebar\'s filtered view', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPicker();
    await screen.findByText('Refactor the parser');

    // This is the whole point of the feature. The sidebar hides never-used
    // sessions and anything outside its recency window to stay readable; someone
    // who came here to resume has already decided which session they mean.
    expect(lastUrl).toContain('onlyActive=false');
    expect(lastUrl).not.toContain('sinceHours');
  });

  it('hides archived sessions, since restoring one is a different decision', async () => {
    vi.stubGlobal('fetch', mockFetch());
    renderPicker();
    await screen.findByText('Refactor the parser');

    expect(screen.queryByText('Old archived work')).toBeNull();
  });

  it('passes the search to the server rather than filtering a page', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    renderPicker();
    await screen.findByText('Refactor the parser');

    await user.type(screen.getByLabelText('Search sessions to resume'), 'parser');

    // Filtering client-side would only ever search the page already fetched,
    // which is exactly the limitation this feature exists to remove.
    await waitFor(() => expect(lastUrl).toContain('q=parser'));
  });

  it('resumes the session that was clicked', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    const onResume = renderPicker();

    await user.click(await screen.findByText('Refactor the parser'));

    // One click, no confirm step: picking from the list is the action.
    expect(onResume).toHaveBeenCalledWith('session_alpha_1');
  });

  it('says so when nothing matches, rather than showing an empty box', async () => {
    vi.stubGlobal('fetch', mockFetch([]));
    const user = userEvent.setup();
    renderPicker();

    await user.type(screen.getByLabelText('Search sessions to resume'), 'nothing');
    expect(await screen.findByText(/no session matches that/i)).toBeTruthy();
  });

  it('reports a failure to load instead of looking empty', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(
          JSON.stringify({
            error: { code: 'SERVER_NOT_FOUND', message: 'jcode is not reachable.', requestId: 'r' },
          }),
          { status: 503 },
        ),
      ),
    );
    renderPicker();

    expect(await screen.findByText(/not reachable/i)).toBeTruthy();
  });
});
