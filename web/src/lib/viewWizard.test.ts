import { describe, expect, it } from 'vitest';
import type { InboxItem } from './api';
import { BRIEF_PROMPT, VIEW_IDEAS, companyOf, composeBrief, suggestViews } from './viewWizard';

const base = { priority: 'medium', read: true, sourceTime: new Date().toISOString() };
const mail = (n: number, from: string, extra: Partial<InboxItem> = {}): InboxItem =>
  ({ ...base, id: `gmail-${from}-${n}`, source: 'gmail', status: 'pending', kind: 'client', title: `t${n}`, sender: 'X', fullContent: `--- d ---\nFrom: X <x${n}@${from}>\nTo: me@x.com\n\nhello`, ...extra }) as InboxItem;
const many = (k: number, from: string) => Array.from({ length: k }, (_, n) => mail(n, from));

describe('companyOf', () => {
  it('names a company from its domain, and nobody from a personal address', () => {
    expect(companyOf('a@hdfc.bank.in')).toBe('HDFC');
    expect(companyOf('a@ripplehire.com')).toBe('Ripplehire');
    // Up to four letters reads as an acronym (HDFC, ICICI is five so is a name), longer ones as a name.
    expect(companyOf('a@mail.acme.co.uk')).toBe('ACME');
    expect(companyOf('a@infosec.io')).toBe('Infosec');
    expect(companyOf('a@gmail.com')).toBe('');
    expect(companyOf('nobody')).toBe('');
  });
});

describe('suggestViews', () => {
  it('suggests a company that fills the inbox, with the reason and the count', () => {
    const s = suggestViews([...many(7, 'hdfc.bank.in'), ...many(2, 'acme.com')]);
    expect(s.map((x) => x.title)).toEqual(['Everything from HDFC']);
    expect(s[0].reason).toBe('7 messages from hdfc.bank.in wait on you');
    expect(s[0].sources).toEqual(['mail']);
  });
  it('suggests nothing for a handful of messages', () => {
    expect(suggestViews(many(4, 'hdfc.bank.in'))).toEqual([]);
    expect(suggestViews([])).toEqual([]);
  });
  it('ignores personal addresses and mail that is not from a client', () => {
    expect(suggestViews(many(9, 'gmail.com'))).toEqual([]);
    expect(suggestViews(Array.from({ length: 9 }, (_, n) => mail(n, 'hdfc.bank.in', { kind: 'automated' })))).toEqual(
      expect.not.arrayContaining([expect.objectContaining({ title: 'Everything from HDFC' })]),
    );
  });
  it('suggests chasing replies when several are waiting on others', () => {
    const waiting = Array.from({ length: 4 }, (_, n) => ({ ...mail(n, 'acme.com'), status: 'done', awaitingSince: new Date().toISOString() }) as InboxItem);
    const s = suggestViews(waiting);
    expect(s[0].title).toBe('Chasing replies');
    expect(s[0].reason).toBe('You wrote last in 4 conversations with no answer');
  });
  it('suggests urgent, code and Slack from what is there, each reading the right place', () => {
    const urgent = Array.from({ length: 3 }, (_, n) => mail(n, 'acme.com', { kind: 'other', triage: { urgency: 'high', stale: false } as InboxItem['triage'] }));
    const code = Array.from({ length: 3 }, (_, n) => ({ ...base, id: `gh-${n}`, source: 'github', status: 'pending', title: 'PR', kind: 'code' }) as InboxItem);
    const chat = Array.from({ length: 5 }, (_, n) => ({ ...base, id: `sl-${n}`, source: 'slack', status: 'pending', title: 'q', channel: 'Direct message', mentioned: true }) as InboxItem);
    const s = suggestViews([...urgent, ...code, ...chat]);
    const by = Object.fromEntries(s.map((x) => [x.id, x]));
    expect(by['sg-urgent'].reason).toBe('3 messages read as urgent right now');
    expect(by['sg-code'].sources).toEqual(['github']);
    expect(by['sg-chat'].sources).toEqual(['chat']);
  });
  it('gives at most four, the weightiest first, and none the person already has', () => {
    const items = [...many(30, 'hdfc.bank.in'), ...many(20, 'ripplehire.com'), ...many(12, 'acme.com'),
      ...Array.from({ length: 12 }, (_, n) => mail(n, 'news.io', { kind: 'newsletter' })),
      ...Array.from({ length: 5 }, (_, n) => ({ ...mail(n, 'acme.com'), status: 'done', awaitingSince: new Date().toISOString() }) as InboxItem)];
    const s = suggestViews(items);
    expect(s.length).toBeLessThanOrEqual(4);
    expect(s[0].title).toBe('Everything from HDFC');
    expect(s.map((x) => x.weight)).toEqual([...s.map((x) => x.weight)].sort((a, b) => b - a));
    // A title they already have is not offered again, however it is capitalised.
    expect(suggestViews(items, ['everything from hdfc']).map((x) => x.title)).not.toContain('Everything from HDFC');
    expect(suggestViews(items, ['EVERYTHING FROM HDFC ']).map((x) => x.title)).not.toContain('Everything from HDFC');
    expect(suggestViews(items, ['Something else']).map((x) => x.title)).toContain('Everything from HDFC');
  });
});

describe('composeBrief', () => {
  const a = { about: 'Each account I sell to', lines: ['last', 'owes', 'next'] as const, range: 'month' as const, group: 'who' as const };
  it('turns the answers into plain sentences', () => {
    expect(composeBrief({ ...a, lines: [...a.lines] })).toBe(
      ['Each account I sell to.', 'For each one, show the last thing they said, who owes whom a reply and what to say or do next.', 'Look at the last 30 days.', 'Order them by person or company.', 'Link each line to its message.'].join('\n'),
    );
  });
  it('handles one line, none, and an about that already ends in a full stop', () => {
    expect(composeBrief({ ...a, lines: ['from'], about: 'Mail from Priya.  ' })).toContain('Mail from Priya.\nFor each one, show who it is from.\n');
    expect(composeBrief({ ...a, lines: [] })).not.toContain('For each one');
  });
});

describe('the ideas', () => {
  it('each has a name, a sentence, and answers to every question', () => {
    expect(VIEW_IDEAS.length).toBeGreaterThanOrEqual(4);
    for (const i of VIEW_IDEAS) {
      expect(i.title && i.about && i.icon, i.id).toBeTruthy();
      expect(i.lines.length, i.id).toBeGreaterThan(0);
      expect(i.sources.length, i.id).toBeGreaterThan(0);
    }
  });
  it('Today\'s brief says what its rules do, in sentences', () => {
    for (const w of ['Urgent', 'New', 'Meetings today', 'Waiting on others', 'Your tasks']) expect(BRIEF_PROMPT).toContain(w);
  });
});
