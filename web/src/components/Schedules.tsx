import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, EmptyState, Field, Input, Modal, Spinner, Switch, Textarea, UIcon } from '@equal-work/ui';
import { api, ApiError, type Schedule, type ScheduleInput } from '../lib/api';

/**
 * Scheduled prompts (ROADMAP A1): "every weekday at 9, summarise overnight
 * alerts". Each run starts a session in the folder (named after the schedule
 * and the time, filed in a group of the same name), or sends the prompt to
 * one session you pick. Runs while Switchboard is running; a run missed by
 * more than an hour is skipped and says so.
 */

const DAY = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
const WEEKDAYS = [1, 2, 3, 4, 5];

export function describeRule(sc: Pick<ScheduleInput, 'days' | 'atTime' | 'everyMinutes'>): string {
  if (sc.everyMinutes) return sc.everyMinutes % 60 === 0 ? `Every ${sc.everyMinutes / 60 === 1 ? 'hour' : `${sc.everyMinutes / 60} hours`}` : `Every ${sc.everyMinutes} minutes`;
  const d = [...sc.days].sort();
  const days =
    d.length === 7 ? 'Every day' : d.join() === WEEKDAYS.join() ? 'Weekdays' : d.join() === '0,6' ? 'Weekends' : d.map((x) => DAY[x]).join(', ');
  return `${days} at ${sc.atTime ?? ''}`;
}

function when(iso?: string) {
  if (!iso) return '';
  const d = new Date(iso);
  const today = new Date();
  const tomorrow = new Date(Date.now() + 86_400_000);
  const time = d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
  if (d.toDateString() === today.toDateString()) return `today ${time}`;
  if (d.toDateString() === tomorrow.toDateString()) return `tomorrow ${time}`;
  return d.toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
}

export function SchedulesPage({ onOpenSession }: { onOpenSession?: (id: string) => void }) {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ['schedules'], queryFn: api.schedules, refetchInterval: 30_000 });
  const [editing, setEditing] = useState<Schedule | 'new' | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['schedules'] });
  const toggle = useMutation({
    mutationFn: (sc: Schedule) => api.saveSchedule({ ...sc, enabled: !sc.enabled }, sc.id),
    onSuccess: refresh,
  });
  const runNow = useMutation({
    mutationFn: (sc: Schedule) => api.runScheduleNow(sc.id),
    onSuccess: (r) => {
      setNotice('Started. It is in the session list.');
      refresh();
      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
      if (r.sessionId && onOpenSession) onOpenSession(r.sessionId);
    },
    onError: (e) => {
      setNotice((e as Error).message);
      refresh();
    },
  });
  const items = list.data?.items ?? [];
  return (
    <div className="space-y-3" data-testid="schedules">
      <div className="flex items-start gap-3">
        <p className="min-w-0 flex-1 text-[12.5px] text-fg-muted">
          Prompts that run on their own: each run starts a session with the prompt (or sends it to a session you pick). They run while Switchboard is open or in the menu bar; a run missed by more than an hour is skipped.
        </p>
        <Button size="sm" variant="primary" onClick={() => setEditing('new')} data-testid="schedule-new">
          <UIcon name="solar:add-circle-linear" size={15} aria-hidden />
          New schedule
        </Button>
      </div>
      {notice && (
        <p className="rounded-lg border border-border/60 bg-bg-muted/40 px-3 py-2 text-[12.5px] text-fg" role="status">
          {notice}
        </p>
      )}
      {list.isLoading ? (
        <Spinner size="sm" label="Reading" />
      ) : list.error ? (
        <p className="text-[12.5px] text-danger">{(list.error as Error).message}</p>
      ) : items.length === 0 ? (
        <EmptyState
          icon={<UIcon name="solar:alarm-bold-duotone" size={30} className="text-fg-subtle" />}
          title="No schedules yet"
          description="For example: every weekday at 9, “summarise overnight alerts and list what needs me”."
          action={
            <Button size="sm" variant="outline" onClick={() => setEditing('new')}>
              New schedule
            </Button>
          }
        />
      ) : (
        <ul className="divide-y divide-border/50 rounded-lg border border-border/60">
          {items.map((sc) => (
            <li key={sc.id} className="flex items-start gap-3 px-3 py-2.5" data-testid="schedule-row">
              <UIcon name="solar:alarm-linear" size={16} className={`mt-0.5 shrink-0 ${sc.enabled ? 'text-brand-400' : 'text-fg-subtle'}`} aria-hidden />
              <button type="button" onClick={() => setEditing(sc)} className="min-w-0 flex-1 text-left" title="Edit">
                <span className={`block truncate text-[13px] font-medium ${sc.enabled ? 'text-fg' : 'text-fg-muted'}`}>{sc.name}</span>
                <span className="block truncate text-[12px] text-fg-muted">
                  {describeRule(sc)}
                  {sc.enabled && sc.nextRunAt ? ` · next ${when(sc.nextRunAt)}` : sc.enabled ? '' : ' · off'}
                  {sc.runs ? ` · ran ${sc.runs}×` : ''}
                </span>
                <span className="block truncate text-[11.5px] text-fg-subtle">{sc.prompt}</span>
                {sc.lastError && <span className="mt-0.5 block text-[11.5px] text-warning">{sc.lastError}</span>}
              </button>
              <div className="flex shrink-0 items-center gap-1.5">
                {sc.lastSessionId && onOpenSession && (
                  <Button size="sm" variant="ghost" onClick={() => onOpenSession(sc.lastSessionId!)} title="Open the last run">
                    Last run
                  </Button>
                )}
                <Button size="sm" variant="outline" onClick={() => runNow.mutate(sc)} disabled={runNow.isPending} data-testid="schedule-run">
                  {runNow.isPending && runNow.variables?.id === sc.id ? 'Starting…' : 'Run now'}
                </Button>
                <Switch checked={sc.enabled} onChange={() => toggle.mutate(sc)} aria-label={sc.enabled ? `Turn off ${sc.name}` : `Turn on ${sc.name}`} switchSize="sm" />
              </div>
            </li>
          ))}
        </ul>
      )}
      {editing && <ScheduleEditor schedule={editing === 'new' ? null : editing} onClose={() => setEditing(null)} onSaved={refresh} />}
    </div>
  );
}

