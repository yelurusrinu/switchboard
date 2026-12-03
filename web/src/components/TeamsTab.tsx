import { useState } from 'react';
import { Button, Chip, Dropdown, EmptyState, Input, Spinner, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, ApiError, type Team, type TeamMember } from '../lib/api';

/**
 * Teams: who works together, and with what rights.
 *
 * A team is not a session group. A group is a folder in the sidebar for
 * arranging sessions; a team is a set of people. They share a word in English
 * and nothing else, which is why the schema, the API and this screen all keep
 * them apart.
 *
 * The role lives on the membership rather than the account, and that is the
 * whole reason this screen exists: the same person can be a developer on one
 * team and an operator on another, which a single role on their account cannot
 * express.
 *
 * Administrators only, for a reason worth stating: membership decides who can
 * write where, so adding yourself to a team is granting yourself write access.
 * That is an access-control action wearing the clothes of an organisational
 * one.
 */

/**
 * The roles a membership can carry, described in the words the server enforces.
 *
 * Kept in step with the permission table by hand. A description that drifts
 * from the enforcement is worse than none, because it tells someone they are
 * granting less than they are.
 */
const TEAM_ROLES = [
  { value: 'developer', label: 'Developer', hint: 'Create and drive sessions. Writes files.' },
  { value: 'operator', label: 'Operator', hint: 'Watch and stop. Cannot send messages.' },
  { value: 'admin', label: 'Admin', hint: 'Everything, everywhere.' },
];

export function TeamsTab() {
  const queryClient = useQueryClient();
  const [selected, setSelected] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const teams = useQuery({ queryKey: ['teams'], queryFn: api.teams });
  const people = useQuery({ queryKey: ['users'], queryFn: api.users });

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['teams'] });
    void queryClient.invalidateQueries({ queryKey: ['team-members'] });
    // A membership change alters what the caller may do, so the answer to
    // "which teams am I in" is stale the moment one lands.
    void queryClient.invalidateQueries({ queryKey: ['my-teams'] });
  };

  const fail = (err: unknown) =>
    setError(err instanceof ApiError ? err.message : 'That did not work.');

  const createTeam = useMutation({
    mutationFn: (name: string) => api.createTeam(name),
    onSuccess: () => {
      setError(null);
      refresh();
    },
    onError: fail,
  });

  const deleteTeam = useMutation({
    mutationFn: (id: string) => api.deleteTeam(id),
    onSuccess: () => {
      setSelected(null);
      setError(null);
      refresh();
    },
    onError: fail,
  });

  if (teams.isLoading) {
    return (
      <div className="flex justify-center py-8">
        <Spinner size="sm" label="Loading teams" />
      </div>
    );
  }

  if (teams.isError) {
    return (
      <EmptyState
        title="Could not load the teams"
        description={
          teams.error instanceof ApiError ? teams.error.message : 'The request failed.'
        }
        action={<Button onClick={() => teams.refetch()}>Retry</Button>}
      />
    );
  }

  const items = teams.data?.items ?? [];

  return (
    <div className="space-y-4">
      <div>
        <h3 className="text-[13px] font-medium text-fg">Teams</h3>
        <p className="mt-0.5 text-[12px] text-fg-muted">
          A team is a set of people. Someone can be in several, with a different
          role in each.
        </p>
      </div>

      {items.length === 0 ? (
        <p className="text-[12px] text-fg-muted">
          No teams yet. Everyone works with the role on their account until one
          exists.
        </p>
      ) : (
        <ul className="space-y-1">
          {items.map((team) => (
            <TeamRow
              key={team.id}
              team={team}
              open={selected === team.id}
              onToggle={() => setSelected(selected === team.id ? null : team.id)}
              onDelete={() => deleteTeam.mutate(team.id)}
              deleting={deleteTeam.isPending}
              people={people.data?.items ?? []}
              onError={fail}
              onChanged={refresh}
            />
          ))}
        </ul>
      )}

      {error && (
        <p className="text-xs text-danger" role="alert">
          {error}
        </p>
      )}

      <NewTeamForm onCreate={(name) => createTeam.mutate(name)} creating={createTeam.isPending} />
    </div>
  );
}

