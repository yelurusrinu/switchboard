import { useState } from 'react';
import { Button, Chip, Input, Spinner, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, ApiError, type User } from '../lib/api';

/**
 * The people who can reach this Manager.
 *
 * The API for this has been complete for a long time — list, create, delete,
 * all with permissions enforced server-side — and nothing rendered it, so
 * adding a second person meant a POST with curl and copying a token out of the
 * response by hand. This is the last thing in the product that could only be
 * done from a terminal.
 *
 * Deliberately small. It is not an identity system: there are no groups, no
 * per-session grants, and no password reset, because the Manager has none of
 * those. What it has is a handful of accounts and three roles, and that is
 * what this shows.
 */

/**
 * What each role can actually do, in words.
 *
 * Taken from the permission table the server enforces rather than invented
 * here, because a description that drifts from the enforcement is worse than
 * no description: it tells someone they are granting less than they are.
 */
const ROLES: { value: string; label: string; hint: string }[] = [
  {
    value: 'admin',
    label: 'Admin',
    hint: 'Everything, including managing people, teams and this machine.',
  },
  {
    value: 'developer',
    label: 'Developer',
    hint: 'Create and drive sessions, and change files. Cannot manage people.',
  },
  {
    value: 'operator',
    label: 'Operator',
    /**
     * Worded to say what it is and what it is not.
     *
     * An operator cannot send a message, which is how files get written, so
     * this is read-only in the Manager. It is not yet a filesystem boundary:
     * every agent still runs as one unix user, and someone with a shell on the
     * machine is not constrained by any of this. Promising more than that here
     * would be the exact drift the note above warns about.
     */
    hint: 'Watch sessions and stop a running agent. Cannot send messages or create sessions.',
  },
];

function roleLabel(role: string): string {
  return ROLES.find((r) => r.value === role)?.label ?? role;
}

/**
 * What the currently selected role can do, in one line.
 *
 * Shown beside the control rather than only in the create form, because the
 * moment someone changes an existing person's role is exactly when they want
 * to know what they are granting. Empty for a role this list does not
 * describe, which is better than inventing a claim about it.
 */
function roleHint(role: string): string {
  return ROLES.find((r) => r.value === role)?.hint ?? '';
}

/**
 * The id the server reports when nobody signed in.
 *
 * The desktop app trusts loopback and skips the login, and `/me` then answers
 * with a synthetic account rather than a row from the table -- deliberately,
 * so nothing mistakes it for a real one. The consequence here is that no row
 * is "you", and the server's own "you cannot remove your own account" rule can
 * never fire either, because that id matches nothing.
 *
 * Said out loud on the page instead of quietly producing a list where every
 * account looks removable and one of them is the account you are using.
 */
const LOCAL_TRUST_ID = 'local-trust';

