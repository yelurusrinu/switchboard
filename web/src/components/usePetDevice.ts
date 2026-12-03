import { useEffect, useRef, useState } from 'react';
import type { Approval, CalendarEvent, PetAsk, PetBriefing, PetDraft } from '../lib/api';
import type { PetNews } from '../lib/petNews';
import type { PetKind } from './PetSprite';
import { approvalEvent, askEvent, briefEvent, diffShown, draftEvent, heardText, meetingEvent, newsEvent, parseAction, readDevicePrivacy, replyEvent, splitDeviceId, talkEvent, type DeviceAction, type DeviceEvent, type PetPhase, type Shown } from '../lib/petDevice';
import { api } from '../lib/api';
import { speakable } from '../lib/useVoice';

/**
 * Mirrors what the floating pet shows onto the desk pet (the board), over the Mac shell's Bluetooth link,
 * and runs what you tap on it. See lib/petDevice.ts for the protocol and the rules.
 *
 * The shell sets window.__petDevice({ connected, line }) when the link comes up or goes down, and when the
 * board sends a line. This hook posts events with the `petDevice` message handler.
 */

type Bridge = { petDevice?: { postMessage: (m: unknown) => void } };

function post(m: Record<string, unknown>) {
  const b = (window as unknown as { webkit?: { messageHandlers?: Bridge } }).webkit?.messageHandlers?.petDevice;
  try {
    b?.postMessage(m);
  } catch {
    /* not in the Mac app */
  }
}

/** Longest answer read aloud from the desk pet: a few sentences. The card keeps the whole answer. */
export const DEVICE_SPOKEN_MAX = 420;

/** The answer as it should be spoken: no markdown or links, and cut at a sentence end if it is long. */
export function spokenAnswer(text: string): string {
  const plain = speakable(text);
  if (plain.length <= DEVICE_SPOKEN_MAX) return plain;
  const head = plain.slice(0, DEVICE_SPOKEN_MAX);
  const stop = Math.max(head.lastIndexOf('. '), head.lastIndexOf('! '), head.lastIndexOf('? '));
  return stop > DEVICE_SPOKEN_MAX * 0.4 ? head.slice(0, stop + 1) : `${head.slice(0, head.lastIndexOf(' ') > 0 ? head.lastIndexOf(' ') : DEVICE_SPOKEN_MAX).trimEnd()}.`;
}

/** Asks the Mac shell to read audio (base64, an .m4a) out on the board's speaker. */
function postSpeech(b64: string) {
  post({ action: 'speak', audio: b64 });
}

async function blobToBase64(b: Blob): Promise<string> {
  // FileReader, not Blob.arrayBuffer(): it works in every WebView the app can run in.
  const url = await new Promise<string>((resolve, reject) => {
    const r = new FileReader();
    r.onerror = () => reject(r.error ?? new Error('could not read the audio'));
    r.onload = () => resolve(String(r.result ?? ''));
    r.readAsDataURL(b);
  });
  const comma = url.indexOf(',');
  return comma >= 0 ? url.slice(comma + 1) : '';
}

/** The WAV the board's microphone made (base64 from the Mac shell), as a blob Whisper can take. */
function wavBlob(b64: string): Blob {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return new Blob([bytes], { type: 'audio/wav' });
}

/**
 * What you said to the board: turned into words here (the local Whisper, like the pet's own microphone), then
 * asked of the pet's session as one more question. The board is told each step so it can show it. The answer
 * comes back through `assistant:answered` (see Assistant.tsx) and is sent to the board as a card.
 *
 * Rules: the words are a QUESTION only. They are never a "yes" to something waiting, they never run an action
 * by themselves, and anything the assistant proposes waits on the Mac for you to approve it there.
 */
let talkBusy = false;
let talkBusySince = 0;

/** Gives a step a deadline: whatever it is waiting on, it ends. A hung request must never hold the pet. */
function within<T>(ms: number, p: Promise<T>, what: string): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const t = window.setTimeout(() => reject(new Error(`${what} took too long`)), ms);
    p.then(
      (v) => (window.clearTimeout(t), resolve(v)),
      (e) => (window.clearTimeout(t), reject(e)),
    );
  });
}

