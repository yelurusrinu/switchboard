/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ShareDialog } from './ShareDialog';

/**
 * Sharing a session.
 *
 * The behaviour that matters is not that a request is sent, but that the
 * dialog tells the truth about who currently has access: an entry that is
 * already shared must not look available, and a failure must say why.
 */

function mockFetch(
  routes: {
    shares?: { subjectKind: 'user' | 'team'; subjectId: string; subjectName?: string }[];
    users?: { id: string; name: string }[];
    teams?: { id: string; name: string }[];
    shareError?: string;
  } = {},
) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = String(url);
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      });

    if (path.includes('/share-subjects')) {
      return json({ users: routes.users ?? [], teams: routes.teams ?? [] });
    }
    if (path.includes('/shares')) {
      if (init?.method === 'POST' && routes.shareError) {
        return json({ error: { message: routes.shareError } }, 400);
      }
      if (init?.method === 'DELETE') return new Response(null, { status: 204 });
      return json({
        items: (routes.shares ?? []).map((share) => ({ sessionId: 's1', ...share })),
      });
    }
    return json({});
  });
}

function setup() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onClose = vi.fn();
  render(
    <QueryClientProvider client={client}>
      <ShareDialog sessionId="s1" open onClose={onClose} />
    </QueryClientProvider>,
  );
  return { onClose };
}

let fetchMock: ReturnType<typeof mockFetch>;
function install(mock: ReturnType<typeof mockFetch>) {
  fetchMock = mock;
  vi.stubGlobal('fetch', mock);
}

beforeEach(() => {
  install(mockFetch());
});

describe('sharing a session', () => {
  it('says what a share actually grants', async () => {
    setup();
    // The one thing someone must not have to guess. Without it, a share is
    // either assumed to be read-only when it is not, or the reverse.
    expect(await screen.findByText(/can read this session/i)).toBeTruthy();
    expect(screen.getByText(/cannot share it onwards/i)).toBeTruthy();
  });

  it('offers people and teams, and shares with one', async () => {
    install(
      mockFetch({
        users: [{ id: 'u2', name: 'Bob' }],
        teams: [{ id: 't1', name: 'Platform' }],
      }),
    );
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByRole('button', { name: /Bob/ }));

    const call = fetchMock.mock.calls.find(
      ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
    );
    expect(call).toBeTruthy();
    expect(JSON.parse(String((call?.[1] as RequestInit).body))).toEqual({
      subjectKind: 'user',
      subjectId: 'u2',
    });
  });

  it('does not offer to share again with someone who already has it', async () => {
    install(
      mockFetch({
        users: [{ id: 'u2', name: 'Bob' }],
        shares: [{ subjectKind: 'user', subjectId: 'u2', subjectName: 'Bob' }],
      }),
    );
    setup();

    // Listed, so the list does not reorder under the pointer, but not
    // clickable: sharing twice is a no-op the server accepts, and offering it
    // would suggest something is happening.
    const rows = await screen.findAllByRole('button', { name: /Bob/ });
    const addRow = rows.find((row) => row.textContent?.includes('shared'));
    expect(addRow).toBeTruthy();
    expect((addRow as HTMLButtonElement).disabled).toBe(true);
  });

  it('shows who it is shared with, and can withdraw', async () => {
    install(
      mockFetch({
        shares: [{ subjectKind: 'team', subjectId: 't1', subjectName: 'Platform' }],
      }),
    );
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByRole('button', { name: /stop sharing with Platform/i }));

    const call = fetchMock.mock.calls.find(
      ([, init]) => (init as RequestInit | undefined)?.method === 'DELETE',
    );
    expect(String(call?.[0])).toContain('/shares/team/t1');
  });

  it('says a team is a team, not only by its icon', async () => {
    install(
      mockFetch({
        shares: [{ subjectKind: 'team', subjectId: 't1', subjectName: 'Platform' }],
      }),
    );
    setup();
    // "Platform" could as easily be a person's name; a colour or glyph alone
    // does not answer that.
    const row = (await screen.findByText('Platform')).closest('li');
    expect(row?.textContent).toContain('team');
  });

  it('says why a share failed', async () => {
    install(
      mockFetch({
        users: [{ id: 'u2', name: 'Bob' }],
        shareError: 'No such person.',
      }),
    );
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByRole('button', { name: /Bob/ }));
    expect((await screen.findByRole('alert')).textContent).toMatch(/no such person/i);
  });

  it('says so plainly when there is nobody to share with', async () => {
    install(mockFetch());
    setup();
    // A single-person install. An empty box here reads as a failure to load.
    expect(await screen.findByText(/nobody else on this manager/i)).toBeTruthy();
  });
});
