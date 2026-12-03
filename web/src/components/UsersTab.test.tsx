/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { UsersTab } from './UsersTab';
import type { User } from '../lib/api';

/**
 * Managing who can reach this Manager.
 *
 * The API has been complete for a long time and nothing rendered it, so adding
 * a second person meant curl. What matters here is not that a list renders but
 * that the irreversible things are hard to do by accident: a token shown once,
 * a delete that asks, and two ways to lock yourself out that are refused.
 */

const YOU: User = {
  id: 'usr_you',
  name: 'Bhargava',
  role: 'admin',
  createdAt: '2026-01-01T00:00:00Z',
};
const MATE: User = {
  id: 'usr_mate',
  name: 'Sam',
  role: 'operator',
  createdAt: '2026-01-02T00:00:00Z',
};
const OTHER_ADMIN: User = {
  id: 'usr_admin2',
  name: 'Ada',
  role: 'admin',
  createdAt: '2026-01-03T00:00:00Z',
};

let fetchMock: ReturnType<typeof vi.fn>;

function mockUsers(items: User[]) {
  fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      });
    if (String(url).includes('/users') && init?.method === 'POST') {
      const sent = JSON.parse(String(init.body));
      return json(
        { user: { id: 'usr_new', name: sent.name, role: sent.role, createdAt: 'now' }, token: 'tok_secret_123' },
        201,
      );
    }
    if (String(url).includes('/users') && init?.method === 'DELETE') {
      return json({ removed: true });
    }
    return json({ items });
  });
  vi.stubGlobal('fetch', fetchMock);
}

/*
 * The list comes from mockUsers, not from here.
 *
 * An earlier signature took the users as a parameter and ignored them, which
 * read as though `setup([A, B])` set the list when only `mockUsers` does. A
 * caller could have changed the array and watched nothing happen.
 */
function setup(currentUserId = YOU.id) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <UsersTab currentUserId={currentUserId} />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  mockUsers([YOU, MATE]);
  /*
   * `navigator.clipboard` is a getter in jsdom, so Object.assign throws. It
   * has to be redefined rather than set.
   */
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: { writeText: vi.fn().mockResolvedValue(undefined) },
  });
});

