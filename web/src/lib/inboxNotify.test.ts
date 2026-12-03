import { describe, expect, it } from 'vitest';
import { DEFAULT_PREFS, inQuietHours, shouldNotify, type InboxNotifyPrefs } from './inboxNotify';
import type { InboxItem } from './api';

const item = (o: Partial<InboxItem>): InboxItem => ({ id: 'x', source: 'gmail', conn: 'gmail', title: 't', summary: '', priority: 'medium', status: 'pending', read: false, sourceTime: '', sender: 'Someone', ...o }) as InboxItem;
const prefs = (o: Partial<InboxNotifyPrefs>): InboxNotifyPrefs => ({ ...DEFAULT_PREFS, ...o });
const noon = new Date('2026-10-03T12:00:00');
const night = new Date('2026-10-03T23:30:00');

describe('inbox notifications', () => {
  it('by default tells you about mentions, DMs and urgent things only', () => {
    expect(shouldNotify(prefs({}), item({ mentioned: true }), noon)).toBe(true);
    expect(shouldNotify(prefs({}), item({ source: 'slack', conn: 'slack', channel: 'Direct message' }), noon)).toBe(true);
    expect(shouldNotify(prefs({}), item({}), noon)).toBe(false);
  });
  it('per account: All and Nothing', () => {
    expect(shouldNotify(prefs({ accounts: { gmail: 'all' } }), item({}), noon)).toBe(true);
    expect(shouldNotify(prefs({ accounts: { gmail: 'none' } }), item({ mentioned: true }), noon)).toBe(false);
  });
  it('VIPs always, even in quiet hours if allowed', () => {
    const p = prefs({ accounts: { gmail: 'none' }, vips: ['priya@acme.com'], quiet: { on: true, from: '22:00', to: '08:00', vipsBreakThrough: true } });
    const vip = item({ fullContent: 'From: Priya <priya@acme.com>' });
    expect(shouldNotify(p, vip, night)).toBe(true);
    expect(shouldNotify({ ...p, quiet: { ...p.quiet, vipsBreakThrough: false } }, vip, night)).toBe(false);
    expect(shouldNotify(p, item({ mentioned: true }), night)).toBe(false);
  });
  it('quiet hours across midnight', () => {
    const p = prefs({ quiet: { on: true, from: '22:00', to: '08:00', vipsBreakThrough: true } });
    expect(inQuietHours(p, night)).toBe(true);
    expect(inQuietHours(p, new Date('2026-10-03T07:59:00'))).toBe(true);
    expect(inQuietHours(p, noon)).toBe(false);
  });
});

describe('focus mode', () => {
  it('lets only what matters through, then everything again', async () => {
    const { setFocus, shouldNotify: should, DEFAULT_PREFS: d } = await import('./inboxNotify');
    const p = { ...d, accounts: { gmail: 'all' as const } };
    const plain = item({});
    expect(should(p, plain, noon)).toBe(true);
    setFocus(noon.getTime() + 3600_000);
    expect(should(p, plain, noon)).toBe(false);
    expect(should(p, item({ mentioned: true }), noon)).toBe(true);
    setFocus(null);
    expect(should(p, plain, noon)).toBe(true);
  });
});
