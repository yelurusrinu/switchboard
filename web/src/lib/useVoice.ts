import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from './api';
import { detectShell } from './server';

/**
 * Two-way voice for the assistant (mobile and desktop): listen, hand over what
 * was said, read the answer aloud, listen again, until you stop it.
 *
 * Listening uses the browser's own speech recognition (Chrome, Edge, Safari,
 * iOS); reading aloud uses its own voices (speechSynthesis). Nothing leaves the
 * device for speech apart from what the browser itself does. Where the
 * browser has no recognition, `supported.listen` is false and the caller falls
 * back to typed input (or the server's dictation).
 */

type Recognition = {
  lang: string;
  interimResults: boolean;
  continuous: boolean;
  onresult: ((e: { resultIndex: number; results: ArrayLike<ArrayLike<{ transcript: string }> & { isFinal: boolean }> }) => void) | null;
  onerror: ((e: { error: string }) => void) | null;
  onend: (() => void) | null;
  start: () => void;
  stop: () => void;
  abort: () => void;
};

function recognitionCtor(): (new () => Recognition) | null {
  if (typeof window === 'undefined') return null;
  const w = window as unknown as { SpeechRecognition?: new () => Recognition; webkitSpeechRecognition?: new () => Recognition };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
}

export const liveVoice = { open: 0 };

export type VoicePhase = 'off' | 'listening' | 'thinking' | 'speaking';

