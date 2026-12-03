import { useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Modal, UIcon } from '@equal-work/ui';
import { api, type Loop, type LoopEvent, type LoopRole, type LoopState } from '../lib/api';
import { useSessionEvents } from '../lib/sessionEvents';
import { SessionDetail } from './SessionDetail';
import { AgentChoice } from './Handover';

/**
 * Loops: two or three agents hand work back and forth until one says it is ready, they disagree, or the rounds run
 * out. Then it asks you, as a task that "Needs you". A routine says WHEN something starts; a loop says HOW agents hand
 * work on. Merging, deploying and sending stay your step.
 */

export const STATE: Record<LoopState, { label: string; tone: string }> = {
  running: { label: 'Working', tone: 'text-brand-400' },
  needs_approval: { label: 'Ready for your yes', tone: 'text-warning' },
  needs_you: { label: 'The roles disagree', tone: 'text-warning' },
  max_rounds: { label: 'Out of rounds', tone: 'text-warning' },
  done: { label: 'Accepted', tone: 'text-success' },
  stopped: { label: 'Stopped', tone: 'text-fg-muted' },
  failed: { label: 'Could not continue', tone: 'text-danger' },
};

/** Where a loop stands in a few words: "Round 2 of 5 · waiting on Reviewer". */
export function loopProgress(l: Loop): string {
  const n = l.roles.length || 1;
  const round = Math.floor(l.turn / n) + 1;
  if (l.state === 'running') return `Round ${Math.min(round, l.maxRounds)} of ${l.maxRounds} · waiting on ${l.roles[l.turn % n]?.name ?? 'the next role'}`;
  return l.note || STATE[l.state].label;
}

export interface LoopTemplate {
  id: string;
  label: string;
  hint: string;
  roles: { name: string; instruction: string }[];
}

/** Starting points. The wording is the point: each role says what to do and when to hand over. */
export const LOOP_TEMPLATES: LoopTemplate[] = [
  {
    id: 'code-review',
    label: 'Code review',
    hint: 'One agent writes the change, another reviews it, until it is ready to merge.',
    roles: [
      { name: 'Author', instruction: 'Make the change and open or update the pull request. Read every review comment, fix what is right, and answer each one on the pull request (github_review_reply). If you disagree with a comment, say why once, politely. Hand over when the comments are dealt with.' },
      { name: 'Reviewer', instruction: 'Review the pull request with fresh eyes: correctness, tests, naming, risk. Post a review with line comments (github_review). When nothing is left to fix and the checks pass, approve it and end with VERDICT: approve.' },
    ],
  },
  {
    id: 'draft-approve',
    label: 'Draft and check',
    hint: 'One agent drafts a reply or a document, another checks it against what was asked.',
    roles: [
      { name: 'Drafter', instruction: 'Write the draft from the work below. Keep it short and in my voice. Save it as a draft: never send. Hand over with the draft text.' },
      { name: 'Checker', instruction: 'Check the draft against what was asked: is anything missing, wrong or too long? If it needs changes, list them and hand back. If it is ready, end with VERDICT: approve.' },
    ],
  },
  {
    id: 'application',
    label: 'Application and review',
    hint: 'One agent prepares an application or a form, another reviews it and asks for what is missing.',
    roles: [
      { name: 'Applicant', instruction: 'Prepare the application from what is known. Answer every question the reviewer asked, and say what you could not fill in. Hand over when it is complete as far as you can take it.' },
      { name: 'Reviewer', instruction: 'Review the application. List exactly what is missing or unclear. If it is complete, end with VERDICT: approve. If you need something only the person can give, end with VERDICT: disagree and say what.' },
    ],
  },
];

const field = 'h-8 w-full rounded-lg border border-border/70 bg-bg px-2.5 text-[12.5px] focus:border-brand-500/50 focus:outline-none';
const label = 'block text-[11px] font-medium uppercase tracking-wider text-fg-subtle';

export interface EditableRole {
  name: string;
  instruction: string;
  /** An agent the person already has. Empty means a new one is started when the role's turn comes. */
  sessionId?: string;
  /** The person chose "an agent I already have" for this role, whether or not one is picked yet. Not sent. */
  wantsExisting?: boolean;
}
/**
 * Two to four roles: a name, what each does, and (on the New loop form) who plays it, chosen the same way as everywhere
 * else an agent is asked for (AgentChoice: a new agent, or one you already have). Shared with the routine form, which
 * has no agent choice (it starts a fresh loop for every message).
 */
