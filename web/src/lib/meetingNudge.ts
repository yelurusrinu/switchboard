/**
 * When the pet nudges about a calendar meeting (docs/MEETINGS_PLAN.md, M2).
 *
 *   early   up to 5 minutes before it starts: "Starts in 4 min", with Join ·
 *           Join + take notes · Ignore
 *   start   at its start (from 15 s after, for 10 minutes), only if you have
 *           not joined: no call on the microphone
 *
 * While a recording runs (the meeting before, running over), both still
 * come, but say "You have a meeting" with Join only: no second recording.
 *
 * Join or Ignore ends it for that meeting. "Joined" is a guess from the
 * microphone (Switchboard cannot see inside Zoom or Teams): a call that was
 * already going at the early nudge (the meeting before, running over) does
 * not count as joining this one, so back-to-back meetings still get the
 * start nudge.
 */
export type Nudge = 'early' | 'start';

export interface NudgeState {
  /** What has been shown or answered, per meeting id. */
  stage: Map<string, Nudge | 'done'>;
  /** Whether a call was already on the mic when the early nudge showed. */
  callAtEarly: Map<string, boolean>;
}

export const EARLY_MS = 5 * 60_000;
export const START_GRACE_MS = 15_000;
export const LATE_MS = 10 * 60_000;

export function newNudgeState(): NudgeState {
  return { stage: new Map(), callAtEarly: new Map() };
}

export function nudgeFor(e: { id: string; start: string }, now: number, s: NudgeState, inCall: boolean, recording: boolean): Nudge | null {
  const at = Date.parse(e.start);
  if (Number.isNaN(at)) return null;
  const seen = s.stage.get(e.id);
  if (seen === 'done') return null;
  const gap = at - now;
  if (gap > EARLY_MS || now - at > LATE_MS) return null;
  if (gap > -START_GRACE_MS) return seen ? null : 'early';
  if (seen === 'start') return null;
  // Recording already (the meeting before, running over, or this one):
  // still told it has started, with Join only (no second recording).
  if (recording) return 'start';
  // Joined: a call is on now that was not on at the early nudge.
  const joined = inCall && !(s.callAtEarly.get(e.id) ?? false);
  return joined ? null : 'start';
}

/** Record that a nudge was shown (and whether a call was on then). */
export function markShown(s: NudgeState, id: string, n: Nudge, inCall: boolean) {
  s.stage.set(id, n);
  if (n === 'early') s.callAtEarly.set(id, inCall);
}

export function whenText(start: string, now: number): string {
  const mins = Math.round((Date.parse(start) - now) / 60_000);
  if (mins > 0) return `Starts in ${mins} min`;
  if (mins === 0) return 'Starting now';
  return `Started ${-mins} min ago`;
}
