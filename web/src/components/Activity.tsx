import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, Spinner } from '@equal-work/ui';
import { api, type AuditEntry, type SleepEvent, type SleepEventKind, type SleepRunRow } from '../lib/api';

/**
 * Toolkit > Activity: what Sleep did, run by run and item by item, and below it a record of every change made
 * through the app (who, how, what, how it ended). Nothing here has message text in it.
 */

const KIND: Record<SleepEventKind, string> = {
  task_closed: 'Task closed',
  session_moved: 'Session moved aside',
  session_archived: 'Session hidden',
  memory_removed: 'Memory tidied',
  lessons_kept: 'Loop lessons',
  check_failed: 'Safety check',
};

const OUTCOME: Record<string, { label: string; tone: string }> = {
  done: { label: 'done', tone: 'text-success' },
  restored: { label: 'put back', tone: 'text-brand-400' },
  failed: { label: 'failed', tone: 'text-danger' },
  skipped: { label: 'skipped', tone: 'text-fg-muted' },
  ok: { label: 'ok', tone: 'text-success' },
  partial: { label: 'partly', tone: 'text-warning' },
  refused: { label: 'refused', tone: 'text-warning' },
};

function when(iso: string) {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}

function Tone({ outcome }: { outcome: string }) {
  const o = OUTCOME[outcome] ?? { label: outcome, tone: 'text-fg-muted' };
  return <span className={`text-[12px] font-medium ${o.tone}`}>{o.label}</span>;
}

function runSummary(r: SleepRunRow) {
  const parts = [
    r.tasks && `${r.tasks} tasks closed`,
    r.sessions && `${r.sessions} sessions moved`,
    r.archived && `${r.archived} hidden`,
    r.memories && `${r.memories} memories tidied`,
    r.lessons && `${r.lessons} lessons`,
  ].filter(Boolean);
  return parts.length ? parts.join(', ') : 'nothing to tidy';
}

function RunEvents({ run }: { run: string }) {
  const [kind, setKind] = useState('');
  const ev = useQuery({ queryKey: ['sleep-events', run, kind], queryFn: () => api.sleepRunEvents(run, kind) });
  if (ev.isLoading) return <Spinner />;
  const counts = ev.data?.counts ?? {};
  const items: SleepEvent[] = ev.data?.items ?? [];
  return (
    <div className="mt-2 space-y-2" data-testid="sleep-run-events">
      <div className="flex flex-wrap gap-1.5">
        <Button size="sm" variant={kind === '' ? 'primary' : 'ghost'} onClick={() => setKind('')}>All</Button>
        {Object.entries(counts).map(([k, n]) => (
          <Button key={k} size="sm" variant={kind === k ? 'primary' : 'ghost'} onClick={() => setKind(k)}>
            {KIND[k as SleepEventKind] ?? k} ({n})
          </Button>
        ))}
      </div>
      {items.length === 0 && <p className="text-[12px] text-fg-muted">Nothing was done to any single item in this run.</p>}
      <ul className="max-h-72 space-y-1 overflow-auto">
        {items.map((e) => (
          <li key={e.id} className="flex items-baseline gap-2 text-[12px]" data-testid="sleep-event">
            <span className="w-28 shrink-0 text-fg-subtle">{KIND[e.kind] ?? e.kind}</span>
            <span className="min-w-0 flex-1 truncate text-fg" title={e.target}>
              {e.title || e.target || e.note}
              {e.title && e.note ? <span className="text-fg-muted"> · {e.note}</span> : null}
            </span>
            <Tone outcome={e.outcome} />
          </li>
        ))}
      </ul>
      {items.length >= 200 && <p className="text-[12px] text-fg-muted">The first 200 are shown. Pick a kind above to narrow it.</p>}
    </div>
  );
}