export function RolesEditor({ roles, onChange, choosable }: { roles: EditableRole[]; onChange: (r: EditableRole[]) => void; choosable?: { busy: ReadonlySet<string> } }) {
  const set = (i: number, patch: Partial<EditableRole>) => onChange(roles.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  return (
    <div className="space-y-2" data-testid="loop-roles">
      {roles.map((r, i) => (
        <div key={i} className="rounded-lg border border-border/60 p-2" data-testid="loop-role">
          <div className="flex items-center gap-2">
            <span className="text-[11px] text-fg-subtle">{i + 1}.</span>
            <input value={r.name} onChange={(e) => set(i, { name: e.target.value })} maxLength={40} placeholder="Role, e.g. Reviewer" className={`${field} flex-1`} aria-label={`Role ${i + 1} name`} data-testid="loop-role-name" />
            {roles.length > 2 && (
              <button type="button" onClick={() => onChange(roles.filter((_, j) => j !== i))} aria-label={`Remove ${r.name || `role ${i + 1}`}`} className="text-fg-subtle hover:text-danger" data-testid="loop-role-remove">
                <UIcon name="solar:trash-bin-minimalistic-linear" size={14} aria-hidden />
              </button>
            )}
          </div>
          {choosable && (
            <div className="mt-1.5" data-testid="loop-role-agent">
              <AgentChoice
                value={r.sessionId}
                onChange={(id) => set(i, { sessionId: id })}
                // One update for both facts: two separate ones would each start from the same old roles, and the
                // second would undo the first (going back to "a new agent" would keep the agent that was picked).
                onMode={(m) => set(i, m === 'existing' ? { wantsExisting: true } : { wantsExisting: false, sessionId: undefined })}
                newTitle="A new agent"
                newHint="Starts when its turn comes, in the project the work is about"
                existingTitle="An agent I already have"
                existingHint="Briefed in its own conversation"
                exclude={new Set([...choosable.busy, ...roles.filter((_, j) => j !== i).map((x) => x.sessionId).filter((x): x is string => !!x)])}
                compact
                testPrefix={`loop-role-${i}`}
              />
            </div>
          )}
          <textarea value={r.instruction} onChange={(e) => set(i, { instruction: e.target.value })} rows={3} maxLength={1500} placeholder="What this role does, and when it hands over" className={`${field} mt-1.5 h-auto py-1.5`} aria-label={`Role ${i + 1} instructions`} data-testid="loop-role-instruction" />
        </div>
      ))}
      {roles.length < 4 && (
        <button type="button" onClick={() => onChange([...roles, { name: '', instruction: '' }])} className="text-[12px] text-fg-muted hover:text-fg" data-testid="loop-role-add">
          + Add a role
        </button>
      )}
    </div>
  );
}

export const rolesReady = (roles: { name: string }[]) => roles.length >= 2 && roles.every((r) => r.name.trim().length > 0);

/** Pick a starting point. Blank gives two empty roles. */
export function TemplatePicker({ onPick }: { onPick: (t: LoopTemplate | null) => void }) {
  return (
    <div className="flex flex-wrap gap-1.5" data-testid="loop-templates" role="group" aria-label="Start from">
      {LOOP_TEMPLATES.map((t) => (
        <button key={t.id} type="button" title={t.hint} onClick={() => onPick(t)} className="rounded-full border border-border/70 px-2.5 py-1 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid={`loop-template-${t.id}`}>
          {t.label}
        </button>
      ))}
      <button type="button" onClick={() => onPick(null)} className="rounded-full border border-border/70 px-2.5 py-1 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="loop-template-blank">
        Blank
      </button>
    </div>
  );
}

/** Agents already in a loop that is still going: they cannot take a second role. */
function useBusyAgents(): ReadonlySet<string> {
  const loops = useQuery({ queryKey: ['loops'], queryFn: api.loops, staleTime: 5_000 });
  return useMemo(() => {
    const busy = new Set<string>();
    for (const l of loops.data?.loops ?? []) {
      if (l.state === 'done' || l.state === 'stopped' || l.state === 'failed') continue;
      for (const r of l.roles) if (r.sessionId) busy.add(r.sessionId);
    }
    return busy;
  }, [loops.data]);
}

export function NewLoopForm({ onDone, onCancel }: { onDone: (l: Loop) => void; onCancel?: () => void }) {
  const busy = useBusyAgents();
  const [brief, setBrief] = useState('');
  const [rounds, setRounds] = useState('5');
  const [roles, setRoles] = useState<EditableRole[]>(LOOP_TEMPLATES[0].roles);
  const start = useMutation({
    mutationFn: () =>
      api.loopStart({
        brief: brief.trim(),
        maxRounds: Number(rounds) || 5,
        roles: roles.map((r) => ({ name: r.name.trim(), instruction: r.instruction.trim(), ...(r.sessionId && r.wantsExisting !== false ? { sessionId: r.sessionId } : {}) })),
      }),
    onSuccess: onDone,
  });
  // A role that says "an agent I already have" has to name one: Start waits for it.
  const can = brief.trim().length > 2 && rolesReady(roles) && !roles.some((r) => r.wantsExisting && !r.sessionId);
  return (
    <form className="space-y-3" onSubmit={(e) => (e.preventDefault(), can && start.mutate())} data-testid="loop-form">
      <label className={label}>
        The work
        <textarea value={brief} onChange={(e) => setBrief(e.target.value)} rows={3} placeholder="What should come out of this. Paste the pull request, ticket or message it is about." className={`${field} mt-1 h-auto py-1.5 normal-case tracking-normal`} data-testid="loop-brief" aria-label="The work" />
      </label>
      <div>
        <p className={`${label} mb-1`}>Start from</p>
        <TemplatePicker onPick={(t) => setRoles(t ? t.roles : [{ name: '', instruction: '' }, { name: '', instruction: '' }])} />
      </div>
      <div>
        <p className={`${label} mb-1`}>Who takes part</p>
        <RolesEditor roles={roles} onChange={setRoles} choosable={{ busy }} />
      </div>
      <label className="flex items-center gap-2 text-[12px] text-fg-muted">
        Stop and ask me after
        <input value={rounds} onChange={(e) => setRounds(e.target.value.replace(/\D/g, ''))} inputMode="numeric" className={`${field} w-14`} data-testid="loop-rounds" aria-label="Rounds" />
        rounds
      </label>
      <p className="text-[11.5px] text-fg-subtle">
        A role with a new agent gets its own session when its turn comes, in the project the work is about. A role with an agent you picked is briefed in that agent&apos;s own conversation. It stops and asks you when a role thinks it is ready, or when two roles cannot agree. Merging, deploying and sending are always your step.
      </p>
      {start.error && <p className="text-[12px] text-danger" role="alert">{(start.error as Error).message}</p>}
      <div className="flex justify-end gap-2">
        {onCancel && <Button size="sm" variant="ghost" type="button" onClick={onCancel}>Cancel</Button>}
        <Button size="sm" type="submit" disabled={!can || start.isPending} data-testid="loop-start">Start loop</Button>
      </div>
    </form>
  );
}

/** The New loop dialog, opened from the Groups header. */
export function NewLoopModal({ onClose, onStarted }: { onClose: () => void; onStarted?: (l: Loop) => void }) {
  const qc = useQueryClient();
  return (
    <Modal open onClose={onClose} title="New loop" size="lg">
      <NewLoopForm
        onCancel={onClose}
        onDone={(l) => {
          void qc.invalidateQueries({ queryKey: ['loops'] });
          onStarted?.(l);
          onClose();
        }}
      />
    </Modal>
  );
}

const VERDICT_WORDS: Record<string, string> = { handoff: 'handed over', approve: 'thinks it is ready', disagree: 'cannot agree' };

function Timeline({ events }: { events: LoopEvent[] }) {
  if (events.length === 0) return <p className="text-[12px] text-fg-muted" data-testid="loop-timeline-empty">The first role is working. Its hand-off shows here.</p>;
  return (
    <ol className="space-y-2" data-testid="loop-timeline">
      {events.map((e) => (
        <li key={e.id} className="rounded-lg border border-border/60 p-2.5" data-testid="loop-event" data-verdict={e.verdict}>
          <p className="text-[12px] font-medium text-fg">
            {e.role} <span className={`font-normal ${e.verdict === 'handoff' ? 'text-fg-muted' : 'text-warning'}`}>{VERDICT_WORDS[e.verdict] ?? e.verdict}</span>
          </p>
          <p className="mt-1 max-h-40 overflow-y-auto whitespace-pre-wrap text-[12px] text-fg-muted">{e.text.replace(/^\W*VERDICT:.*$/gim, '').trim() || '(no text)'}</p>
        </li>
      ))}
    </ol>
  );
}

/** What earlier loops learned about this folder: each one can be forgotten, since a lesson can stop being true. */
function Lessons({ loopId }: { loopId: string }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ['loops', loopId, 'memory'], queryFn: () => api.loopMemory(loopId) });
  const forget = useMutation({ mutationFn: (id: string) => api.loopForget(id), onSuccess: () => void qc.invalidateQueries({ queryKey: ['loops', loopId, 'memory'] }) });
  const notes = q.data?.notes ?? [];
  if (notes.length === 0) return null;
  return (
    <details className="rounded-lg border border-border/60 px-2.5 py-2" data-testid="loop-lessons">
      <summary className="cursor-pointer text-[12px] text-fg-muted">What loops have learned about this folder ({notes.length})</summary>
      <p className="mt-1 text-[11.5px] text-fg-subtle">Every role starts with these, as notes to weigh and not as rules. Forget one that is no longer true.</p>
      <ul className="mt-1.5 space-y-1">
        {notes.map((n) => (
          <li key={n.id} className="flex items-start gap-2 text-[12px] text-fg-muted" data-testid="loop-lesson">
            <span className="min-w-0 flex-1">{n.note}</span>
            <button type="button" disabled={forget.isPending} onClick={() => forget.mutate(n.id)} aria-label={`Forget: ${n.note}`} className="shrink-0 text-fg-subtle hover:text-danger" data-testid="loop-lesson-forget">
              <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
            </button>
          </li>
        ))}
      </ul>
    </details>
  );
}