function ScheduleEditor({ schedule, onClose, onSaved }: { schedule: Schedule | null; onClose: () => void; onSaved: () => void }) {
  const projects = useQuery({ queryKey: ['projects'], queryFn: api.projects, staleTime: 60_000 });
  const [name, setName] = useState(schedule?.name ?? '');
  const [prompt, setPrompt] = useState(schedule?.prompt ?? '');
  const [workingDir, setWorkingDir] = useState(schedule?.workingDir ?? '');
  const [runtime, setRuntime] = useState<ScheduleInput['runtime']>(schedule?.runtime ?? 'jcode');
  const [mode, setMode] = useState<'days' | 'every'>(schedule?.everyMinutes ? 'every' : 'days');
  const [days, setDays] = useState<number[]>(schedule?.days?.length ? schedule.days : WEEKDAYS);
  const [atTime, setAtTime] = useState(schedule?.atTime || '09:00');
  const [every, setEvery] = useState(schedule?.everyMinutes ?? 60);
  const [error, setError] = useState<string | null>(null);
  const del = useMutation({ mutationFn: () => api.deleteSchedule(schedule!.id), onSuccess: () => (onSaved(), onClose()) });
  const save = useMutation({
    mutationFn: () =>
      api.saveSchedule(
        {
          name: name.trim(),
          prompt: prompt.trim(),
          runtime,
          workingDir: workingDir.trim(),
          days: mode === 'days' ? days : [],
          atTime: mode === 'days' ? atTime : '',
          everyMinutes: mode === 'every' ? every : 0,
          enabled: schedule?.enabled ?? true,
        },
        schedule?.id,
      ),
    onSuccess: () => (onSaved(), onClose()),
    onError: (e) => setError(e instanceof ApiError ? e.message : (e as Error).message),
  });
  const folders = (projects.data?.items ?? []).slice(0, 12);
  const chip = (on: boolean) =>
    `rounded-md border px-2 py-1 text-[12px] ${on ? 'border-brand-500/60 bg-brand-500/15 text-fg' : 'border-border text-fg-muted hover:text-fg'}`;
  return (
    <Modal
      open
      onClose={onClose}
      title={schedule ? 'Edit schedule' : 'New schedule'}
      size="lg"
      footer={
        <div className="flex w-full items-center gap-2">
          {schedule && (
            <Button variant="ghost" size="sm" onClick={() => window.confirm(`Delete “${schedule.name}”? Its past runs stay in the session list.`) && del.mutate()}>
              Delete
            </Button>
          )}
          <span className="min-w-0 flex-1 text-[12px] text-danger">{error}</span>
          <Button variant="ghost" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" size="sm" onClick={() => save.mutate()} disabled={save.isPending || !name.trim() || !prompt.trim() || !workingDir.trim() || (mode === 'days' && !days.length)} data-testid="schedule-save">
            {save.isPending ? 'Saving…' : 'Save'}
          </Button>
        </div>
      }
    >
      <div className="space-y-4" data-testid="schedule-editor">
        <Field label="Name" hint="Also the group its runs are filed in.">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Morning alerts" autoFocus aria-label="Name" />
        </Field>
        <Field label="Prompt" hint="What the agent is asked each time.">
          <Textarea value={prompt} onChange={(e) => setPrompt(e.target.value)} rows={4} placeholder="Summarise overnight alerts in #alerts and list what needs me." aria-label="Prompt" />
        </Field>
        <Field label="When">
          <div className="space-y-2">
            <div className="flex gap-1.5" role="radiogroup" aria-label="Kind of schedule">
              <button type="button" role="radio" aria-checked={mode === 'days'} className={chip(mode === 'days')} onClick={() => setMode('days')}>
                On days, at a time
              </button>
              <button type="button" role="radio" aria-checked={mode === 'every'} className={chip(mode === 'every')} onClick={() => setMode('every')}>
                Every few hours
              </button>
            </div>
            {mode === 'days' ? (
              <div className="flex flex-wrap items-center gap-1.5">
                {[1, 2, 3, 4, 5, 6, 0].map((d) => (
                  <button
                    key={d}
                    type="button"
                    aria-pressed={days.includes(d)}
                    className={chip(days.includes(d))}
                    onClick={() => setDays((cur) => (cur.includes(d) ? cur.filter((x) => x !== d) : [...cur, d]))}
                  >
                    {DAY[d]}
                  </button>
                ))}
                <span className="mx-1 text-[12px] text-fg-subtle">at</span>
                <input type="time" value={atTime} onChange={(e) => setAtTime(e.target.value)} aria-label="Time" className="h-8 rounded-md border border-border bg-transparent px-2 text-[13px] text-fg" />
              </div>
            ) : (
              <div className="flex flex-wrap gap-1.5">
                {[60, 120, 240, 480, 720].map((m) => (
                  <button key={m} type="button" aria-pressed={every === m} className={chip(every === m)} onClick={() => setEvery(m)}>
                    {m / 60} {m === 60 ? 'hour' : 'hours'}
                  </button>
                ))}
              </div>
            )}
            <p className="text-[11.5px] text-fg-subtle">{describeRule({ days, atTime, everyMinutes: mode === 'every' ? every : 0 })}</p>
          </div>
        </Field>
        <Field label="Folder" hint="Where each run's session works: one you have started sessions in (below), or any folder inside your workspace.">
          <div className="space-y-1.5">
            <Input value={workingDir} onChange={(e) => setWorkingDir(e.target.value)} placeholder="/Users/you/code/project" aria-label="Folder" className="font-mono" />
            {folders.length > 0 && (
              <div className="flex flex-wrap gap-1.5">
                {folders.map((p) => (
                  <button key={p.path} type="button" className={chip(workingDir === p.path)} onClick={() => setWorkingDir(p.path)} title={p.path}>
                    {p.name}
                  </button>
                ))}
              </div>
            )}
          </div>
        </Field>
        <Field label="Agent">
          <div className="flex gap-1.5">
            {(['jcode', 'claude-code', 'codex'] as const).map((r) => (
              <button key={r} type="button" aria-pressed={runtime === r} className={chip(runtime === r)} onClick={() => setRuntime(r)}>
                {r === 'jcode' ? 'jcode' : r === 'claude-code' ? 'Claude Code' : 'Codex'}
              </button>
            ))}
          </div>
        </Field>
      </div>
    </Modal>
  );
}
