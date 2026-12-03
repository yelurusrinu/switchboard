import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, type Routine, type RoutineRun, type RoutineRunState } from '../lib/api';

/**
 * Executions: every time a routine took a message, newest first, and how it ended.
 *
 * A record of what happened, not of what exists: runs of a routine you later deleted stay, shown as "A deleted
 * routine". Filter by routine or by how it ended; page with "Show more". Each row opens the message, and the
 * agent's session where the agent's report is.
 */
const STATE: Record<RoutineRunState, { label: string; tone: string }> = {
  applied: { label: 'Done', tone: 'text-success' },
  running: { label: 'Working on it', tone: 'text-brand-400' },
  draft_ready: { label: 'Draft ready', tone: 'text-success' },
  no_draft: { label: 'Finished, no draft', tone: 'text-warning' },
  reported: { label: 'Reported back', tone: 'text-success' },
  failed: { label: 'Could not start', tone: 'text-danger' },
  timed_out: { label: 'Did not finish', tone: 'text-danger' },
};
const PAGE = 25;

/** "12 s", "3 min", "2 h 5 min": how long a run took, or that it is still going. */
export function took(r: Pick<RoutineRun, 'startedAt' | 'finishedAt'>): string {
  const a = new Date(r.startedAt).getTime();
  if (!r.finishedAt) return 'still going';
  const b = new Date(r.finishedAt).getTime();
  if (!Number.isFinite(a) || !Number.isFinite(b) || b < a) return '';
  const s = Math.round((b - a) / 1000);
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min`;
  return `${Math.floor(m / 60)} h ${m % 60} min`;
}

const when = (iso: string) => {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleString(undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
};

type Hooks = { __openSession?: (id: string) => void; __openInboxItem?: (id: string, then?: string) => void };
const hooks = () => window as unknown as Hooks;

export function RoutineExecutions({ routines }: { routines: Routine[] }) {
  const [routine, setRoutine] = useState('');
  const [state, setState] = useState('');
  const [pages, setPages] = useState(1);
  const key = ['routine-runs', routine, state, pages];
  const q = useQuery({
    queryKey: key,
    queryFn: () => api.routineRuns({ routine, state, limit: PAGE * pages }),
    refetchInterval: 10_000,
  });
  const runs = q.data?.runs ?? [];
  const total = q.data?.total ?? 0;
  const nameOf = (r: RoutineRun) => r.routineName || routines.find((x) => x.id === r.routineId)?.name || 'A deleted routine';
  return (
    <div className="space-y-2" data-testid="routine-executions">
      <div className="flex flex-wrap items-center gap-2">
        <h4 className="text-[12.5px] font-medium text-fg">Executions</h4>
        <span className="text-[11.5px] text-fg-subtle" data-testid="exec-count">{total === 1 ? '1 run' : `${total} runs`}</span>
        <span className="flex-1" />
        <select aria-label="Routine" value={routine} onChange={(e) => (setRoutine(e.target.value), setPages(1))} className="h-7 max-w-[14rem] rounded-md border border-border bg-bg px-1 text-[12px]" data-testid="exec-routine">
          <option value="">All routines</option>
          {routines.map((r) => (
            <option key={r.id} value={r.id}>{r.name}</option>
          ))}
        </select>
        <select aria-label="Outcome" value={state} onChange={(e) => (setState(e.target.value), setPages(1))} className="h-7 rounded-md border border-border bg-bg px-1 text-[12px]" data-testid="exec-state">
          <option value="">Any outcome</option>
          {(Object.keys(STATE) as RoutineRunState[]).map((k) => (
            <option key={k} value={k}>{STATE[k].label}</option>
          ))}
        </select>
      </div>
      {q.isLoading ? (
        <p className="text-[12px] text-fg-muted">Loading…</p>
      ) : runs.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border/70 px-3 py-3 text-[12px] text-fg-muted" data-testid="exec-empty">
          {routine || state ? 'No runs match that.' : 'Nothing has run yet. A routine takes only messages that arrive after you make it.'}
        </p>
      ) : (
        <ul className="divide-y divide-border/40 overflow-hidden rounded-xl border border-border/70" data-testid="exec-list">
          {runs.map((r) => {
            const st = STATE[r.state] ?? { label: r.state, tone: 'text-fg-muted' };
            return (
              <li key={r.id} className="flex items-start gap-3 px-3 py-2" data-testid="exec-row" data-state={r.state}>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-[12.5px] text-fg" title={r.subject}>{r.subject || '(no subject)'}</p>
                  <p className="truncate text-[11.5px] text-fg-subtle">
                    <span className={st.tone} data-testid="exec-state-label">{st.label}</span>
                    {' · '}{nameOf(r)}{' · '}{when(r.startedAt)}{took(r) ? ` · ${took(r)}` : ''}
                  </p>
                  {r.note && r.state !== 'draft_ready' && <p className="mt-0.5 text-[11.5px] text-fg-muted" data-testid="exec-note">{r.note}</p>}
                </div>
                <button type="button" onClick={() => hooks().__openInboxItem?.(r.itemId)} className="shrink-0 rounded-md px-2 py-0.5 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="exec-open-message">
                  Message
                </button>
                {r.agentSession && (
                  <button type="button" onClick={() => hooks().__openSession?.(r.agentSession as string)} className="shrink-0 rounded-md px-2 py-0.5 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="exec-open-agent">
                    {r.state === 'reported' ? 'Report' : 'Agent'}
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {runs.length < total && (
        <button type="button" onClick={() => setPages((p) => p + 1)} className="text-[12px] text-brand-300 underline decoration-dotted" data-testid="exec-more">
          Show more ({total - runs.length} left)
        </button>
      )}
    </div>
  );
}
