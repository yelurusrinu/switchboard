import type { InboxItem } from './api';
import { readNotifyPrefs, shouldNotify, type InboxNotifyPrefs } from './inboxNotify';

/**
 * The pet's news: when a message worth your attention arrives, the pet
 * jumps, then holds it out with a one-line summary and what to do about it.
 *
 * Which messages: the same rules as notifications (Preferences →
 * Notifications: per account, VIPs, quiet hours, Focus), so the pet is never
 * louder than the banners you chose.
 *
 * And it never nags:
 *   - nothing on the first look (opening the app is quiet), nor for anything
 *     already seen (kept across reloads)
 *   - a message waits up to 75 s for the triage read, so the summary is the
 *     read rather than the raw first line; after that it shows what it has
 *   - one card at a time; several arrivals at once become one "N new" card
 *   - at most one card every 2 minutes and 20 an hour
 *   - off with "Don't show these" (Preferences → Pet turns it back on)
 */

const KEY = 'dispatch.pet-news';
const SEEN_KEY = 'dispatch.pet-news-seen';
export const PET_NEWS_EVENT = 'pet-news:changed';
export const WAIT_FOR_READ_MS = 75_000;
const GAP_MS = 2 * 60_000;
const PER_HOUR = 20;

export function petNewsOn(): boolean {
  try {
    return localStorage.getItem(KEY) !== 'off';
  } catch {
    return true;
  }
}

export function setPetNews(on: boolean) {
  try {
    localStorage.setItem(KEY, on ? 'on' : 'off');
  } catch {
    /* not kept */
  }
  window.dispatchEvent(new Event(PET_NEWS_EVENT));
}

export interface PetNews {
  /** The message the card is about (the newest, when several came). */
  item: InboxItem;
  /** How many arrived together (1 for one). */
  count: number;
  /** The one line to show: the triage read, else the message's own words. */
  line: string;
  /** Whether the line is the AI's read (vs the raw message). */
  read: boolean;
}

export interface NewsState {
  seen: Set<string>;
  /** When each new id was first noticed, to wait for its read. */
  firstSeen: Map<string, number>;
  shown: number[];
  primed: boolean;
}

export function newNewsState(): NewsState {
  let seen: string[] = [];
  try {
    seen = JSON.parse(localStorage.getItem(SEEN_KEY) ?? '[]');
  } catch {
    seen = [];
  }
  return { seen: new Set(seen), firstSeen: new Map(), shown: [], primed: seen.length > 0 };
}

function keepSeen(s: NewsState) {
  try {
    // The newest 600 are enough: older ids never come back as new.
    localStorage.setItem(SEEN_KEY, JSON.stringify([...s.seen].slice(-600)));
  } catch {
    /* not kept */
  }
}

/** A current (not stale) triage read. */
function hasRead(i: InboxItem): boolean {
  return !!i.triage && !i.triage.stale && !!i.triage.ask;
}

export function newsLine(i: InboxItem): { line: string; read: boolean } {
  if (hasRead(i)) return { line: i.triage!.ask, read: true };
  const raw = (i.summary || i.title || '').replace(/\s+/g, ' ').trim();
  return { line: raw.length > 180 ? `${raw.slice(0, 179)}…` : raw, read: false };
}

/**
 * What to show now, if anything. Call on every Inbox refresh; it updates the
 * state (seen ids, pacing) and returns a card when one is due.
 */
export function pickNews(items: InboxItem[], s: NewsState, now = Date.now(), prefs: InboxNotifyPrefs = readNotifyPrefs(), on = petNewsOn()): PetNews | null {
  // First look: everything there now is old news.
  if (!s.primed) {
    for (const i of items) s.seen.add(i.id);
    s.primed = true;
    keepSeen(s);
    return null;
  }
  const fresh = items.filter((i) => !s.seen.has(i.id));
  for (const i of fresh) if (!s.firstSeen.has(i.id)) s.firstSeen.set(i.id, now);
  // Gone, read or handled before we spoke: nothing to say about them.
  const worth = fresh.filter((i) => on && shouldNotify(prefs, i, new Date(now)));
  for (const i of fresh) if (!worth.includes(i)) (s.seen.add(i.id), s.firstSeen.delete(i.id));
  if (!worth.length) {
    keepSeen(s);
    return null;
  }
  // Ready: read by triage, or waited long enough for it.
  const ready = worth.filter((i) => hasRead(i) || now - (s.firstSeen.get(i.id) ?? now) >= WAIT_FOR_READ_MS);
  if (!ready.length) return null;
  s.shown = s.shown.filter((t) => now - t < 60 * 60_000);
  const last = s.shown[s.shown.length - 1] ?? 0;
  if (now - last < GAP_MS || s.shown.length >= PER_HOUR) return null;
  // Everything waiting goes into this one card.
  for (const i of worth) (s.seen.add(i.id), s.firstSeen.delete(i.id));
  keepSeen(s);
  s.shown.push(now);
  // The most pressing first: urgent, then newest.
  const top = [...ready].sort((a, b) => {
    const ua = a.triage?.urgency === 'high' ? 1 : 0;
    const ub = b.triage?.urgency === 'high' ? 1 : 0;
    return ub - ua || b.sourceTime.localeCompare(a.sourceTime);
  })[0];
  return { item: top, count: worth.length, ...newsLine(top) };
}

/** The actions the card offers, the suggested one first. */
export type NewsAction = 'reply' | 'done' | 'task' | 'snooze' | 'handover' | 'open';

export function newsActions(i: InboxItem): NewsAction[] {
  const s = i.triage && !i.triage.stale ? i.triage.suggestion : undefined;
  const first: NewsAction = s === 'reply' ? 'reply' : s === 'done' ? 'done' : s === 'task' ? 'task' : s === 'handover' ? 'handover' : s === 'wait' ? 'snooze' : 'reply';
  const rest: NewsAction[] = (['reply', 'done', 'task', 'snooze'] as NewsAction[]).filter((a) => a !== first);
  return [first, ...rest].slice(0, 4);
}

export const NEWS_ACTION_LABEL: Record<NewsAction, string> = {
  reply: 'Reply',
  done: 'Done',
  task: 'Make a task',
  snooze: 'Snooze 1h',
  handover: 'Hand to agent',
  open: 'Open',
};