export function UsersTab({ currentUserId }: { currentUserId?: string }) {
  const queryClient = useQueryClient();
  const [error, setError] = useState<string | null>(null);
  /**
   * The one-time token for an account just created.
   *
   * Held here rather than in the row, because it exists exactly once: the
   * server stores only its hash, so if this is dismissed without being copied
   * the account is unreachable and has to be deleted and made again. That is
   * worth a panel that stays until acknowledged.
   */
  const [issued, setIssued] = useState<{ user: User; token: string } | null>(null);

  const users = useQuery({ queryKey: ['users'], queryFn: api.users });

  const failed = (err: unknown) =>
    setError(err instanceof ApiError ? err.message : 'That did not work.');

  const create = useMutation({
    mutationFn: ({ name, role }: { name: string; role: string }) => api.createUser(name, role),
    onSuccess: (result) => {
      setError(null);
      setIssued(result);
      void queryClient.invalidateQueries({ queryKey: ['users'] });
    },
    onError: failed,
  });

  /**
   * Changing a role, rather than deleting and recreating the account.
   *
   * The old answer to "this person needs to send messages now" was to remove
   * them and make a new account, which loses every session they own, or to
   * edit the database by hand. Both happened.
   */
  const setRole = useMutation({
    mutationFn: ({ id, role }: { id: string; role: string }) => api.setUserRole(id, role),
    onSuccess: () => {
      setError(null);
      void queryClient.invalidateQueries({ queryKey: ['users'] });
    },
    onError: failed,
  });

  const remove = useMutation({
    mutationFn: (id: string) => api.deleteUser(id),
    onSuccess: () => {
      setError(null);
      void queryClient.invalidateQueries({ queryKey: ['users'] });
    },
    onError: failed,
  });

  if (users.isLoading) {
    return (
      <div className="flex items-center justify-center py-10">
        <Spinner size="md" label="Loading people" />
      </div>
    );
  }

  const items = users.data?.items ?? [];
  const admins = items.filter((u) => u.role === 'admin').length;
  const localTrust = currentUserId === LOCAL_TRUST_ID;

  return (
    <div className="space-y-5">
      {issued && <IssuedToken issued={issued} onDismiss={() => setIssued(null)} />}

      <section className="space-y-3">
        <div>
          <h3 className="text-sm font-semibold text-fg">People</h3>
          <p className="mt-0.5 text-xs text-fg-muted">
            Everyone who can reach this Manager. Sessions are shared: an account is a way in, not
            a private workspace.
          </p>
          {localTrust && (
            /* Worth saying plainly: without it, every row looks equally
               removable and none of them is marked as the one you are using,
               which is confusing in exactly the situation where it matters. */
            <p className="mt-1.5 flex items-start gap-1.5 rounded bg-bg-subtle/60 px-2 py-1.5 text-xs text-fg-muted">
              <UIcon
                name="solar:shield-check-bold-duotone"
                size={14}
                className="mt-px shrink-0 text-fg-subtle"
                aria-hidden
              />
              <span>
                You are signed in through local trust rather than as one of these accounts, so
                none of them is marked as yours. Removing the account you use elsewhere will not
                lock you out of this window.
              </span>
            </p>
          )}
        </div>

        <ul className="space-y-2">
          {items.map((user) => (
            <UserRow
              key={user.id}
              user={user}
              isYou={user.id === currentUserId}
              /*
               * The last admin cannot be removed here.
               *
               * The server already refuses to let anyone delete their own
               * account, which covers the common case, but two admins can
               * still remove each other down to one and that one can be
               * removed by nobody -- leaving an install where user management
               * is unreachable forever. Hiding the control is not a
               * substitute for a server rule, and it is what stops a person
               * walking into it today.
               */
              lastAdmin={user.role === 'admin' && admins === 1}
              onRoleChange={(role) => setRole.mutate({ id: user.id, role })}
              changingRole={setRole.isPending && setRole.variables?.id === user.id}
              onRemove={() => remove.mutate(user.id)}
              removing={remove.isPending}
            />
          ))}
        </ul>

        {error && <p className="text-xs text-danger">{error}</p>}
      </section>

      <section className="space-y-3 border-t border-border pt-5">
        <h3 className="text-sm font-semibold text-fg">Add someone</h3>
        <NewUserForm onCreate={(name, role) => create.mutate({ name, role })} creating={create.isPending} />
      </section>
    </div>
  );
}

/**
 * The token, shown once because it exists once.
 *
 * The server keeps only a SHA-256 of it. Dismissing this without copying makes
 * the account unreachable, so it says so, and it does not disappear on its own.
 */
function IssuedToken({
  issued,
  onDismiss,
}: {
  issued: { user: User; token: string };
  onDismiss: () => void;
}) {
  const [copied, setCopied] = useState(false);

  return (
    <div className="space-y-2 rounded-lg border border-brand-500/40 bg-brand-500/10 p-3">
      <p className="flex items-center gap-2 text-sm font-medium text-fg">
        <UIcon name="solar:key-bold-duotone" size={16} className="text-brand-400" aria-hidden />
        {issued.user.name} can sign in with this token
      </p>
      <p className="text-xs text-fg-muted">
        Copy it now. Only a hash of it is stored, so it cannot be shown again — if it is lost the
        account has to be removed and made afresh.
      </p>
      <div className="flex items-center gap-1.5">
        <code className="min-w-0 flex-1 truncate rounded bg-bg/60 px-2 py-1 font-mono text-[12px] text-fg">
          {issued.token}
        </code>
        <Button
          size="sm"
          onClick={() => {
            void navigator.clipboard?.writeText(issued.token);
            setCopied(true);
          }}
        >
          {copied ? 'Copied' : 'Copy'}
        </Button>
        {/* Only offered once it has been copied, so the panel cannot be
            dismissed by reflex before the token is anywhere. */}
        <Button size="sm" variant="ghost" onClick={onDismiss} disabled={!copied}>
          Done
        </Button>
      </div>
    </div>
  );
}

