import { describe, expect, it } from 'vitest';
import { markShown, newNudgeState, nudgeFor, whenText } from './meetingNudge';

const T = Date.parse('2026-10-05T10:30:00Z');
const ev = { id: 'm1', start: new Date(T).toISOString() };
const min = 60_000;

describe('meeting nudges', () => {
  it('nudges 5 minutes before, then again at the start when you have not joined', () => {
    const s = newNudgeState();
    expect(nudgeFor(ev, T - 6 * min, s, false, false)).toBeNull();
    expect(nudgeFor(ev, T - 5 * min, s, false, false)).toBe('early');
    markShown(s, 'm1', 'early', false);
    expect(nudgeFor(ev, T - 2 * min, s, false, false)).toBeNull();
    expect(nudgeFor(ev, T + 20_000, s, false, false)).toBe('start');
    markShown(s, 'm1', 'start', false);
    expect(nudgeFor(ev, T + 2 * min, s, false, false)).toBeNull();
  });

  it('does not nudge at the start once you are in the call; while recording it still says the meeting started (Join only)', () => {
    const s = newNudgeState();
    markShown(s, 'm1', 'early', false);
    expect(nudgeFor(ev, T + 30_000, s, true, false)).toBeNull();
    expect(nudgeFor(ev, T + 30_000, s, false, true)).toBe('start');
  });

  it('while recording, the early nudge still comes (shown as Join only by the pet)', () => {
    const s = newNudgeState();
    expect(nudgeFor(ev, T - 4 * min, s, true, true)).toBe('early');
    markShown(s, 'm1', 'early', true);
    expect(nudgeFor(ev, T + 30_000, s, true, true)).toBe('start');
    markShown(s, 'm1', 'start', true);
    expect(nudgeFor(ev, T + 2 * min, s, true, true)).toBeNull();
  });

  it('still nudges when the call on the mic is the meeting before, running over', () => {
    const s = newNudgeState();
    markShown(s, 'm1', 'early', true);
    expect(nudgeFor(ev, T + 30_000, s, true, false)).toBe('start');
  });

  it('Join or Ignore ends it; a meeting opened late gets the start nudge only', () => {
    const s = newNudgeState();
    s.stage.set('m1', 'done');
    expect(nudgeFor(ev, T + 30_000, s, false, false)).toBeNull();
    const late = newNudgeState();
    expect(nudgeFor(ev, T + 3 * min, late, false, false)).toBe('start');
    expect(nudgeFor(ev, T + 11 * min, late, false, false)).toBeNull();
  });

  it('says when', () => {
    expect(whenText(ev.start, T - 4 * min)).toBe('Starts in 4 min');
    expect(whenText(ev.start, T)).toBe('Starting now');
    expect(whenText(ev.start, T + 3 * min)).toBe('Started 3 min ago');
  });
});
