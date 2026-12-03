import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type InboxItem, type RoutineRun } from '../lib/api';
import { loopTabKey } from '../lib/tabs';
import { Button, Spinner, UIcon } from '@equal-work/ui';
import { RoutineForm } from './RoutinesSection';

/**
 * The routine line on an email's suggestion card: which routine took the mail, or that none did.
 *
 *   Change  "that is the wrong routine": pick another routine, or none, for THIS mail. Your word replaces the
 *           model's. It starts nothing by itself.
 *   Try     a dry run: which routine WOULD take this mail, and why. Starts no agent and saves nothing, so it is
 *           safe on any mail, old ones too, and is how you tune a routine's description before it runs for real.
 *
 *   Start   after Try: run the routine it found on this message now. The same hand-over the automatic run makes, so it
 *           shows in Executions. Asks for no confirmation because it only prepares a draft or a report, never sends.
 *   Wrong   beside each Start: this routine should not have taken it. You may say why in a few words, a model proposes
 *           ONE short "Not for ..." rule about the KIND of message, you read and edit it, and only when you save does
 *           the routine learn it (the matcher is shown it with the routine's description) and this message comes off it.
 *   Create  make a new routine from this message: the group, the sub-group, "about" and the agent are suggested from the
 *           message (its group, what it asks, the agent the read suggested) and the new routine is chosen for this mail.
 *           When it hands work to an agent (an agent or a loop), saving it also starts it on this message, so making the
 *           routine and getting the work going is one step. A routine that does something itself (mark done, ignore,
 *           snooze, make a task) is chosen but not run: that acts on the message, so it waits for Start.
 *   Start   beside Create, once a routine has the message: hand it over now, without going through Try.
 *
 * It is a highlighted band of its own on the card, not a grey line, because a routine decides who works on the mail.
 * The line shows even before a decision exists, so Try can be used on mail that was never looked at.
 */
/**
 * The starting "the message is about" when no suggestion could be fetched at all (the request failed): the subject with its
 * Re:/Fwd: and anything that looks like an id or a number taken off. The server does the same and better; this only keeps
 * a failed request from putting this message's names and ids in the box.
 */
export function fallbackAbout(subject: string): string {
  return (subject || '')
    .replace(/[\w.+-]+@[\w-]+(\.[\w-]+)+/g, '')
    .replace(/\([^)]*\)/g, '')
    // A reference with a letter prefix and a dash (INV-20931, AB-12345) goes WHOLE first; then grouped numbers (45,000, 12/11/2026),
    // then any other id. In this order, so no pattern takes the digits and leaves "INV-" or half of a number behind.
    .replace(/\b[A-Za-z]{1,5}-\d{3,}\b/g, '')
    .replace(/\b\d[\d,./-]{3,}\b/g, '')
    .replace(/\b[A-Za-z]*\d{3,}[\w-]*\b/g, '')
    .replace(/#\s*(?=[\s,.;:]|$)/g, '')
    .replace(/^\s*((re|fwd?|fw)\s*:\s*)+/i, '')
    .replace(/\s+/g, ' ')
    .replace(/\b(for|and|or|to|of|from|on|by|with|about|due)\s*([,.;:]|$)/gi, '$2')
    .replace(/\s+([,.;:])/g, '$1')
    .replace(/^[\s,;:-]+|[\s,;:-]+$/g, '')
    .slice(0, 120);
}

/** In words: where a routine's run on this message stands. */
function runWords(run: RoutineRun): { text: string; tone: 'working' | 'done' | 'bad' } {
  switch (run.state) {
    case 'running':
      return { text: 'Working on it', tone: 'working' };
    case 'draft_ready':
      return { text: 'Done: a draft is on the mail', tone: 'done' };
    case 'no_draft':
      return { text: 'Finished, left no draft', tone: 'done' };
    case 'reported':
      return { text: run.loopId ? 'Loop started' : 'Done: its report is in the session', tone: 'done' };
    case 'applied':
      return { text: run.note || 'Done', tone: 'done' };
    case 'failed':
      return { text: run.note || 'Could not hand it over', tone: 'bad' };
    case 'timed_out':
      return { text: 'The agent never finished', tone: 'bad' };
  }
}

