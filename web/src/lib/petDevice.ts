/**
 * The pet on your desk (the ES3C28P board): what the floating pet shows, sent to it over Bluetooth, and
 * what you tap on it, coming back.
 *
 * The floating pet already decides which card is current (approval, then a question, a draft, new mail,
 * the briefing, a meeting) and whether the assistant is thinking or a call is being recorded. This file
 * turns that into the device's small JSON events, and turns the device's taps back into the same actions
 * the on-screen cards run. The Mac shell (mac/Sources/JcodeManagerApp/PetDevice.swift) owns the Bluetooth
 * link and only moves JSON lines; nothing here knows about Bluetooth.
 *
 * Protocol (also in the board's firmware, pet_ble.h): one JSON object per line, "v":1.
 *   to the device   hello, state, news, ask, approval, draft, meeting, brief, clear, kind
 *   from the device done, snooze, open, reply, dismiss, answer, join, ack, approve|decline (never acted on)
 *
 * Rules kept from the desktop pet: the same cards in the same order, the same message text, and the device
 * never decides an approval (a tap on a small screen must not authorise a send): it shows it and says
 * "check your Mac".
 */
import type { Approval, InboxItem, PetAsk, PetDraft, PetBriefing } from './api';
import type { PetKind } from '../components/PetSprite';
import type { PetNews } from './petNews';

export type DeviceEvent = { v: 1; e: string; [k: string]: unknown };
export type DeviceAction = { v?: number; a: string; id: string; val?: string };

/** Longest message text the device keeps (its buffer is 480 bytes). */
export const DEVICE_TEXT_MAX = 440;
const HEAD_MAX = 44;

/** Cut to a length without splitting a word or a surrogate pair, adding an ellipsis. */
export function clip(s: string, max: number): string {
  const t = (s ?? '').replace(/\s+/g, ' ').trim();
  if (t.length <= max) return t;
  let cut = t.slice(0, max - 1);
  const sp = cut.lastIndexOf(' ');
  if (sp > max * 0.6) cut = cut.slice(0, sp);
  // do not leave half of a surrogate pair
  const last = cut.charCodeAt(cut.length - 1);
  if (last >= 0xd800 && last <= 0xdbff) cut = cut.slice(0, -1);
  return `${cut.trimEnd()}…`;
}

/** How much of a message the device shows: everything, the sender only, or just "new message". */
export type DevicePrivacy = 'full' | 'sender' | 'minimal';

const PRIVACY_KEY = 'dispatch.pet-device-privacy';
export function readDevicePrivacy(): DevicePrivacy {
  try {
    const v = localStorage.getItem(PRIVACY_KEY);
    if (v === 'sender' || v === 'minimal') return v;
  } catch {
    /* not kept */
  }
  return 'full';
}
export function setDevicePrivacy(p: DevicePrivacy) {
  try {
    localStorage.setItem(PRIVACY_KEY, p);
  } catch {
    /* not kept */
  }
}

export function helloEvent(kind: PetKind, nowMs = Date.now()): DeviceEvent {
  return { v: 1, e: 'hello', kind, t: Math.floor(nowMs / 1000) };
}

export function newsEvent(n: PetNews, privacy: DevicePrivacy = 'full'): DeviceEvent {
  const from = privacy === 'minimal' ? 'New message' : clip(n.item.sender || 'New message', HEAD_MAX);
  const line = privacy === 'full' ? clip(n.line, DEVICE_TEXT_MAX) : privacy === 'sender' ? '' : '';
  const urgent = n.item.triage?.urgency === 'high' && !n.item.triage.stale;
  return { v: 1, e: 'news', id: `news:${n.item.id}`, from, line, n: n.count, urg: urgent ? 1 : 0 };
}

export function askEvent(a: PetAsk, privacy: DevicePrivacy = 'full'): DeviceEvent {
  const opts = privacy === 'full' ? (a.options ?? []).slice(0, 3).map((o) => clip(o, 20)) : [];
  return { v: 1, e: 'ask', id: `ask:${a.sessionId}:${a.at}`, title: clip(a.title || 'An agent', HEAD_MAX), q: privacy === 'full' ? clip(a.question, DEVICE_TEXT_MAX) : 'Needs an answer', opts };
}

export function approvalEvent(a: Approval, privacy: DevicePrivacy = 'full'): DeviceEvent {
  const what = `${a.client ? `${a.client}: ` : ''}${a.tool.replace(/_/g, ' ')}${privacy === 'full' && a.summary ? `. ${a.summary}` : ''}`;
  return { v: 1, e: 'approval', id: `approval:${a.id}`, what: clip(what, DEVICE_TEXT_MAX) };
}

export function draftEvent(d: PetDraft, privacy: DevicePrivacy = 'full'): DeviceEvent {
  return { v: 1, e: 'draft', id: `draft:${d.itemId}`, subject: privacy === 'full' ? clip(d.subject || '(no subject)', 200) : 'A draft is ready' };
}

