import { PhoneBack } from '../lib/phoneBack';
import { VDots } from './VDots';
import { TaskBoard } from './TaskBoard';
import { TaskDrawer } from './TaskDrawer';
import { useAssistantProvider } from '../lib/assistant';
import { toolAction } from '../lib/tools';
import { useEffect, useMemo, useState } from 'react';
import { Button, Checkbox, Dropdown, Modal, RichTextEditor, Spinner, Tooltip, UIcon } from '@equal-work/ui';
import { htmlToText } from '../lib/compose';
import { installUndoKeys, pushUndo } from '../lib/undo';
import { UndoRedo } from './Inbox';
import { StateIndicator } from './StateIndicator';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type Task, type TaskList, type TaskStatus } from '../lib/api';

/**
 * Pending tasks (ROADMAP X1).
 *
 * One list of everything that is waiting on someone, fed by three sources the
 * server merges: the agent's own plan (its todo list), pending side-panel
 * pages, and tasks you add by hand. The server derives each task's status and
 * whether it makes its session "Needs you", so this file only presents and
 * acts, and the counts here cannot disagree with the session list's.
 *
 * Layout: the left bar lists projects, each opening to its sessions; the main
 * panel groups the filtered tasks project → session. Choosing a project or
 * session in the left bar is just a filter, so it composes with the rest.
 */

export const TASKS_QUERY_KEY = ['tasks'] as const;

export type TaskScope = { project?: string; session?: string };

const STATUS_FILTERS: { id: string; label: string; statuses: string }[] = [
  { id: 'open', label: 'Open', statuses: 'open' },
  { id: 'waiting', label: 'Waiting', statuses: 'waiting,blocked' },
  { id: 'done', label: 'Done', statuses: 'done' },
  { id: 'closed', label: 'Closed', statuses: 'closed' },
  { id: 'all', label: 'All', statuses: 'all' },
];

const SOURCE_LABEL: Record<string, string> = { plan: 'Agent plan', pending: 'Pending page', manual: 'Added by you' };

const AGE_FILTERS: { id: string; label: string; hours: number }[] = [
  { id: 'any', label: 'Any age', hours: 0 },
  { id: '1d', label: 'Last day', hours: 24 },
  { id: '7d', label: 'Last week', hours: 24 * 7 },
  { id: 'old', label: 'Older than a week', hours: -24 * 7 },
];

/** Every task the caller can see, any status, for the left bar and badge. */
export function useAllTasks() {
  return useQuery({
    queryKey: [...TASKS_QUERY_KEY, 'all'],
    queryFn: () => api.tasks({ status: 'all' }),
    refetchInterval: 20_000,
  });
}

/** Complete, close or reopen, with the lists refreshed after. */
/**
 * Changing tasks, undoably (⌘Z / ⇧⌘Z and the buttons by New task): each
 * change records what each task was before, so Undo puts them back.
 */
export function useUndoableTaskStatus() {
  const set = useSetTaskStatus();
  return (tasks: Task[], status: 'done' | 'closed' | 'open') => {
    const acting = tasks.filter((t) => t.status !== 'in_progress');
    if (!acting.length) return;
    const before = acting.map((t) => ({ id: t.id, status: (t.status === 'done' || t.status === 'closed' ? t.status : 'open') as 'done' | 'closed' | 'open' }));
    const apply = (list: { id: string; status: 'done' | 'closed' | 'open' }[]) => Promise.all(list.map((x) => set.mutateAsync(x)));
    void apply(acting.map((t) => ({ id: t.id, status })));
    const what = acting.length === 1 ? `“${acting[0].title.slice(0, 40)}”` : `${acting.length} tasks`;
    const verb = status === 'done' ? 'Completed' : status === 'closed' ? 'Closed' : 'Reopened';
    pushUndo({
      label: `${verb} ${what}`,
      undo: () => apply(before),
      redo: () => apply(acting.map((t) => ({ id: t.id, status }))),
    });
  };
}

export function useSetTaskStatus() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, status }: { id: string; status: 'done' | 'closed' | 'open' }) => api.setTaskStatus(id, status),
    onMutate: async ({ id, status }) => {
      // Optimistic, so ticking a box feels like ticking a box.
      await queryClient.cancelQueries({ queryKey: TASKS_QUERY_KEY });
      const next: TaskStatus = status === 'open' ? 'open' : status;
      queryClient.setQueriesData<TaskList>({ queryKey: TASKS_QUERY_KEY }, (data) =>
        data
          ? {
              ...data,
              items: data.items.map((t) =>
                t.id === id ? { ...t, status: next, needsYou: next === 'open' && t.needsYou } : t,
              ),
            }
          : data,
      );
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: TASKS_QUERY_KEY });
      // A session's "Needs you" follows its open tasks.
      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
    },
  });
}

/** jcode's readable middle segment ("dog" in session_dog_…), as the session list falls back to. */
function shortSessionName(id: string): string {
  const parts = id.split('_');
  return parts.length > 1 ? `Session ${parts[1]}` : id;
}

export function projectLabel(project: string): string {
  return project || 'No project';
}

/* ─────────────── Left bar ─────────────── */

