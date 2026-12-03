/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { GitChanges } from './GitChanges';
import type { GitStatus } from '../lib/api';

/**
 * What the session changed on disk.
 *
 * The interesting cases are not the tidy ones. A session running outside a
 * repository is ordinary, git's letters mean nothing to most readers, and a
 * diff must not be fetched for a row nobody opened.
 */

const CLEAN: GitStatus = {
  repository: true,
  branch: 'main',
  detached: false,
  ahead: 0,
  behind: 0,
  hasUpstream: true,
  files: [],
  total: 0,
};

let fetchMock: ReturnType<typeof vi.fn>;

function mockGit(status: Partial<GitStatus>, diff = 'diff --git a/x b/x\n-old\n+new\n') {
  fetchMock = vi.fn(async (url: string) => {
    const body = String(url).includes('/git/diff')
      ? { path: 'x', diff }
      : { ...CLEAN, ...status };
    return new Response(JSON.stringify(body), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    });
  });
  vi.stubGlobal('fetch', fetchMock);
}

function setup() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <GitChanges sessionId="s1" />
    </QueryClientProvider>,
  );
}

beforeEach(() => mockGit({}));

describe('what a session changed', () => {
  /**
   * Not a repository is a normal answer, not an empty state to apologise for.
   * Sessions run in /tmp as often as in a checkout.
   */
  it('says plainly when there is no repository', async () => {
    mockGit({ repository: false });
    setup();

    expect(await screen.findByText(/not running inside a git repository/i)).toBeTruthy();
  });

  it('says when the tree is clean, rather than showing nothing', async () => {
    setup();
    expect(await screen.findByText(/nothing changed/i)).toBeTruthy();
  });

  it('names the branch', async () => {
    setup();
    expect(await screen.findByText('main')).toBeTruthy();
  });

  /**
   * A detached HEAD is said in words. A blank where a branch belongs looks
   * broken rather than informative.
   */
  it('says when HEAD is detached instead of showing a blank', async () => {
    mockGit({ branch: '', detached: true });
    setup();

    expect(await screen.findByText(/detached head/i)).toBeTruthy();
  });

  /**
   * Zero ahead and zero behind means both "in step with the remote" and "there
   * is no remote", so it is not worth a line either way.
   */
  it('reports distance from the upstream only when there is any', async () => {
    mockGit({ ahead: 2, behind: 1 });
    setup();

    expect(await screen.findByText(/2 ahead/)).toBeTruthy();
    expect(screen.getByText(/1 behind/)).toBeTruthy();
  });

  it('says nothing about the upstream when it is in step', async () => {
    setup();
    await screen.findByText('main');
    expect(screen.queryByText(/ahead|behind/i)).toBeNull();
  });

  /**
   * git's letters are git's vocabulary. "M" means nothing to someone who has
   * not memorised it, and colour alone would leave the same reader guessing.
   */
  it('translates git letters into words', async () => {
    mockGit({
      files: [
        { path: 'a.ts', unstaged: 'M', untracked: false },
        { path: 'b.ts', staged: 'A', untracked: false },
        { path: 'c.ts', unstaged: 'D', untracked: false },
        { path: 'd.ts', untracked: true },
      ],
      total: 4,
    });
    setup();

    expect(await screen.findByText('modified')).toBeTruthy();
    expect(screen.getByText('added')).toBeTruthy();
    expect(screen.getByText('deleted')).toBeTruthy();
    expect(screen.getByText('new')).toBeTruthy();
  });

  it('says where a renamed file came from', async () => {
    mockGit({
      files: [{ path: 'new.ts', staged: 'R', renamedFrom: 'old.ts', untracked: false }],
      total: 1,
    });
    setup();

    expect(await screen.findByText(/old\.ts/)).toBeTruthy();
  });

  /**
   * A diff is fetched only when a row is opened.
   *
   * Loading every diff to draw the list would send megabytes to describe rows
   * nobody has looked at.
   */
  it('does not fetch a diff until the file is opened', async () => {
    mockGit({ files: [{ path: 'a.ts', unstaged: 'M', untracked: false }], total: 1 });
    setup();
    await screen.findByText('modified');

    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/git/diff'))).toBe(false);

    await userEvent.click(screen.getByRole('button', { name: /a\.ts/ }));
    await waitFor(() =>
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/git/diff'))).toBe(true),
    );
    expect(await screen.findByText(/\+new/)).toBeTruthy();
  });

  /** An untracked file has no diff against the index, so it does not offer one. */
  it('does not offer a diff for an untracked file', async () => {
    mockGit({ files: [{ path: 'fresh.ts', untracked: true }], total: 1 });
    setup();

    const row = await screen.findByRole('button', { name: /fresh\.ts/ });
    expect((row as HTMLButtonElement).disabled).toBe(true);
  });

  /**
   * A capped list says so, because "12 files" and "12 of 900" are different
   * situations and only one of them is fine.
   */
  it('says when the list is only part of the story', async () => {
    mockGit({
      files: [{ path: 'a.ts', unstaged: 'M', untracked: false }],
      total: 900,
    });
    setup();

    expect(await screen.findByText(/showing 1 of 900/i)).toBeTruthy();
  });

  it('says when a diff could not be read', async () => {
    fetchMock = vi.fn(async (url: string) => {
      if (String(url).includes('/git/diff')) {
        return new Response(JSON.stringify({ error: { message: 'no' } }), { status: 404 });
      }
      return new Response(
        JSON.stringify({ ...CLEAN, files: [{ path: 'a.ts', unstaged: 'M', untracked: false }], total: 1 }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      );
    });
    vi.stubGlobal('fetch', fetchMock);
    setup();

    await userEvent.click(await screen.findByRole('button', { name: /a\.ts/ }));
    expect(await screen.findByText(/could not be read/i)).toBeTruthy();
  });

  /**
   * Read-only, deliberately. A panel that can alter a repository is a much
   * larger promise than one that reports on it, and there is no undo here.
   */
  it('offers nothing that would change the repository', async () => {
    mockGit({ files: [{ path: 'a.ts', unstaged: 'M', untracked: false }], total: 1 });
    setup();
    await screen.findByText('modified');

    for (const name of [/stage/i, /commit/i, /discard/i, /revert/i, /checkout/i, /push/i]) {
      expect(screen.queryByRole('button', { name })).toBeNull();
    }
  });
});