export function RoutineLine({ item, onOpenSession }: { item: InboxItem; onOpenSession?: (sessionId: string) => void }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [trying, setTrying] = useState(false);
  const [creating, setCreating] = useState(false);
  const routines = useQuery({ queryKey: ['routines'], queryFn: api.routines, enabled: open, staleTime: 30_000 });
  const tryIt = useQuery({
    queryKey: ['routine-try', item.id],
    queryFn: () => api.routineTry(item.id),
    enabled: trying,
    staleTime: 0,
    gcTime: 0,
    retry: 0,
  });
  // Several routines may be started on one message (each hands it to its own agent), so what has started, and what
  // went wrong, is kept per routine.
  const [started, setStarted] = useState<Record<string, string>>({});
  const [failed, setFailed] = useState<Record<string, string>>({});
  // "Wrong" on one row: the routine, what you said, the proposed rule (editable), and what came of it.
  const [wrong, setWrong] = useState<{ id: string; reason: string; note: string | null; by?: string; why?: string } | null>(null);
  const [taught, setTaught] = useState<Record<string, string>>({});
  const suggest = useMutation({
    mutationFn: (v: { id: string; reason: string }) => api.routineWrongSuggest(item.id, v.id, v.reason),
    onSuccess: (res, v) => setWrong({ id: v.id, reason: v.reason, note: res.note, by: res.by, why: res.why }),
    onError: (err, v) => setWrong({ id: v.id, reason: v.reason, note: v.reason ? `Not for: ${v.reason}` : '', by: 'you', why: err instanceof Error ? err.message : 'No suggestion could be made. Write the rule yourself.' }),
  });
  const teach = useMutation({
    mutationFn: (v: { id: string; note: string }) => api.routineWrong(item.id, v.id, v.note),
    onSuccess: (res, v) => {
      setTaught((t) => ({ ...t, [v.id]: res.learned ? v.note : '' }));
      setWrong(null);
      void qc.invalidateQueries({ queryKey: ['inbox'] });
      void qc.invalidateQueries({ queryKey: ['routines'] });
    },
  });
  const start = useMutation({
    mutationFn: (routineId: string) => api.routineStart(item.id, routineId),
    onMutate: (routineId) => setFailed((f) => ({ ...f, [routineId]: '' })),
    onError: (err, routineId) => setFailed((f) => ({ ...f, [routineId]: err instanceof Error ? err.message : 'Could not start that.' })),
    onSuccess: (res, routineId) => {
      setStarted((m) => ({ ...m, [routineId]: res.note || res.agent || res.routine }));
      // The run is in the answer: show it at once, then the query keeps it fresh.
      if (res.run) qc.setQueryData(['item-routine-runs', item.id], (old: { runs: RoutineRun[] } | undefined) => ({ runs: [res.run!, ...(old?.runs ?? []).filter((x) => x.id !== res.run!.id)] }));
      void qc.invalidateQueries({ queryKey: ['item-routine-runs', item.id] });
      void qc.invalidateQueries({ queryKey: ['inbox'] });
      void qc.invalidateQueries({ queryKey: ['routine-runs'] });
    },
  });
  const choose = useMutation({
    mutationFn: (routineId: string) => api.routineSet(item.id, routineId),
    onSuccess: () => {
      setOpen(false);
      void qc.invalidateQueries({ queryKey: ['inbox'] });
    },
  });
  const r = item.routine;
  // What the routines have done with this message: asked once, then kept fresh while one is still working, so the
  // progress shows and ends on its own.
  const runsQuery = useQuery({
    queryKey: ['item-routine-runs', item.id],
    queryFn: () => api.itemRoutineRuns(item.id),
    staleTime: 5_000,
    refetchInterval: (q) => ((q.state.data?.runs ?? []).some((x) => x.state === 'running') ? 3_000 : false),
  });
  const runs = runsQuery.data?.runs ?? [];
  const runOf = (routineId?: string) => (routineId ? runs.find((x) => x.routineId === routineId) : undefined);
  const list = (routines.data?.routines ?? []).filter((x) => x.enabled);
  const btn = 'rounded px-1 text-[11.5px] font-medium text-brand-400 underline-offset-2 hover:underline';
  // What a new routine would start from, read off the message: its group, what the read says is asked, the agent
  // the read suggested. All editable in the form; nothing is saved until you press Save.
  // Pressing Create asks for the two boxes to be written for the KIND of message (never with this message's names or ids).
  const draft = useMutation({ mutationFn: () => api.routineDraft(item.id), retry: 0 });
  // However the form is opened (Create, or + New routine in the Choose list), the suggestion is asked for once per message.
  const asked = useRef<string | null>(null);
  useEffect(() => {
    if (creating && asked.current !== item.id) {
      asked.current = item.id;
      draft.reset();
      draft.mutate();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [creating, item.id]);
  const suggestion = {
    space: item.space?.space ?? '',
    issue: item.space?.issue ?? '',
    agentSession: item.triage?.sessionId ?? '',
  };
  return (
    <div className={`mt-2 rounded-lg border px-3 py-2 text-[12.5px] ${r && !r.none ? 'border-brand-500/40 bg-brand-500/10 text-fg' : 'border-warning/40 bg-warning/10 text-fg-muted'}`} data-testid="triage-routine-box">
      <p className="flex flex-wrap items-center gap-x-1" data-testid="triage-routine" title={r?.reason}>
        <UIcon name="solar:bolt-bold-duotone" size={14} className={r && !r.none ? 'text-brand-400' : 'text-warning'} aria-hidden />
        {!r ? 'No routine decided yet' : r.none ? 'No routine matched' : <>Routine: <span className="font-semibold text-fg">{r.name}</span></>}
        <button type="button" className={`ml-1.5 ${btn}`} onClick={() => setOpen((o) => !o)} aria-expanded={open} data-testid="routine-change">
          {r ? 'Wrong?' : 'Choose'}
        </button>
        <button type="button" className={btn} onClick={() => setTrying(true)} title="See which routine would take this mail, without starting anything" data-testid="routine-try">
          Try
        </button>
        <button type="button" className={btn} onClick={() => setCreating((c) => !c)} aria-expanded={creating} title="Make a new routine for messages like this one, and start it on this message" data-testid="routine-create">
          Create
        </button>
        {r && !r.none && r.id && !started[r.id] && !runOf(r.id) && !runsQuery.isLoading && (
          <button
            type="button"
            className={`${btn} disabled:opacity-60`}
            disabled={start.isPending}
            onClick={() => start.mutate(r.id!)}
            title={`Hand this message to ${r.name ?? 'the routine'}'s agent now`}
            data-testid="routine-start-now"
          >
            {start.isPending && start.variables === r.id ? 'Starting…' : 'Start'}
          </button>
        )}
      </p>
      {r?.id && start.isPending && start.variables === r.id && !runOf(r.id) && (
        <p className="mt-1 flex items-center gap-2 text-[12px] text-fg-muted" data-testid="routine-starting"><Spinner size="sm" /> Starting…</p>
      )}
      {runs.map((run) => {
        const w = runWords(run);
        const where = run.loopId ? 'loop' : 'session';
        return (
          <div key={run.id} className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[12px]" data-testid="routine-run" data-state={run.state} data-routine={run.routineId}>
            {w.tone === 'working' ? <Spinner size="sm" /> : <UIcon name={w.tone === 'done' ? 'solar:check-circle-bold' : 'solar:danger-triangle-bold'} size={14} className={w.tone === 'done' ? 'text-success' : 'text-danger'} aria-hidden />}
            <span className={w.tone === 'bad' ? 'text-danger' : 'text-fg'} data-testid="routine-run-state" role={w.tone === 'working' ? 'status' : undefined}>
              {run.routineName ? `${run.routineName}: ` : ''}
              {w.text}
            </span>
            {run.state === 'running' && <span className="text-fg-subtle">· since {new Date(run.startedAt).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}</span>}
            {(run.sessionId || run.loopId) && onOpenSession && (
              <button
                type="button"
                className={btn}
                onClick={() => onOpenSession(run.loopId ? loopTabKey(run.loopId) : run.sessionId!)}
                title={run.loopId ? 'Open this loop in Sessions' : 'Open the agent session that has this message'}
                data-testid="routine-run-open"
              >
                Open {where}
              </button>
            )}
          </div>
        );
      })}
      {r?.id && failed[r.id] && <p className="mt-1 text-[12px] text-danger" role="alert" data-testid="routine-start-now-error">{failed[r.id]}</p>}
      {creating && (
        <div className="mt-2" data-testid="routine-create-form">
          {!draft.isSuccess && !draft.isError ? (
            // Until the answer is in (including the first render, before the request has even started), no form: it would
            // show the triage line, which names people and ids, for a moment.
            <p className="flex items-center gap-2 text-[12px] text-fg-muted" data-testid="routine-draft-pending"><Spinner size="sm" /> Writing a suggestion for this kind of message…</p>
          ) : (
            <>
              <p className="mb-1 text-[11.5px] text-fg-subtle" data-testid="routine-draft-note">
                {draft.data?.by === 'model' ? 'Written for this KIND of message, with no names or ids from this one. Change anything, then save: it is chosen for this message too.' : `${draft.data?.why ?? 'A starting point.'} Change anything, then save: it is chosen for this message too.`}
              </p>
          <RoutineForm
            key={draft.data ? 'drafted' : 'plain'}
            space={suggestion.space}
            issue={suggestion.issue}
            description={draft.data?.description ?? fallbackAbout(item.title)}
            instruction={draft.data?.instruction}
            agentSession={suggestion.agentSession}
            onCancel={() => setCreating(false)}
            onDone={(saved) => {
              setCreating(false);
              void qc.invalidateQueries({ queryKey: ['routines'] });
              if (!saved?.id) return;
              // Work for an agent starts at once; the routine is chosen for this message either way (a start that fails
              // still leaves it chosen, and Start is there to try again).
              if (!saved.action || saved.action === 'agent' || saved.action === 'loop') start.mutate(saved.id, { onError: () => choose.mutate(saved.id!) });
              else choose.mutate(saved.id);
            }}
          />
            </>
          )}
        </div>
      )}
      {open && (
        <div className="mt-1 flex flex-wrap items-center gap-1" data-testid="routine-choices">
          {routines.isLoading && <span>Loading…</span>}
          {list.map((x) => (
            <button key={x.id} type="button" disabled={choose.isPending || r?.id === x.id} onClick={() => choose.mutate(x.id)} className={`rounded-full border px-2 py-0.5 text-[11px] ${r?.id === x.id ? 'border-brand-500/50 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted hover:bg-bg-muted'}`} data-testid="routine-choice">
              {x.name}
            </button>
          ))}
          <button type="button" disabled={choose.isPending || !!r?.none} onClick={() => choose.mutate('')} className={`rounded-full border px-2 py-0.5 text-[11px] ${r?.none ? 'border-brand-500/50 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted hover:bg-bg-muted'}`} data-testid="routine-choice-none">
            None
          </button>
          {!routines.isLoading && list.length === 0 && <span>No routines yet.</span>}
          <button type="button" onClick={() => (setOpen(false), setCreating(true))} className="rounded-full border border-dashed border-brand-500/50 px-2 py-0.5 text-[11px] text-brand-300 hover:bg-brand-500/10" data-testid="routine-choice-create">
            + New routine
          </button>
          {choose.error && <span className="text-danger" role="alert">{(choose.error as Error).message}</span>}
        </div>
      )}
      {trying && (
        <div className="mt-2 rounded-md border border-border/60 bg-bg/60 px-2 py-1.5 text-[12px] text-fg-muted" data-testid="routine-try-result">
          {tryIt.isLoading ? (
            'Checking…'
          ) : tryIt.isError ? (
            <span className="text-danger" role="alert">{(tryIt.error as Error).message}</span>
          ) : (
            <>
              <p className="text-fg" data-testid="routine-try-summary">
                {tryIt.data?.would ? (
                  <>Best match: <span className="font-medium">{tryIt.data.would.name}</span>{tryIt.data.would.reason ? ` · ${tryIt.data.would.reason}` : ''}</>
                ) : tryIt.data?.considered.length ? (
                  // The list is below: saying "no match" above it reads as a contradiction. The matcher was not sure, which is
                  // not the same as nothing being able to take it.
                  `Not sure which one fits${tryIt.data.note ? ` (${tryIt.data.note.replace(/^none\s*/i, '').replace(/^\(|\)$/g, '') || 'no clear fit'})` : ''}. Any of these can still take it.`
                ) : (
                  'No routine can take this message'
                )}
                {!tryIt.data?.considered.length && tryIt.data?.note ? ` · ${tryIt.data.note}` : ''}
              </p>
              {!!tryIt.data?.considered.length && (
                <ul className="mt-1 space-y-1" data-testid="routine-try-list" aria-label="Routines that could take this message">
                  {tryIt.data.considered.map((c) => {
                    const best = tryIt.data?.would?.id === c.id;
                    const done = started[c.id];
                    return (
                      <li key={c.id} className={`rounded-md border px-2 py-1 ${best ? 'border-brand-500/40 bg-brand-500/10' : 'border-border/50'}`} data-testid="routine-try-row" data-best={best ? '1' : '0'}>
                        <div className="flex items-center gap-2">
                          <span className="min-w-0 flex-1 truncate text-fg">{c.name}</span>
                          {best && <span className="shrink-0 rounded bg-brand-500/20 px-1.5 text-[10.5px] text-brand-300">Best match</span>}
                          {taught[c.id] !== undefined ? (
                            <span className="shrink-0 text-[11.5px] text-fg" data-testid="routine-taught">{taught[c.id] ? 'Learned' : 'Marked wrong'}</span>
                          ) : (
                            <button type="button" onClick={() => (setWrong({ id: c.id, reason: '', note: null }), suggest.reset(), teach.reset())} aria-expanded={wrong?.id === c.id} className="shrink-0 rounded-md px-1.5 py-0.5 text-[11.5px] text-fg-muted hover:bg-bg-muted hover:text-fg" title="This routine should not have taken this message" data-testid="routine-wrong">
                              Wrong
                            </button>
                          )}
                          {done ? (
                            <span className="shrink-0 text-[11.5px] text-fg" data-testid="routine-started">{c.action && c.action !== 'agent' ? done : `Started: ${done} has it`}</span>
                          ) : (
                            <button
                              type="button"
                              disabled={start.isPending}
                              onClick={() => start.mutate(c.id)}
                              className={`shrink-0 rounded-md px-2 py-0.5 text-[11.5px] font-medium disabled:opacity-60 ${best ? 'bg-brand-500 text-white hover:bg-brand-400' : 'border border-border/70 text-fg hover:bg-bg-muted'}`}
                              title={`Hand this message to ${c.name}'s agent now`}
                              data-testid="routine-start"
                            >
                              {start.isPending && start.variables === c.id ? 'Starting…' : c.action === 'done' ? 'Mark done' : c.action === 'ignore' ? 'Ignore' : c.action === 'snooze' ? 'Snooze' : c.action === 'task' ? 'Make a task' : 'Start'}
                            </button>
                          )}
                        </div>
                        {failed[c.id] && <p className="mt-0.5 text-danger" role="alert" data-testid="routine-start-error">{failed[c.id]}</p>}
                        {taught[c.id] && <p className="mt-0.5 text-fg-muted" data-testid="routine-taught-note">{c.name} will now turn away: {taught[c.id].replace(/^not for:?\s*/i, '')}</p>}
                        {wrong?.id === c.id && (
                          <div className="mt-1.5 space-y-1.5 rounded-md border border-border/60 bg-bg-subtle/40 p-2" data-testid="routine-wrong-panel">
                            {wrong.note === null ? (
                              <>
                                <label className="block text-[11.5px] text-fg-muted">
                                  Why is it wrong? <span className="text-fg-subtle">(a few words, optional)</span>
                                  <input value={wrong.reason} onChange={(e) => setWrong({ ...wrong, reason: e.target.value })} maxLength={300} placeholder="e.g. it is a vendor invoice, not a kit problem" className="mt-0.5 h-7 w-full rounded-md border border-border/70 bg-bg px-2 text-[12px] text-fg focus:border-brand-500/50 focus:outline-none" data-testid="routine-wrong-reason" aria-label="Why is it wrong" />
                                </label>
                                <div className="flex items-center gap-2">
                                  <Button size="sm" variant="primary" disabled={suggest.isPending} onClick={() => suggest.mutate({ id: c.id, reason: wrong.reason })} data-testid="routine-wrong-go">
                                    {suggest.isPending ? 'Working out a rule…' : 'Suggest what to learn'}
                                  </Button>
                                  <button type="button" className={btn} onClick={() => setWrong(null)}>Cancel</button>
                                </div>
                              </>
                            ) : (
                              <>
                                <label className="block text-[11.5px] text-fg-muted">
                                  {c.name} will learn this, and this message comes off it. Edit it if it is not quite right.
                                  <textarea value={wrong.note} onChange={(e) => setWrong({ ...wrong, note: e.target.value })} rows={2} maxLength={200} className="mt-0.5 w-full resize-y rounded-md border border-border/70 bg-bg px-2 py-1 text-[12px] text-fg focus:border-brand-500/50 focus:outline-none" data-testid="routine-wrong-note" aria-label="What it should learn" />
                                </label>
                                {wrong.why && <p className="text-[11.5px] text-fg-subtle" data-testid="routine-wrong-why">{wrong.why}</p>}
                                {teach.error && <p className="text-danger" role="alert" data-testid="routine-wrong-error">{(teach.error as Error).message}</p>}
                                <div className="flex items-center gap-2">
                                  <Button size="sm" variant="primary" disabled={teach.isPending} onClick={() => teach.mutate({ id: c.id, note: wrong.note ?? '' })} data-testid="routine-wrong-save">
                                    {wrong.note?.trim() ? 'Learn this' : 'Take it off without a rule'}
                                  </Button>
                                  <button type="button" className={btn} onClick={() => setWrong(null)}>Cancel</button>
                                </div>
                              </>
                            )}
                          </div>
                        )}
                      </li>
                    );
                  })}
                </ul>
              )}
            </>
          )}
          <p className="mt-1 text-fg-subtle">
            {Object.keys(started).length ? 'Started routines prepare a draft or a report; nothing is sent.' : 'Trying started nothing and saved nothing.'}
            <button type="button" className={`ml-2 ${btn}`} onClick={() => (setTrying(false), setStarted({}), setFailed({}), setTaught({}), setWrong(null), start.reset())} data-testid="routine-try-close">Close</button>
          </p>
        </div>
      )}
    </div>
  );
}
