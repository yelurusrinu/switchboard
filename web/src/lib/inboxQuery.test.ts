import { describe, expect, it } from 'vitest';
import cases from '../../../testdata/inbox-query-cases.json';
import type { InboxItem } from './api';
import { isStructured, leftOutBy, matchQuery } from './inboxQuery';

// Shared with the Go filter (backend/internal/inbox/filter_test.go).
const fixture = cases as unknown as {
  now: string;
  items: Record<string, InboxItem>;
  cases: { q: string; match: string[] }[];
  leaveOut: { rule: string; out: string[] }[];
};
const now = Date.parse(fixture.now);
const keys = (keep: (it: InboxItem) => boolean) => Object.entries(fixture.items).filter(([, it]) => keep(it)).map(([k]) => k).sort();

describe('inbox query', () => {
  for (const c of fixture.cases) {
    it(`${c.q}`, () => expect(keys((it) => matchQuery(c.q, it, now))).toEqual([...c.match].sort()));
  }
  for (const c of fixture.leaveOut) {
    it(`leave out ${c.rule}`, () => expect(keys((it) => leftOutBy(c.rule, it, now))).toEqual([...c.out].sort()));
  }
  it('knows a filter from a plain search', () => {
    expect(isStructured('from:x')).toBe(true);
    expect(isStructured('-deploy')).toBe(true);
    expect(isStructured('http://x.com')).toBe(false);
    expect(isStructured('deploy ok')).toBe(false);
  });
});
