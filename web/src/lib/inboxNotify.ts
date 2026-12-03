import type { InboxItem } from './api';

/**
 * Inbox notifications and their controls (Inbox v2, D5).
 *
 * A banner when something new arrives that you would want to know about, per
 * your rules: per account All / Mentions & DMs / Nothing, VIP people who
 * always get through, and quiet hours when nothing does (except VIPs, if you
 * say so). Kept on this device; nothing about it is sent anywhere.
 */
export type AccountLevel = 'all' | 'mentions' | 'none';

export interface InboxNotifyPrefs {
  /** Per account (conn id like "gmail", "slack~2"). Default: mentions. */
  accounts: Record<string, AccountLevel>;
  /** Names or email addresses whose messages always notify. */
  vips: string[];
  quiet: { on: boolean; from: string; to: string; vipsBreakThrough: boolean };
}

const KEY = 'dispatch.inbox-notify';
export const DEFAULT_PREFS: InboxNotifyPrefs = { accounts: {}, vips: [], quiet: { on: false, from: '22:00', to: '08:00', vipsBreakThrough: true } };

export function readNotifyPrefs(): InboxNotifyPrefs {
  try {
    const raw = localStorage.getItem(KEY);
    if (!raw) return DEFAULT_PREFS;
    const p = JSON.parse(raw) as Partial<InboxNotifyPrefs>;
    return { ...DEFAULT_PREFS, ...p, quiet: { ...DEFAULT_PREFS.quiet, ...(p.quiet ?? {}) }, accounts: p.accounts ?? {}, vips: p.vips ?? [] };
  } catch {
    return DEFAULT_PREFS;
  }
}
export function writeNotifyPrefs(p: InboxNotifyPrefs) {
  try {
    localStorage.setItem(KEY, JSON.stringify(p));
  } catch {
    /* not kept */
  }
}

const minutes = (hhmm: string) => {
  const [h, m] = hhmm.split(':').map(Number);
  return (h || 0) * 60 + (m || 0);
};

/** Inside quiet hours (which may run past midnight). */
export function inQuietHours(p: InboxNotifyPrefs, now = new Date()): boolean {
  if (!p.quiet.on) return false;
  const t = now.getHours() * 60 + now.getMinutes();
  const a = minutes(p.quiet.from);
  const b = minutes(p.quiet.to);
  return a <= b ? t >= a && t < b : t >= a || t < b;
}

export function isVip(p: InboxNotifyPrefs, item: InboxItem): boolean {
  const hay = `${item.sender ?? ''} ${item.fullContent?.match(/^From: .*$/m)?.[0] ?? ''}`.toLowerCase();
  return p.vips.some((v) => v.trim() && hay.includes(v.trim().toLowerCase()));
}

/** Whether a newly arrived item should raise a banner. */
export function shouldNotify(p: InboxNotifyPrefs, item: InboxItem, now = new Date()): boolean {
  if (item.status !== 'pending' || item.read) return false;
  if (focusUntil(now.getTime()) && !passesFocus(p, item)) return false;
  const vip = isVip(p, item);
  if (inQuietHours(p, now) && !(vip && p.quiet.vipsBreakThrough)) return false;
  if (vip) return true;
  const level = p.accounts[item.conn ?? item.source] ?? 'mentions';
  if (level === 'none') return false;
  if (level === 'all') return true;
  // Mentions & DMs: addressed to you, a direct message, or marked urgent.
  return !!item.mentioned || item.channel === 'Direct message' || (!!item.triage && !item.triage.stale && item.triage.urgency === 'high');
}

/**
 * Show banners for items that just arrived. `seen` holds ids already known
 * (the first load fills it without notifying, so opening the app is quiet).
 */
export function notifyNewItems(
  items: InboxItem[],
  seen: Set<string>,
  opts: { enabled: boolean; permitted: boolean; onOpen: (id: string) => void; prefs?: InboxNotifyPrefs; now?: Date },
): number {
  const prefs = opts.prefs ?? readNotifyPrefs();
  let shown = 0;
  const fresh = items.filter((i) => !seen.has(i.id));
  for (const i of items) seen.add(i.id);
  if (!opts.enabled || !opts.permitted) return 0;
  for (const it of fresh.filter((i) => shouldNotify(prefs, i, opts.now)).slice(0, 4)) {
    try {
      // Chats name where it was said (#channel, a group); mail's channel is a message count.
      const where = (it.source === 'slack' || it.source === 'teams') && it.channel && it.channel !== 'Direct message' ? ` · ${it.channel}` : '';
      const banner = new window.Notification(`${it.sender || 'New message'}${where}`, { body: it.title || it.summary, tag: `dispatch-inbox:${it.id}` });
      banner.onclick = () => {
        window.focus();
        opts.onOpen(it.id);
        banner.close();
      };
      shown++;
    } catch {
      /* refused: carry on */
    }
  }
  return shown;
}

/**
 * Focus mode (Inbox v2, E5): for a while, only what matters reaches you.
 * Waiting shows just people who always get through, mentions, DMs and
 * urgent items; banners follow the same rule; the rest is held, not lost,
 * and shows again when focus ends.
 */
const FOCUS_KEY = 'dispatch.focus-until';
export function focusUntil(now = Date.now()): number | null {
  try {
    const v = Number(localStorage.getItem(FOCUS_KEY) || 0);
    return v > now ? v : null;
  } catch {
    return null;
  }
}
export function setFocus(until: number | null) {
  try {
    if (until) localStorage.setItem(FOCUS_KEY, String(until));
    else localStorage.removeItem(FOCUS_KEY);
  } catch {
    /* not kept */
  }
  window.dispatchEvent(new CustomEvent('dispatch:focus'));
}
/** What focus lets through. */
export function passesFocus(p: InboxNotifyPrefs, item: InboxItem): boolean {
  return isVip(p, item) || !!item.mentioned || item.channel === 'Direct message' || (!!item.triage && !item.triage.stale && item.triage.urgency === 'high');
}