function UserRow({
  user,
  isYou,
  lastAdmin,
  onRemove,
  removing,
  onRoleChange,
  changingRole,
}: {
  user: User;
  isYou: boolean;
  lastAdmin: boolean;
  onRemove: () => void;
  removing: boolean;
  onRoleChange: (role: string) => void;
  changingRole: boolean;
}) {
  const [confirming, setConfirming] = useState(false);
  // Two reasons, and they are different, so they get different words.
  const blocked = isYou
    ? 'You cannot remove your own account.'
    : lastAdmin
      ? 'The only admin cannot be removed; make another admin first.'
      : null;

  return (
    <li className="rounded-lg border border-border p-3">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <p className="flex items-center gap-1.5 text-sm font-medium text-fg">
            <span className="truncate">{user.name}</span>
            {isYou && (
              <Chip tone="brand" variant="soft" size="sm">
                You
              </Chip>
            )}
          </p>
          {/* The email only. The role used to live on this line too, and now
              that it is a control directly below, printing it here as well
              said the same word twice in two styles. */}
          {user.email ? (
            <p className="mt-0.5 truncate text-xs text-fg-muted">{user.email}</p>
          ) : null}
          {/**
           * The role as a control, not as a label.
           *
           * A native select rather than a menu: this is one field with three
           * values, it is keyboard-accessible without any work, and on a phone
           * it opens the platform picker. The hint below says what the chosen
           * role can actually do, because "Operator" means nothing to someone
           * who has not read the permission table.
           *
           * Your own row is read-only. The server refuses it too — demoting
           * yourself is how an admin locks themselves out — but a disabled
           * control explains that before the click rather than after it.
           */}
          {isYou ? (
            <p className="mt-1.5 text-xs text-fg-subtle">{roleLabel(user.role)} · your account</p>
          ) : (
            <div className="mt-1.5">
              <label className="sr-only" htmlFor={`role-${user.id}`}>
                Role for {user.name}
              </label>
              <select
                id={`role-${user.id}`}
                value={user.role}
                disabled={changingRole}
                onChange={(event) => onRoleChange(event.target.value)}
                className="rounded border border-border bg-bg px-1.5 py-0.5 text-xs text-fg disabled:opacity-50"
              >
                {ROLES.map((entry) => (
                  <option key={entry.value} value={entry.value}>
                    {entry.label}
                  </option>
                ))}
                {/* A role the server knows and this list does not — super_admin,
                    or one added later — would otherwise render as an empty
                    select and silently demote the account on any change. */}
                {!ROLES.some((entry) => entry.value === user.role) && (
                  <option value={user.role}>{roleLabel(user.role)}</option>
                )}
              </select>
              <span className="ml-2 text-xs text-fg-subtle">
                {changingRole ? 'Saving…' : roleHint(user.role)}
              </span>
            </div>
          )}
        </div>

        {confirming ? (
          <span className="flex shrink-0 items-center gap-1.5">
            <span className="text-xs text-fg-muted">Remove?</span>
            <button
              type="button"
              onClick={onRemove}
              disabled={removing}
              className="rounded px-1.5 py-0.5 text-xs font-medium text-danger hover:bg-danger/15"
            >
              {removing ? 'Removing…' : 'Remove'}
            </button>
            <button
              type="button"
              onClick={() => setConfirming(false)}
              className="rounded px-1.5 py-0.5 text-xs text-fg-muted hover:bg-bg-muted hover:text-fg"
            >
              Keep
            </button>
          </span>
        ) : (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => setConfirming(true)}
            disabled={Boolean(blocked)}
            // Says why, rather than presenting a dead control.
            title={blocked ?? `Remove ${user.name}`}
          >
            Remove
          </Button>
        )}
      </div>
      {blocked && <p className="mt-1 text-xs text-fg-subtle">{blocked}</p>}
    </li>
  );
}

function NewUserForm({
  onCreate,
  creating,
}: {
  onCreate: (name: string, role: string) => void;
  creating: boolean;
}) {
  const [name, setName] = useState('');
  // Operator, not admin: the safe default for someone being added to a machine
  // that runs agents with write access to real work.
  const [role, setRole] = useState('operator');

  return (
    <form
      className="space-y-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (!name.trim() || creating) return;
        onCreate(name.trim(), role);
        setName('');
        setRole('operator');
      }}
    >
      <Input
        value={name}
        onChange={(event) => setName(event.target.value)}
        placeholder="Name"
        aria-label="Name of the person to add"
      />

      <div role="radiogroup" aria-label="Role" className="space-y-1.5">
        {ROLES.map((entry) => (
          <label
            key={entry.value}
            className={[
              'flex cursor-pointer items-start gap-2 rounded-lg border p-2 transition-colors',
              role === entry.value
                ? 'border-brand-500/50 bg-brand-500/10'
                : 'border-border hover:bg-bg-subtle/60',
            ].join(' ')}
          >
            <input
              type="radio"
              name="role"
              value={entry.value}
              checked={role === entry.value}
              onChange={() => setRole(entry.value)}
              className="mt-0.5"
            />
            <span className="min-w-0">
              <span className="block text-[13px] font-medium text-fg">{entry.label}</span>
              {/* What it grants, said before the choice rather than discovered
                  when someone cannot do what they were asked to do. */}
              <span className="block text-xs text-fg-muted">{entry.hint}</span>
            </span>
          </label>
        ))}
      </div>

      <Button type="submit" size="sm" disabled={!name.trim() || creating}>
        {creating ? 'Adding…' : 'Add person'}
      </Button>
    </form>
  );
}