/** Text for speaking: no markdown, no long links. */
export function speakable(text: string): string {
  return text
    .replace(/```[\s\S]*?```/g, ' (code omitted) ')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .replace(/https?:\/\/\S+/g, 'a link')
    .replace(/[*_#>]+/g, '')
    .replace(/\s+/g, ' ')
    .trim();
}

/** "yes", "send it", "go ahead": a spoken yes to what is waiting. */
export function isSpokenYes(text: string): boolean {
  return /^(yes|yeah|yep|sure|ok|okay|do it|go ahead|send it|send|confirm|approve|please do)\b/i.test(text.trim());
}

/** "no", "skip", "cancel": a spoken no. */
export function isSpokenNo(text: string): boolean {
  return /^(no|nope|skip|cancel|don'?t|stop that|not now)\b/i.test(text.trim());
}

export interface Voice {
  supported: { listen: boolean; speak: boolean };
  phase: VoicePhase;
  /** What is being heard right now (live caption). */
  heard: string;
  error: string | null;
  /** Start a conversation: listen now, and again after each spoken answer. */
  start: () => void;
  /** End it; returns what was being heard and not yet sent (for the box). */
  stop: () => string;
  /** Where words still being transcribed at End are handed (the box). */
  onEnded: (fn: ((text: string) => void) | null) => void;
  /** Read an answer aloud; listening resumes when it ends (if still on). */
  say: (text: string) => void;
  /** Tell it an answer is being prepared (shows "thinking"). */
  thinking: () => void;
}

/**
 * One utterance through the speech server on this Mac: record until about a
 * second and a half of quiet (or 20 s), then transcribe. Used where the
 * browser's recognition is missing or refused (the Mac app: macOS refuses
 * its speech service to an app that is not notarised).
 */
export async function recordUtterance(isOn: () => boolean, onLevel?: (speaking: boolean) => void): Promise<string> {
  const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  const type = MediaRecorder.isTypeSupported('audio/webm') ? 'audio/webm' : 'audio/mp4';
  const rec = new MediaRecorder(stream, { mimeType: type });
  const parts: Blob[] = [];
  rec.ondataavailable = (e) => e.data.size && parts.push(e.data);
  const done = new Promise<void>((resolve) => (rec.onstop = () => resolve()));
  // Quiet detection from the input level.
  const ctx = new AudioContext();
  const analyser = ctx.createAnalyser();
  ctx.createMediaStreamSource(stream).connect(analyser);
  const buf = new Uint8Array(analyser.fftSize);
  let heardSpeech = false;
  let quietSince = Date.now();
  const began = Date.now();
  rec.start();
  await new Promise<void>((resolve) => {
    const tick = () => {
      if (!isOn() || rec.state !== 'recording') return resolve();
      analyser.getByteTimeDomainData(buf);
      let peak = 0;
      for (const v of buf) peak = Math.max(peak, Math.abs(v - 128));
      const loud = peak > 6;
      onLevel?.(loud);
      if (loud) (heardSpeech = true), (quietSince = Date.now());
      const quietFor = Date.now() - quietSince;
      if ((heardSpeech && quietFor > 1500) || Date.now() - began > 20_000 || (!heardSpeech && Date.now() - began > 8000)) return resolve();
      window.setTimeout(tick, 100);
    };
    tick();
  });
  if (rec.state === 'recording') rec.stop();
  await done;
  stream.getTracks().forEach((t) => t.stop());
  void ctx.close();
  const blob = new Blob(parts, { type });
  // Ended by hand (End): transcribe what was recorded even if the level
  // check never thought it loud (a quiet mic, a far voice); Whisper decides.
  const endedByHand = !isOn();
  if ((!heardSpeech && !endedByHand) || blob.size < 2000) return '';
  // Ended (End pressed) or not, what was said is transcribed: the caller
  // decides whether to send it or put it in the box.
  // A command to the assistant: the server hints Whisper with the app's
  // commands and your people, and reads the words against what the app can
  // do ("send a flag message to 310" -> "send a Slack message to Srijan").
  const said = (await api.transcribe(blob, type === 'audio/webm' ? 'speech.webm' : 'speech.mp4', undefined, 'command')).trim();
  // Whisper's names for silence and noise ("[BLANK_AUDIO]", "[Music]",
  // "(silence)") are not words.
  return /^[\[(][^\])]*[\])]\.?$/.test(said) ? '' : said;
}

type AskHandler = { postMessage: (m: unknown) => Promise<unknown> };

/**
 * The Mac app's floating pet: its panel's microphone hears silence, so the
 * main window listens for it (petAsk listen / listen-stop) and returns the
 * words. Null outside the pet.
 */
function petListen(): ((isOn: () => boolean) => Promise<string>) | null {
  const h = (window as unknown as { webkit?: { messageHandlers?: { petAsk?: AskHandler } } }).webkit?.messageHandlers?.petAsk;
  if (!h) return null;
  return async (isOn) => {
    // End: tell the main window to stop now, and take what it heard.
    const watch = window.setInterval(() => {
      if (!isOn()) {
        window.clearInterval(watch);
        void h.postMessage({ op: 'listen-stop' }).catch(() => undefined);
      }
    }, 100);
    try {
      const said = String((await h.postMessage({ op: 'listen' })) ?? '').trim();
      return /^[\[(][^\])]*[\])]\.?$/.test(said) ? '' : said;
    } finally {
      window.clearInterval(watch);
    }
  };
}

