import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api, type Routine, type RoutineAction, type RoutineRunState } from '../lib/api';
import { RoutineExecutions } from './RoutineExecutions';
import { AgentList } from './Handover';
import { LOOP_TEMPLATES, RolesEditor, TemplatePicker, rolesReady, toSpecRoles } from './Loops';

/**
 * Routines: when a new message arrives (an email, a Slack or Teams message, a GitHub notification, a ticket),
 * hand it to an agent. For email the agent leaves a DRAFT; for the rest it reports back.
 *
 * It never sends, posts, approves or deletes anything for you. It only takes messages that arrive after you make
 * it, one run per message, a few an hour. It is quiet: your pet tells you once when a run ends, not when it
 * starts. Make one here, or from a group in Toolkit → Groups; edit, pause or delete any time (editing keeps
 * the date it started, so it never sweeps up old messages).
 */
const NO_GROUP = 'No group';
const UNSORTED = 'Not sorted yet';

const STATE: Record<RoutineRunState, { label: string; tone: string }> = {
  applied: { label: 'Done', tone: 'text-success' },
  running: { label: 'Working on it', tone: 'text-brand-400' },
  draft_ready: { label: 'Draft ready', tone: 'text-success' },
  no_draft: { label: 'Finished, no draft', tone: 'text-warning' },
  reported: { label: 'Reported back', tone: 'text-success' },
  failed: { label: 'Could not start', tone: 'text-danger' },
  timed_out: { label: 'Did not finish', tone: 'text-danger' },
};

export function RoutinesSection() {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ['routines'], queryFn: api.routines });
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['routines'] });
  const save = useMutation({ mutationFn: api.routineSave, onSuccess: refresh });
  const del = useMutation({ mutationFn: (id: string) => api.routineDelete(id), onSuccess: refresh });
  const [making, setMaking] = useState(false);
  const [editing, setEditing] = useState<string | null>(null);
  const routines = list.data?.routines ?? [];
  return (
    <div className="space-y-3" data-testid="routines-section">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <h3 className="text-[13px] font-medium text-fg">Routines</h3>
          <p className="mt-0.5 text-[12px] text-fg-muted">
            When a new message arrives (an email, Slack or Teams message, GitHub notification or ticket), an agent takes it. For email it leaves a draft; for the rest it reports back to you. Nothing is ever sent or posted for you. Your pet tells you once when it is done.
          </p>
        </div>
        <Button size="sm" variant="outline" onClick={() => (setEditing(null), setMaking((m) => !m))} data-testid="routine-new">
          {making ? 'Cancel' : 'New routine'}
        </Button>
      </div>
      {making && <RoutineForm onDone={() => (setMaking(false), refresh())} />}
      {list.isLoading ? (
        <p className="text-[12px] text-fg-muted">Loading…</p>
      ) : routines.length === 0 && !making ? (
        <p className="rounded-lg border border-dashed border-border/70 px-3 py-4 text-[12px] text-fg-muted" data-testid="routines-empty">
          No routines yet. Make one for messages you handle the same way each time, such as onboarding follow-ups or pull-request reviews.
        </p>
      ) : (
        <ul className="divide-y divide-border/40 overflow-hidden rounded-xl border border-border/70" data-testid="routine-list">
          {routines.map((r) =>
            editing === r.id ? (
              <li key={r.id} className="p-2" data-testid="routine-edit-row">
                <RoutineForm routine={r} onCancel={() => setEditing(null)} onDone={() => (setEditing(null), refresh())} />
              </li>
            ) : (
              <RoutineRow key={r.id} r={r} onEdit={() => (setMaking(false), setEditing(r.id))} onToggle={() => save.mutate({ ...r, enabled: !r.enabled })} onDelete={() => window.confirm(`Delete the routine "${r.name}"? What it already produced (drafts, reports) stays where it is.`) && del.mutate(r.id)} />
            ),
          )}
        </ul>
      )}
      {!list.isLoading && <RoutineExecutions routines={routines} />}
      {(save.error || del.error) && <p className="text-[12px] text-danger" role="alert">{((save.error ?? del.error) as Error).message}</p>}
    </div>
  );
}