function TeamRow({
  team,
  open,
  onToggle,
  onDelete,
  deleting,
  people,
  onError,
  onChanged,
}: {
  team: Team;
  open: boolean;
  onToggle: () => void;
  onDelete: () => void;
  deleting: boolean;
  people: { id: string; name: string; email?: string }[];
  onError: (err: unknown) => void;
  onChanged: () => void;
}) {
  /**
   * Members are fetched only while the row is open.
   *
   * One request per team on mount would be a request per team for a panel most
   * of which is collapsed, and the member list is the part that changes.
   */
  const members = useQuery({
    queryKey: ['team-members', team.id],
    queryFn: () => api.teamMembers(team.id),
    enabled: open,
  });

  const setMember = useMutation({
    mutationFn: ({ userId, role }: { userId: string; role: string }) =>
      api.setTeamMember(team.id, userId, role),
    onSuccess: () => {
      void members.refetch();
      onChanged();
    },
    onError,
  });

  const removeMember = useMutation({
    mutationFn: (userId: string) => api.removeTeamMember(team.id, userId),
    onSuccess: () => {
      void members.refetch();
      onChanged();
    },
    onError,
  });

  const current = members.data?.items ?? [];
  const currentIds = new Set(current.map((m) => m.userId));
  const addable = people.filter((p) => !currentIds.has(p.id));

  return (
    <li className="rounded-md border border-border">
      <div className="flex items-center gap-2 px-2 py-1.5">
        <button
          type="button"
          onClick={onToggle}
          aria-expanded={open}
          className="flex min-w-0 flex-1 items-center gap-2 text-left"
        >
          <UIcon
            name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'}
            size={14}
            className="shrink-0 text-fg-subtle"
            aria-hidden
          />
          <span className="min-w-0 truncate text-[13px] text-fg">{team.name}</span>
          <Chip size="sm" variant="soft">
            {team.memberCount} {team.memberCount === 1 ? 'person' : 'people'}
          </Chip>
        </button>
        <Button
          size="sm"
          variant="ghost"
          onClick={onDelete}
          disabled={deleting}
          title={`Delete ${team.name}`}
        >
          Delete
        </Button>
      </div>

      {open && (
        <div className="space-y-2 border-t border-border/70 px-2 py-2">
          {members.isLoading ? (
            <Spinner size="sm" label="Loading members" />
          ) : current.length === 0 ? (
            <p className="text-[12px] text-fg-muted">Nobody is in this team yet.</p>
          ) : (
            <ul className="space-y-1">
              {current.map((member) => (
                <MemberRow
                  key={member.userId}
                  member={member}
                  onRoleChange={(role) => setMember.mutate({ userId: member.userId, role })}
                  onRemove={() => removeMember.mutate(member.userId)}
                  busy={setMember.isPending || removeMember.isPending}
                />
              ))}
            </ul>
          )}

          {addable.length > 0 && (
            <AddMember
              people={addable}
              onAdd={(userId, role) => setMember.mutate({ userId, role })}
              busy={setMember.isPending}
            />
          )}
        </div>
      )}
    </li>
  );
}

function MemberRow({
  member,
  onRoleChange,
  onRemove,
  busy,
}: {
  member: TeamMember;
  onRoleChange: (role: string) => void;
  onRemove: () => void;
  busy: boolean;
}) {
  return (
    <li className="flex items-center gap-2">
      <span className="min-w-0 flex-1 truncate text-[12px] text-fg">
        {member.name || member.email || member.userId}
      </span>
      <Dropdown
        triggerSize="sm"
        className="w-[8.5rem] text-[12px]"
        value={member.role}
        onChange={onRoleChange}
        disabled={busy}
        options={TEAM_ROLES.map((r) => ({ value: r.value, label: r.label }))}
      />
      <Button size="sm" variant="ghost" onClick={onRemove} disabled={busy}>
        Remove
      </Button>
    </li>
  );
}

function AddMember({
  people,
  onAdd,
  busy,
}: {
  people: { id: string; name: string; email?: string }[];
  onAdd: (userId: string, role: string) => void;
  busy: boolean;
}) {
  const [userId, setUserId] = useState(people[0]?.id ?? '');
  // Operator, not developer: a role arrived at by not choosing one must be the
  // narrower. The server defaults the same way for the same reason.
  const [role, setRole] = useState('operator');

  return (
    <div className="flex items-center gap-2 border-t border-border/50 pt-2">
      <Dropdown
        triggerSize="sm"
        className="min-w-0 flex-1 text-[12px]"
        value={userId}
        onChange={setUserId}
        options={people.map((p) => ({ value: p.id, label: p.name || p.email || p.id }))}
      />
      <Dropdown
        triggerSize="sm"
        className="w-[8.5rem] text-[12px]"
        value={role}
        onChange={setRole}
        options={TEAM_ROLES.map((r) => ({ value: r.value, label: r.label }))}
      />
      <Button size="sm" onClick={() => userId && onAdd(userId, role)} disabled={busy || !userId}>
        Add
      </Button>
    </div>
  );
}

function NewTeamForm({
  onCreate,
  creating,
}: {
  onCreate: (name: string) => void;
  creating: boolean;
}) {
  const [name, setName] = useState('');

  return (
    <form
      className="flex items-center gap-2 border-t border-border/60 pt-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (!name.trim() || creating) return;
        onCreate(name.trim());
        setName('');
      }}
    >
      <Input
        value={name}
        onChange={(event) => setName(event.target.value)}
        placeholder="New team name"
        aria-label="New team name"
        className="min-w-0 flex-1"
      />
      <Button type="submit" size="sm" disabled={!name.trim() || creating}>
        {creating ? 'Creating…' : 'Create'}
      </Button>
    </form>
  );
}
