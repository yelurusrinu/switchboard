import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Spinner, UIcon } from '@equal-work/ui';
import { api, type Task } from '../lib/api';

/**
 * The pet's Tasks tab: everything on your plate, in collapsible groups by project. Yours come
 * first, then the projects with the most recent activity. Inside a group the newest are on top.
 * "Needs you" is shown once in the header and as a mark on a row only when some tasks do not
 * (when every task needs you, the mark says nothing). Which groups are open is remembered.
 * Tick one to mark it done, add your own at the bottom, tap an agent's task to open its session
 * (your own have no session). Refreshes by itself while the tab is open.
 */

const FILTERS = [
  { id: 'open', label: 'Open', statuses: 'open' },
  { id: 'waiting', label: 'Waiting', statuses: 'waiting,blocked' },
  { id: 'done', label: 'Done', statuses: 'done' },
] as const;

type FilterId = (typeof FILTERS)[number]['id'];

export interface TaskGroup {
  key: string;
  label: string;
  yours: boolean;
  tasks: Task[];
  needsYou: number;
  latest: string;
}

/** Tasks grouped by project: yours first, then the most recently active; newest first inside each. */
export function groupTasks(items: Task[]): TaskGroup[] {
  const by = new Map<string, TaskGroup>();
  for (const t of items) {
    const yours = t.source === 'manual';
    const label = t.project || (yours ? 'My tasks' : 'Other');
    const g = by.get(label) ?? { key: label, label, yours: false, tasks: [], needsYou: 0, latest: '' };
    g.yours = g.yours || yours;
    g.tasks.push(t);
    if (t.needsYou) g.needsYou++;
    if ((t.updatedAt || '') > g.latest) g.latest = t.updatedAt || '';
    by.set(label, g);
  }
  const groups = [...by.values()];
  for (const g of groups) g.tasks.sort((a, b) => (b.updatedAt || '').localeCompare(a.updatedAt || ''));
  return groups.sort((a, b) => Number(b.yours) - Number(a.yours) || b.latest.localeCompare(a.latest) || a.label.localeCompare(b.label));
}

const OPEN_KEY = 'pet.tasks.open';
function loadOpen(): Record<string, boolean> {
  try {
    return JSON.parse(localStorage.getItem(OPEN_KEY) ?? '{}') as Record<string, boolean>;
  } catch {
    return {};
  }
}

/** The count the tab shows: tasks waiting on you. */
export function useTaskCount(enabled = true) {
  return useQuery({
    queryKey: ['pet-tasks', 'count'],
    queryFn: () => api.tasks({ status: 'open' }).then((r) => ({ open: r.counts.open ?? r.items.length, needsYou: r.counts.needsYou ?? 0 })),
    enabled,
    refetchInterval: 60000,
  });
}

