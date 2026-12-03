import { describe, expect, it } from 'vitest';
import { buildDigest, digestSentence } from './digest';
import type { InboxItem, Task } from './api';

const now = new Date('2026-10-03T08:00:00');
const item = (o: Partial<InboxItem>): InboxItem => ({ id: 'x', source: 'gmail', title: 't', summary: '', priority: 'medium', status: 'pending', read: false, sourceTime: '2026-10-03T07:00:00', ...o }) as InboxItem;

describe('digest', () => {
  it('sorts what came in, what is urgent, and who owes you a reply', () => {
    const d = buildDigest(
      [
        item({ id: 'new' }),
        item({ id: 'old', sourceTime: '2026-10-01T09:00:00' }),
        item({ id: 'urgent', sourceTime: '2026-10-01T09:00:00', priority: 'high', triage: { urgency: 'high', stale: false } as InboxItem['triage'] }),
        item({ id: 'gmail-important', sourceTime: '2026-10-01T09:00:00', priority: 'high' }),
        item({ id: 'owed', status: 'done', awaitingSince: '2026-09-29T10:00:00' }),
        item({ id: 'recent-sent', status: 'done', awaitingSince: '2026-10-02T10:00:00' }),
      ],
      [{ id: 'k', source: 'manual', status: 'open', needsYou: true } as Task, { id: 'j', source: 'manual', status: 'open', needsYou: false } as Task, { id: 'a', source: 'plan', status: 'open', needsYou: true } as Task],
      now,
    );
    expect(d.overnight.map((i) => i.id)).toEqual(['new']);
    expect(d.urgent.map((i) => i.id)).toEqual(['urgent']);
    expect(d.waitingOnOthers.map((i) => i.id)).toEqual(['owed']);
    expect(d.tasks.map((t) => t.id)).toEqual(['k']);
    expect(digestSentence(d)).toBe('Good morning. 1 new since last evening, 1 urgent, 1 waiting on others for 2+ days, 1 task needs you.');
  });
});