export const DECIDING: LoopState[] = ['needs_approval', 'needs_you', 'max_rounds'];
export const FINISHED: LoopState[] = ['done', 'stopped', 'failed'];

/** One role's session, live, with its composer: the same conversation as in Sessions. */
function RolePane({ role, active, onOpenSession }: { role: LoopRole; active: boolean; onOpenSession?: (id: string) => void }) {
  const live = useSessionEvents(role.sessionId ?? '');
  return (
    <section className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-border/70" data-testid="loop-pane" data-active={active ? '1' : '0'}>
      <header className="flex items-center gap-2 border-b border-border/60 px-3 py-1.5">
        <span className={`h-2 w-2 shrink-0 rounded-full ${active ? 'bg-brand-400' : 'bg-border'}`} aria-hidden />
        <span className="min-w-0 flex-1 truncate text-[12.5px] font-medium text-fg">{role.name}</span>
        <span className="text-[11px] text-fg-subtle">{active ? 'its turn' : role.sessionId ? 'waiting' : ''}</span>
        {role.sessionId && onOpenSession && (
          <button type="button" onClick={() => onOpenSession(role.sessionId!)} title="Open it on its own" className="text-fg-subtle hover:text-fg" data-testid="loop-role-open" aria-label={`Open ${role.name} on its own`}>
            <UIcon name="solar:arrow-right-up-linear" size={13} aria-hidden />
          </button>
        )}
      </header>
      <div className="min-h-0 flex-1">
        {role.sessionId ? (
          <SessionDetail key={role.sessionId} sessionId={role.sessionId} events={live.events} rehydrateKey={live.rehydrateKey} noPanel />
        ) : (
          <p className="p-4 text-[12px] text-fg-muted" data-testid="loop-pane-pending">
            {role.name} starts when its turn comes, as a new agent. Its conversation shows here then.
          </p>
        )}
      </div>
    </section>
  );
}

