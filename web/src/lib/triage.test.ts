import { describe, expect, it } from 'vitest';
import { habitLines, needsTriage } from './triage';
import type { InboxItem } from './api';

const item = (id: string, extra: Partial<InboxItem> = {}): InboxItem =>
  ({ id, source: 'gmail', title: id, summary: '', priority: 'medium', status: 'pending', read: false, sourceTime: new Date().toISOString(), ...extra }) as InboxItem;

describe('triage', () => {
  it('reads waiting items with no read, or a stale one', () => {
    const t = { ask: 'x', urgency: 'normal' as const, forMe: true, suggestion: 'done' as const, updatedAt: '' };
    const got = needsTriage([item('a'), item('b', { triage: t }), item('c', { triage: { ...t, stale: true } }), item('d', { status: 'done' })]);
    expect(got.map((i) => i.id)).toEqual(['a', 'c']);
  });
  it('turns habits into short lines naming the agents', () => {
    const lines = habitLines(
      [
        { from: 'hdfc.bank.in', kind: 'client', n: 5, actions: { handover: 4, done: 1 }, sessions: { session_x: 4 }, reasons: ['PAN failures go to Issue Debug'] },
        { from: 'rare.com', kind: '', n: 1, actions: { done: 1 }, sessions: {}, reasons: [] },
      ],
      (id) => (id === 'session_x' ? 'Issue Debug' : undefined),
    );
    expect(lines).toEqual(['hdfc.bank.in client: handover 4, done 1; handed to Issue Debug (session_x); because "PAN failures go to Issue Debug"']);
  });
});
