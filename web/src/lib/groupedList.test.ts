import { describe, expect, it } from 'vitest';
import type { InboxItem } from './api';
import { groupItems, groupedOrder, showsIssueHeading } from './groupedList';

const mk = (id: string, title: string, space?: string, issue?: string, o: Partial<InboxItem> = {}): InboxItem =>
  ({ id, source: 'gmail', title, summary: '', sender: 'Jane', status: 'pending', read: false, sourceTime: '2026-10-20T10:00:00Z', space: space ? { itemId: id, space, issue: issue ?? '' } : undefined, ...o }) as InboxItem;

describe('the grouped list', () => {
  const items = [
    mk('1', 'Renewal', 'HDFC', 'BGV'),
    mk('2', 'Report', 'HDFC', 'BGV'),
    mk('3', 'Invoice', 'HDFC', 'Billing'),
    mk('4', 'Quote', 'Acme', 'Quote'),
    mk('5', 'Lunch?', undefined, undefined),
  ];
  it('puts each message under its space and issue, with the Not sorted yet group last', () => {
    const g = groupItems(items);
    expect(g.map((s) => s.name)).toEqual(['HDFC', 'Acme', 'Not sorted yet']);
    const hdfc = g.find((s) => s.name === 'HDFC')!;
    expect(hdfc.issues.map((i) => [i.name, i.items.map((x) => x.id)])).toEqual([['BGV', ['1', '2']], ['Billing', ['3']]]);
    expect(hdfc.total).toBe(3);
  });
  it('uses the very same items (nothing copied or changed), so a row behaves as it does in the list', () => {
    const g = groupItems(items);
    expect(g.flatMap((s) => s.items).every((x) => items.includes(x))).toBe(true);
    expect(g.flatMap((s) => s.items)).toHaveLength(items.length);
  });
  it('ranks a group with an urgent waiting message first', () => {
    const urgent = mk('9', 'Fire', 'Zeta', 'Fire', { triage: { urgency: 'high', ask: 'now', stale: false } as InboxItem['triage'] });
    expect(groupItems([...items, urgent])[0].name).toBe('Zeta');
  });
  it('counts waiting separately from done', () => {
    const g = groupItems([mk('a', 'x', 'S', 'I'), mk('b', 'y', 'S', 'I', { status: 'done' })]);
    expect([g[0].waiting, g[0].total]).toEqual([1, 2]);
  });
  it('walks in drawn order, and skips what is folded away', () => {
    const g = groupItems(items);
    expect(groupedOrder(g, new Set())).toEqual(['1', '2', '3', '4', '5']);
    expect(groupedOrder(g, new Set(['HDFC']))).toEqual(['4', '5']);
    expect(groupedOrder(g, new Set(['HDFC\u0000BGV']))).toEqual(['3', '4', '5']);
  });
  it('does not repeat a subject as a sub-heading when it is the one message under it', () => {
    const g = groupItems(items);
    const acme = g.find((s) => s.name === 'Acme')!;
    expect(showsIssueHeading(acme, acme.issues[0])).toBe(false);
    const hdfc = g.find((s) => s.name === 'HDFC')!;
    expect(showsIssueHeading(hdfc, hdfc.issues[0])).toBe(true);
  });
  it('is empty for nothing', () => {
    expect(groupItems([])).toEqual([]);
    expect(groupedOrder([], new Set())).toEqual([]);
  });
});
