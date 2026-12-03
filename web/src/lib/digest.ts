import type { InboxItem, Task } from './api';

/**
 * The morning digest (Inbox v2, D4): once a day, what came in overnight, what
 * is due or urgent, and what is waiting on other people. Worked out on this
 * device from what is already loaded; nothing is sent anywhere.
 */
export interface Digest {
  /** Arrived since you were last here (or since 6 pm yesterday). */
  overnight: InboxItem[];
  /** Marked urgent by the AI read, or high priority, and still waiting. */
  urgent: InboxItem[];
  /** You wrote last and they have not answered for 2+ days. */
  waitingOnOthers: InboxItem[];
  /** Your own open tasks (not the agents' plans). */
  tasks: Task[];
}

const SEEN_KEY = 'dispatch.digest.seen';
const OFF_KEY = 'dispatch.digest.off';

export function digestOff(): boolean {
  try {
    return localStorage.getItem(OFF_KEY) === '1';
  } catch {
    return false;
  }
}
export function setDigestOff(off: boolean) {
  try {
    if (off) localStorage.setItem(OFF_KEY, '1');
    else localStorage.removeItem(OFF_KEY);
  } catch {
    /* not kept */
  }
  // The left bar and Preferences both show it: tell whichever is on screen.
  if (typeof window !== 'undefined') window.dispatchEvent(new CustomEvent('dispatch:digest-off', { detail: off }));
}

/** Shown once a day: not if already dismissed today. */
export function digestDue(now = new Date()): boolean {
  if (digestOff()) return false;
  try {
    return localStorage.getItem(SEEN_KEY) !== now.toDateString();
  } catch {
    return true;
  }
}
export function dismissDigest(now = new Date()) {
  try {
    localStorage.setItem(SEEN_KEY, now.toDateString());
  } catch {
    /* not kept */
  }
}

export function buildDigest(items: InboxItem[], tasks: Task[], now = new Date()): Digest {
  const since = new Date(now);
  since.setDate(since.getDate() - 1);
  since.setHours(18, 0, 0, 0);
  const pending = items.filter((i) => i.status === 'pending');
  const overnight = pending.filter((i) => new Date(i.sourceTime) >= since).sort((a, b) => b.sourceTime.localeCompare(a.sourceTime));
  // Urgent: the AI read says so. Gmail's "important" flag alone is too broad
  // (half a busy inbox), so it counts only where no AI read exists.
  const urgent = pending.filter((i) => (i.triage && !i.triage.stale ? i.triage.urgency === 'high' : i.priority === 'high' && i.source !== 'gmail'));
  const twoDays = now.getTime() - 2 * 86_400_000;
  const waitingOnOthers = items
    .filter((i) => i.status === 'done' && i.awaitingSince && new Date(i.awaitingSince).getTime() < twoDays)
    .sort((a, b) => (a.awaitingSince ?? '').localeCompare(b.awaitingSince ?? ''));
  return { overnight, urgent, waitingOnOthers, tasks: tasks.filter((t) => t.status === 'open' && t.needsYou && t.source === 'manual') };
}

/** One sentence for reading aloud or for an AI tool. */
export function digestSentence(d: Digest): string {
  const parts: string[] = [];
  if (d.overnight.length) parts.push(`${d.overnight.length} new since last evening`);
  if (d.urgent.length) parts.push(`${d.urgent.length} urgent`);
  if (d.waitingOnOthers.length) parts.push(`${d.waitingOnOthers.length} waiting on others for 2+ days`);
  if (d.tasks.length) parts.push(d.tasks.length === 1 ? '1 task needs you' : `${d.tasks.length} tasks need you`);
  return parts.length ? `Good morning. ${parts.join(', ')}.` : 'Good morning. Nothing needs you right now.';
}