function SleepRuns() {
  const runs = useQuery({ queryKey: ['sleep-runs'], queryFn: api.sleepRuns });
  const [open, setOpen] = useState('');
  return (
    <section className="space-y-3" data-testid="activity-sleep">
      <h3 className="text-[13px] font-semibold text-fg">Sleep runs</h3>
      <p className="text-[12.5px] leading-relaxed text-fg-muted">
        Each night, and each time you press Run now. Open a run to see what it did to every task, session and memory, and what Undo put back.
      </p>
      {runs.isLoading && <Spinner />}
      {runs.data && runs.data.items.length === 0 && <p className="text-[12.5px] text-fg-muted">No runs yet.</p>}
      {(runs.data?.items ?? []).map((r) => (
        <div key={r.run} className="rounded-lg border border-border/60 p-3" data-testid="sleep-run-row">
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <p className="text-[13px] text-fg">
              {when(r.at)} <span className="text-fg-muted">· {r.trigger === 'nightly' ? 'nightly' : 'you pressed Run now'}</span>
            </p>
            <p className="text-[12px]">
              {r.undoneAt && <span className="mr-2 text-brand-400">undone {when(r.undoneAt)}</span>}
              {r.failed > 0 && <span className="text-danger">{r.failed} failed</span>}
            </p>
          </div>
          <p className="text-[12.5px] text-fg-muted">{runSummary(r)}</p>
          <Button size="sm" variant="ghost" onClick={() => setOpen(open === r.run ? '' : r.run)} data-testid="sleep-run-open">
            {open === r.run ? 'Hide the log' : 'Show the log'}
          </Button>
          {open === r.run && <RunEvents run={r.run} />}
        </div>
      ))}
    </section>
  );
}

const VIA: Record<AuditEntry['via'], string> = { app: 'the app', phone: 'a paired phone', token: 'a token', system: 'Switchboard itself' };

function AuditLog() {
  const [area, setArea] = useState('');
  const [older, setOlder] = useState<AuditEntry[]>([]);
  const [done, setDone] = useState(false);
  const log = useQuery({ queryKey: ['audit', area], queryFn: () => api.auditLog(area), refetchInterval: 30000 });
  const first = log.data?.items ?? [];
  const rows = [...first, ...older];
  const more = async () => {
    const last = rows[rows.length - 1];
    if (!last) return;
    const next = await api.auditLog(area, last.id);
    setOlder((o) => [...o, ...next.items]);
    if (next.items.length < 100) setDone(true);
  };
  const pick = (a: string) => {
    setArea(a);
    setOlder([]);
    setDone(false);
  };
  const areas = Object.entries(log.data?.areas ?? {}).sort((a, b) => b[1] - a[1]);
  return (
    <section className="space-y-3 border-t border-border/60 pt-4" data-testid="activity-audit">
      <h3 className="text-[13px] font-semibold text-fg">Every change</h3>
      <p className="text-[12.5px] leading-relaxed text-fg-muted">
        One line for each thing changed through the app: who did it, how, and how it ended. Message text is never kept here. Reading and looking are not recorded.
      </p>
      <div className="flex flex-wrap gap-1.5">
        <Button size="sm" variant={area === '' ? 'primary' : 'ghost'} onClick={() => pick('')}>Everything</Button>
        {areas.map(([a, n]) => (
          <Button key={a} size="sm" variant={area === a ? 'primary' : 'ghost'} onClick={() => pick(a)}>
            {a} ({n})
          </Button>
        ))}
      </div>
      {log.isLoading && <Spinner />}
      {log.data && rows.length === 0 && <p className="text-[12.5px] text-fg-muted">Nothing recorded yet.</p>}
      <ul className="space-y-1">
        {rows.map((e) => (
          <li key={e.id} className="flex flex-wrap items-baseline gap-x-2 text-[12px]" data-testid="audit-row" title={e.requestId}>
            <span className="w-36 shrink-0 text-fg-subtle">{when(e.at)}</span>
            <span className="min-w-0 flex-1 truncate text-fg">
              <span className="font-medium">{e.action}</span>
              {e.target && e.target !== `/api/v1${e.action}` ? <span className="text-fg-muted"> · {e.target.replace('/api/v1', '')}</span> : null}
              {e.detail ? <span className="text-fg-muted"> · {e.detail}</span> : null}
            </span>
            <span className="text-fg-muted">
              {e.actor || 'unknown'} via {VIA[e.via] ?? e.via}
            </span>
            <Tone outcome={e.outcome} />
          </li>
        ))}
      </ul>
      {rows.length >= 100 && !done && (
        <Button size="sm" variant="ghost" onClick={() => void more()} data-testid="audit-more">
          Older
        </Button>
      )}
    </section>
  );
}

export function ActivitySection() {
  return (
    <div className="space-y-6" data-testid="activity">
      <SleepRuns />
      <AuditLog />
    </div>
  );
}