export function TasksTab({ onOpen }: { onOpen: (task: Task) => void }) {
  const qc = useQueryClient();
  const [filter, setFilter] = useState<FilterId>('open');
  const [title, setTitle] = useState('');
  const [error, setError] = useState<string | null>(null);
  // Open or closed per group. A group never opened or closed by you: yours is open, the rest are closed.
  const [openMap, setOpenMap] = useState<Record<string, boolean>>(loadOpen);
  const list = useQuery({
    queryKey: ['pet-tasks', filter],
    queryFn: () => api.tasks({ status: FILTERS.find((f) => f.id === filter)!.statuses }),
    refetchInterval: 20000,
  });
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['pet-tasks'] });
    void qc.invalidateQueries({ queryKey: ['tasks'] });
  };
  const toggle = useMutation({
    mutationFn: (t: Task) => api.setTaskStatus(t.id, t.status === 'done' ? 'open' : 'done'),
    onSuccess: refresh,
    onError: (e) => setError((e as Error).message),
  });
  const add = useMutation({
    mutationFn: (text: string) => api.addTask('me', text),
    onSuccess: () => (setTitle(''), setError(null), refresh()),
    onError: (e) => setError((e as Error).message),
  });
  const groups = groupTasks(list.data?.items ?? []);
  const isOpen = (g: TaskGroup) => openMap[g.key] ?? g.yours;
  const setOpen = (next: Record<string, boolean>) => {
    setOpenMap(next);
    try {
      localStorage.setItem(OPEN_KEY, JSON.stringify(next));
    } catch {
      /* private mode: it just is not remembered */
    }
  };
  const allOpen = groups.length > 0 && groups.every(isOpen);
  const total = list.data?.items.length ?? 0;

  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="tasks-tab">
      <div className="flex items-center gap-1 px-3 py-1.5" role="group" aria-label="Show">
        {FILTERS.map((f) => (
          <button
            key={f.id}
            type="button"
            aria-pressed={filter === f.id}
            onClick={() => setFilter(f.id)}
            className={`rounded-full px-2.5 py-0.5 text-[11.5px] ${filter === f.id ? 'bg-brand-500/15 text-brand-600' : 'text-fg-muted hover:bg-bg-muted'}`}
            data-testid={`tasks-filter-${f.id}`}
          >
            {f.label}
          </button>
        ))}
        {groups.length > 1 && (
          <button
            type="button"
            onClick={() => setOpen(Object.fromEntries(groups.map((g) => [g.key, !allOpen])))}
            className="ml-auto rounded px-1.5 py-0.5 text-[11px] text-fg-muted hover:bg-bg-muted hover:text-fg"
            data-testid="tasks-toggle-all"
          >
            {allOpen ? 'Collapse all' : 'Expand all'}
          </button>
        )}
      </div>
      {error && <p className="px-3 pb-1 text-[11.5px] text-danger" role="alert" data-testid="tasks-error">{error}</p>}
      {list.isLoading ? (
        <div className="grid flex-1 place-items-center p-6" data-testid="tasks-loading"><Spinner /></div>
      ) : list.isError ? (
        <p className="p-4 text-[12.5px] text-danger" data-testid="tasks-load-error">Could not read your tasks.</p>
      ) : groups.length === 0 ? (
        <div className="grid flex-1 place-items-center p-6 text-center" data-testid="tasks-empty">
          <div>
            <div className="flex items-center justify-center gap-2">
              <span className="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-brand-500/15 text-brand-500">
                <UIcon name="solar:checklist-minimalistic-linear" size={16} aria-hidden />
              </span>
              <p className="text-[13.5px] font-medium text-fg">{filter === 'done' ? 'Nothing done yet' : 'Nothing waiting'}</p>
            </div>
            <p className="mt-1 text-[12.5px] text-fg-muted">Add one below, or ask the pet to.</p>
          </div>
        </div>
      ) : (
        <div className="min-h-0 flex-1 overflow-y-auto" data-testid="tasks-list">
          {groups.map((g) => {
            const open = isOpen(g);
            // The mark on a row only tells something when some tasks in the group do not need you.
            const markRows = g.needsYou > 0 && g.needsYou < g.tasks.length;
            return (
              <section key={g.key} className="border-t border-border/50 first:border-t-0" data-testid="tasks-group" data-group={g.label} data-open={open ? '1' : '0'}>
                <button
                  type="button"
                  aria-expanded={open}
                  onClick={() => setOpen({ ...openMap, [g.key]: !open })}
                  className="sticky top-0 z-10 flex w-full items-center gap-1.5 bg-bg-elevated/95 px-3 py-1.5 text-left backdrop-blur hover:bg-bg-muted/60"
                  data-testid="tasks-group-head"
                >
                  <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={13} className="shrink-0 text-fg-subtle" aria-hidden />
                  <span className="min-w-0 flex-1 truncate text-[12px] font-medium text-fg">{g.label}</span>
                  {g.needsYou > 0 && filter === 'open' && <span className="shrink-0 text-[10.5px] text-warning" data-testid="tasks-group-needs">{g.needsYou === g.tasks.length ? 'all need you' : `${g.needsYou} need you`}</span>}
                  <span className="shrink-0 rounded-full bg-bg-muted px-1.5 text-[10.5px] text-fg-muted" data-testid="tasks-group-count">{g.tasks.length}</span>
                </button>
                {open && (
                  <ul className="divide-y divide-border/40">
                    {g.tasks.map((t) => (
                      <li key={t.id} className="flex items-start gap-2 py-1.5 pl-7 pr-3" data-testid="tasks-item" data-needs-you={t.needsYou ? '1' : '0'}>
                        <input
                          type="checkbox"
                          checked={t.status === 'done'}
                          onChange={() => toggle.mutate(t)}
                          aria-label={t.status === 'done' ? `Reopen ${t.title}` : `Mark ${t.title} done`}
                          className="mt-1 h-3.5 w-3.5 shrink-0 accent-brand-500"
                          data-testid="tasks-check"
                        />
                        <button type="button" onClick={() => onOpen(t)} className="min-w-0 flex-1 text-left" data-testid="tasks-open">
                          <span className={`line-clamp-2 block text-[12.5px] leading-snug ${t.status === 'done' ? 'text-fg-subtle line-through' : 'text-fg'}`} title={t.title}>{t.title}</span>
                          <span className="mt-0.5 flex items-center gap-1.5 text-[11px] text-fg-subtle">
                            {markRows && t.needsYou && <span className="rounded bg-warning/15 px-1 font-medium text-warning">Needs you</span>}
                            {t.source !== 'manual' && t.sessionTitle && <span className="truncate">{t.sessionTitle}</span>}
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            );
          })}
        </div>
      )}
      <form
        className="flex items-center gap-1.5 border-t border-border/50 px-3 py-1.5"
        onSubmit={(e) => {
          e.preventDefault();
          if (title.trim() && !add.isPending) add.mutate(title.trim());
        }}
      >
        <input
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder={total ? `Add a task… (${total} ${filter})` : 'Add a task…'}
          aria-label="Add a task"
          maxLength={500}
          className="min-w-0 flex-1 rounded-lg border border-border/70 bg-bg px-2.5 py-1 text-[12.5px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          data-testid="tasks-add-input"
        />
        <button type="submit" disabled={!title.trim() || add.isPending} className="rounded-lg bg-brand-500 px-2.5 py-1 text-[12px] font-medium text-white disabled:opacity-40" data-testid="tasks-add">
          Add
        </button>
      </form>
    </div>
  );
}