export function useVoice(onUtterance: (text: string) => void, lang = typeof navigator === 'undefined' ? 'en-US' : navigator.language || 'en-US'): Voice {
  const browserCtor = recognitionCtor();
  // The local speech server, used when the browser's recognition is absent
  // or refused (service-not-allowed in the Mac app).
  const [server, setServer] = useState(false);
  // The Mac can read replies aloud. On the phone that is the voice used: the
  // phone's own web view often has none, which left the assistant silent.
  const [macVoice, setMacVoice] = useState(false);
  // One audio element for the whole conversation, started by the tap that
  // began it: a phone refuses to play sound the page was not asked to make,
  // but lets an element that has already played carry on.
  const player = useRef<HTMLAudioElement | null>(null);
  const [refused, setRefused] = useState(false);
  useEffect(() => {
    let live = true;
    api.speechStatus().then((s) => live && (setServer(!!s.available), setMacVoice(!!s.speak && detectShell() === 'android'))).catch(() => undefined);
    return () => void (live = false);
  }, []);
  // The speech server on this Mac first, when it runs (private, and the
  // Mac app's WebKit recognition can sit on "Listening…" hearing nothing,
  // unsigned apps being refused silently); else the browser's.
  // In the pet, the main window listens (local server path, always).
  const inPet = !!petListen();
  const Ctor = refused || server || inPet ? null : browserCtor;
  const canSpeak = typeof window !== 'undefined' && 'speechSynthesis' in window;
  const [phase, setPhaseState] = useState<VoicePhase>('off');
  const [heard, setHeardState] = useState('');
  const phaseRef = useRef<VoicePhase>('off');
  const setPhase = (v: VoicePhase) => ((phaseRef.current = v), setPhaseState(v));
  const setHeard = (v: string) => ((heardLive.current = v), setHeardState(v));
  const heardLive = useRef('');
  const [error, setError] = useState<string | null>(null);
  const on = useRef(false);
  const rec = useRef<Recognition | null>(null);
  // Where words heard after End go (the local server transcribes after).
  const endedWith = useRef<((text: string) => void) | null>(null);
  // Each listening turn's number; End records which one it ended.
  const turnNo = useRef(0);
  const endedTurn = useRef(0);
  const handler = useRef(onUtterance);
  handler.current = onUtterance;

  const listen = useCallback(() => {
    if (!on.current) return;
    if (!Ctor) {
      if (!server && !inPet) {
        setError('No speech recognition here: start the local speech server (VoiceMode Whisper) or use Chrome or Safari.');
        on.current = false;
        setPhase('off');
        return;
      }
      setHeard('');
      setPhase('listening');
      const turn = ++turnNo.current;
      // In the pet's panel the main window does the listening.
      const viaMain = petListen();
      (viaMain ? viaMain(() => on.current && turnNo.current === turn) : recordUtterance(() => on.current && turnNo.current === turn))
        .then((said) => {
          // Ended by hand: what was said goes to the box.
          if (turnNo.current !== turn && endedTurn.current === turn) {
            if (said) endedWith.current?.(said);
            else endedWith.current?.('');
            return;
          }
          // Ended while speaking: what was said goes to the box, not lost.
          if (!on.current) {
            if (said) endedWith.current?.(said);
            return;
          }
          if (said) {
            setPhase('thinking');
            setHeard(said);
            handler.current(said);
          } else window.setTimeout(() => listenRef.current(), 150);
        })
        .catch((e: Error) => {
          setError(/denied|NotAllowed/i.test(e.message) ? 'Microphone access was refused. Allow it in System Settings → Privacy → Microphone.' : `Could not listen (${e.message}).`);
          on.current = false;
          setPhase('off');
        });
      return;
    }
    rec.current?.abort();
    const r = new Ctor();
    r.lang = lang;
    r.interimResults = true;
    r.continuous = false;
    let finalText = '';
    r.onresult = (e) => {
      let interim = '';
      for (let i = e.resultIndex; i < e.results.length; i++) {
        const res = e.results[i];
        if (res.isFinal) finalText += res[0].transcript;
        else interim += res[0].transcript;
      }
      setHeard((finalText + ' ' + interim).trim());
    };
    r.onerror = (e) => {
      // "no-speech" is silence: listen again rather than give up.
      if (e.error === 'no-speech' || e.error === 'aborted') return;
      // The speech service refused this app (the Mac app, not notarised):
      // carry on with the local speech server if there is one.
      if ((e.error === 'service-not-allowed' || e.error === 'not-allowed' || e.error === 'network') && server) {
        rec.current = null;
        setRefused(true);
        return;
      }
      setError(e.error === 'not-allowed' ? 'Microphone access was refused. Allow it in the browser or system settings.' : `Could not listen (${e.error}).`);
      on.current = false;
      setPhase('off');
    };
    r.onend = () => {
      if (!on.current || rec.current !== r) return;
      const said = finalText.trim();
      if (said) {
        setPhase('thinking');
        setHeard(said);
        handler.current(said);
      } else {
        window.setTimeout(listen, 150);
      }
    };
    rec.current = r;
    setHeard('');
    setPhase('listening');
    try {
      r.start();
    } catch {
      /* already started */
    }
  }, [Ctor, lang, server]);
  const listenRef = useRef(listen);
  listenRef.current = listen;
  // Switched to the local server mid-conversation: pick up listening there.
  useEffect(() => {
    if (refused && on.current) window.setTimeout(() => listenRef.current(), 100);
  }, [refused]);

  const stopPlayer = () => {
    const a = player.current;
    if (!a) return;
    a.onended = null;
    a.onerror = null;
    a.pause();
  };

  const stop = useCallback(() => {
    const left = phaseRef.current === 'listening' ? heardLive.current.trim() : '';
    if (phaseRef.current === 'listening') endedTurn.current = turnNo.current;
    turnNo.current++;
    on.current = false;
    rec.current?.abort();
    if (canSpeak) window.speechSynthesis.cancel();
    stopPlayer();
    setPhase('off');
    setHeard('');
    return left;
  }, [canSpeak]);

  const start = useCallback(() => {
    setError(null);
    on.current = true;
    if (macVoice && typeof Audio !== 'undefined' && !player.current) {
      // Made inside the tap that starts the conversation (see `player`).
      const a = new Audio('data:audio/wav;base64,UklGRiQAAABXQVZFZm10IBAAAAABAAEAQB8AAEAfAAABAAgAZGF0YQAAAAA=');
      void a.play().catch(() => undefined);
      player.current = a;
    }
    listen();
  }, [listen, macVoice]);

  // The phone's or browser's own voice.
  const sayHere = (words: string) => {
    try {
      window.speechSynthesis.cancel();
      const u = new SpeechSynthesisUtterance(words);
      u.lang = lang;
      u.rate = 1.05;
      u.onend = () => on.current && listen();
      u.onerror = () => on.current && listen();
      setPhase('speaking');
      window.speechSynthesis.speak(u);
    } catch {
      listen();
    }
  };

  const say = useCallback(
    (text: string) => {
      const words = speakable(text);
      if (!on.current) return;
      if (liveVoice.open > 0) {
        listen();
        return;
      }
      if (macVoice && words && player.current) {
        const a = player.current;
        const turn = turnNo.current;
        setPhase('speaking');
        const fallback = () => {
          if (!on.current || turnNo.current !== turn) return;
          if (canSpeak) sayHere(words);
          else listen();
        };
        api
          .speechSpeak(words)
          .then((blob) => {
            if (!on.current || turnNo.current !== turn) return;
            const url = URL.createObjectURL(blob);
            const done = () => {
              URL.revokeObjectURL(url);
              if (on.current && turnNo.current === turn) listen();
            };
            a.onended = done;
            a.onerror = () => {
              URL.revokeObjectURL(url);
              fallback();
            };
            a.src = url;
            return a.play();
          })
          .catch(fallback);
        return;
      }
      if (!canSpeak || !words) {
        listen();
        return;
      }
      // Reading aloud must never break the conversation: if the browser
      // refuses (no voices, blocked), carry on listening.
      try {
        window.speechSynthesis.cancel();
        const u = new SpeechSynthesisUtterance(words);
        u.lang = lang;
        u.rate = 1.05;
        u.onend = () => on.current && listen();
        u.onerror = () => on.current && listen();
        setPhase('speaking');
        window.speechSynthesis.speak(u);
      } catch {
        listen();
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [canSpeak, lang, listen, macVoice],
  );

  const thinking = useCallback(() => {
    if (on.current) setPhase('thinking');
  }, []);

  useEffect(() => () => void stop(), [stop]);

  const onEnded = useCallback((fn: ((text: string) => void) | null) => void (endedWith.current = fn), []);
  return { supported: { listen: !!Ctor || server || inPet, speak: canSpeak || macVoice }, phase, heard, error, start, stop, say, thinking, onEnded };
}