describe('the people who can reach this Manager', () => {
  it('lists everyone with the role each one holds', async () => {
    setup();
    expect(await screen.findByText('Bhargava')).toBeTruthy();
    expect(screen.getByText('Sam')).toBeTruthy();
    // The role is now a control rather than text, so it is read from the
    // select's value. Scoped to Sam's row, because the create form below has
    // its own role picker with the same option labels.
    const sam = screen.getByText('Sam').closest('li')!;
    const picker = within(sam).getByLabelText(/role for sam/i) as HTMLSelectElement;
    expect(picker.value).toBe('operator');
  });

  it('marks which one is you', async () => {
    setup();
    const you = (await screen.findByText('Bhargava')).closest('li')!;
    expect(within(you).getByText(/^you$/i)).toBeTruthy();
  });

  describe('adding someone', () => {
    /**
     * The token exists once. The server keeps only a hash, so a person who
     * dismisses this without copying has made an account nobody can use.
     */
    it('shows the sign-in token once, and says it cannot be shown again', async () => {
      const user = userEvent.setup();
      setup();

      await user.type(await screen.findByRole('textbox', { name: /name of the person/i }), 'Ada');
      await user.click(screen.getByRole('button', { name: /add person/i }));

      expect(await screen.findByText('tok_secret_123')).toBeTruthy();
      expect(screen.getByText(/cannot be shown again/i)).toBeTruthy();
    });

    /**
     * Dismissing is gated on copying, so the panel cannot be cleared by reflex
     * before the token is anywhere.
     */
    it('will not let the token be dismissed before it is copied', async () => {
      const user = userEvent.setup();
      setup();

      await user.type(await screen.findByRole('textbox', { name: /name of the person/i }), 'Ada');
      await user.click(screen.getByRole('button', { name: /add person/i }));
      await screen.findByText('tok_secret_123');

      expect((screen.getByRole('button', { name: /^done$/i }) as HTMLButtonElement).disabled).toBe(
        true,
      );

      await user.click(screen.getByRole('button', { name: /^copy$/i }));
      expect((screen.getByRole('button', { name: /^done$/i }) as HTMLButtonElement).disabled).toBe(
        false,
      );
    });

    /** Operator, not admin: the safe default on a machine that runs agents. */
    it('defaults to the least powerful useful role', async () => {
      const user = userEvent.setup();
      setup();

      await user.type(await screen.findByRole('textbox', { name: /name of the person/i }), 'Ada');
      await user.click(screen.getByRole('button', { name: /add person/i }));

      await waitFor(() => {
        const posted = fetchMock.mock.calls.find(
          ([, init]) => (init as RequestInit)?.method === 'POST',
        );
        expect(JSON.parse(String((posted![1] as RequestInit).body))).toEqual({
          name: 'Ada',
          role: 'operator',
        });
      });
    });

    /**
     * Each role says what it grants, before it is chosen.
     *
     * Granting more than intended is the failure this prevents, and the
     * descriptions have to move when the roles do: these asserted the previous
     * meanings, where operator was the write-capable role and viewer was the
     * read-only one. Developer is now the first and operator the second, so a
     * description left alone would have told an administrator they were
     * granting read access while granting write.
     */
    it('says what each role can do before it is chosen', async () => {
      setup();
      // The same hints now appear beside every existing person's role picker
      // as well as in this form, so both are matched rather than one.
      expect((await screen.findAllByText(/cannot manage people/i)).length).toBeGreaterThan(0);
      // The line that matters most: an operator cannot send a message, which
      // is how an agent writes files.
      expect(screen.getAllByText(/cannot send messages or create sessions/i).length).toBeGreaterThan(0);
    });

    it('will not add someone with no name', async () => {
      setup();
      expect(
        (await screen.findByRole('button', { name: /add person/i })) as HTMLButtonElement,
      ).toHaveProperty('disabled', true);
    });
  });

  describe('removing someone', () => {
    it('asks before removing anyone', async () => {
      const user = userEvent.setup();
      setup();

      const row = (await screen.findByText('Sam')).closest('li')!;
      await user.click(within(row).getByRole('button', { name: /remove/i }));

      expect(within(row).getByText(/remove\?/i)).toBeTruthy();
      const deletes = fetchMock.mock.calls.filter(
        ([, init]) => (init as RequestInit)?.method === 'DELETE',
      );
      expect(deletes).toHaveLength(0);
    });

    it('removes only once confirmed', async () => {
      const user = userEvent.setup();
      setup();

      const row = (await screen.findByText('Sam')).closest('li')!;
      await user.click(within(row).getByRole('button', { name: /remove/i }));
      await user.click(within(row).getByRole('button', { name: /^remove$/i }));

      await waitFor(() => {
        const del = fetchMock.mock.calls.find(
          ([, init]) => (init as RequestInit)?.method === 'DELETE',
        );
        expect(String(del![0])).toContain('usr_mate');
      });
    });

    it('can be talked out of it', async () => {
      const user = userEvent.setup();
      setup();

      const row = (await screen.findByText('Sam')).closest('li')!;
      await user.click(within(row).getByRole('button', { name: /remove/i }));
      await user.click(within(row).getByRole('button', { name: /^keep$/i }));

      const deletes = fetchMock.mock.calls.filter(
        ([, init]) => (init as RequestInit)?.method === 'DELETE',
      );
      expect(deletes).toHaveLength(0);
    });

    /**
     * The two ways to lock yourself out.
     *
     * The server refuses self-deletion, so that half is defence in depth. The
     * last-admin case it does NOT refuse: two admins can remove each other
     * down to one, and nothing stops that one going too, leaving an install
     * where user management is unreachable forever.
     */
    it('refuses to remove your own account, and says why', async () => {
      setup();
      const you = (await screen.findByText('Bhargava')).closest('li')!;

      expect(within(you).getByRole('button', { name: /remove/i })).toHaveProperty('disabled', true);
      expect(within(you).getByText(/cannot remove your own account/i)).toBeTruthy();
    });

    it('refuses to remove the only admin, and says what to do first', async () => {
      // Someone else is signed in, so the self-delete rule is not what stops it.
      mockUsers([YOU, MATE]);
      setup(MATE.id);

      const onlyAdmin = (await screen.findByText('Bhargava')).closest('li')!;
      expect(within(onlyAdmin).getByRole('button', { name: /remove/i })).toHaveProperty(
        'disabled',
        true,
      );
      expect(within(onlyAdmin).getByText(/make another admin first/i)).toBeTruthy();
    });

    /** With two admins, either can go: the install keeps one. */
    it('allows removing an admin when another remains', async () => {
      mockUsers([YOU, OTHER_ADMIN]);
      setup(YOU.id);

      const other = (await screen.findByText('Ada')).closest('li')!;
      expect(within(other).getByRole('button', { name: /remove/i })).toHaveProperty(
        'disabled',
        false,
      );
    });
  });

  /**
   * The desktop app trusts loopback and skips the login, so `/me` answers with
   * a synthetic account rather than a row in this table. No row is "you", and
   * the server's own self-delete rule cannot fire either, because that id
   * matches nothing.
   */
  describe('when signed in through local trust', () => {
    it('says so, rather than showing a list with nobody marked as you', async () => {
      setup('local-trust');

      expect(await screen.findByText(/signed in through local trust/i)).toBeTruthy();
      // And it says the consequence, not just the fact.
      expect(screen.getByText(/will not lock you out/i)).toBeTruthy();
    });

    it('marks nobody as you, because nobody is', async () => {
      setup('local-trust');
      await screen.findByText('Bhargava');
      expect(screen.queryByText(/^you$/i)).toBeNull();
    });

    /** The last-admin rule still applies: it does not depend on who is asking. */
    it('still refuses to remove the only admin', async () => {
      setup('local-trust');

      const onlyAdmin = (await screen.findByText('Bhargava')).closest('li')!;
      expect(within(onlyAdmin).getByRole('button', { name: /remove/i })).toHaveProperty(
        'disabled',
        true,
      );
    });
  });

  /** A failure has to be visible, or the list just sits there looking fine. */
  it('says when the server refused', async () => {
    const user = userEvent.setup();
    setup();
    await screen.findByText('Sam');

    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        // A message no static hint on the page also carries, so this proves
        // the SERVER's words were surfaced rather than matching our own copy.
        new Response(JSON.stringify({ error: { message: 'That user is already gone.' } }), {
          status: 400,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );

    const row = screen.getByText('Sam').closest('li')!;
    await user.click(within(row).getByRole('button', { name: /remove/i }));
    await user.click(within(row).getByRole('button', { name: /^remove$/i }));

    expect(await screen.findByText(/that user is already gone/i)).toBeTruthy();
  });
});

/**
 * Changing an existing person's role.
 *
 * Added after four people in one morning signed in through SSO, landed as
 * operators, were shared a session, and were refused the moment they tried to
 * send a message. The only fixes available were deleting the account, which
 * loses their sessions, or editing the database by hand.
 */
describe('changing a role', () => {
  it('offers a picker on everyone else, set to the role they hold', async () => {
    setup();
    const sam = (await screen.findByText('Sam')).closest('li')!;

    const picker = within(sam).getByLabelText(/role for sam/i) as HTMLSelectElement;
    expect(picker.value).toBe('operator');
    expect(within(sam).getByText(/cannot send messages or create sessions/i)).toBeTruthy();
  });

  it('sends the change to the server', async () => {
    const user = userEvent.setup();
    setup();
    const sam = (await screen.findByText('Sam')).closest('li')!;

    await user.selectOptions(within(sam).getByLabelText(/role for sam/i), 'developer');

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([url, init]) =>
          String(url).includes('/users/') &&
          String(url).endsWith('/role') &&
          (init as RequestInit | undefined)?.method === 'PATCH',
      );
      expect(call).toBeTruthy();
      expect(String((call![1] as RequestInit).body)).toContain('developer');
    });
  });

  /**
   * Your own row cannot be changed.
   *
   * The server refuses it as well, because demoting yourself is how an
   * administrator locks themselves out. A control that is simply absent
   * explains that before the click rather than after it.
   */
  it('does not offer the picker on your own row', async () => {
    setup();
    const you = (await screen.findByText('Bhargava')).closest('li')!;

    expect(within(you).queryByLabelText(/role for bhargava/i)).toBeNull();
    expect(within(you).getByText(/your account/i)).toBeTruthy();
  });
});
