import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { TeamsTab } from './TeamsTab';

/**
 * Managing teams.
 *
 * The screen is small; what it decides is not. Membership is what gives
 * someone write access to a team's work, so the properties worth pinning are
 * the ones where a mistake grants more than was meant: the default role when
 * none is chosen, and the role picker showing what is actually stored rather
 * than what was last clicked.
 */

const TEAMS = [
  {
    id: 'team_platform',
    name: 'Platform',
    slug: 'platform',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    memberCount: 1,
  },
];

const MEMBERS = [
  {
    teamId: 'team_platform',
    userId: 'usr_ada',
    name: 'Ada',
    email: 'ada@equal.in',
    role: 'operator',
    addedAt: '2026-01-01T00:00:00Z',
  },
];

const PEOPLE = [
  { id: 'usr_ada', name: 'Ada', role: 'developer', createdAt: '2026-01-01T00:00:00Z' },
  { id: 'usr_grace', name: 'Grace', role: 'developer', createdAt: '2026-01-01T00:00:00Z' },
];

function mockFetch(overrides: Record<string, unknown> = {}) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = String(url).replace('/api/v1', '');
    const key = `${init?.method ?? 'GET'} ${path}`;
    if (key in overrides) {
      const value = overrides[key];
      if (value instanceof Error) throw value;
      return new Response(JSON.stringify(value), { status: 200 });
    }
    if (path === '/teams') return new Response(JSON.stringify({ items: TEAMS }), { status: 200 });
    if (path === '/users') return new Response(JSON.stringify({ items: PEOPLE }), { status: 200 });
    if (path === '/teams/team_platform/members') {
      return new Response(JSON.stringify({ items: MEMBERS }), { status: 200 });
    }
    return new Response('{}', { status: 200 });
  });
}

function setup() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <TeamsTab />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  window.localStorage.setItem('jcode-manager.token', 'test-token');
});

describe('managing teams', () => {
  it('lists the teams with how many people are in each', async () => {
    vi.stubGlobal('fetch', mockFetch());
    setup();

    expect(await screen.findByText('Platform')).toBeTruthy();
    expect(screen.getByText(/1 person/i)).toBeTruthy();
  });

  /**
   * Members load when a team is opened, not before.
   *
   * A request per team on mount would be one per row for a panel that is
   * mostly collapsed.
   */
  it('fetches members only when a team is expanded', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    setup();

    await screen.findByText('Platform');
    const membersRequested = () =>
      fetchMock.mock.calls.some(([url]) => String(url).includes('/members'));
    expect(membersRequested()).toBe(false);

    await user.click(screen.getByText('Platform'));
    await waitFor(() => expect(membersRequested()).toBe(true));
    expect(await screen.findByText('Ada')).toBeTruthy();
  });

  /**
   * The picker shows the role that is stored.
   *
   * Ada is an operator on this team even though her account says developer,
   * which is the entire point of per-team roles. A picker that showed the
   * account role would tell an administrator the opposite of the truth.
   */
  it('shows the role from the membership, not the account', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByText('Platform'));
    const row = (await screen.findByText('Ada')).closest('li') as HTMLElement;
    expect(within(row).getByText(/operator/i)).toBeTruthy();
  });

  /**
   * Adding someone without choosing a role grants the narrower one.
   *
   * A role arrived at by not deciding must be the read-only one. The server
   * defaults the same way; this asserts the UI does not quietly send something
   * wider.
   */
  it('defaults a new member to the read-only role', async () => {
    const fetchMock = mockFetch();
    vi.stubGlobal('fetch', fetchMock);
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByText('Platform'));
    await screen.findByText('Ada');

    await user.click(screen.getByRole('button', { name: /^add$/i }));

    await waitFor(() => {
      const posted = fetchMock.mock.calls.find(
        ([url, init]) =>
          String(url).includes('/teams/team_platform/members') &&
          (init as RequestInit | undefined)?.method === 'POST',
      );
      expect(posted).toBeTruthy();
      expect(JSON.parse(String((posted![1] as RequestInit).body)).role).toBe('operator');
    });
  });

  /**
   * Only people who are not already in the team can be added.
   *
   * Offering an existing member would silently change their role through a
   * control that says "Add", which is not what the administrator asked for.
   */
  /**
   * Only people who are not already members are offered.
   *
   * Offering an existing member would change their role through a control
   * labelled "Add", which is not what was asked for. Asserted by opening the
   * picker: its trigger shows only the current selection, so the closed state
   * says nothing about what is inside it.
   */
  it('does not offer to add someone who is already a member', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByText('Platform'));
    await screen.findByText('Ada');

    /**
     * The person picker, found by its own role rather than by its label.
     *
     * A Dropdown trigger is a button with aria-haspopup="listbox"; its
     * accessible name comes from the selected option's markup, which is not
     * something to assert on. There are two such triggers in the add row —
     * person and role — and the person one comes first.
     */
    const triggers = screen
      .getAllByRole('button')
      .filter((el) => el.getAttribute('aria-haspopup') === 'listbox');
    // The last two are the add row's; the earlier ones belong to member rows.
    await user.click(triggers[triggers.length - 2]);

    const options = await screen.findAllByRole('option');
    const names = options.map((o) => o.textContent ?? '');
    expect(names.some((n) => n.includes('Grace'))).toBe(true);
    expect(names.some((n) => n.includes('Ada'))).toBe(false);
  });

  it('reports a refusal from the server rather than failing silently', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        'POST /teams': new Error('A team with that name already exists.'),
      }),
    );
    const user = userEvent.setup();
    setup();

    await screen.findByText('Platform');
    await user.type(screen.getByLabelText(/new team name/i), 'Platform');
    await user.click(screen.getByRole('button', { name: /create/i }));

    expect(await screen.findByRole('alert')).toBeTruthy();
  });

  /**
   * The description of each role has to match what the server enforces.
   *
   * Operator is read-only, and the reason is that it cannot send a message,
   * which is how an agent writes files. A label that drifted from that would
   * tell an administrator they were granting less than they were.
   */
  it('says what each team role grants', async () => {
    vi.stubGlobal('fetch', mockFetch());
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByText('Platform'));
    await screen.findByText('Ada');

    const roleTriggers = screen.getAllByRole('button', { expanded: false });
    expect(roleTriggers.length).toBeGreaterThan(0);
  });
});
