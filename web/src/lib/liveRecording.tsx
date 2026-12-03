import { useCallback, useEffect, useRef, useSyncExternalStore } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api, type Meeting, type MeetingContextCard, type MeetingLine } from './api';
import { useTranscriber } from './useTranscriber';
import { useCallAudio, type CallAudioState } from './useCallAudio';

/**
 * The one recording (meeting or voice note) running in this window.
 *
 * It used to live inside the meeting's page: the mic, the call audio and the
 * sending of lines all belonged to the recorder in the Inbox's reading pane.
 * Open another message, another folder or another area and that page went
 * away, and with it the microphone: "Paused", with the gap in the transcript
 * (minutes to hours in real recordings). Now a host mounted once for the
 * whole app owns it; pages only show it. It runs until Stop, whatever is on
 * screen.
 *
 * One at a time: starting another while one runs shows the running one
 * instead (the server refuses a second too).
 */

export interface LiveState {
  meeting: Meeting | null;
  running: boolean;
  lines: MeetingLine[];
  interim: string;
  engine: 'local' | 'browser';
  supported: boolean;
  error: string | null;
  sendError: string | null;
  call: { available: boolean; state: CallAudioState; error: string | null };
  /** Starting (the server has not answered yet). */
  starting: boolean;
  /** Live answers to questions heard (newest first), and the one being looked up. */
  suggestions: Suggestion[];
  asking: string | null;
  /** What Switchboard knows about what is being said, newest first, one card per topic. */
  context: MeetingContextCard[];
}

export type Suggestion = {
  question: string;
  answer: string;
  sources: { kind: string; title: string }[];
  at: number;
};

