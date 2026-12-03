import { afterEach, describe, expect, it } from 'vitest';
import { maybeAskWhyMoved, onWhyQuestion, stopAskingWhy, type WhyQuestion } from './petWhy';

// The pet asks why after you move a message to another group, so that group learns what belongs in it.

afterEach(() => window.localStorage.clear());
const t0 = Date.parse('2026-10-25T10:00:00Z');
const move = (o: Partial<Parameters<typeof maybeAskWhyMoved>[0]> = {}) => ({
  itemId: 'gmail-thread-a', title: 'EPFO verification Confirmation', sender: 'Mamta', from: 'mamta@hdfc.bank.in',
  space: 'HDFC', issue: 'UAN verification', was: { space: 'HDFC', issue: 'Onboarding follow-ups' }, ...o,
});

describe('the pet asks why a message was moved', () => {
  it('names where it came from and where it went, and says which group the answer is for', () => {
    const heard: WhyQuestion[] = [];
    const off = onWhyQuestion((q) => heard.push(q));
    const q = maybeAskWhyMoved(move(), t0)!;
    off();
    expect(q.question).toContain('from HDFC › Onboarding follow-ups to HDFC › UAN verification');
    expect(q.move).toEqual({ space: 'HDFC', issue: 'UAN verification' });
    expect(q.action).toBe('move');
    expect(heard).toHaveLength(1);
  });

  it('asks differently when it had no group before', () => {
    expect(maybeAskWhyMoved(move({ was: null }), t0)!.question).toMatch(/You put .* in HDFC › UAN verification/);
  });

  it('does not ask when nothing changed, when taken out of a group, or for a bulk move', () => {
    expect(maybeAskWhyMoved(move({ was: { space: 'HDFC', issue: 'UAN verification' } }), t0)).toBeNull();
    expect(maybeAskWhyMoved(move({ space: '', issue: '' }), t0)).toBeNull();
    expect(maybeAskWhyMoved(move({ bulk: true }), t0)).toBeNull();
  });

  it('does not nag: 10 minutes apart, six a day, never the same sender to the same place twice, off when asked', () => {
    expect(maybeAskWhyMoved(move(), t0)).not.toBeNull();
    expect(maybeAskWhyMoved(move({ from: 'b@x.in', issue: 'Billing' }), t0 + 60_000)).toBeNull(); // too soon
    expect(maybeAskWhyMoved(move(), t0 + 11 * 60_000)).toBeNull(); // same sender, same place
    expect(maybeAskWhyMoved(move({ issue: 'Billing' }), t0 + 12 * 60_000)).not.toBeNull(); // same sender, new place
    stopAskingWhy();
    expect(maybeAskWhyMoved(move({ from: 'c@x.in', issue: 'Other' }), t0 + 60 * 60_000)).toBeNull();
  });

  it('stops at six a day', () => {
    let asked = 0;
    for (let i = 0; i < 9; i++) if (maybeAskWhyMoved(move({ from: `p${i}@x.in`, issue: `Issue ${i}` }), t0 + i * 11 * 60_000)) asked++;
    expect(asked).toBe(6);
  });
});