export function TasksRail({
  scope,
  onScope,
  titleOf,
}: {
  scope: TaskScope;
  onScope: (scope: TaskScope) => void;
  /** The session's name as the session list shows it. */
  titleOf?: (sessionId: string) => string | undefined;
}) {
  const all = useAllTasks();
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const tree = useMemo(() => {
    const projects = new Map<string, { open: number; sessions: Map<string, { title: string; open: number }> }>();
    for (const t of all.data?.items ?? []) {
      let p = projects.get(t.project);
      if (!p) {
        p = { open: 0, sessions: new Map() };
        projects.set(t.project, p);
      }
      let s = p.sessions.get(t.sessionId);
      if (!s) {
        s = { title: titleOf?.(t.sessionId) || t.sessionTitle || shortSessionName(t.sessionId), open: 0 };
        p.sessions.set(t.sessionId, s);
      }
      if (t.status === 'open' || t.status === 'in_progress') {
        p.open++;
        s.open++;
      }
    }
    // Projects with open work first, then by name.
    return [...projects.entries()].sort((a, b) => (b[1].open > 0 ? 1 : 0) - (a[1].open > 0 ? 1 : 0) || a[0].localeCompare(b[0]));
  }, [all.data, titleOf]);
  const totalOpen = all.data?.counts.open ?? 0;

  const row = (selected: boolean) =>
    [
      'flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[13px] transition-colors',
      selected ? 'bg-brand-500/10 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg',
    ].join(' ');

  return (
    <nav aria-label="Tasks" className="min-h-0 flex-1 overflow-y-auto px-2 pb-2 pt-1" data-testid="tasks-rail">
      <p className="px-2 pb-2 pt-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Tasks</p>
      <button type="button" className={row(!scope.project && !scope.session)} onClick={() => onScope({})}>
        <UIcon name="solar:checklist-minimalistic-bold-duotone" size={16} aria-hidden />
        <span className="min-w-0 flex-1 truncate">All tasks</span>
        {totalOpen > 0 && <span className="text-[11px] tabular-nums text-fg-subtle">{totalOpen}</span>}
      </button>
      {all.isLoading && <Spinner size="sm" label="Reading tasks" />}
      <ul className="mt-1 space-y-0.5">
        {tree.map(([project, p]) => {
          const open = expanded[project] ?? scope.project === project;
          return (
            <li key={project || '(none)'}>
              <div className="flex items-center">
                <button
                  type="button"
                  aria-label={open ? 'Collapse' : 'Expand'}
                  aria-expanded={open}
                  onClick={() => setExpanded((e) => ({ ...e, [project]: !open }))}
                  className="grid h-6 w-5 shrink-0 place-items-center text-fg-subtle hover:text-fg"
                >
                  <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={12} aria-hidden />
                </button>
                <button
                  type="button"
                  className={row(scope.project === project && !scope.session)}
                  onClick={() => onScope({ project })}
                >
                  <UIcon name="solar:folder-bold-duotone" size={15} aria-hidden />
                  <span className="min-w-0 flex-1 truncate">{projectLabel(project)}</span>
                  {p.open > 0 && <span className="text-[11px] tabular-nums text-fg-subtle">{p.open}</span>}
                </button>
              </div>
              {open && (
                <ul className="ml-5 space-y-0.5">
                  {[...p.sessions.entries()].map(([sessionId, s]) => (
                    <li key={sessionId}>
                      <button
                        type="button"
                        className={row(scope.session === sessionId)}
                        onClick={() => onScope({ project, session: sessionId })}
                        title={s.title}
                      >
                        <span className="min-w-0 flex-1 truncate">{s.title}</span>
                        {s.open > 0 && <span className="text-[11px] tabular-nums text-fg-subtle">{s.open}</span>}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          );
        })}
      </ul>
    </nav>
  );
}

/* ─────────────── Main panel ─────────────── */

export function TasksPage({
  scope,
  onScope,
  onOpenSession,
  onOpenInboxItem,
  runtimeOf,
  titleOf,
}: {
  scope: TaskScope;
  onScope: (scope: TaskScope) => void;
  onOpenSession: (id: string) => void;
  /** Show one Inbox message (a task made from it links back). */
  onOpenInboxItem?: (item: import('../lib/api').InboxItem) => void;
  titleOf?: (sessionId: string) => string | undefined;
  /** The runtime of a session, when the session list knows it. */
  runtimeOf: (sessionId: string) => string | undefined;
}) {
  const [statusFilter, setStatusFilter] = useState('open');
  // The task whose details are open in the drawer (by id, so it stays live).
  const [openTaskId, setOpenTaskId] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const queryClient = useQueryClient();
  // List, board (columns by state) or lanes (board rows per project).
  // Remembered, since it is how you like to look at work, not a filter.
  const [view, setViewState] = useState<TaskView>(() => readTaskView());
  const setView = (next: TaskView) => {
    setViewState(next);
    try {
      window.localStorage.setItem(TASK_VIEW_KEY, next);
    } catch {
      /* storage refused */
    }
  };
  const boardLike = view !== 'list';
  const [source, setSource] = useState('');
  const [age, setAge] = useState('any');
  const [runtime, setRuntime] = useState('');
  const [text, setText] = useState('');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  // A board shows every state as a column, so it asks for all of them; the
  // state filter is the list's way of doing the same thing.
  const statuses = boardLike ? 'all' : (STATUS_FILTERS.find((f) => f.id === statusFilter)?.statuses ?? 'open');

  const query = useQuery({
    queryKey: [...TASKS_QUERY_KEY, 'list', statuses, scope.project ?? null, scope.session ?? null, source],
    queryFn: () =>
      api.tasks({
        status: statuses,
        session: scope.session,
        // An empty project is a real grouping ("No project"), filtered here.
        project: scope.project || undefined,
        source: source || undefined,
      }),
    refetchInterval: 20_000,
  });

  const items = useMemo(() => {
    const needle = text.trim().toLowerCase();
    const ageHours = AGE_FILTERS.find((a) => a.id === age)?.hours ?? 0;
    const now = Date.now();
    return (query.data?.items ?? []).filter((t) => {
      if (scope.project === '' && t.project !== '') return false;
      if (needle && !`${t.title} ${plainDetail(t.detail ?? '')} ${t.sessionTitle ?? ''}`.toLowerCase().includes(needle)) return false;
      if (runtime && (runtimeOf(t.sessionId) ?? 'jcode') !== runtime) return false;
      if (ageHours) {
        const hours = (now - new Date(t.createdAt).getTime()) / 3_600_000;
        if (ageHours > 0 && hours > ageHours) return false;
        if (ageHours < 0 && hours < -ageHours) return false;
      }
      return true;
    });
  }, [query.data, text, age, runtime, runtimeOf, scope.project]);

  const grouped = useMemo(() => {
    const projects = new Map<string, Map<string, Task[]>>();
    for (const t of items) {
      const sessions = projects.get(t.project) ?? new Map<string, Task[]>();
      projects.set(t.project, sessions);
      const list = sessions.get(t.sessionId) ?? [];
      sessions.set(t.sessionId, list);
      list.push(t);
    }
    return [...projects.entries()];
  }, [items]);

  // Ids the model named that are on this list (not ones the agent is on now).
  const knownTaskIds = (p: Record<string, unknown>, notRunning: boolean) => {
    const ids = (Array.isArray(p.ids) ? p.ids : []).map(String).filter((id) => items.some((t) => t.id === id && (!notRunning || t.status !== 'in_progress')));
    if (!ids.length) throw new Error('None of those tasks are here.');
    return ids;
  };
  const refreshTasks = () => void queryClient.invalidateQueries({ queryKey: ['tasks'] });
  useAssistantProvider({
    id: 'tasks',
    focus: () => items.find((t) => t.id === openTaskId)?.title,
    page: `Tasks${scope.project ? ` · ${scope.project}` : ''} (${boardLike ? view : statusFilter})`,
    suggestions: ['What needs me most?', 'Which tasks look stale?', 'Summarise open tasks by project'],
    context: () => ({
      tasks: items.slice(0, 300).map((t) => ({
        id: t.id,
        title: t.title.slice(0, 160),
        status: t.status,
        project: t.project,
        session: titleOf?.(t.sessionId) || t.sessionTitle,
        source: t.source,
        created: t.createdAt,
      })),
    }),
    actions: [
      // Server tools (MCP Phase 0), the same ones any MCP client gets.
      toolAction({
        type: 'tasks.complete',
        tool: 'tasks_complete',
        description: 'Mark tasks complete',
        params: { ids: 'task ids' },
        args: (p) => ({ ids: knownTaskIds(p, true) }),
        after: refreshTasks,
      }),
      toolAction({
        type: 'tasks.reopen',
        tool: 'tasks_reopen',
        description: 'Reopen finished or closed tasks',
        params: { ids: 'task ids' },
        args: (p) => ({ ids: knownTaskIds(p, false) }),
        after: refreshTasks,
      }),
      toolAction({
        type: 'tasks.add',
        tool: 'tasks_add',
        description: 'Add a task for the user (a to-do of their own), optionally with details',
        params: { title: 'short task title', detail: 'optional details' },
        args: (p) => {
          const title = String(p.title ?? '').trim();
          if (!title) throw new Error('A task needs a title.');
          return { title, detail: String(p.detail ?? '').trim() };
        },
        after: refreshTasks,
      }),
      {
        type: 'tasks.open',
        description: 'Show one task\'s details',
        params: { id: 'task id' },
        confirm: false,
        run: async (p) => {
          const id = String(p.id ?? '');
          if (!items.some((t) => t.id === id)) throw new Error('No such task here.');
          setOpenTaskId(id);
          return 'Opened';
        },
      },
      toolAction({
        type: 'tasks.close',
        tool: 'tasks_close',
        description: 'Close tasks (not doing them)',
        params: { ids: 'task ids' },
        args: (p) => ({ ids: knownTaskIds(p, true) }),
        after: refreshTasks,
      }),
    ],
  });

  // Running tasks cannot be selected: nothing bulk may do applies to them.
  const visibleIds = items.filter((t) => t.status !== 'in_progress').map((t) => t.id);
  const selectedVisible = visibleIds.filter((id) => selected.has(id));
  const allSelected = visibleIds.length > 0 && selectedVisible.length === visibleIds.length;
  const change = useUndoableTaskStatus();
  const bulk = (status: 'done' | 'closed' | 'open') => {
    change(items.filter((t) => selectedVisible.includes(t.id)), status);
    setSelected(new Set());
  };
  // ⌘Z / ⇧⌘Z on this page.
  useEffect(() => installUndoKeys(), []);

  const selectClass =
    'h-8 rounded-lg border border-border bg-bg-subtle/60 px-2 text-[12px] text-fg focus:border-brand-500/50 focus:outline-none';

  return (
    <div className="flex h-full min-h-0 flex-col" data-testid="tasks-page">
      <header className="border-b border-border/70 px-6 pb-3 pt-4" data-rail-clear>
        <div className="flex items-center gap-2">
          <PhoneBack />
          <UIcon name="solar:checklist-minimalistic-bold-duotone" size={18} className="text-fg-muted" aria-hidden />
          <h1 className="text-[15px] font-semibold text-fg">Tasks</h1>
          <span className="flex-1 order-last" />
          <span className="order-last"><UndoRedo /></span>
          <Button size="sm" variant="primary" className="order-last" onClick={() => setCreating(true)} data-testid="task-new">
            <UIcon name="solar:add-circle-linear" size={15} aria-hidden />
            New task
          </Button>
          {(scope.project !== undefined || scope.session) && (
            <button
              type="button"
              onClick={() => onScope({})}
              className="ml-1 inline-flex items-center gap-1 rounded-full border border-border/70 px-2 py-0.5 text-[11px] text-fg-muted hover:text-fg"
            >
              {scope.session
                ? (titleOf?.(scope.session) || query.data?.items.find((t) => t.sessionId === scope.session)?.sessionTitle || 'This session')
                : projectLabel(scope.project ?? '')}
              <UIcon name="solar:close-circle-linear" size={12} aria-hidden />
            </button>
          )}
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-2" role="toolbar" aria-label="Task filters">
          <div className="flex rounded-lg border border-border/70 p-0.5" role="radiogroup" aria-label="View">
            {TASK_VIEWS.map((v) => (
              <button
                key={v.id}
                type="button"
                role="radio"
                aria-checked={view === v.id}
                aria-label={v.label}
                title={v.hint}
                onClick={() => setView(v.id)}
                className={[
                  'flex items-center gap-1 rounded-md px-2 py-1 text-[12px] transition-colors',
                  view === v.id ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:text-fg',
                ].join(' ')}
              >
                <UIcon name={v.icon} size={14} aria-hidden />
                <span className="hidden lg:inline">{v.label}</span>
              </button>
            ))}
          </div>
          {!boardLike && (
          <div className="flex rounded-lg border border-border/70 p-0.5" role="radiogroup" aria-label="State">
            {STATUS_FILTERS.map((f) => (
              <button
                key={f.id}
                type="button"
                role="radio"
                aria-checked={statusFilter === f.id}
                onClick={() => {
                  setStatusFilter(f.id);
                  setSelected(new Set());
                }}
                className={[
                  'rounded-md px-2.5 py-1 text-[12px] transition-colors',
                  statusFilter === f.id ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:text-fg',
                ].join(' ')}
              >
                {f.label}
                {f.id === 'open' && (query.data?.counts.open ?? 0) > 0 && (
                  <span className="ml-1 tabular-nums text-fg-subtle">{query.data?.counts.open}</span>
                )}
              </button>
            ))}
          </div>
          )}
          <select aria-label="Source" value={source} onChange={(e) => setSource(e.target.value)} className={selectClass}>
            <option value="">Any source</option>
            <option value="plan">Agent plan</option>
            <option value="pending">Pending page</option>
            <option value="manual">Added by you</option>
          </select>
          <select aria-label="Age" value={age} onChange={(e) => setAge(e.target.value)} className={selectClass}>
            {AGE_FILTERS.map((a) => (
              <option key={a.id} value={a.id}>
                {a.label}
              </option>
            ))}
          </select>
          <select aria-label="Runtime" value={runtime} onChange={(e) => setRuntime(e.target.value)} className={selectClass}>
            <option value="">Any runtime</option>
            <option value="jcode">jcode</option>
            <option value="claude">Claude Code</option>
            <option value="codex">Codex</option>
          </select>
          <input
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder="Filter tasks"
            aria-label="Filter tasks"
            className={`${selectClass} min-w-40 flex-1 placeholder:text-fg-subtle`}
          />
        </div>
      </header>
      {creating && (
        <NewTaskDialog
          defaultProject={scope.project || ''}
          knownProjects={[...new Set((query.data?.items ?? []).map((t) => t.project).filter(Boolean))]}
          onClose={() => setCreating(false)}
        />
      )}

      {boardLike && !query.isLoading ? (
        <div className="min-h-0 flex-1 overflow-auto px-4 py-4">
          <TaskBoard
            tasks={items}
            mode={view === 'lanes' ? 'lanes' : 'board'}
            onOpenSession={onOpenSession}
            onOpenTask={(t) => setOpenTaskId(t.id)}
            titleOf={titleOf}
            projectLabel={projectLabel}
          />
        </div>
      ) : (
      <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
        <div className="mx-auto max-w-3xl">
          {query.isLoading ? (
            <Spinner size="sm" label="Reading tasks" />
          ) : items.length === 0 ? (
            <div className="py-16 text-center">
              <UIcon name="solar:check-circle-bold-duotone" size={36} className="mx-auto text-fg-subtle" aria-hidden />
              <p className="mt-3 text-[14px] text-fg">{statusFilter === 'open' ? 'Nothing waiting on you.' : 'No tasks match.'}</p>
              <p className="mt-1 text-[12px] text-fg-muted">
                Tasks come from agents&apos; plans left open after a turn, pending pages, and ones you add from a session&apos;s side panel.
              </p>
            </div>
          ) : (
            <>
              <div
                className={`sticky top-0 z-[2] mb-3 flex min-h-9 items-center gap-3 rounded-lg px-2 text-[12px] ${selectedVisible.length ? 'bg-brand-500/10 text-fg' : 'text-fg-muted'}`}
              >
                {selectedVisible.length > 0 ? (
                  <Checkbox
                    checked={allSelected}
                    indeterminate={!allSelected}
                    onChange={() => setSelected(allSelected ? new Set() : new Set(visibleIds))}
                    label={`${selectedVisible.length} selected`}
                  />
                ) : (
                  <>
                    <span>{items.length} tasks</span>
                    <button type="button" onClick={() => setSelected(new Set(visibleIds))} className="rounded-md px-1.5 py-0.5 text-fg-subtle hover:bg-bg-muted hover:text-fg" data-testid="tasks-select-mode" title="Select tasks to complete or close several at once (or ⌘-click a task)">
                      Select
                    </button>
                  </>
                )}
                {selectedVisible.length > 0 && (
                  <span className="ml-auto flex items-center gap-1.5" data-testid="tasks-bulk">
                    {statusFilter !== 'done' && (
                      <button type="button" onClick={() => bulk('done')} className="rounded-md border border-border px-2 py-0.5 hover:text-fg">
                        Complete
                      </button>
                    )}
                    {statusFilter !== 'closed' && (
                      <button type="button" onClick={() => bulk('closed')} className="rounded-md border border-border px-2 py-0.5 hover:text-fg">
                        Close
                      </button>
                    )}
                    {(statusFilter === 'done' || statusFilter === 'closed' || statusFilter === 'all') && (
                      <button type="button" onClick={() => bulk('open')} className="rounded-md border border-border px-2 py-0.5 hover:text-fg">
                        Reopen
                      </button>
                    )}
                    <button type="button" onClick={() => setSelected(new Set())} className="rounded-md px-2 py-0.5 text-fg-subtle hover:text-fg" data-testid="tasks-select-cancel">
                      Cancel
                    </button>
                  </span>
                )}
              </div>
              <div className="space-y-5">
                {grouped.map(([project, sessions]) => (
                  <section key={project || '(none)'} aria-label={projectLabel(project)}>
                    <h2 className="mb-1.5 flex items-center gap-1.5 text-[12px] font-medium uppercase tracking-wider text-fg-subtle">
                      <UIcon name="solar:folder-bold-duotone" size={14} aria-hidden />
                      {projectLabel(project)}
                    </h2>
                    <div className="space-y-3">
                      {[...sessions.entries()].map(([sessionId, tasks]) => (
                        <div key={sessionId} className="rounded-lg border border-border/60">
                          <button
                            type="button"
                            onClick={() => onOpenSession(sessionId)}
                            className="flex w-full items-center gap-2 border-b border-border/50 px-3 py-2 text-left text-[13px] font-medium text-fg hover:bg-bg-subtle/50"
                            title="Open session"
                          >
                            <span className="min-w-0 flex-1 truncate">{titleOf?.(sessionId) || tasks[0].sessionTitle || shortSessionName(sessionId)}</span>
                            <UIcon name="solar:arrow-right-up-linear" size={14} className="text-fg-subtle" aria-hidden />
                          </button>
                          <ul className="divide-y divide-border/40">
                            {tasks.map((task) => (
                              <TaskRow
                                key={task.id}
                                task={task}
                                onOpen={() => setOpenTaskId(task.id)}
                                selected={selected.has(task.id)}
                                selecting={selectedVisible.length > 0}
                                onSelect={(on) =>
                                  setSelected((prev) => {
                                    const next = new Set(prev);
                                    if (on) next.add(task.id);
                                    else next.delete(task.id);
                                    return next;
                                  })
                                }
                              />
                            ))}
                          </ul>
                        </div>
                      ))}
                    </div>
                  </section>
                ))}
              </div>
            </>
          )}
        </div>
      </div>
      )}
      <TaskDrawer
        task={(query.data?.items ?? []).find((t) => t.id === openTaskId) ?? null}
        onClose={() => setOpenTaskId(null)}
        sessionTitle={(() => {
          const t = (query.data?.items ?? []).find((x) => x.id === openTaskId);
          return t ? titleOf?.(t.sessionId) : undefined;
        })()}
        onOpenSession={(id) => {
          setOpenTaskId(null);
          onOpenSession(id);
        }}
        onOpenInboxItem={(item) => {
          setOpenTaskId(null);
          if (onOpenInboxItem) onOpenInboxItem(item);
          else onOpenSession(`inbox:${item.id}`);
        }}
      />
    </div>
  );
}

type TaskView = 'list' | 'board' | 'lanes';
const TASK_VIEW_KEY = 'jcode-manager.tasks.view';
const TASK_VIEWS: { id: TaskView; label: string; icon: string; hint: string }[] = [
  { id: 'list', label: 'List', icon: 'solar:list-bold-duotone', hint: 'Grouped by project and session, with bulk actions' },
  { id: 'board', label: 'Board', icon: 'solar:widget-4-bold-duotone', hint: 'Columns by state; drag to complete, close or reopen' },
  { id: 'lanes', label: 'By project', icon: 'solar:layers-minimalistic-bold-duotone', hint: 'Unfinished work, one row per project, most waiting on you first' },
];
function readTaskView(): TaskView {
  try {
    const saved = window.localStorage.getItem(TASK_VIEW_KEY);
    if (saved === 'board' || saved === 'lanes' || saved === 'list') return saved;
  } catch {
    /* storage refused */
  }
  return 'list';
}

const STATUS_CHIP: Partial<Record<TaskStatus, string>> = {
  in_progress: 'In progress',
  waiting: 'Waiting',
  blocked: 'Blocked',
  done: 'Done',
  closed: 'Closed',
};

/**
 * One task: a box to complete it, and a menu to close or reopen.
 *
 * `onSelect` is for bulk actions; without it (the session panel) the row is
 * just the task.
 */
export function TaskRow({
  task,
  selected,
  selecting,
  onSelect,
  onOpen,
  compact,
}: {
  task: Task;
  selected?: boolean;
  /** Some tasks are selected: every row shows its select box. */
  selecting?: boolean;
  onSelect?: (on: boolean) => void;
  /** Click the row to open its details. */
  onOpen?: () => void;
  compact?: boolean;
}) {
  const change = useUndoableTaskStatus();
  const [menu, setMenu] = useState(false);
  const finished = task.status === 'done' || task.status === 'closed';
  // The agent is on it now: shown running, and not the user's to tick or
  // close until the turn ends (the server refuses too).
  const running = task.status === 'in_progress';
  return (
    <li
      className={`group flex items-start gap-2 rounded-lg ${compact ? 'py-1.5' : 'px-3 py-2'} ${selected ? 'bg-brand-500/10' : ''}`}
      data-testid="task-row"
      data-selected={selected || undefined}
      // ⌘/Ctrl or Shift + click selects, as in Mail and Finder.
      onClickCapture={(e) => {
        if (onSelect && !running && (e.metaKey || e.ctrlKey || e.shiftKey)) {
          e.preventDefault();
          e.stopPropagation();
          onSelect(!selected);
        }
      }}
    >
      {onSelect && selecting && (
        <input
          type="checkbox"
          aria-label={`Select ${task.title}`}
          checked={!!selected}
          disabled={running}
          onChange={(e) => onSelect(e.target.checked)}
          className="mt-1 h-3.5 w-3.5 shrink-0 accent-brand-500"
          data-testid="task-select"
        />
      )}
      {running ? (
        <Tooltip content="The agent is working on this now" side="top">
          <span
            role="img"
            aria-label={`In progress: ${task.title}`}
            data-testid="task-running"
            className="mt-0.5 grid h-4 w-4 shrink-0 place-items-center"
          >
            <StateIndicator kind="running" size={14} />
          </span>
        </Tooltip>
      ) : (
        <Tooltip content={task.status === 'done' ? 'Mark not done' : 'Mark done'} side="top">
          <button
            type="button"
            role="checkbox"
            aria-checked={task.status === 'done'}
            aria-label={task.status === 'done' ? `Reopen ${task.title}` : `Complete ${task.title}`}
            onClick={() => change([task], task.status === 'done' ? 'open' : 'done')}
            className={[
              'mt-0.5 grid h-[18px] w-[18px] shrink-0 place-items-center rounded-full border-[1.5px] transition-colors',
              task.status === 'done'
                ? 'border-success bg-success text-white'
                : 'border-fg-subtle/60 text-transparent hover:border-success hover:bg-success/10 hover:text-success',
            ].join(' ')}
          >
            <UIcon name="solar:check-read-linear" size={12} aria-hidden />
          </button>
        </Tooltip>
      )}
      <div
        className={`min-w-0 flex-1 ${onOpen ? 'cursor-pointer' : ''}`}
        onClick={onOpen}
        onKeyDown={(e) => onOpen && (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onOpen())}
        role={onOpen ? 'button' : undefined}
        tabIndex={onOpen ? 0 : undefined}
        aria-label={onOpen ? `Details for ${task.title}` : undefined}
        data-testid={onOpen ? 'task-open' : undefined}
      >
        <p className={`text-[13px] leading-snug ${onOpen ? 'group-hover:text-brand-300 ' : ''}${finished ? 'text-fg-subtle line-through' : running ? 'font-medium text-fg' : 'text-fg'}`}>{task.title}</p>
        {!compact && task.detail && <p className="mt-0.5 line-clamp-2 text-[12px] text-fg-muted">{plainDetail(task.detail)}</p>}
        <p className="mt-0.5 flex flex-wrap gap-x-2 text-[11px] text-fg-subtle">
          <span>{SOURCE_LABEL[task.source] ?? task.source}</span>
          {task.owner && <span>· {task.owner}</span>}
          {STATUS_CHIP[task.status] && <span>· {STATUS_CHIP[task.status]}</span>}
          {task.closedBy && finished && <span>· by {task.closedBy === 'agent' ? 'the agent' : 'you'}</span>}
        </p>
      </div>
      <div className={`relative shrink-0 ${running ? 'invisible' : ''}`} aria-hidden={running || undefined}>
        <button
          type="button"
          disabled={running}
          aria-label={`More for ${task.title}`}
          aria-haspopup="menu"
          aria-expanded={menu}
          onClick={() => setMenu((m) => !m)}
          className="grid h-6 w-6 place-items-center rounded-md text-fg-subtle opacity-0 hover:bg-bg-muted hover:text-fg group-hover:opacity-100 focus:opacity-100 aria-expanded:opacity-100"
        >
          <VDots size={14} />
        </button>
        {menu && (
          <>
            <div className="fixed inset-0 z-10" onClick={() => setMenu(false)} aria-hidden />
            <div role="menu" className="absolute right-0 top-7 z-20 w-40 rounded-lg border border-border bg-bg-elevated p-1 text-[12px] shadow-lg">
              {task.status !== 'done' && (
                <MenuItem label="Complete" onClick={() => { change([task], 'done'); setMenu(false); }} />
              )}
              {task.status !== 'closed' && (
                <MenuItem label="Close (won't do)" onClick={() => { change([task], 'closed'); setMenu(false); }} />
              )}
              {finished && <MenuItem label="Reopen" onClick={() => { change([task], 'open'); setMenu(false); }} />}
            </div>
          </>
        )}
      </div>
    </li>
  );
}

function MenuItem({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button type="button" role="menuitem" onClick={onClick} className="block w-full rounded-md px-2.5 py-1.5 text-left text-fg-muted hover:bg-bg-muted hover:text-fg">
      {label}
    </button>
  );
}

/* ─────────────── Session side panel ─────────────── */

/**
 * The session's own tasks, at the top of its side panel: open ones, with a
 * way to add one, and the finished ones folded away.
 */
export function useSessionTasks(sessionId: string) {
  return useQuery({
    queryKey: [...TASKS_QUERY_KEY, 'session', sessionId],
    queryFn: () => api.tasks({ session: sessionId, status: 'all' }),
    refetchInterval: 20_000,
  });
}

export function SessionTasks({ sessionId }: { sessionId: string }) {
  const queryClient = useQueryClient();
  const query = useSessionTasks(sessionId);
  const [adding, setAdding] = useState(false);
  const [draft, setDraft] = useState('');
  const [showFinished, setShowFinished] = useState(false);
  const add = useMutation({
    mutationFn: (title: string) => api.addTask(sessionId, title),
    onSuccess: () => {
      setDraft('');
      void queryClient.invalidateQueries({ queryKey: TASKS_QUERY_KEY });
      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
    },
  });
  const items = query.data?.items ?? [];
  // What the agent is on first, then what is open, then what waits on others.
  const rank: Record<string, number> = { in_progress: 0, open: 1, waiting: 2, blocked: 2 };
  const active = items
    .filter((t) => t.status in rank)
    .sort((a, b) => rank[a.status] - rank[b.status]);
  const finished = items.filter((t) => t.status === 'done' || t.status === 'closed');

  return (
    <div className="space-y-1" data-testid="session-tasks">
      {active.length === 0 && !adding && <p className="text-[12px] text-fg-muted">No open tasks.</p>}
      {active.length > 0 && (
        <ul>
          {active.map((task) => (
            <TaskRow key={task.id} task={task} compact />
          ))}
        </ul>
      )}
      {adding ? (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (draft.trim()) add.mutate(draft.trim());
          }}
          className="flex gap-1.5"
        >
          <input
            autoFocus
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                setAdding(false);
                setDraft('');
              }
            }}
            placeholder="What needs doing?"
            aria-label="New task"
            className="h-7 min-w-0 flex-1 rounded-md border border-border bg-bg-subtle/60 px-2 text-[12px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          />
          <button type="submit" disabled={!draft.trim() || add.isPending} className="rounded-md bg-brand-500/15 px-2 text-[12px] text-fg disabled:opacity-50">
            Add
          </button>
        </form>
      ) : (
        <button
          type="button"
          onClick={() => setAdding(true)}
          className="inline-flex items-center gap-1 text-[12px] text-fg-muted hover:text-fg"
        >
          <UIcon name="solar:add-circle-linear" size={14} aria-hidden />
          Add task
        </button>
      )}
      {finished.length > 0 && (
        <div>
          <button
            type="button"
            onClick={() => setShowFinished((v) => !v)}
            className="text-[11px] text-fg-subtle hover:text-fg"
            aria-expanded={showFinished}
          >
            {showFinished ? 'Hide' : 'Show'} {finished.length} finished
          </button>
          {showFinished && (
            <ul>
              {finished.map((task) => (
                <TaskRow key={task.id} task={task} compact />
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * New task: a title, optional notes, and the project it belongs to (your
 * projects, the ones tasks already use, or "My tasks"). Filed on your own
 * list, so only you see it.
 */
export function NewTaskDialog({ defaultProject, knownProjects, onClose }: { defaultProject: string; knownProjects: string[]; onClose: () => void }) {
  const queryClient = useQueryClient();
  const projects = useQuery({ queryKey: ['projects'], queryFn: api.projects, staleTime: 5 * 60_000 });
  const names = useMemo(() => {
    // Your projects, favourites and recently opened first; scratch folders
    // from test runs (e2e-, cc-, tmp) are left out of the picker.
    const scratch = /^(e2e-|cc-|tmp|test-)/i;
    const mine = [...(projects.data?.items ?? [])]
      .sort((a, b) => Number(b.favorite) - Number(a.favorite) || (b.lastOpenedAt ?? '').localeCompare(a.lastOpenedAt ?? ''))
      .map((p) => p.name);
    const all = new Set<string>(['My tasks', ...knownProjects, ...mine].filter((n) => n === defaultProject || !scratch.test(n)));
    return [...all].filter(Boolean).sort((a, b) => (a === 'My tasks' ? -1 : b === 'My tasks' ? 1 : a.localeCompare(b)));
  }, [knownProjects, projects.data, defaultProject]);
  const [title, setTitle] = useState('');
  // The description, formatted (bold, lists, links), kept as HTML.
  const [detail, setDetail] = useState('');
  const [project, setProject] = useState(defaultProject || 'My tasks');
  const add = useMutation({
    // Empty formatting ("<p></p>") is no description.
    mutationFn: () => api.addTask('me', title.trim(), htmlToText(detail).trim() ? detail : '', project === 'My tasks' ? undefined : project),
    onSuccess: (task) => {
      void queryClient.invalidateQueries({ queryKey: TASKS_QUERY_KEY });
      const refresh = () => void queryClient.invalidateQueries({ queryKey: TASKS_QUERY_KEY });
      // Undo takes it off your list (closed); redo puts it back.
      pushUndo({
        label: `Added “${task.title.slice(0, 40)}”`,
        undo: async () => (await api.setTaskStatus(task.id, 'closed'), refresh()),
        redo: async () => (await api.setTaskStatus(task.id, 'open'), refresh()),
      });
      onClose();
    },
  });
  return (
    <Modal open onClose={onClose} title="New task" size="md">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (title.trim()) add.mutate();
        }}
        data-testid="task-new-form"
      >
        <input
          autoFocus
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="What needs doing?"
          aria-label="Title"
          maxLength={300}
          className="w-full rounded-lg border border-border/70 bg-bg px-3 py-2 text-[13.5px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
        />
        <div className="text-[12px] text-fg-muted">
          <p className="mb-1">Description</p>
          <div className="overflow-hidden rounded-lg border border-border/70 [&_.card]:rounded-none [&_.card]:border-0 [&_.card]:bg-transparent [&_.card]:shadow-none [&_.tiptap]:text-[13.5px]" data-testid="task-new-description">
            <RichTextEditor value={detail} onChange={setDetail} placeholder="Details, links, steps (optional)" toolbar="compact" allowMedia={false} allowFiles={false} allowImages={false} minHeight={110} maxHeight={320} />
          </div>
        </div>
        <div className="text-[12px] text-fg-muted" data-testid="task-new-project">
          <p className="mb-1">Project</p>
          <Dropdown
            searchable
            value={project}
            onChange={(v) => setProject(String(v))}
            options={names.map((n) => ({ value: n, label: n, group: n === 'My tasks' ? 'Personal' : 'Projects' }))}
            panelClassName="max-h-72"
          />
        </div>
        {add.error && <p className="text-[12px] text-danger" role="alert">{(add.error as Error).message}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <Button size="sm" variant="ghost" type="button" onClick={onClose}>Cancel</Button>
          <Button size="sm" variant="primary" type="submit" disabled={!title.trim() || add.isPending}>{add.isPending ? 'Adding…' : 'Add task'}</Button>
        </div>
      </form>
    </Modal>
  );
}

/** A description as one plain line for the list (formatted ones are HTML). */
export function plainDetail(detail: string): string {
  return /^\s*</.test(detail) ? htmlToText(detail).replace(/\s+/g, ' ').trim() : detail;
}

/** Your own tasks (added by you), not the agents' plans. */
export const myTask = (t: Task) => t.source === 'manual';
/** The folder a task of yours sits in. */
export const taskFolder = (t: Task) => t.project || 'My tasks';

/**
 * Tasks as an Inbox provider: your own tasks, one folder per project
 * ("My tasks" when it has none). Tick to finish, click for details, add one
 * with New task. Agent plans stay on the Tasks screen.
 */
export function MyTasks({ folder, onOpenInboxItem }: { folder?: string; onOpenInboxItem?: (item: import('../lib/api').InboxItem) => void }) {
  const all = useAllTasks();
  const [openId, setOpenId] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [showDone, setShowDone] = useState(false);
  const mine = (all.data?.items ?? []).filter((t) => myTask(t) && (!folder || taskFolder(t) === folder));
  const open = mine.filter((t) => t.status === 'open' || t.status === 'waiting' || t.status === 'blocked' || t.status === 'in_progress');
  const finished = mine.filter((t) => t.status === 'done');
  const byFolder = new Map<string, Task[]>();
  for (const t of open) byFolder.set(taskFolder(t), [...(byFolder.get(taskFolder(t)) ?? []), t]);
  const known = [...new Set((all.data?.items ?? []).filter(myTask).map((t) => t.project).filter(Boolean))];
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="my-tasks" role="region" aria-label="My tasks">
      <header className="flex items-center gap-3 border-b border-border/60 px-8 pb-4 pt-5 max-md:px-4 max-md:pt-[calc(0.75rem+var(--inset-top))]">
        <PhoneBack />
        <span className="grid h-10 w-10 shrink-0 place-items-center rounded-full bg-success/15">
          <UIcon name="solar:clipboard-list-bold-duotone" size={22} className="text-success" aria-hidden />
        </span>
        <div className="min-w-0 flex-1">
          <h2 className="text-[18px] font-semibold leading-tight text-fg">{folder || 'My tasks'}</h2>
          <p className="text-[12.5px] text-fg-muted">{open.length ? `${open.length} to do` : 'Nothing to do. Add one when something comes up.'}</p>
        </div>
        <Button size="sm" variant="primary" onClick={() => setCreating(true)} data-testid="my-task-new">
          <UIcon name="solar:add-circle-linear" size={14} aria-hidden />
          New task
        </Button>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
        {[...byFolder.entries()].sort(([a], [b]) => (a === 'My tasks' ? -1 : b === 'My tasks' ? 1 : a.localeCompare(b))).map(([name, list]) => (
          <section key={name} className="mb-5" data-testid="my-task-folder">
            {!folder && (
              <h3 className="mb-1 flex items-baseline gap-2 px-3 text-[12px] font-medium uppercase tracking-wider text-fg-subtle">
                {name}
                <span className="tabular-nums normal-case tracking-normal">{list.length}</span>
              </h3>
            )}
            <ul>{list.map((t) => <TaskRow key={t.id} task={t} onOpen={() => setOpenId(t.id)} />)}</ul>
          </section>
        ))}
        {finished.length > 0 && (
          <div>
            <button type="button" onClick={() => setShowDone((v) => !v)} className="px-3 text-[12px] text-fg-muted hover:text-fg">
              {showDone ? 'Hide done' : `Show ${finished.length} done`}
            </button>
            {showDone && <ul className="mt-1">{finished.map((t) => <TaskRow key={t.id} task={t} onOpen={() => setOpenId(t.id)} />)}</ul>}
          </div>
        )}
      </div>
      {creating && <NewTaskDialog defaultProject={folder && folder !== 'My tasks' ? folder : ''} knownProjects={known} onClose={() => setCreating(false)} />}
      <TaskDrawer
        task={mine.find((t) => t.id === openId) ?? null}
        onClose={() => setOpenId(null)}
        onOpenSession={() => setOpenId(null)}
        onOpenInboxItem={(item) => (setOpenId(null), onOpenInboxItem?.(item))}
      />
    </div>
  );
}
