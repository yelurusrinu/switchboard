import { afterEach, describe, expect, it } from 'vitest';
import { whyFor, stopAskingWhy } from './petWhy';
import type { InboxItem } from './api';

const item = (over: Partial<InboxItem> = {}): InboxItem =>
  ({ id: 'gmail-thread-a', source: 'gmail', title: 'PAN failed', summary: '', sender: 'Rajvi', priority: 'medium', status: 'done', read: true, sourceTime: '', kind: 'client', fullContent: 'From: Rajvi <rajvi@hdfc.bank.in>', ...over }) as InboxItem;

afterEach(() => window.localStorage.clear());

describe('pet asks why', () => {
  it('asks after a hand-over, and after a done in a few seconds, but not a slow one', () => {
    const t0 = Date.parse('2026-09-29T10:00:00Z');
    expect(whyFor({ item: item(), action: 'handover', note: 'existing session' }, t0)?.question).toMatch(/always go there/);
    window.localStorage.clear();
    expect(whyFor({ item: item(), action: 'done', secondsOpen: 40 }, t0)).toBeNull();
    expect(whyFor({ item: item(), action: 'done', secondsOpen: 3 }, t0)?.question).toMatch(/safe to skip/);
  });

  it('does not nag: once per sender and action, 10 minutes apart, never on bulk, and off when asked', () => {
    const t0 = Date.parse('2026-09-29T10:00:00Z');
    expect(whyFor({ item: item(), action: 'mute' }, t0)).not.toBeNull();
    expect(whyFor({ item: item({ id: 'b', fullContent: 'From: x@acme.example' }), action: 'mute' }, t0 + 60_000)).toBeNull(); // too soon
    expect(whyFor({ item: item(), action: 'mute' }, t0 + 11 * 60_000)).toBeNull(); // same sender and action
    expect(whyFor({ item: item({ id: 'c', fullContent: 'From: y@globex.example' }), action: 'mute' }, t0 + 12 * 60_000)).not.toBeNull();
    expect(whyFor({ item: item({ id: 'd', fullContent: 'From: z@z.example' }), action: 'handover', via: 'bulk' }, t0 + 30 * 60_000)).toBeNull();
    stopAskingWhy();
    expect(whyFor({ item: item({ id: 'e', fullContent: 'From: w@w.example' }), action: 'handover' }, t0 + 60 * 60_000)).toBeNull();
  });
});