export async function handleSpeech(b64: string, missing = 0): Promise<void> {
  // A talk that has been "busy" for far longer than any step is allowed to take is stuck, not busy: let go of it.
  if (talkBusy && Date.now() - talkBusySince > 150_000) talkBusy = false;
  if (talkBusy) return void post({ action: 'send', event: talkEvent('error', 'busy') });
  talkBusy = true;
  talkBusySince = Date.now();
  try {
    let words = '';
    try {
      words = heardText(await within(30_000, api.transcribe(wavBlob(b64), 'speech.wav', undefined, 'command'), 'listening'));
    } catch {
      return void post({ action: 'send', event: talkEvent('error') });
    }
    if (!words) return void post({ action: 'send', event: talkEvent('empty') });
    post({ action: 'send', event: talkEvent('heard', words) });
    // Lost audio frames can make a sentence wrong: say so to the board instead of guessing silently.
    void missing;
    const answered = new Promise<{ text?: string; error?: string; busy?: boolean }>((resolve) => {
      const timer = window.setTimeout(() => (window.removeEventListener('assistant:answered', on), resolve({ error: 'no answer' })), 55_000);
      const on = (e: Event) => {
        const d = (e as CustomEvent<{ question?: string; text?: string; error?: string; busy?: boolean }>).detail ?? {};
        if (d.question !== words) return;
        window.clearTimeout(timer);
        window.removeEventListener('assistant:answered', on);
        resolve(d);
      };
      window.addEventListener('assistant:answered', on);
    });
    window.dispatchEvent(new CustomEvent('assistant:device-ask', { detail: { question: words } }));
    post({ action: 'send', event: talkEvent('thinking') });
    const r = await answered;
    if (r.text) {
      post({ action: 'send', event: talkEvent('reply') });
      post({ action: 'send', event: replyEvent(words, r.text) });
      // And say it out loud, from the same words as the card. If the Mac cannot make the speech, the card is
      // still there: the answer is never lost for want of a voice.
      try {
        const say = spokenAnswer(r.text);
        if (say) postSpeech(await within(25_000, (async () => blobToBase64(await api.speechSpeak(say)))(), 'speaking'));
      } catch {
        /* no voice: the card is enough */
      }
    } else {
      post({ action: 'send', event: talkEvent('error', r.busy ? 'busy' : '') });
    }
  } finally {
    talkBusy = false;
  }
}

export interface DeviceCards {
  approval: Approval | null;
  ask: PetAsk | null;
  draft: PetDraft | null;
  news: PetNews | null;
  brief: PetBriefing | null;
  meeting: (CalendarEvent & { nudge: string }) | null;
}

export interface DeviceHandlers {
  /** Open a message in the main window (reply box ready when `then` is 'reply'). */
  openItem: (id: string, then?: 'reply') => void;
  openSession: (sessionId: string) => void;
  join: (url: string) => void;
  doneItem: (id: string) => Promise<unknown>;
  snoozeItem: (id: string) => Promise<unknown>;
  answerAsk: (sessionId: string, text: string) => Promise<unknown>;
  dismissAsk: (a: PetAsk) => void;
  dismissDraft: (d: PetDraft) => void;
  dismissNews: () => void;
  dismissBrief: (b: PetBriefing) => void;
  dismissMeeting: () => void;
}

