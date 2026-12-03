import { useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@equal-work/ui';
import { api, type Doc, type View, type ViewSchedule, type ViewSource } from '../lib/api';

/** The recipe of a view: what it is for, what it may read, and when it refreshes (docs/PLAN-custom-views.md). */

export const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

/** "Every day at 09:00", "Every Monday at 09:00", "On the 1st of each month at 09:00", or "Manual". */
export function scheduleWords(v: Pick<View, 'schedule' | 'atTime' | 'dayOfWeek' | 'dayOfMonth'>): string {
  const at = v.atTime || '09:00';
  if (v.schedule === 'daily') return `Every day at ${at}`;
  if (v.schedule === 'weekly') return `Every ${WEEKDAYS[v.dayOfWeek] ?? 'Monday'} at ${at}`;
  if (v.schedule === 'monthly') {
    const d = v.dayOfMonth || 1;
    const suffix = d % 10 === 1 && d !== 11 ? 'st' : d % 10 === 2 && d !== 12 ? 'nd' : d % 10 === 3 && d !== 13 ? 'rd' : 'th';
    return `On the ${d}${suffix} of each month at ${at}`;
  }
  return 'Manual: only when you press Refresh';
}

function ago(iso?: string): string {
  if (!iso) return '';
  const t = new Date(iso).getTime();
  if (!Number.isFinite(t)) return '';
  const m = Math.max(0, Math.round((Date.now() - t) / 60_000));
  if (m < 1) return 'just now';
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h} h ago`;
  return `${Math.round(h / 24)} d ago`;
}

/** What the last refresh did, in words. */
export function statusLine(v: View): string {
  if (v.refreshing) return 'Refreshing…';
  if (!v.lastRunAt) return 'Not refreshed yet';
  const when = ago(v.lastRunAt);
  if (v.lastStatus === 'failed') return `Last refresh failed ${when}${v.lastNote ? `: ${v.lastNote}` : ''}`;
  if (v.lastStatus === 'unchanged') return `Checked ${when}: nothing new`;
  return `Updated ${when}${v.lastNote ? `. ${v.lastNote}` : ''}`;
}

/** The recipe form: brief, what it may read, and the schedule. Used to pin a doc and to change a view. */
export function ViewRecipe({
  doc,
  view,
  initial,
  onDone,
  onCancel,
}: {
  /** The doc to pin. Omit it to make a NEW view from the brief alone (a title is asked, and the pet writes the first version). */
  doc?: Pick<Doc, 'id' | 'title'>;
  view?: View;
  /** Where a NEW view starts: a name, the brief already written (to edit), what it reads and when it refreshes. */
  initial?: { title?: string; brief?: string; sources?: ViewSource[]; schedule?: ViewSchedule; atTime?: string };
  onDone: (v: View) => void;
  onCancel?: () => void;
}) {
  const sourcesQ = useQuery({ queryKey: ['views'], queryFn: api.views, staleTime: 30_000 });
  const all = sourcesQ.data?.sources ?? [];
  const [brief, setBrief] = useState(view?.brief ?? initial?.brief ?? '');
  const [sources, setSources] = useState<ViewSource[]>(view?.sources ?? initial?.sources ?? ['mail', 'meetings', 'calendar', 'tasks']);
  const [schedule, setSchedule] = useState<ViewSchedule>(view?.schedule ?? initial?.schedule ?? '');
  const [atTime, setAtTime] = useState(view?.atTime || initial?.atTime || '09:00');
  const [dayOfWeek, setDayOfWeek] = useState(view?.schedule === 'weekly' ? view.dayOfWeek : 1);
  const [dayOfMonth, setDayOfMonth] = useState(view?.dayOfMonth || 1);
  const qc = useQueryClient();
  const [title, setTitle] = useState(initial?.title ?? '');
  const save = useMutation({
    mutationFn: () =>
      doc
        ? api.viewSave({ docId: doc.id, brief: brief.trim(), sources, schedule, atTime, dayOfWeek, dayOfMonth })
        : api.viewCreate({ title: title.trim(), brief: brief.trim(), sources, schedule, atTime, dayOfWeek, dayOfMonth }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['views'] });
      onDone(res.view);
    },
  });
  // One press makes one view. React state does not change between two events in the same tick (a click and the Enter it
  // causes), so the guard is a ref, set at once and let go when the request ends.
  const sending = useRef(false);
  const submit = () => {
    if (!brief.trim() || sending.current) return;
    sending.current = true;
    save.mutate(undefined, { onSettled: () => (sending.current = false) });
  };
  const toggle = (id: ViewSource) => setSources((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]));
  const field = 'h-8 rounded-lg border border-border/70 bg-bg px-2.5 text-[12.5px] focus:border-brand-500/50 focus:outline-none';
  return (
    <form className="space-y-3 rounded-xl border border-border/70 p-3" onSubmit={(e) => (e.preventDefault(), submit())} data-testid="view-recipe">
      {!doc && !view && (
        <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
          Name <span className="normal-case tracking-normal">(optional)</span>
          <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={60} placeholder="e.g. My pipeline" className={`${field} mt-1 w-full normal-case tracking-normal`} aria-label="Name of the view" data-testid="view-title" />
        </label>
      )}
      <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
        What this view is for
        <textarea value={brief} onChange={(e) => setBrief(e.target.value)} rows={4} maxLength={4000} placeholder="e.g. Each account I am selling to: the last thing they wrote, who owes whom a reply, and what to say next. Then my meetings tomorrow with a line of prep for each." className="mt-1 w-full rounded-lg border border-border/70 bg-bg px-2.5 py-1.5 text-[12.5px] normal-case tracking-normal focus:border-brand-500/50 focus:outline-none" data-testid="view-brief" aria-label="What this view is for" />
      </label>
      <fieldset>
        <legend className="mb-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">It may read</legend>
        <div className="flex flex-wrap gap-1" data-testid="view-sources">
          {all.map((s) => (
            <button key={s.id} type="button" role="checkbox" aria-checked={sources.includes(s.id)} onClick={() => toggle(s.id)} data-testid={`view-source-${s.id}`} className={`rounded-full border px-2.5 py-1 text-[12px] ${sources.includes(s.id) ? 'border-brand-500/50 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted hover:bg-bg-muted'}`}>
              {s.label}
            </button>
          ))}
        </div>
        <p className="mt-1 text-[11.5px] text-fg-subtle">It only reads these, and never sends, replies or changes a message. A message from an account where AI is off is never read.</p>
      </fieldset>
      <fieldset data-testid="view-schedule">
        <legend className="mb-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Refresh</legend>
        <div className="flex flex-wrap items-center gap-2 text-[12.5px] text-fg-muted">
          <select value={schedule} onChange={(e) => setSchedule(e.target.value as ViewSchedule)} className={field} aria-label="How often" data-testid="view-schedule-kind">
            <option value="">Only when I press Refresh</option>
            <option value="daily">Every day</option>
            <option value="weekly">Every week</option>
            <option value="monthly">Every month</option>
          </select>
          {schedule === 'weekly' && (
            <select value={dayOfWeek} onChange={(e) => setDayOfWeek(Number(e.target.value))} className={field} aria-label="Day of the week" data-testid="view-schedule-dow">
              {WEEKDAYS.map((d, i) => <option key={d} value={i}>{d}</option>)}
            </select>
          )}
          {schedule === 'monthly' && (
            <label className="flex items-center gap-1.5">
              on day
              <input type="number" min={1} max={31} value={dayOfMonth} onChange={(e) => setDayOfMonth(Math.max(1, Math.min(31, Number(e.target.value) || 1)))} className={`${field} w-16`} aria-label="Day of the month" data-testid="view-schedule-dom" />
            </label>
          )}
          {schedule !== '' && (
            <label className="flex items-center gap-1.5">
              at
              <input type="time" value={atTime} onChange={(e) => setAtTime(e.target.value)} className={field} aria-label="Time" data-testid="view-schedule-time" />
            </label>
          )}
        </div>
        <p className="mt-1 text-[11.5px] text-fg-subtle" data-testid="view-schedule-words">
          {scheduleWords({ schedule, atTime, dayOfWeek, dayOfMonth })}. {schedule ? 'Only while Switchboard is running, and it skips when nothing is new so it costs nothing then.' : ''}
        </p>
      </fieldset>
      {save.error && <p className="text-[12px] text-danger" role="alert" data-testid="view-error">{(save.error as Error).message}</p>}
      <div className="flex justify-end gap-2">
        {onCancel && <Button size="sm" variant="ghost" type="button" onClick={onCancel} data-testid="view-cancel">Cancel</Button>}
        <Button size="sm" type="submit" disabled={!brief.trim() || save.isPending} data-testid="view-save">{view ? 'Save changes' : doc ? `Pin "${doc.title}" to the Inbox` : 'Create view'}</Button>
      </div>
    </form>
  );
}