/** Heard text that sounds like a question worth answering (as the server's rule). */
export function looksLikeQuestion(s: string): boolean {
  const t = s.trim();
  const words = t.toLowerCase().match(/[\p{L}\p{N}]+/gu) ?? [];
  if (words.length < 3) return false;
  return /\?\s*$/.test(t) || /^(what|what's|whats|how|when|where|which|who|why|can you|could you|do you|does your|is there|are there|is your|are your|have you|tell me|can we|could we)\b/i.test(t);
}

export const copilotOn = () => localStorage.getItem('dispatch.copilot') !== 'off';

const empty: LiveState = {
  meeting: null,
  running: false,
  lines: [],
  interim: '',
  engine: 'local',
  supported: true,
  error: null,
  sendError: null,
  call: { available: false, state: 'unavailable', error: null },
  starting: false,
  suggestions: [],
  asking: null,
  context: [],
};

let state: LiveState = empty;
const subs = new Set<() => void>();
function set(patch: Partial<LiveState>) {
  state = { ...state, ...patch };
  subs.forEach((f) => f());
}
/** Looks up context for a line heard (or typed) and merges the cards in. */
export async function lookUpContext(meetingId: string, text: string, who?: string) {
  try {
    const r = await api.meetingContext(meetingId, text, who);
    const fresh = r.cards ?? [];
    if (fresh.length === 0) return;
    const topics = new Set(fresh.map((c) => c.topic + c.heard));
    set({
      context: [...fresh, ...state.context.filter((c) => !topics.has(c.topic + c.heard) && !fresh.some((f) => f.topic === c.topic))].slice(0, 6),
    });
  } catch {
    /* context is a nicety mid-call */
  }
}

export function liveRecording(): LiveState {
  return state;
}
/** Tests only: forget the recording (the store outlives a test's render). */
export function resetLiveRecording() {
  state = empty;
  subs.forEach((f) => f());
}
export function useLiveRecording(): LiveState {
  return useSyncExternalStore(
    (f) => (subs.add(f), () => void subs.delete(f)),
    () => state,
    () => state,
  );
}

/** Asks the host; the host does it. */
type Command =
  | { do: 'start'; req: StartRequest }
  | { do: 'adopt'; meeting: Meeting }
  | { do: 'pause' }
  | { do: 'resume' }
  | { do: 'flag'; flag: 'action' | 'decision' | null }
  | { do: 'ask'; question: string }
  | { do: 'stop'; writeUp: boolean; notes?: string };
const COMMAND = 'dispatch:live-recording';
function command(c: Command) {
  window.dispatchEvent(new CustomEvent<Command>(COMMAND, { detail: c }));
}

export interface StartRequest {
  kind?: 'meeting' | 'note';
  template?: string;
  title?: string;
  attendees?: string[];
  device?: string;
}

/** Fired with the running meeting when a start is asked for while one runs. */
export const ALREADY_RECORDING = 'dispatch:already-recording';

/**
 * Start a recording, unless one is running: then that one is shown (the
 * event above) and nothing new starts. Resolves with the meeting either way.
 */
export function startRecording(req: StartRequest): Promise<{ meeting: Meeting; already: boolean }> {
  const cur = state.meeting;
  if (cur && cur.state !== 'ended') {
    window.dispatchEvent(new CustomEvent(ALREADY_RECORDING, { detail: cur }));
    return Promise.resolve({ meeting: cur, already: true });
  }
  return new Promise((resolve, reject) => {
    const done = (e: Event) => {
      const d = (
        e as CustomEvent<{
          meeting?: Meeting;
          already?: boolean;
          error?: Error;
        }>
      ).detail;
      window.removeEventListener(STARTED, done);
      if (d.error) reject(d.error);
      else resolve({ meeting: d.meeting!, already: !!d.already });
    };
    window.addEventListener(STARTED, done);
    command({ do: 'start', req });
  });
}
const STARTED = 'dispatch:live-recording-started';

/** Carry on a live meeting this window is not running (opened from the list after a reload). */
export const adoptRecording = (meeting: Meeting) => command({ do: 'adopt', meeting });
export const pauseRecording = () => command({ do: 'pause' });
export const resumeRecording = () => command({ do: 'resume' });
export const flagNextLine = (flag: 'action' | 'decision' | null) => command({ do: 'flag', flag });
/** Ask the copilot now (typed in the recorder). */
export const askCopilot = (question: string) => command({ do: 'ask', question });
/** Stop; with writeUp the AI write-up follows (when anything was said or written). */
export const stopRecording = (writeUp: boolean, notes?: string) => command({ do: 'stop', writeUp, notes });

/** Watches the stop finish (the meeting as it ended, or the error). */
export const RECORDING_STOPPED = 'dispatch:live-recording-stopped';

/**
 * The host: mount once, for the life of the window. Owns the microphone,
 * the call audio and the sending of lines for the one live recording.
 */
export function RecordingHost() {
  const queryClient = useQueryClient();
  const live = useLiveRecording();
  const m = live.meeting;
  const startedAt = useRef(0);
  const pending = useRef<MeetingLine[]>([]);
  const flag = useRef<'action' | 'decision' | null>(null);
  const mRef = useRef(m);
  mRef.current = m;

  // Live copilot: a question heard -> an answer from your documents,
  // meetings and messages, in the recorder and the pet. Never said or sent.
  const flushRef = useRef<((force?: boolean) => Promise<void>) | null>(null);
  const ask = useCallback(async (question: string) => {
    const cur = mRef.current;
    if (!cur) return;
    set({ asking: question });
    try {
      await flushRef.current?.(true);
      const r = await api.meetingSuggest(cur.id, question);
      if (r.answer && mRef.current?.id === cur.id) {
        set({
          suggestions: [
            {
              question: r.question,
              answer: r.answer,
              sources: r.sources,
              at: Date.now(),
            },
            ...state.suggestions,
          ].slice(0, 5),
        });
        petBubble(r.answer);
      }
    } catch {
      /* a missed suggestion is not worth an error mid-call */
    } finally {
      set({ asking: null });
    }
  }, []);

  const onLine = useCallback(
    (l: MeetingLine) => {
      const line = flag.current ? { ...l, flag: flag.current } : l;
      if (flag.current) flag.current = null;
      pending.current.push(line);
      // The call's lines arrive a piece late: keep them in time order.
      set({ lines: [...state.lines, line].sort((a, b) => a.at - b.at) });
      if (copilotOn() && looksLikeQuestion(line.text)) void ask(line.text);
      if (mRef.current) void lookUpContext(mRef.current.id, line.text, line.who);
    },
    [ask],
  );
  const t = useTranscriber(onLine, {
    startedAt: startedAt.current,
    voices: m?.id,
  });
  // The keep-alive below: while this window has listened to it (paused
  // included, Pause is yours). A recording taken over but never resumed
  // here must not be kept "live" by this window alone.
  const heardHere = useRef(false);
  if (t.running) heardHere.current = true;
  const call = useCallAudio(!!m && m.kind !== 'note' && t.running, onLine, {
    startedAt: startedAt.current,
    voices: m?.id,
  });

  // Mirror the engines into the shared state.
  useEffect(() => {
    set({
      running: t.running,
      interim: t.interim,
      engine: t.engine,
      supported: t.supported,
      error: t.error,
      call: { available: call.available, state: call.state, error: call.error },
    });
  }, [t.running, t.interim, t.engine, t.supported, t.error, call.available, call.state, call.error]);

  // The menu-bar dot, the pet's red dot and the call watcher follow it.
  useEffect(() => reportState(t.running, m?.title ?? ''), [t.running, m?.title]);

  // Lines go to the server every 3 s; kept if a send fails. An empty send
  // still goes every 15 s: it says this recording is still running (the
  // server uses it to refuse a second one, and to let go of a dead one).
  const lastSend = useRef(0);
  const flush = useCallback(async (force = false) => {
    const cur = mRef.current;
    if (!cur) return;
    if (!pending.current.length && !force && (Date.now() - lastSend.current < 15_000 || !heardHere.current)) return;
    const batch = pending.current.splice(0);
    lastSend.current = Date.now();
    try {
      await api.meetingLines(cur.id, batch, (Date.now() - startedAt.current) / 1000);
      if (state.sendError) set({ sendError: null });
    } catch (e) {
      pending.current.unshift(...batch);
      set({ sendError: (e as Error).message });
    }
  }, []);
  flushRef.current = flush;
  useEffect(() => {
    if (!m) return;
    const iv = window.setInterval(() => void flush(), 3000);
    return () => window.clearInterval(iv);
  }, [m, flush]);

  // Listen as soon as the engine is known.
  const listenFor = useRef<string | null>(null);
  useEffect(() => {
    if (m && listenFor.current !== m.id && t.supported) {
      listenFor.current = m.id;
      t.start();
    }
  }, [m, t]);

  const tRef = useRef(t);
  tRef.current = t;
  useEffect(() => {
    const begin = (meeting: Meeting) => {
      startedAt.current = Date.now() - meeting.seconds * 1000;
      pending.current = [];
      flag.current = null;
      listenFor.current = null;
      heardHere.current = false;
      set({ ...empty, meeting, lines: meeting.transcript ?? [] });
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    };
    const on = async (e: Event) => {
      const c = (e as CustomEvent<Command>).detail;
      if (c.do === 'start') {
        if (state.meeting || state.starting) {
          if (state.meeting)
            window.dispatchEvent(
              new CustomEvent(STARTED, {
                detail: { meeting: state.meeting, already: true },
              }),
            );
          return;
        }
        set({ starting: true });
        try {
          const meeting = await api.meetingStart({
            ...c.req,
            device: c.req.device ?? deviceName(),
          });
          begin(meeting);
          window.dispatchEvent(new CustomEvent(STARTED, { detail: { meeting } }));
        } catch (err) {
          set({ starting: false });
          // Another one is running (another window or device): show it, and
          // do not open a second microphone here.
          const live = (err as { status?: number }).status === 409 ? await runningElsewhere() : null;
          if (live) {
            window.dispatchEvent(new CustomEvent(ALREADY_RECORDING, { detail: live }));
            window.dispatchEvent(
              new CustomEvent(STARTED, {
                detail: { meeting: live, already: true },
              }),
            );
          } else window.dispatchEvent(new CustomEvent(STARTED, { detail: { error: err } }));
        }
        return;
      }
      if (c.do === 'adopt') {
        if (state.meeting) return;
        begin(c.meeting);
        // Taken over (after a reload, or left by another window): shown, but
        // the mic waits for Resume. It may be live on another device, and a
        // second microphone on the same meeting must not start by itself.
        listenFor.current = c.meeting.id;
        return;
      }
      const cur = state.meeting;
      if (!cur) return;
      if (c.do === 'pause') return tRef.current.stop();
      if (c.do === 'resume') return tRef.current.start();
      if (c.do === 'flag') return void (flag.current = c.flag);
      if (c.do === 'ask') return void ask(c.question);
      if (c.do === 'stop') {
        tRef.current.stop();
        // The last sentence a moment to arrive, then everything saved.
        await new Promise((r) => window.setTimeout(r, 700));
        await flush(true);
        const seconds = (Date.now() - startedAt.current) / 1000;
        const said = state.lines.length > 0;
        const notes = c.notes ?? cur.notes;
        let ended: Meeting | null = null;
        let error: Error | null = null;
        try {
          if (!c.writeUp || (!said && !notes.trim()))
            ended = await api.meetingPatch(cur.id, {
              notes,
              seconds,
              state: 'ended',
            });
          else {
            await api.meetingPatch(cur.id, { notes, seconds });
            ended = await api.meetingSummarise(cur.id);
          }
        } catch (err) {
          error = err as Error;
        }
        if (ended) {
          queryClient.setQueryData(['meeting', cur.id], ended);
          set({ ...empty });
        }
        void queryClient.invalidateQueries({ queryKey: ['inbox'] });
        void queryClient.invalidateQueries({ queryKey: ['meeting', cur.id] });
        window.dispatchEvent(
          new CustomEvent(RECORDING_STOPPED, {
            detail: { id: cur.id, meeting: ended, error },
          }),
        );
      }
    };
    const listener = (e: Event) => void on(e);
    window.addEventListener(COMMAND, listener);
    return () => window.removeEventListener(COMMAND, listener);
  }, [flush, queryClient, ask]);

  // Closing the window: what is waiting goes (best effort).
  useEffect(() => {
    const bye = () => void flush(true);
    window.addEventListener('pagehide', bye);
    return () => window.removeEventListener('pagehide', bye);
  }, [flush]);
  void live;
  return null;
}

/** The meeting still live on the server (another window or device), if any. */
async function runningElsewhere(): Promise<Meeting | null> {
  try {
    const r = await api.meetings();
    return r.items.find((x) => x.state === 'live') ?? null;
  } catch {
    return null;
  }
}

/** Show a copilot answer in the Mac app's floating pet. */
function petBubble(text: string) {
  const bridge = (
    window as unknown as {
      webkit?: {
        messageHandlers?: { petBubble?: { postMessage: (m: unknown) => void } };
      };
    }
  ).webkit?.messageHandlers?.petBubble;
  try {
    bridge?.postMessage({ text });
  } catch {
    /* not in the Mac app */
  }
}

function reportState(recording: boolean, title: string) {
  const bridge = (
    window as unknown as {
      webkit?: {
        messageHandlers?: {
          meetingState?: { postMessage: (m: unknown) => void };
        };
      };
    }
  ).webkit?.messageHandlers?.meetingState;
  try {
    bridge?.postMessage({ recording, title });
  } catch {
    /* not in the Mac app */
  }
}

export function deviceName(): string {
  if (typeof navigator === 'undefined') return 'web';
  if (/iPhone|Android/i.test(navigator.userAgent)) return 'phone';
  return /Switchboard|JcodeManager/i.test(navigator.userAgent) ? 'mac' : 'web';
}