export function meetingEvent(m: { id: string; title: string; start: string }, nowMs = Date.now(), privacy: DevicePrivacy = 'full'): DeviceEvent {
  const inSec = Math.round((Date.parse(m.start) - nowMs) / 1000);
  return { v: 1, e: 'meeting', id: `meeting:${m.id}`, title: privacy === 'full' ? clip(m.title || 'Meeting', HEAD_MAX) : 'Meeting', in: Number.isFinite(inSec) ? Math.max(0, inSec) : 0 };
}

export function briefEvent(b: PetBriefing, privacy: DevicePrivacy = 'full'): DeviceEvent {
  return { v: 1, e: 'brief', text: privacy === 'full' ? clip(b.text.replace(/[*_`#>]/g, ''), DEVICE_TEXT_MAX) : 'Your briefing is ready' };
}

export type PetPhase = 'idle' | 'thinking' | 'recording' | 'call';
export function stateEvent(phase: PetPhase): DeviceEvent {
  return { v: 1, e: 'state', s: phase };
}
export function clearEvent(id: string): DeviceEvent {
  return { v: 1, e: 'clear', id };
}
export function kindEvent(kind: PetKind): DeviceEvent {
  return { v: 1, e: 'kind', k: kind };
}

/** Longest question taken from the desk pet's microphone. A longer one is cut, not refused. */
export const DEVICE_QUESTION_MAX = 500;

/** What was heard, cleaned up: Whisper's names for silence and noise are not words. Empty means "nothing". */
export function heardText(raw: string): string {
  const t = (raw ?? '').replace(/\s+/g, ' ').trim();
  if (!t) return '';
  if (/^[\[(][^\])]*[\])]\.?$/.test(t)) return '';          // [BLANK_AUDIO], (silence), [Music]
  if (!/[\p{L}\p{N}]/u.test(t)) return '';                // only punctuation
  return t.length > DEVICE_QUESTION_MAX ? t.slice(0, DEVICE_QUESTION_MAX) : t;
}

/** Progress of a spoken question, for the board: heard (with the words), thinking, empty, error. */
export function talkEvent(s: 'heard' | 'thinking' | 'empty' | 'error' | 'reply', text = ''): DeviceEvent {
  return { v: 1, e: 'talk', s, t: clip(text, 40) };
}

/** The answer to a spoken question, as a card: the question as its heading, the answer as its text. */
export function replyEvent(question: string, answer: string, nowMs = Date.now()): DeviceEvent {
  return { v: 1, e: 'reply', id: `reply:${nowMs}`, q: clip(question, HEAD_MAX), text: clip(answer.replace(/[*_`#>]/g, ''), DEVICE_TEXT_MAX) };
}

/**
 * What is on screen now, as the cards that should be on the device. Compared with what the device was last told,
 * it gives the events to send: new cards added, cards that are gone cleared. Nothing is resent for a card the
 * device already has, so reconnecting resends everything and a steady state sends nothing.
 */
export interface Shown {
  /** device card id -> the event that creates it */
  cards: Map<string, DeviceEvent>;
  phase: PetPhase;
  kind: PetKind;
}

export function diffShown(prev: Shown | null, next: Shown, resendAll = false): DeviceEvent[] {
  const out: DeviceEvent[] = [];
  if (!prev || resendAll) out.push(helloEvent(next.kind));
  else if (prev.kind !== next.kind) out.push(kindEvent(next.kind));
  for (const [id, ev] of next.cards) {
    const before = prev?.cards.get(id);
    if (resendAll || !before || JSON.stringify(before) !== JSON.stringify(ev)) out.push(ev);
  }
  if (prev && !resendAll) for (const id of prev.cards.keys()) if (!next.cards.has(id)) out.push(clearEvent(id));
  if (!prev || resendAll || prev.phase !== next.phase) out.push(stateEvent(next.phase));
  return out;
}

/** Parse a line from the device. Returns null for anything that is not a well-formed action. */
export function parseAction(line: string): DeviceAction | null {
  let o: unknown;
  try {
    o = JSON.parse(line);
  } catch {
    return null;
  }
  if (!o || typeof o !== 'object') return null;
  const r = o as Record<string, unknown>;
  if (typeof r.a !== 'string' || typeof r.id !== 'string' || r.id.length === 0 || r.id.length > 200) return null;
  if (!/^[a-z]{2,12}$/.test(r.a)) return null;
  const val = typeof r.val === 'string' ? r.val.slice(0, 300) : undefined;
  return { a: r.a, id: r.id, val };
}

/** Which kind of card a device id is, and the id the app knows it by. */
export function splitDeviceId(id: string): { type: string; rest: string } {
  const i = id.indexOf(':');
  return i < 0 ? { type: id, rest: '' } : { type: id.slice(0, i), rest: id.slice(i + 1) };
}

export type { InboxItem };
