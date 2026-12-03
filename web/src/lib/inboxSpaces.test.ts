import { describe, expect, it } from 'vitest';
import type { InboxItem } from './api';
import { spacesFromItems } from './inboxSpaces';

const item = (id: string, over: Partial<InboxItem> = {}): InboxItem =>
  ({ id, source: 'slack', title: `t-${id}`, sender: 'A', status: 'pending', read: true, sourceTime: '2026-10-01T00:00:00Z', ...over }) as InboxItem;

describe('spacesFromItems', () => {
  it('groups the list by its filing, catch-alls last', () => {
    const spaces = spacesFromItems([
      item('1', { space: { itemId: '1', space: 'Billing', issue: 'Invoices' } }),
      item('2', { space: { itemId: '2', space: 'Billing', issue: 'Invoices' }, status: 'done' }),
      item('3'),
      item('4', { space: { itemId: '4', space: '', issue: '', byPerson: true } }),
      item('5', { space: { itemId: '5', space: 'Hiring', issue: 'Offer' }, sourceTime: '2026-10-02T00:00:00Z' }),
    ]);
    expect(spaces.map((s) => s.name)).toEqual(['Hiring', 'Billing', 'No group', 'Not sorted yet']);
    const billing = spaces.find((s) => s.name === 'Billing')!;
    // Done ones stay on the map (it shows what the list shows), after waiting ones.
    expect(billing.total).toBe(2);
    expect(billing.waiting).toBe(1);
    expect(billing.issues[0].items.map((i) => i.id)).toEqual(['1', '2']);
    // Unfiled ones sit under their own subject.
    expect(spaces.find((s) => s.name === 'Not sorted yet')!.issues[0].name).toBe('t-3');
  });

  it('ranks urgent waiting groups first', () => {
    const spaces = spacesFromItems([
      item('1', { space: { itemId: '1', space: 'Calm', issue: 'x' }, sourceTime: '2026-10-09T00:00:00Z' }),
      item('2', { space: { itemId: '2', space: 'Hot', issue: 'y' }, triage: { urgency: 'high', ask: 'Reply', stale: false } as InboxItem['triage'] }),
    ]);
    expect(spaces[0].name).toBe('Hot');
    expect(spaces[0].urgent).toBe(1);
  });
});
