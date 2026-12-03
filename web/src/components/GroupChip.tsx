import { useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Input, Popover, UIcon } from '@equal-work/ui';
import { api, type InboxItem } from '../lib/api';
import { maybeAskWhyMoved } from '../lib/petWhy';

/*
 * The group and sub-group a message is filed under (a space and an issue on
 * the Inbox map), shown on its summary card: "HDFC › BGV document collection".
 * Click to change it (pick an existing group or sub-group, or type a new one)
 * or take it out of every group. What you choose is kept: later reads never
 * move it back.
 */

const UNSORTED = 'Not sorted yet';
const NO_GROUP = 'No group';

export function GroupChip({ item }: { item: InboxItem }) {
  const queryClient = useQueryClient();
  const f = item.space;
  // Why it is here: you moved it, one of your filters filed it, or it was a guess.
  const rules = useQuery({ queryKey: ['group-rules'], queryFn: api.groupRules, staleTime: 30_000, enabled: !!f?.ruleId });
  const byRule = f?.ruleId ? (rules.data?.rules ?? []).find((r) => r.id === f.ruleId) : undefined;
  const removed = !!f && !f.space && f.byPerson;
  const file = useMutation({
    mutationFn: (v: { space: string; issue: string }) => api.inboxFile(item.id, v.space, v.issue),
    // Moved by hand into a group: the pet asks why (once in a while), and the answer teaches that group.
    onSuccess: (_, v) => maybeAskWhyMoved({ itemId: item.id, title: item.title, sender: item.sender ?? '', space: v.space, issue: v.issue, was: item.space?.space ? { space: item.space.space, issue: item.space.issue } : null }),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    },
  });
  // Shown as the change goes through, not after the next read.
  const shown = file.isPending && file.variables ? { space: file.variables.space, issue: file.variables.issue } : f && f.space ? { space: f.space, issue: f.issue } : null;

  return (
    <Popover
      align="start"
      trigger={({ toggle, ref }) => (
        <button
          ref={ref as React.RefObject<HTMLButtonElement>}
          type="button"
          onClick={toggle}
          className="inline-flex max-w-full items-center gap-1 rounded-md border border-border/70 bg-bg/40 px-1.5 py-0.5 text-[11.5px] text-fg-muted hover:border-brand-500/50 hover:text-fg"
          title={f?.ruleId ? `Filed here by your filter${byRule ? ` ${byRule.filter}` : ''}. Move it and your pet will ask why.` : f?.byDesc ? 'Filed here because it fits what you wrote this group is for. Move it and your pet will ask why.' : shown ? 'Change the group, or remove it from the group' : 'Put it in a group'}
          data-testid="group-chip"
        >
          <UIcon name="solar:routing-2-linear" size={12} aria-hidden />
          {shown ? (
            <span className="truncate">
              <span className="font-medium text-fg">{shown.space}</span>
              {shown.issue && <span> › {shown.issue}</span>}
            </span>
          ) : (
            <span>{removed ? 'No group' : 'Add to a group'}</span>
          )}
          {f?.ruleId && <UIcon name="solar:filter-linear" size={11} className="text-brand-400" aria-label="Filed by your filter" data-testid="group-chip-rule" />}
          {!f?.ruleId && f?.byDesc && <UIcon name="solar:text-field-linear" size={11} className="text-brand-400" aria-label="Filed by this group's description" data-testid="group-chip-desc" />}
          <UIcon name="solar:alt-arrow-down-linear" size={11} aria-hidden />
        </button>
      )}
    >
      {(close) => (
        <GroupPicker
          current={shown}
          error={(file.error as Error | null)?.message}
          onPick={(space, issue) => (file.mutate({ space, issue }), close())}
          onRemove={shown ? () => (file.mutate({ space: '', issue: '' }), close()) : undefined}
        />
      )}
    </Popover>
  );
}

