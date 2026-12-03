/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { INTERRUPTS, INTERRUPTS_EVENT, interruptOn, setAllInterrupts, setInterrupt } from './interrupts';
import { describeNotification } from './notifications';
import type { ManagerEvent } from './useEventSocket';

afterEach(() => localStorage.clear());

const ev = (type: string, payload?: Record<string, unknown>): ManagerEvent => ({ type, seq: 1, timestamp: '2026-01-01T00:00:00Z', sessionId: 's1', payload });
const ctx = { labelFor: () => 'Alpha', selectedId: null as string | null, documentVisible: true };

describe('what may interrupt you: the switches', () => {
  it('every kind is on until the person switches it off, and a switch is remembered', () => {
    for (const i of INTERRUPTS) expect(interruptOn(i.kind)).toBe(true);
    setInterrupt('done', false);
    expect(interruptOn('done')).toBe(false);
    expect(interruptOn('asks')).toBe(true);
  });

  it('tells every open window when a switch moves', () => {
    const heard = vi.fn();
    window.addEventListener(INTERRUPTS_EVENT, heard);
    setInterrupt('news', false);
    window.removeEventListener(INTERRUPTS_EVENT, heard);
    expect(heard).toHaveBeenCalledTimes(1);
  });

  it('quiet mode turns every kind off, and back on', () => {
    setAllInterrupts(false);
    for (const i of INTERRUPTS) expect(interruptOn(i.kind)).toBe(false);
    setAllInterrupts(true);
    for (const i of INTERRUPTS) expect(interruptOn(i.kind)).toBe(true);
  });

  it('a damaged saved value is ignored, not trusted', () => {
    localStorage.setItem('dispatch.interrupts', '{not json');
    expect(interruptOn('asks')).toBe(true);
    localStorage.setItem('dispatch.interrupts', JSON.stringify({ asks: 'no' }));
    expect(interruptOn('asks')).toBe(true);
  });

  it('there is no switch for an approval: an agent is blocked on it', () => {
    expect(INTERRUPTS.map((i) => i.kind as string)).not.toContain('approvals');
  });
});

describe('agent banners follow the switches', () => {
  const cases: [string, ManagerEvent, Parameters<typeof setInterrupt>[0]][] = [
    ['a finished turn', ev('session.turn_completed', { lastText: 'All sorted.' }), 'done'],
    ['a question', ev('session.turn_completed', { lastText: 'Which one do you want?' }), 'asks'],
    ['waiting for your answer', ev('session.attention', { reason: 'waiting' }), 'asks'],
    ['a step that failed', ev('session.attention', { reason: 'tool_failure' }), 'failed'],
    ['an error', ev('session.error', { message: 'rate limit' }), 'failed'],
    ['a turn that finished with failed steps', ev('session.turn_completed', { lastText: 'Done.', toolsFailed: 2 }), 'failed'],
    ['a turn with no reply', ev('session.turn_completed', { noReply: true }), 'failed'],
    ['a terminal that failed', ev('terminal.exited', { exitCode: 1 }), 'failed'],
  ];
  for (const [name, event, kind] of cases) {
    it(`${name} is a banner while "${kind}" is on, and none once it is off`, () => {
      expect(describeNotification(event, ctx)).not.toBeNull();
      setInterrupt(kind, false);
      expect(describeNotification(event, ctx)).toBeNull();
    });
  }

  it('switching off one kind leaves the others speaking', () => {
    setInterrupt('done', false);
    expect(describeNotification(ev('session.turn_completed', { lastText: 'All sorted.' }), ctx)).toBeNull();
    expect(describeNotification(ev('session.turn_completed', { lastText: 'Should I go ahead?' }), ctx)).not.toBeNull();
    expect(describeNotification(ev('session.error', { message: 'x' }), ctx)).not.toBeNull();
  });
});
