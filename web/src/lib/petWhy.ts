import type { InboxActivityEvent } from '../components/Inbox';

/**
 * When the pet asks "why?" after something you did in the Inbox, and what.
 *
 * It learns from your answers (they become memories the assistant and your
 * agents use), so it asks where an answer teaches something:
 *   - a hand-over: why that agent, for this kind of mail
 *   - done within a few seconds: is all mail like this safe to clear
 *   - a mute: what makes this sender noise
 *   - a snooze of mail from a client
 *   - the first time a sender gets a task
 *
 * And it never nags: at most one question every 10 minutes, at most 6 a
 * day, never twice for the same sender and action, never while you are in a
 * bulk run, and not at all once you say "don't ask".
 */
export interface WhyQuestion {
  itemId: string;
  action: string;
  question: string;
  /** For a move between groups: where it went, so the answer becomes a lesson for that group. */
  move?: { space: string; issue: string };
  /** One-tap answers; the person can also type. */
  choices: string[];
}

const KEY = 'jcode-manager.pet-why';
interface WhyState {
  off?: boolean;
  last?: number;
  day?: string;
  countToday?: number;
  asked?: string[];
}

function read(): WhyState {
  try {
    return JSON.parse(window.localStorage.getItem(KEY) ?? '{}') as WhyState;
  } catch {
    return {};
  }
}
function write(s: WhyState) {
  try {
    window.localStorage.setItem(KEY, JSON.stringify(s));
  } catch {
    /* not kept */
  }
}

export function stopAskingWhy() {
  write({ ...read(), off: true });
}
export function askingWhy(): boolean {
  return !read().off;
}
export function resumeAskingWhy() {
  const s = read();
  delete s.off;
  write(s);
}

function domainOf(text: string): string {
  const m = /@([^\s>,]+)/.exec(text);
  return m ? m[1].toLowerCase() : '';
}

/** Decide whether to ask, and the question. `now` is injectable for tests. */
export function whyFor(e: InboxActivityEvent, now = Date.now()): WhyQuestion | null {
  if (e.via === 'bulk' || e.via === 'assistant') return null;
  const s = read();
  if (s.off) return null;
  const today = new Date(now).toISOString().slice(0, 10);
  const count = s.day === today ? s.countToday ?? 0 : 0;
  if (count >= 6 || (s.last && now - s.last < 10 * 60_000)) return null;
  const who = e.item.sender || 'this sender';
  const from = domainOf(e.item.fullContent ?? '') || who;
  const kind = e.item.kind ?? 'other';
  const key = `${e.action}|${from}`;
  if (s.asked?.includes(key)) return null;

  let q: WhyQuestion | null = null;
  const base = { itemId: e.item.id, action: e.action };
  switch (e.action) {
    case 'handover':
      q = {
        ...base,
        question: `You gave ${who}'s mail to ${e.note === 'new session' ? 'a new agent' : 'that agent'}. Should mail like this always go there?`,
        choices: ['Yes, always for this sender', 'Only for this kind of issue', 'Just this once'],
      };
      break;
    case 'done':
      if ((e.secondsOpen ?? 99) <= 8)
        q = {
          ...base,
          question: `Cleared ${who} in a few seconds. Is mail like this safe to skip?`,
          choices: ['Yes, it is just FYI', 'Only this one', 'I handled it elsewhere'],
        };
      break;
    case 'mute':
      q = { ...base, question: `What makes ${who} noise for you?`, choices: ['Automated, never needs me', 'Someone else handles it', 'Too frequent'] };
      break;
    case 'snooze':
      if (kind === 'client') q = { ...base, question: `Snoozed a client mail from ${who}. What are you waiting for?`, choices: ['Waiting on someone else', 'Not urgent', 'Need to check first'] };
      break;
    case 'task':
      q = { ...base, question: `Made ${who}'s mail a task. What kind of work is it?`, choices: ['Needs a reply later', 'Needs an investigation', 'Needs someone else'] };
      break;
  }
  if (!q) return null;
  write({ ...s, last: now, day: today, countToday: count + 1, asked: [...(s.asked ?? []).slice(-200), key] });
  return q;
}

// A tiny bus from the page that saw the action to the pet in the corner.
type Listener = (q: WhyQuestion) => void;
const listeners = new Set<Listener>();
export function onWhyQuestion(l: Listener) {
  listeners.add(l);
  return () => void listeners.delete(l);
}
/** Called by pages after an action: asks, if the rules say it is worth it. */
export function maybeAskWhy(e: InboxActivityEvent) {
  const q = whyFor(e);
  if (q) listeners.forEach((l) => l(q));
}

/**
 * A message was moved to another group or sub-group by hand: ask why, once in a while, so the group
 * learns what belongs in it. Same limits as the other questions (one every 10 minutes, six a day, none
 * after "don't ask"), and never twice for the same sender going to the same place. `bulk` moves (many
 * messages at once) never ask: it is one decision, not a sample.
 */
export function maybeAskWhyMoved(m: { itemId: string; title: string; sender: string; from?: string; space: string; issue: string; was?: { space: string; issue: string } | null; bulk?: boolean }, now = Date.now()) {
  if (m.bulk || !m.space) return null;
  // Not a move at all: it did not change group.
  if (m.was && m.was.space === m.space && m.was.issue === m.issue) return null;
  const s = read();
  if (s.off) return null;
  const today = new Date(now).toISOString().slice(0, 10);
  const count = s.day === today ? s.countToday ?? 0 : 0;
  if (count >= 6 || (s.last && now - s.last < 10 * 60_000)) return null;
  const who = m.sender || 'this sender';
  const key = `move|${(m.from || who).toLowerCase()}|${m.space}|${m.issue}`;
  if (s.asked?.includes(key)) return null;
  const to = m.issue ? `${m.space} › ${m.issue}` : m.space;
  const q: WhyQuestion = {
    itemId: m.itemId,
    action: 'move',
    move: { space: m.space, issue: m.issue },
    question: m.was?.space ? `You moved "${m.title.slice(0, 60)}" from ${m.was.issue ? `${m.was.space} › ${m.was.issue}` : m.was.space} to ${to}. What makes it belong there?` : `You put "${m.title.slice(0, 60)}" in ${to}. What makes it belong there?`,
    choices: [`It's from ${who}`, 'It is about this issue, not the other', 'The other group is wrong for mail like this'],
  };
  write({ ...s, last: now, day: today, countToday: count + 1, asked: [...(s.asked ?? []).slice(-200), key] });
  listeners.forEach((l) => l(q));
  return q;
}