export function GroupPicker({
  current,
  error,
  onPick,
  onRemove,
}: {
  current: { space: string; issue: string } | null;
  error?: string;
  onPick: (space: string, issue: string) => void;
  onRemove?: () => void;
}) {
  const spaces = useQuery({ queryKey: ['inbox', 'spaces'], queryFn: () => api.inboxSpaces(), staleTime: 30_000 });
  const [space, setSpace] = useState(current?.space ?? '');
  const [issue, setIssue] = useState(current?.issue ?? '');
  const groups = useMemo(() => (spaces.data?.spaces ?? []).filter((s) => s.name !== UNSORTED && s.name !== NO_GROUP), [spaces.data]);
  const subs = useMemo(() => groups.find((g) => g.name.toLowerCase() === space.trim().toLowerCase())?.issues.map((i) => i.name) ?? [], [groups, space]);
  // Typing narrows the choices; untouched (still the current names) shows all.
  const matchGroups = groups.filter((g) => !space.trim() || space === current?.space || g.name.toLowerCase().includes(space.trim().toLowerCase())).slice(0, 10);
  const matchSubs = subs.filter((n) => !issue.trim() || issue === current?.issue || n.toLowerCase().includes(issue.trim().toLowerCase())).slice(0, 10);
  const can = space.trim().length > 0;
  const chip = (on: boolean) => `rounded-md px-2 py-0.5 text-[12px] ${on ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg'}`;

  return (
    <form
      className="w-[22rem] space-y-2 p-3"
      onSubmit={(e) => (e.preventDefault(), can && onPick(space.trim(), issue.trim()))}
      data-testid="group-picker"
    >
      <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
        Group
        <span className="mt-1 block normal-case tracking-normal">
          <Input inputSize="sm" autoFocus value={space} onChange={(e) => setSpace(e.target.value)} placeholder="Client, partner, team or project" data-testid="group-space" />
        </span>
      </label>
      {matchGroups.length > 0 && (
        <div className="flex flex-wrap gap-1" data-testid="group-options">
          {matchGroups.map((g) => (
            <button key={g.name} type="button" className={chip(g.name === space)} onClick={() => (setSpace(g.name), g.name !== space && setIssue(''))}>
              {g.name}
            </button>
          ))}
        </div>
      )}
      <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
        Sub-group <span className="normal-case tracking-normal text-fg-subtle">(optional)</span>
        <span className="mt-1 block normal-case tracking-normal">
          <Input inputSize="sm" value={issue} onChange={(e) => setIssue(e.target.value)} placeholder="The issue or workstream" data-testid="group-issue" />
        </span>
      </label>
      {matchSubs.length > 0 && (
        <div className="flex flex-wrap gap-1" data-testid="issue-options">
          {matchSubs.map((n) => (
            <button key={n} type="button" className={chip(n === issue)} onClick={() => setIssue(n)}>
              {n}
            </button>
          ))}
        </div>
      )}
      {error && <p className="text-[12px] text-danger" role="alert">{error}</p>}
      <div className="flex items-center gap-2 pt-1">
        {onRemove && (
          <Button type="button" size="sm" variant="ghost" onClick={onRemove} className="text-danger" data-testid="group-remove">
            Remove from group
          </Button>
        )}
        <span className="flex-1" />
        <Button type="submit" size="sm" disabled={!can} data-testid="group-save">
          {groups.some((g) => g.name.toLowerCase() === space.trim().toLowerCase()) || !can ? 'Move' : 'Create & move'}
        </Button>
      </div>
    </form>
  );
}

/**
 * "Move to group" for picked messages: the same picker, applied to each.
 * Remove takes them all out of their groups.
 */
export function BulkGroupButton({ ids, onDone }: { ids: string[]; onDone?: (label: string) => void }) {
  const queryClient = useQueryClient();
  const move = useMutation({
    mutationFn: async (v: { space: string; issue: string }) => {
      for (const id of ids) await api.inboxFile(id, v.space, v.issue);
      return v;
    },
    onSuccess: (v) => onDone?.(v.space ? `Moved ${ids.length} to ${v.space}${v.issue ? ` › ${v.issue}` : ''}` : `Took ${ids.length} out of their groups`),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
  });
  return (
    <Popover
      align="end"
      trigger={({ toggle, ref }) => (
        <button
          ref={ref as React.RefObject<HTMLButtonElement>}
          type="button"
          onClick={toggle}
          title="Move to a group"
          className="inline-flex h-6 shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-1 text-fg-muted hover:bg-bg-muted hover:text-fg"
          data-testid="bulk-group"
        >
          <UIcon name="solar:routing-2-linear" size={14} aria-hidden />
          {move.isPending ? 'Moving…' : 'Group'}
        </button>
      )}
    >
      {(close) => (
        <GroupPicker
          current={null}
          error={(move.error as Error | null)?.message}
          onPick={(space, issue) => (move.mutate({ space, issue }), close())}
          onRemove={() => (move.mutate({ space: '', issue: '' }), close())}
        />
      )}
    </Popover>
  );
}
