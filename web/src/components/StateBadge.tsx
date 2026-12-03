import { StatusPill, type StatusPillTone } from '@equal-work/ui';
import { KIND_FOR_STATE, StateIndicator } from './StateIndicator';
import { RuntimeIcon, runtimeName } from './RuntimeIcon';
import type { Runtime, SessionState, SessionSummary } from '../lib/api';

/**
 * Why a running session sometimes has to be guessed at.
 *
 * jcode's session list reports "idle" for every session it has ever created,
 * so the Manager reads recency of writes instead. That is real evidence but it
 * is not an observation, and it has a knowable failure mode: a session that
 * stopped moments ago still reads as running for up to a minute and a half.
 * Saying so costs one tooltip and is the difference between a tool that is
 * trusted and one that is quietly wrong.
 */
const INFERRED_HINT =
  'Running: jcode wrote to this session in the last 90 seconds. ' +
  'The session list does not report activity, so this is inferred from recent writes.';

const tones: Record<SessionState, StatusPillTone> = {
  RUNNING: 'brand',
  WAITING: 'warning',
  ERROR: 'danger',
  COMPLETED: 'success',
  IDLE: 'neutral',
  STOPPING: 'warning',
  DISCONNECTED: 'danger',
  RECONNECTING: 'warning',
  UNKNOWN: 'neutral',
};

// Status is never conveyed by colour alone: each state has a distinct word, and
// the label is what a screen reader announces.
const labels: Record<SessionState, string> = {
  RUNNING: 'Running',
  WAITING: 'Waiting',
  ERROR: 'Error',
  COMPLETED: 'Completed',
  IDLE: 'Idle',
  STOPPING: 'Stopping',
  DISCONNECTED: 'Disconnected',
  RECONNECTING: 'Reconnecting',
  UNKNOWN: 'Unknown',
};

export function StateBadge({
  state,
  rawStatus,
  stateSource,
}: {
  state: SessionState;
  rawStatus?: string;
  stateSource?: 'OBSERVED' | 'INFERRED';
}) {
  // An unmapped upstream status shows its raw value rather than being silently
  // flattened into "Unknown", which would hide a jcode change from the user.
  const label = state === 'UNKNOWN' && rawStatus ? rawStatus : labels[state];
  const inferred = stateSource === 'INFERRED' && state === 'RUNNING';
  return (
    // size="sm" is hardcoded to 10px upstream, which is below comfortable
    // reading size. className wins, so the pill keeps its compact height with
    // legible text.
    <span title={inferred ? INFERRED_HINT : undefined}>
      <StatusPill tone={tones[state]} size="sm" className="text-[12px]">
        {label}
      </StatusPill>
    </span>
  );
}

/**
 * The state as an indicator alone.
 *
 * Drawn shapes rather than icon-set glyphs: see StateIndicator for why. Colour is
 * never the only carrier, and neither is shape: the state's word is on the element
 * as both `title` (so hovering explains it) and visually-hidden text (so a screen
 * reader announces "Idle", not "image").
 */
export function StateIcon({
  state,
  rawStatus,
  stateSource,
  size = 14,
}: {
  state: SessionState;
  rawStatus?: string;
  stateSource?: 'OBSERVED' | 'INFERRED';
  size?: number;
}) {
  const base = state === 'UNKNOWN' && rawStatus ? rawStatus : labels[state];
  const inferred = stateSource === 'INFERRED' && state === 'RUNNING';
  // The visible tooltip carries the caveat; the announced label stays the plain
  // word, so a screen reader is not read a paragraph on every row.
  return (
    <span className="inline-flex shrink-0 items-center" title={inferred ? INFERRED_HINT : base}>
      <StateIndicator kind={KIND_FOR_STATE[state]} size={size} />
      <span className="sr-only">{base}</span>
    </span>
  );
}

/**
 * "Needs you", as an indicator.
 *
 * Kept distinct from the state indicator rather than folded into it: a session can
 * be idle *and* waiting on a human, and collapsing the two would lose the reason
 * the row is worth looking at. Its expanding halo is the only outward motion in
 * the set, which is what makes it findable while scrolling.
 */
const ATTENTION_WORDS: Record<string, string> = {
  error: 'hit an error',
  waiting: 'waiting for you',
  tool_failure: 'a tool failed',
  no_reply: 'ended without a reply (the model returned nothing)',
  completed: 'finished',
  tasks: 'open tasks',
};

export function AttentionIcon({ reasons, size = 14 }: { reasons?: string[]; size?: number }) {
  const label = reasons?.length ? `Needs you: ${reasons.map((r) => ATTENTION_WORDS[r] ?? r).join(', ')}` : 'Needs you';
  return (
    <span className="inline-flex shrink-0 items-center" title={label}>
      <StateIndicator kind="attention" size={size} />
      <span className="sr-only">{label}</span>
    </span>
  );
}

export function formatBytes(bytes: number): string {
  if (bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  const index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const value = bytes / 1024 ** index;
  return `${value >= 10 || index === 0 ? Math.round(value) : value.toFixed(1)} ${units[index]}`;
}

export function sessionLabel(session: SessionSummary): string {
  if (session.displayName) return session.displayName;
  if (session.title) return session.title;
  // A sub-agent is given a task label by whoever spawned it, and almost never
  // gets a title of its own, so without this an entire swarm reads as a list of
  // animal names. Below a user-chosen name and the agent's own title, because
  // both of those are more specific.
  if (session.agentLabel) return session.agentLabel;
  // The jcode session id is opaque, so the readable middle segment is used as a
  // last resort rather than deriving any meaning from the id itself.
  const parts = session.sessionId.split('_');
  return parts.length > 1 ? parts[1] : session.sessionId;
}

/**
 * Which agent runs a session.
 *
 * A separate mark rather than a variant of the state indicator, though folding
 * it in was the first idea. The state gutter answers exactly one question,
 * "is this one working", and that is what makes a long list scannable: one
 * column, one meaning, every row. Encoding the runtime there would multiply
 * nine states by three runtimes into twenty-seven glyphs, and the two facts
 * are independent, so a reader would have to decode a shape to learn either.
 *
 * The brand mark, not a monogram. This was "CC" in a pill, on the reasoning
 * that both runtimes were Claude underneath so any logo would be the same logo
 * twice. Codex made that false: three runtimes from two companies, whose marks
 * are instantly distinguishable where two-letter codes would have needed a
 * legend.
 *
 * Still nothing for jcode. It is the overwhelming majority and the default, so
 * marking it too would put a badge on every row and make the unusual one
 * harder to spot rather than easier: the mark means "this one is different".
 * The tooltip and screen-reader text name the runtime in full, so nothing
 * depends on recognising a logo.
 */
export function RuntimeMark({ runtime }: { runtime?: Runtime }) {
  if (!runtime || runtime === 'jcode') return null;
  return (
    <span
      data-runtime-mark={runtime}
      title={`Runs on the ${runtimeName(runtime)} CLI`}
      // Tinted by runtime so the two are told apart at a glance even before
      // the shape resolves, at the small size a list row allows.
      className={[
        'inline-flex h-[18px] w-[18px] shrink-0 items-center justify-center rounded',
        runtime === 'claude-code'
          ? 'border border-warning/30 bg-warning/10 text-warning'
          : 'border border-brand-500/30 bg-brand-500/10 text-brand-300',
      ].join(' ')}
    >
      <RuntimeIcon runtime={runtime} size={11} />
      <span className="sr-only">{runtimeName(runtime)} session</span>
    </span>
  );
}