function RoutineRow({ r, onEdit, onToggle, onDelete }: { r: Routine; onEdit: () => void; onToggle: () => void; onDelete: () => void }) {
  const last = r.last ? STATE[r.last.state] : null;
  return (
    <li className="flex items-start gap-3 px-3 py-2.5" data-testid="routine-row" data-enabled={r.enabled}>
      <UIcon name="solar:routing-2-bold-duotone" size={16} className={`mt-0.5 shrink-0 ${r.enabled ? 'text-brand-400' : 'text-fg-subtle'}`} aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="truncate text-[12.5px] font-medium text-fg">{r.name}</p>
        {r.description && <p className="truncate text-[12px] text-fg-muted" data-testid="routine-description">For messages like: {r.description}</p>}
        {r.match && <p className="truncate text-[12px] text-fg-muted" data-testid="routine-match-line">Matching <code className="font-mono text-fg">{r.match}</code></p>}
        <p className="truncate text-[12px] text-fg-muted" data-testid="routine-does">
          {r.action === 'done' ? 'Marks it done' : r.action === 'ignore' ? 'Ignores it (done and read)' : r.action === 'snooze' ? `Snoozes it for ${r.snoozeHours ?? 0} hours` : r.action === 'task' ? 'Makes it a task' : r.action === 'loop' ? `Starts a loop: ${(r.loop?.roles ?? []).map((x) => x.name).join(' and ')}` : `With ${r.agentTitle || 'an agent'}: ${r.instruction}`}
        </p>
        {!!r.notes?.length && <LearnedNotes r={r} />}
        <p className="mt-0.5 text-[11.5px] text-fg-subtle" data-testid="routine-last">
          {!r.enabled ? 'Paused' : last ? <><span className={last.tone}>{last.label}</span>{r.last?.subject ? ` · ${r.last.subject}` : ''}</> : r.space ? 'Waiting for new messages in this group' : 'Waiting for new messages that fit'}
          {r.enabled && r.running > 0 ? ` · ${r.running} running` : ''}
        </p>
      </div>
      <button type="button" onClick={onEdit} className="shrink-0 rounded-md px-2 py-0.5 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="routine-edit">
        Edit
      </button>
      <button type="button" onClick={onToggle} className="shrink-0 rounded-md px-2 py-0.5 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="routine-toggle">
        {r.enabled ? 'Pause' : 'Resume'}
      </button>
      <button type="button" onClick={onDelete} aria-label={`Delete ${r.name}`} className="shrink-0 text-fg-subtle hover:text-danger" data-testid="routine-delete">
        <UIcon name="solar:trash-bin-minimalistic-linear" size={14} aria-hidden />
      </button>
    </li>
  );
}