/** The roles side by side: up to three in view, the rest a swipe away. */
function SplitView({ l, onOpenSession }: { l: Loop; onOpenSession?: (id: string) => void }) {
  const n = l.roles.length;
  const turnRole = l.state === 'running' ? l.turn % n : -1;
  return (
    <div className="flex h-[min(70vh,720px)] min-h-[420px] gap-3 overflow-x-auto pb-1 [scroll-snap-type:x_proximity]" data-testid="loop-split" data-panes={n}>
      {l.roles.map((r) => (
        <div key={r.index} className="flex min-h-0 min-w-[320px] [scroll-snap-align:start]" style={{ flex: n <= 3 ? '1 1 0' : '0 0 calc((100% - 1.5rem) / 3)' }}>
          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            <RolePane role={r} active={r.index === turnRole} onOpenSession={onOpenSession} />
          </div>
        </div>
      ))}
    </div>
  );
}

/** One loop: where it stands, what you can do about it, the agents side by side, and the hand-offs. */
export function LoopDetail({ id, onBack, onOpenSession }: { id: string; onBack?: () => void; onOpenSession?: (sessionId: string) => void }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ['loops', id], queryFn: () => api.loop(id), refetchInterval: 4000 });
  const [say, setSay] = useState('');
  const decide = useMutation({
    mutationFn: (a: 'continue' | 'accept' | 'stop') => api.loopDecide(id, a, say),
    onSuccess: () => {
      setSay('');
      void qc.invalidateQueries({ queryKey: ['loops'] });
      void qc.invalidateQueries({ queryKey: ['tasks'] });
    },
  });
  const l = q.data?.loop;
  if (!l) return <p className="text-[12px] text-fg-muted">{q.isError ? 'That loop is not there.' : 'Loading…'}</p>;
  const asks = DECIDING.includes(l.state);
  const over = l.state === 'done' || l.state === 'stopped';
  return (
    <div className="space-y-3" data-testid="loop-detail" data-state={l.state}>
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1">
          {onBack && <button type="button" onClick={onBack} className="text-[12px] text-fg-muted hover:text-fg" data-testid="loop-back">← Back</button>}
          <h3 className={`${onBack ? 'mt-1 ' : ''}flex items-center gap-2 truncate text-[14px] font-medium text-fg`}>
            <UIcon name="solar:refresh-circle-bold-duotone" size={16} className={`shrink-0 ${STATE[l.state].tone}`} aria-hidden />
            <span className="truncate">{l.name}</span>
          </h3>
          <p className={`text-[12px] ${STATE[l.state].tone}`} data-testid="loop-progress">{loopProgress(l)}</p>
          {(l.project || (l.groups?.length ?? 0) > 0) && (
            <p className="text-[11.5px] text-fg-subtle" data-testid="loop-where">{[l.project, ...(l.groups ?? [])].filter(Boolean).join(' · ')}</p>
          )}
        </div>
        {!over && (
          <div className="flex shrink-0 flex-wrap items-center justify-end gap-2" data-testid="loop-decide">
            <Button size="sm" variant="ghost" onClick={() => window.confirm('Stop this loop? What the agents already did stays where it is.') && decide.mutate('stop')} disabled={decide.isPending} data-testid="loop-stop">Stop</Button>
            {asks && <Button size="sm" variant="outline" onClick={() => decide.mutate('continue')} disabled={decide.isPending} data-testid="loop-continue">Keep going{say.trim() ? ' with this' : ''}</Button>}
            {l.state === 'needs_approval' && <Button size="sm" onClick={() => decide.mutate('accept')} disabled={decide.isPending} data-testid="loop-accept">Accept</Button>}
          </div>
        )}
      </div>
      {asks && !over && (
        <label className={label}>
          {l.state === 'needs_approval' ? 'Anything to add before you accept? (optional)' : 'Your decision, in words (optional)'}
          <textarea value={say} onChange={(e) => setSay(e.target.value)} rows={2} className={`${field} mt-1 h-auto py-1.5 normal-case tracking-normal`} data-testid="loop-say" aria-label="Your decision" />
        </label>
      )}
      {l.state === 'needs_approval' && !over && <p className="text-[11.5px] text-fg-subtle">Accepting ends the loop. Merging and deploying are still yours to do.</p>}
      {decide.error && <p className="text-[12px] text-danger" role="alert">{(decide.error as Error).message}</p>}
      <SplitView l={l} onOpenSession={onOpenSession} />
      {l.roles.length > 3 && <p className="text-[11.5px] text-fg-subtle">Three agents show at a time. Scroll sideways for the rest.</p>}
      <details open className="rounded-xl border border-border/60 px-3 py-2" data-testid="loop-handoffs">
        <summary className="cursor-pointer text-[12.5px] font-medium text-fg">Hand-offs</summary>
        <div className="mt-2"><Timeline events={q.data?.events ?? []} /></div>
      </details>
      <Lessons loopId={id} />
    </div>
  );
}

export type By = 'state' | 'project' | 'group';
export const BY_LABEL: Record<By, string> = { state: 'By state', project: 'By project', group: 'By group' };

/** Roles for a routine's loop, kept as the API expects them. */
export function toSpecRoles(roles: { name: string; instruction: string }[]): LoopRole[] {
  return roles.map((r, i) => ({ index: i, name: r.name.trim(), instruction: r.instruction.trim() }));
}
