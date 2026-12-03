import { useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api, type DayPlan, type DayPlanTask } from '../lib/api';

/**
 * Plan my day: today's meetings (fixed, read from your calendar) and your open
 * tasks laid out in the free time around them, most important first.
 *
 * The plan lives in Switchboard. Moving a block moves only the block: nothing here
 * writes to your calendar (the calendar connection is read-only), and the page
 * says so. Where a task goes is a suggestion until you place it: a task you put
 * somewhere stays exactly there, and the rest flow around it.
 */

const toMin = (hhmm: string) => (/^\d{1,2}:\d{2}$/.test(hhmm) ? Number(hhmm.slice(0, hhmm.indexOf(':'))) * 60 + Number(hhmm.slice(-2)) : -1);
const fromMin = (m: number) => `${String(Math.floor(m / 60) % 24).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
const PRIORITY: Record<number, { label: string; tone: string }> = {
  1: { label: 'First', tone: 'bg-danger/15 text-danger' },
  2: { label: 'Normal', tone: 'bg-bg-muted text-fg-muted' },
  3: { label: 'Later', tone: 'bg-info/15 text-info' },
};

type Row = { kind: 'meeting'; at: number; end: number; title: string; join?: string } | { kind: 'task'; at: number; task: DayPlanTask };

export function PlanDay({ onOpenTasks }: { onOpenTasks?: () => void }) {
  const queryClient = useQueryClient();
  // The day shown: today to start, and you can step to another day. YYYY-MM-DD in this Mac's timezone.
  const todayStr = new Date().toLocaleDateString('en-CA');
  const [day, setDay] = useState(todayStr);
  const step = (n: number) => {
    const d = new Date(`${day}T12:00:00`); // noon: a daylight-saving change cannot move it to another date
    d.setDate(d.getDate() + n);
    setDay(d.toLocaleDateString('en-CA'));
  };
  const isToday = day === todayStr;
  const label = isToday ? 'Today' : day === new Date(Date.now() + 86_400_000).toLocaleDateString('en-CA') ? 'Tomorrow' : day === new Date(Date.now() - 86_400_000).toLocaleDateString('en-CA') ? 'Yesterday' : '';
  const nice = new Date(`${day}T12:00:00`).toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' });
  const plan = useQuery({ queryKey: ['dayplan', day], queryFn: () => api.dayPlan(day), staleTime: 15_000, retry: false });
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['dayplan'] });
  const set = useMutation({
    mutationFn: (v: { id: string; start?: string; minutes?: number; priority?: number }) => api.dayPlanSet(v.id, { day, start: v.start, minutes: v.minutes, priority: v.priority }),
    onSuccess: refresh,
  });
  const add = useMutation({
    mutationFn: async (v: { title: string; start: string; minutes: number }) => {
      const made = await api.addTask('me', v.title);
      const id = (made as { id?: string; task?: { id: string } }).id ?? (made as { task?: { id: string } }).task?.id;
      if (id && v.start) await api.dayPlanSet(id, { day, start: v.start, minutes: v.minutes });
      return id;
    },
    onSuccess: () => {
      refresh();
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
  });
  const [title, setTitle] = useState('');
  const [when, setWhen] = useState('');
  const [mins, setMins] = useState(30);

  const rows = useMemo<Row[]>(() => {
    const p = plan.data;
    if (!p) return [];
    const out: Row[] = p.meetings.map((m) => ({ kind: 'meeting', at: toMin(m.start), end: toMin(m.end) || 24 * 60, title: m.title, join: m.joinUrl }));
    for (const t of p.tasks) if (t.fits && t.start) out.push({ kind: 'task', at: toMin(t.start), task: t });
    return out.sort((a, b) => a.at - b.at || (a.kind === 'meeting' ? -1 : 1));
  }, [plan.data]);

  if (plan.isLoading) return <p className="px-1 py-6 text-[13px] text-fg-muted">Laying out your day…</p>;
  if (plan.error || !plan.data) {
    return (
      <p className="px-1 py-6 text-[13px] text-danger" role="alert">
        Could not plan the day: {(plan.error as Error | null)?.message ?? 'no answer'}
      </p>
    );
  }
  const p: DayPlan = plan.data;
  const unplaced = p.tasks.filter((t) => !t.fits || !t.start);
  const calendarDown = p.calendar.accounts.length > 0 && p.calendar.accounts.every((a) => !a.ok);

  return (
    <div className="space-y-4" data-testid="plan-day" data-day={day}>
      <div className="flex items-center gap-1" role="group" aria-label="Day" data-testid="plan-nav">
        <button type="button" onClick={() => step(-1)} aria-label="Previous day" title="Previous day" className="grid h-8 w-8 place-items-center rounded-lg text-fg-muted hover:bg-bg-muted max-md:h-9 max-md:w-9" data-testid="plan-prev">
          <UIcon name="solar:alt-arrow-left-linear" size={16} aria-hidden />
        </button>
        <span className="min-w-0 flex-1 truncate text-center text-[13px] font-medium text-fg" aria-live="polite" data-testid="plan-date">
          {label ? `${label} · ` : ''}
          {nice}
        </span>
        <button type="button" onClick={() => step(1)} aria-label="Next day" title="Next day" className="grid h-8 w-8 place-items-center rounded-lg text-fg-muted hover:bg-bg-muted max-md:h-9 max-md:w-9" data-testid="plan-next">
          <UIcon name="solar:alt-arrow-right-linear" size={16} aria-hidden />
        </button>
        {!isToday && (
          <button type="button" onClick={() => setDay(todayStr)} className="ml-1 rounded-lg px-2 py-1 text-[12px] text-brand-400 hover:bg-bg-muted" data-testid="plan-today">
            Today
          </button>
        )}
      </div>
      <p className="px-1 text-[12px] leading-snug text-fg-subtle" data-testid="plan-note">
        Meetings are fixed (read from your calendar). Your tasks fill the free time, most important first. Move a task and it stays where you put it. This plan lives in Switchboard: your calendar is never changed.
      </p>
      {(p.calendarNote || calendarDown) && (
        <p className="rounded-lg bg-warning/10 px-3 py-2 text-[12px] text-warning" role="status" data-testid="plan-calendar-note">
          {p.calendarNote ?? 'Your calendar could not be read, so the plan has no meetings in it.'}
        </p>
      )}

      <ol className="space-y-1.5" aria-label="Your day" data-testid="plan-timeline">
        {rows.length === 0 && <li className="px-1 py-4 text-[13px] text-fg-muted">Nothing planned. Add a task below, or your open tasks will appear here.</li>}
        {rows.map((r) =>
          r.kind === 'meeting' ? (
            <li key={`m-${r.at}-${r.title}`} className="flex items-start gap-3 rounded-xl border border-border/60 bg-bg-subtle/60 px-3 py-2" data-testid="plan-meeting">
              <span className="w-[3.25rem] shrink-0 pt-0.5 text-[12px] tabular-nums text-fg-subtle">{fromMin(r.at)}</span>
              <UIcon name="solar:calendar-bold-duotone" size={16} className="mt-0.5 shrink-0 text-fg-subtle" aria-hidden />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[13px] font-medium text-fg">{r.title}</span>
                <span className="block text-[11.5px] text-fg-subtle">
                  until {fromMin(r.end % (24 * 60))} · fixed
                </span>
              </span>
            </li>
          ) : (
            <TaskBlock key={r.task.id} t={r.task} busy={set.isPending} onChange={(v) => set.mutate({ id: r.task.id, ...v })} />
          ),
        )}
      </ol>

      {unplaced.length > 0 && (
        <section aria-label="Does not fit today" data-testid="plan-unplaced">
          <h3 className="px-1 text-[12px] font-medium text-fg-muted">Does not fit today ({unplaced.length})</h3>
          <ul className="mt-1 space-y-1">
            {unplaced.map((t) => (
              <li key={t.id} className="flex flex-wrap items-center gap-2 rounded-lg px-2 py-1 text-[13px] text-fg-muted" data-testid="plan-unplaced-task">
                <span className="min-w-0 flex-1 truncate" title={t.title}>{t.title}</span>
                {/* Make it shorter or less important so it can fit, or put it somewhere yourself. */}
                <select aria-label={`Length of ${t.title}`} value={t.minutes} onChange={(e) => set.mutate({ id: t.id, minutes: Number(e.target.value) })} className="h-6 rounded border border-border/60 bg-bg px-0.5 text-[11.5px] text-fg" data-testid="plan-unplaced-length">
                  {[...new Set([15, 30, 45, 60, 90, 120, t.minutes])].sort((a, b) => a - b).map((m) => (
                    <option key={m} value={m}>
                      {m}m
                    </option>
                  ))}
                </select>
                <button type="button" className="shrink-0 rounded px-1.5 py-0.5 text-[12px] text-brand-400 hover:bg-bg-muted" onClick={() => set.mutate({ id: t.id, start: fromMin(Math.max(toMin(p.workStart), 9 * 60)) })} title="Put it at the start of the day anyway">
                  Put it first
                </button>
                <button type="button" aria-label={`Mark ${t.title} done`} title="Done" className="grid h-6 w-6 shrink-0 place-items-center rounded text-success hover:bg-success/10" onClick={() => void api.setTaskStatus(t.id, 'done').then(refresh)} data-testid="plan-unplaced-done">
                  <UIcon name="solar:check-circle-linear" size={15} aria-hidden />
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      <form
        className="flex flex-wrap items-center gap-2 rounded-xl border border-border/60 bg-bg-subtle/40 p-2.5"
        onSubmit={(e) => {
          e.preventDefault();
          if (!title.trim() || add.isPending) return;
          add.mutate({ title: title.trim(), start: when, minutes: mins }, { onSuccess: () => (setTitle(''), setWhen('')) });
        }}
        data-testid="plan-add"
      >
        <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Add a task to this day…" aria-label="New task" className="h-8 min-w-[10rem] flex-1 rounded-lg border border-border bg-bg px-2.5 text-[13px] text-fg" data-testid="plan-add-title" />
        <input type="time" value={when} onChange={(e) => setWhen(e.target.value)} aria-label="At (optional)" className="h-8 rounded-lg border border-border bg-bg px-2 text-[12.5px] text-fg" data-testid="plan-add-time" />
        <select value={mins} onChange={(e) => setMins(Number(e.target.value))} aria-label="How long" className="h-8 rounded-lg border border-border bg-bg px-1.5 text-[12.5px] text-fg" data-testid="plan-add-minutes">
          {[15, 30, 45, 60, 90, 120].map((m) => (
            <option key={m} value={m}>
              {m} min
            </option>
          ))}
        </select>
        <Button size="sm" variant="primary" type="submit" disabled={!title.trim() || add.isPending} data-testid="plan-add-go">
          {add.isPending ? 'Adding…' : 'Add'}
        </Button>
        {add.error && <span className="w-full text-[12px] text-danger" role="alert">{(add.error as Error).message}</span>}
      </form>
      {set.error && <p className="text-[12px] text-danger" role="alert" data-testid="plan-error">{(set.error as Error).message}</p>}
      {onOpenTasks && (
        <button type="button" onClick={onOpenTasks} className="px-1 text-[11.5px] text-fg-subtle hover:text-fg">
          All your tasks
        </button>
      )}
    </div>
  );
}

/** One task on the timeline: when, how long, how important, with move / resize / rank and Done. */
function TaskBlock({ t, busy, onChange }: { t: DayPlanTask; busy: boolean; onChange: (v: { start?: string; minutes?: number; priority?: number }) => void }) {
  const queryClient = useQueryClient();
  const done = useMutation({
    mutationFn: () => api.setTaskStatus(t.id, 'done'),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['dayplan'] });
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
  });
  const pr = PRIORITY[t.priority] ?? PRIORITY[2];
  const shift = (by: number) => onChange({ start: fromMin(Math.min(Math.max(toMin(t.start) + by, 0), 23 * 60 + 45)) });
  return (
    <li className={`flex items-start gap-3 rounded-xl border px-3 py-2 ${t.clash ? 'border-warning/50 bg-warning/[0.06]' : 'border-brand-500/25 bg-brand-500/[0.05]'}`} data-testid="plan-task" data-placed={t.placed || undefined}>
      <span className="w-[3.25rem] shrink-0 pt-0.5 text-[12px] font-medium tabular-nums text-fg">{t.start}</span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-fg" title={t.title}>{t.title}</span>
          <span className={`shrink-0 rounded-full px-1.5 py-0.5 text-[10.5px] font-medium ${pr.tone}`} title={t.prioritySet ? 'You set this' : t.why ? `Suggested: ${t.why}` : 'Normal unless you say otherwise'} data-testid="plan-priority">
            {pr.label}
            {!t.prioritySet && t.suggested ? ' (suggested)' : ''}
          </span>
        </span>
        <span className="mt-1 flex flex-wrap items-center gap-1 text-[11.5px] text-fg-subtle">
          <span>{t.minutes} min{t.placed ? ' · you placed it' : ''}</span>
          {t.clash && <span className="text-warning" data-testid="plan-clash">· overlaps something</span>}
          {/* On a phone the controls take their own line and wrap, so none runs off the edge. */}
          <span className="ml-auto flex flex-wrap items-center justify-end gap-1 max-md:ml-0 max-md:w-full max-md:justify-start max-md:pt-1">
            <button type="button" disabled={busy} aria-label={`Move ${t.title} 15 minutes earlier`} title="15 minutes earlier" onClick={() => shift(-15)} className="grid h-6 w-6 place-items-center rounded hover:bg-bg-muted max-md:h-9 max-md:w-9" data-testid="plan-earlier">
              <UIcon name="solar:alt-arrow-up-linear" size={14} aria-hidden />
            </button>
            <button type="button" disabled={busy} aria-label={`Move ${t.title} 15 minutes later`} title="15 minutes later" onClick={() => shift(15)} className="grid h-6 w-6 place-items-center rounded hover:bg-bg-muted max-md:h-9 max-md:w-9" data-testid="plan-later">
              <UIcon name="solar:alt-arrow-down-linear" size={14} aria-hidden />
            </button>
            <input type="time" aria-label={`Start time for ${t.title}`} value={t.start} step={900} onChange={(e) => e.target.value && onChange({ start: e.target.value })} className="h-6 rounded border border-border/60 bg-bg px-1 text-[11.5px] text-fg max-md:h-9 max-md:text-[13px]" data-testid="plan-time" />
            <select aria-label={`Length of ${t.title}`} value={t.minutes} onChange={(e) => onChange({ minutes: Number(e.target.value) })} className="h-6 rounded border border-border/60 bg-bg px-0.5 text-[11.5px] text-fg max-md:h-9 max-md:text-[13px]" data-testid="plan-length">
              {[...new Set([15, 30, 45, 60, 90, 120, t.minutes])].sort((a, b) => a - b).map((m) => (
                <option key={m} value={m}>
                  {m}m
                </option>
              ))}
            </select>
            <select aria-label={`Priority of ${t.title}`} value={t.prioritySet ? t.priority : 0} onChange={(e) => onChange({ priority: Number(e.target.value) })} className="h-6 rounded border border-border/60 bg-bg px-0.5 text-[11.5px] text-fg max-md:h-9 max-md:text-[13px]" data-testid="plan-priority-set">
              <option value={0}>Auto</option>
              <option value={1}>First</option>
              <option value={2}>Normal</option>
              <option value={3}>Later</option>
            </select>
            {t.placed && (
              <button type="button" disabled={busy} aria-label={`Let Switchboard place ${t.title} again`} title="Let Switchboard place it again" onClick={() => onChange({ start: '' })} className="rounded px-1 text-[11.5px] text-brand-400 hover:bg-bg-muted max-md:h-9 max-md:px-2 max-md:text-[13px]" data-testid="plan-unplace">
                Auto-place
              </button>
            )}
            <button type="button" disabled={done.isPending} aria-label={`Mark ${t.title} done`} title="Done" onClick={() => done.mutate()} className="grid h-6 w-6 place-items-center rounded text-success hover:bg-success/10 max-md:h-9 max-md:w-9" data-testid="plan-done">
              <UIcon name="solar:check-circle-linear" size={15} aria-hidden />
            </button>
          </span>
        </span>
      </span>
    </li>
  );
}