export function usePetDevice({ kind, phase, cards, handlers }: { kind: PetKind; phase: PetPhase; cards: DeviceCards; handlers: DeviceHandlers }) {
  const [connected, setConnected] = useState(false);
  const last = useRef<Shown | null>(null);
  const resend = useRef(true);
  const h = useRef(handlers);
  h.current = handlers;
  const live = useRef(cards);
  live.current = cards;

  // The shell tells the page about the link, and passes on the board's lines.
  useEffect(() => {
    const w = window as unknown as { __petDevice?: (s: { connected?: boolean; line?: string; speech?: string; missing?: number }) => void };
    w.__petDevice = (s) => {
      if (typeof s.speech === 'string') void handleSpeech(s.speech, s.missing ?? 0);
      if (typeof s.connected === 'boolean') {
        setConnected(s.connected);
        // A link that just came up knows nothing: the next update resends everything.
        if (s.connected) (resend.current = true), (last.current = null);
      }
      if (typeof s.line === 'string') {
        const a = parseAction(s.line);
        if (a) void run(a, live.current, h.current);
      }
    };
    post({ action: 'ready' });
    return () => void delete w.__petDevice;
  }, []);

  // Send what changed.
  const privacy = readDevicePrivacy();
  const key = JSON.stringify([kind, phase, privacy, cards.approval?.id, cards.ask && `${cards.ask.sessionId}:${cards.ask.at}`, cards.draft?.itemId, cards.news?.item.id, cards.news?.count, cards.news?.line, cards.brief && `${cards.brief.day}:${cards.brief.createdAt}`, cards.meeting && `${cards.meeting.id}:${cards.meeting.nudge}`]);
  useEffect(() => {
    if (!connected) return;
    const map = new Map<string, DeviceEvent>();
    const c = live.current;
    const now = Date.now();
    if (c.approval) map.set(`approval:${c.approval.id}`, approvalEvent(c.approval, privacy));
    if (c.ask) map.set(`ask:${c.ask.sessionId}:${c.ask.at}`, askEvent(c.ask, privacy));
    if (c.draft) map.set(`draft:${c.draft.itemId}`, draftEvent(c.draft, privacy));
    if (c.news) map.set(`news:${c.news.item.id}`, newsEvent(c.news, privacy));
    if (c.brief) map.set('brief', briefEvent(c.brief, privacy));
    if (c.meeting) map.set(`meeting:${c.meeting.id}`, meetingEvent({ id: c.meeting.id, title: c.meeting.title, start: c.meeting.start }, now, privacy));
    const next: Shown = { cards: map, phase, kind };
    const events = diffShown(last.current, next, resend.current);
    resend.current = false;
    last.current = next;
    for (const e of events) post({ action: 'send', event: e });
  }, [connected, key]);

  return { connected };
}

/** What a tap on the board does. The board's ids say which card it was. */
async function run(a: DeviceAction, c: DeviceCards, h: DeviceHandlers): Promise<void> {
  const { type, rest } = splitDeviceId(a.id);
  const ack = (ok: boolean, note?: string) => post({ action: 'send', event: { v: 1, e: 'ack', id: a.id, ok, note: note ?? '' } });
  try {
    switch (type) {
      case 'news': {
        if (a.a === 'done') return void (await h.doneItem(rest), h.dismissNews(), ack(true));
        if (a.a === 'snooze') return void (await h.snoozeItem(rest), h.dismissNews(), ack(true));
        if (a.a === 'open') return void (h.openItem(rest), h.dismissNews(), ack(true));
        if (a.a === 'reply') return void (h.openItem(rest, 'reply'), h.dismissNews(), ack(true));
        if (a.a === 'dismiss') return void (h.dismissNews(), ack(true));
        break;
      }
      case 'ask': {
        const ask = c.ask && `${c.ask.sessionId}:${c.ask.at}` === rest ? c.ask : null;
        if (!ask) return ack(false, 'gone');
        if (a.a === 'open') return void (h.openSession(ask.sessionId), h.dismissAsk(ask), ack(true));
        // Only an answer the question itself offered can be sent from the board.
        if (a.a === 'answer' && a.val && (ask.options ?? []).includes(a.val)) return void (await h.answerAsk(ask.sessionId, a.val), h.dismissAsk(ask), ack(true));
        break;
      }
      case 'draft': {
        const d = c.draft && c.draft.itemId === rest ? c.draft : null;
        if (a.a === 'open') return void (h.openItem(rest), d && h.dismissDraft(d), ack(true));
        if (a.a === 'dismiss' && d) return void (h.dismissDraft(d), ack(true));
        break;
      }
      case 'meeting': {
        if (a.a === 'join' && c.meeting?.joinUrl && c.meeting.id === rest) return void (h.join(c.meeting.joinUrl), h.dismissMeeting(), ack(true));
        if (a.a === 'dismiss') return void (h.dismissMeeting(), ack(true));
        break;
      }
      case 'brief': {
        if (a.a === 'dismiss' && c.brief) return void (h.dismissBrief(c.brief), ack(true));
        break;
      }
      case 'approval': {
        // Never decided from the board: it only asks the Mac to look.
        return void ack(false, 'decide on the Mac');
      }
    }
    ack(false, 'not handled');
  } catch (e) {
    ack(false, (e as Error).message.slice(0, 80));
  }
}

export { run as runDeviceAction };
