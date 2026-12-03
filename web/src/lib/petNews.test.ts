import { beforeEach, describe, expect, it } from 'vitest';
import type { InboxItem } from './api';
import { newNewsState, newsActions, pickNews, WAIT_FOR_READ_MS } from './petNews';
import type { InboxNotifyPrefs } from './inboxNotify';

const prefs = { accounts: {}, vips: [], quiet: { on: false, from: '22:00', to: '08:00', vipsBreakThrough: true } } as unknown as InboxNotifyPrefs;
const item = (id: string, over: Partial<InboxItem> = {}): InboxItem =>
  ({ id, source: 'slack', title: `t ${id}`, summary: `hello from ${id}`, sender: 'Asha', channel: 'Direct message', status: 'pending', read: false, sourceTime: '2026-10-14T10:00:00Z', ...over }) as InboxItem;
const read = (ask: string, extra = {}) => ({ triage: { ask, urgency: 'normal', forMe: true, suggestion: 'reply', updatedAt: '', ...extra } as InboxItem['triage'] });

describe('pet news', () => {
  beforeEach(() => localStorage.clear());

  it('is quiet on the first look, then brings a new message with its read', () => {
    const s = newNewsState();
    const t0 = 1_000_000;
    expect(pickNews([item('a')], s, t0, prefs, true)).toBeNull();
    const n = pickNews([item('a'), item('b', read('Asha wants the invoice'))], s, t0 + 1000, prefs, true);
    expect(n?.item.id).toBe('b');
    expect(n?.line).toBe('Asha wants the invoice');
    expect(n?.read).toBe(true);
    // Never twice.
    expect(pickNews([item('a'), item('b', read('x'))], s, t0 + 10 * 60_000, prefs, true)).toBeNull();
  });

  it('waits for the read, then shows the message\'s own words', () => {
    const s = newNewsState();
    const t0 = 1_000_000;
    pickNews([], s, t0, prefs, true);
    expect(pickNews([item('c')], s, t0 + 1000, prefs, true)).toBeNull();
    const n = pickNews([item('c')], s, t0 + 1000 + WAIT_FOR_READ_MS, prefs, true);
    expect(n?.read).toBe(false);
    expect(n?.line).toBe('hello from c');
  });

  it('paces itself and folds several arrivals into one card, urgent first', () => {
    const s = newNewsState();
    const t0 = 1_000_000;
    pickNews([], s, t0, prefs, true);
    const n = pickNews([item('d', read('normal one')), item('e', read('urgent one', { urgency: 'high' }))], s, t0 + 1000, prefs, true);
    expect(n?.item.id).toBe('e');
    expect(n?.count).toBe(2);
    // A minute later: too soon for another card.
    expect(pickNews([item('f', read('next'))], s, t0 + 61_000, prefs, true)).toBeNull();
    expect(pickNews([item('f', read('next'))], s, t0 + 3 * 60_000, prefs, true)?.item.id).toBe('f');
  });

  it('follows the notification rules and the off switch', () => {
    const s = newNewsState();
    pickNews([], s, 1, prefs, true);
    // A channel message that does not mention you: not worth a hop.
    expect(pickNews([item('g', { channel: '#general', mentioned: false })], s, 2, prefs, true)).toBeNull();
    expect(pickNews([item('h', read('x'))], s, 3, prefs, false)).toBeNull();
    // Already read elsewhere: nothing to say.
    expect(pickNews([item('i', { ...read('x'), read: true })], s, 4, prefs, true)).toBeNull();
  });

  it('offers the suggested action first', () => {
    expect(newsActions(item('j', read('x', { suggestion: 'done' })))[0]).toBe('done');
    expect(newsActions(item('k', read('x', { suggestion: 'handover' })))).toEqual(['handover', 'reply', 'done', 'task']);
    expect(newsActions(item('l'))).toEqual(['reply', 'done', 'task', 'snooze']);
  });
});