export function RoutineForm({ space = '', issue = '', description = '', instruction = '', match = '', agentSession = '', routine, onDone, onCancel }: { space?: string; issue?: string; /** A starting filter, e.g. from:name@company.com. */ match?: string; /** A starting point for "the message is about", e.g. suggested from a message. */ description?: string; /** A starting agent. */ agentSession?: string; /** Starting steps for "what it should do". */ instruction?: string; routine?: Routine; onDone: (saved?: Routine) => void; onCancel?: () => void }) {
  const spaces = useQuery({ queryKey: ['inbox', 'spaces'], queryFn: () => api.inboxSpaces(), staleTime: 30_000 });
  const sessions = useQuery({ queryKey: ['sessions', 'routine'], queryFn: () => api.sessions({ limit: 200 }), staleTime: 15_000 });
  const groups = (spaces.data?.spaces ?? []).filter((g) => g.name !== NO_GROUP && g.name !== UNSORTED && g.name !== 'Other');
  // Editing a routine starts from what it already says; making one starts from the group it was opened from.
  const [sp, setSp] = useState(routine ? routine.space : space);
  const [is, setIs] = useState(routine ? routine.issue ?? '' : issue);
  const [agent, setAgent] = useState(routine?.agentSession ?? agentSession);
  const [desc, setDesc] = useState(routine?.description ?? description);
  const [what, setWhat] = useState(routine?.instruction ?? (instruction || 'Read it, check what is asked, and prepare a reply or the next step in my voice.'));
  const [name, setName] = useState(routine?.name ?? '');
  const [act, setAct] = useState<RoutineAction>(routine?.action ?? 'agent');
  const [filter, setFilter] = useState(routine?.match ?? match);
  const [hours, setHours] = useState(routine?.snoozeHours ? String(routine.snoozeHours) : '24');
  const [loopRoles, setLoopRoles] = useState<{ name: string; instruction: string }[]>(routine?.loop?.roles ?? LOOP_TEMPLATES[0].roles);
  const [loopRounds, setLoopRounds] = useState(String(routine?.loop?.maxRounds ?? 5));
  const subs = groups.find((g) => g.name === sp)?.issues.map((i) => i.name) ?? [];
  const agents = (sessions.data?.items ?? []).filter((s) => s.title || s.displayName);
  // An agent the list no longer shows (archived, or past the first 200) stays selectable while you edit.
  const known = agents.some((s) => s.sessionId === agent);
  const chosen = agents.find((s) => s.sessionId === agent);
  const save = useMutation({
    mutationFn: () =>
      api.routineSave({
        ...(routine ? { id: routine.id, enabled: routine.enabled } : { enabled: true }),
        ...(name.trim() ? { name: name.trim() } : {}),
        space: sp,
        issue: is,
        description: desc.trim(),
        match: filter.trim(),
        action: act,
        ...(act === 'snooze' ? { snoozeHours: Number(hours) } : {}),
        ...(act === 'loop' ? { loop: { maxRounds: Number(loopRounds) || 5, roles: toSpecRoles(loopRoles) } } : {}),
        agentSession: act === 'agent' ? agent : '',
        agentTitle: act === 'agent' ? chosen?.title || chosen?.displayName || (agent === routine?.agentSession ? routine.agentTitle : '') : '',
        instruction: act === 'agent' ? what.trim() : '',
      }),
    onSuccess: (res) => onDone(res?.routine),
  });
  // A group, a description, or both: each is a filter and a mail has to pass every one that is set.
  // What it needs: something that picks messages (a group, a filter, a description), and, for an agent, the agent and what to do; for a snooze, how long.
  const picks = !!sp || filter.trim().length > 2 || desc.trim().length > 2;
  const acts = act === 'agent' ? !!agent && what.trim().length > 2 : act === 'snooze' ? Number(hours) >= 1 : act === 'loop' ? rolesReady(loopRoles) : true;
  const can = picks && acts;
  const field = 'h-8 w-full rounded-lg border border-border/70 bg-bg px-2.5 text-[12.5px] focus:border-brand-500/50 focus:outline-none';
  return (
    <form className="space-y-2 rounded-xl border border-border/70 p-3" onSubmit={(e) => (e.preventDefault(), can && save.mutate())} data-testid="routine-form" data-editing={routine ? '1' : '0'}>
      {routine && (
        <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
          Name
          <input value={name} onChange={(e) => setName(e.target.value)} maxLength={80} className={`${field} mt-1 normal-case tracking-normal`} data-testid="routine-name" aria-label="Name" />
        </label>
      )}
      <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
        When a new message arrives in <span className="normal-case tracking-normal">(optional)</span>
        <select value={sp} onChange={(e) => (setSp(e.target.value), setIs(''))} className={`${field} mt-1 normal-case tracking-normal`} data-testid="routine-group" aria-label="Group">
          <option value="">Any group</option>
          {groups.map((g) => <option key={g.name} value={g.name}>{g.name}</option>)}
        </select>
      </label>
      {subs.length > 0 && (
        <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
          Sub-group <span className="normal-case tracking-normal">(optional: leave empty for the whole group)</span>
          <select value={is} onChange={(e) => setIs(e.target.value)} className={`${field} mt-1 normal-case tracking-normal`} data-testid="routine-issue" aria-label="Sub-group">
            <option value="">Any sub-group</option>
            {subs.map((n) => <option key={n} value={n}>{n}</option>)}
          </select>
        </label>
      )}
      <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
        And the message is about <span className="normal-case tracking-normal">(optional, in your words)</span>
        <textarea value={desc} onChange={(e) => setDesc(e.target.value)} rows={2} maxLength={600} placeholder="e.g. a candidate cannot submit the pre-offer kit, or asks us to check their onboarding status" className={`${field} mt-1 h-auto py-1.5 normal-case tracking-normal`} data-testid="routine-description-input" aria-label="The message is about" />
      </label>
      <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
        And it matches <span className="normal-case tracking-normal">(optional filter, as in the search box)</span>
        <input value={filter} onChange={(e) => setFilter(e.target.value)} maxLength={300} placeholder="e.g. from:support@ripplehire.com, subject:invoice, in:#alerts" className={`${field} mt-1 font-mono normal-case tracking-normal`} data-testid="routine-match" aria-label="Filter" />
      </label>
      <p className="text-[11.5px] text-fg-subtle" data-testid="routine-filters-note">Pick a group, a filter, describe the message, or any of them. A message has to match every one you set. Each new message goes to one routine, or none. Any kind counts: email, Slack, Teams, GitHub, tickets.</p>
      <fieldset data-testid="routine-action">
        <legend className="mb-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Then</legend>
        <div className="flex flex-wrap gap-1" role="radiogroup" aria-label="What it does">
          {([['agent', 'Hand to an agent'], ['done', 'Mark done'], ['ignore', 'Ignore'], ['snooze', 'Snooze'], ['task', 'Make a task'], ['loop', 'Start a loop']] as [RoutineAction, string][]).map(([v, label]) => (
            <button key={v} type="button" role="radio" aria-checked={act === v} onClick={() => setAct(v)} data-testid={`routine-action-${v}`} className={`rounded-full border px-2.5 py-1 text-[12px] ${act === v ? 'border-brand-500/50 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted hover:bg-bg-muted'}`}>
              {label}
            </button>
          ))}
        </div>
        {act === 'snooze' && (
          <label className="mt-1.5 flex items-center gap-2 text-[12px] text-fg-muted">
            Come back after
            <input value={hours} onChange={(e) => setHours(e.target.value.replace(/\D/g, ''))} inputMode="numeric" className={`${field} w-16`} data-testid="routine-snooze-hours" aria-label="Hours to snooze" />
            hours
          </label>
        )}
      </fieldset>
      {act === 'loop' && (
        <div className="space-y-2" data-testid="routine-loop">
          <p className="text-[11.5px] text-fg-subtle">Starts a loop for each message it takes: agents hand work back and forth, and it asks you when one thinks it is ready, when they disagree, or after the rounds you set. The message is the work, and the agents work in the project it is about.</p>
          <TemplatePicker onPick={(t) => setLoopRoles(t ? t.roles : [{ name: '', instruction: '' }, { name: '', instruction: '' }])} />
          <RolesEditor roles={loopRoles} onChange={setLoopRoles} />
          <label className="flex items-center gap-2 text-[12px] text-fg-muted">
            Stop and ask me after
            <input value={loopRounds} onChange={(e) => setLoopRounds(e.target.value.replace(/\D/g, ''))} inputMode="numeric" className={`${field} w-14`} aria-label="Rounds" data-testid="routine-loop-rounds" />
            rounds
          </label>
        </div>
      )}
      {act === 'agent' && (<>
      <div data-testid="routine-agent" data-value={agent}>
        <p className="mb-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Hand it to</p>
        <AgentList
          value={agent || null}
          onChange={(id) => setAgent(id ?? '')}
          keep={agent && !known ? { id: agent, label: routine?.agentTitle || 'The current agent' } : undefined}
          compact
          testId="routine-agent-list"
        />
        {chosen && <p className="mt-1 text-[11.5px] text-fg-subtle">Chosen: {chosen.title || chosen.displayName}</p>}
      </div>
      <label className="block text-[11px] font-medium uppercase tracking-wider text-fg-subtle">
        What it should do
        <textarea value={what} onChange={(e) => setWhat(e.target.value)} rows={Math.min(9, Math.max(2, what.split("\n").length + 1))} maxLength={1500} className={`${field} mt-1 h-auto py-1.5 normal-case tracking-normal`} data-testid="routine-what" aria-label="What it should do" />
      </label>
      <p className="text-[11.5px] text-fg-subtle">For email it leaves a draft in the thread. For anything else it reports back to you. It never sends or posts. {routine ? 'It keeps the date it started: only messages that arrived after that are taken. ' : 'Only messages that arrive after you save this are taken, '}at most 3 an hour.</p>
      </>)}
      {act !== 'agent' && act !== 'loop' && (
        <p className="text-[11.5px] text-fg-subtle" data-testid="routine-direct-note">
          It does this itself, at once, with no agent, and says so on each message with an Undo. It never sends or replies. {routine ? 'It keeps the date it started: only messages that arrived after that are taken.' : 'Only messages that arrive after you save this are taken.'}
        </p>
      )}
      {save.error && <p className="text-[12px] text-danger" role="alert">{(save.error as Error).message}</p>}
      <div className="flex justify-end gap-2">
        {onCancel && <Button size="sm" variant="ghost" type="button" onClick={onCancel} data-testid="routine-edit-cancel">Cancel</Button>}
        <Button size="sm" type="submit" disabled={!can || save.isPending} data-testid="routine-save">{routine ? 'Save changes' : 'Save routine'}</Button>
      </div>
    </form>
  );
}

/** What a routine learned from "Wrong", each rule removable: a lesson that stopped being true should not stay. */
function LearnedNotes({ r }: { r: Routine }) {
  const qc = useQueryClient();
  const save = useMutation({
    mutationFn: (notes: string[]) => api.routineNotes(r.id, notes),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['routines'] }),
  });
  return (
    <ul className="mt-0.5 flex flex-wrap gap-1" data-testid="routine-learned" aria-label="What it has learned">
      {(r.notes ?? []).map((n) => (
        <li key={n} className="inline-flex max-w-full items-center gap-1 rounded-full bg-bg-muted px-2 py-0.5 text-[11px] text-fg-muted" data-testid="routine-learned-note">
          <span className="truncate">{n}</span>
          <button type="button" disabled={save.isPending} onClick={() => save.mutate((r.notes ?? []).filter((x) => x !== n))} aria-label={`Forget: ${n}`} className="shrink-0 text-fg-subtle hover:text-danger" data-testid="routine-learned-forget">
            <UIcon name="solar:close-circle-linear" size={12} aria-hidden />
          </button>
        </li>
      ))}
    </ul>
  );
}
