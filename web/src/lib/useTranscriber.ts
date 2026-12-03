import { useCallback, useEffect, useRef, useState } from 'react';
import { api, type MeetingLine } from './api';

/**
 * Continuous transcription for meetings and voice notes
 * (docs/MEETINGS_PLAN.md, M1).
 *
 Two engines. The speech server on this Mac (VoiceMode's Whisper, as
 * dictation uses) when it is running: audio goes only to it. Otherwise the
 * browser's own recognition (Chrome, Safari, the Mac app's WebKit, phones),
 * which sends the audio to Apple or Google to be transcribed; the recorder
 * says so. Either way Switchboard keeps only the text.
 *
 * This hears the room through the mic: your voice, and the call's other side
 * when it plays through speakers. Capturing the call's own audio as a second
 * track ("Them") is the Mac app's job (M2).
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

export function transcriptionSupported(): boolean {
  return recognitionCtor() !== null;
}

export interface Transcriber {
  supported: boolean;
  /** The speech service refused this app; another engine may take over. */
  refused?: boolean;
  /**
   * Where speech becomes text. "local": the speech server on this Mac
   * (nothing leaves it). "browser": the browser's or macOS's recognition,
   * which sends the audio to Apple or Google to transcribe.
   */
  engine: 'local' | 'browser';
  running: boolean;
  /** What is being heard now, not yet final. */
  interim: string;
  error: string | null;
  start: () => void;
  stop: () => void;
}

/**
 * Calls onLine with each finished sentence, timed from `startedAt` (ms since
 * epoch). `who` labels them ("Me" on a single mic is the honest default:
 * whatever the mic hears).
 */
export function useTranscriber(onLine: (line: MeetingLine) => void, opts: { startedAt: number; who?: string; lang?: string; voices?: string }): Transcriber {
  const Ctor = recognitionCtor();
  const chunked = useChunkedTranscriber(onLine, opts);
  const speech = useSpeechTranscriber(Ctor, onLine, opts);
  // The speech server on this Mac when it is running (private: the audio
  // never leaves the Mac); else the browser's recognition (Apple's or
  // Google's service), which the recorder says plainly.
  // Refused by the speech service (the Mac app, not notarised): the local
  // server instead, when it is there.
  if (speech.refused && chunked.supported) return chunked;
  if (chunked.supported || !Ctor) return chunked;
  // Until the server says whether its speech server is running, do not
  // start the browser's recognition: on the Mac that would ask for (and use)
  // Apple's speech service when the private local one is there.
  if (!chunked.checked) return { ...speech, supported: false, error: null };
  return speech;
}

function useSpeechTranscriber(
  Ctor: (new () => Recognition) | null,
  onLine: (line: MeetingLine) => void,
  opts: { startedAt: number; who?: string; lang?: string },
): Transcriber {
  const [running, setRunning] = useState(false);
  const [interim, setInterim] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [refused, setRefused] = useState(false);
  const on = useRef(false);
  const rec = useRef<Recognition | null>(null);
  const cb = useRef(onLine);
  cb.current = onLine;
  const optsRef = useRef(opts);
  optsRef.current = opts;

  const begin = useCallback(() => {
    if (!on.current || !Ctor) return;
    const r = new Ctor();
    r.lang = optsRef.current.lang ?? (typeof navigator === 'undefined' ? 'en-US' : navigator.language || 'en-US');
    r.interimResults = true;
    r.continuous = true;
    r.onresult = (e) => {
      let live = '';
      for (let i = e.resultIndex; i < e.results.length; i++) {
        const res = e.results[i];
        const text = res[0].transcript.trim();
        if (res.isFinal) {
          if (text) cb.current({ who: optsRef.current.who ?? 'Me', text, at: Math.max(0, (Date.now() - optsRef.current.startedAt) / 1000) });
        } else live += ' ' + text;
      }
      setInterim(live.trim());
    };
    r.onerror = (e) => {
      if (e.error === 'no-speech' || e.error === 'aborted' || e.error === 'network') return;
      if (e.error === 'service-not-allowed') setRefused(true);
      setError(
        e.error === 'service-not-allowed'
          ? "macOS's speech service is not available to this app. Start the local speech server (VoiceMode Whisper) to take notes here, or use Switchboard in Safari or Chrome."
          : e.error === 'not-allowed'
            ? 'Microphone access was refused. Allow it in System Settings → Privacy → Microphone.'
            : `Listening stopped (${e.error}).`,
      );
      on.current = false;
      setRunning(false);
    };
    // Sessions end on their own (silence, a time limit): carry on.
    r.onend = () => {
      setInterim('');
      if (on.current) window.setTimeout(begin, 120);
    };
    rec.current = r;
    try {
      r.start();
    } catch {
      /* already running */
    }
  }, [Ctor]);

  const start = useCallback(() => {
    if (!Ctor) {
      setError('This browser cannot transcribe. Use Chrome, Edge or Safari, or the Switchboard app.');
      return;
    }
    setError(null);
    on.current = true;
    setRunning(true);
    begin();
  }, [Ctor, begin]);

  const stop = useCallback(() => {
    on.current = false;
    setRunning(false);
    setInterim('');
    try {
      rec.current?.stop();
    } catch {
      /* not running */
    }
  }, []);

  useEffect(() => () => {
    on.current = false;
    rec.current?.abort();
  }, []);

  return { supported: !!Ctor, running, interim, error, start, stop, engine: 'browser' as const, refused };
}

/**
 * Fallback: record the mic in ~12 s pieces and transcribe each with the
 * speech server on this Mac (VoiceMode's Whisper, as dictation does). The
 * audio is sent only to that local server and dropped once it is text.
 */
function useChunkedTranscriber(onLine: (line: MeetingLine) => void, opts: { startedAt: number; who?: string; voices?: string }): Transcriber & { checked: boolean } {
  const [running, setRunning] = useState(false);
  const [interim, setInterim] = useState('');
  const [error, setError] = useState<string | null>(null);
  // Unknown until the server says the speech server is running: assumed
  // absent, so the browser's recognition is used meanwhile (never a dead end).
  const [supported, setSupported] = useState(false);
  const [checked, setChecked] = useState(false);
  const on = useRef(false);
  const stream = useRef<MediaStream | null>(null);
  const recorder = useRef<MediaRecorder | null>(null);
  const cb = useRef(onLine);
  cb.current = onLine;
  const optsRef = useRef(opts);
  optsRef.current = opts;

  useEffect(() => {
    if (typeof MediaRecorder === 'undefined' || !navigator.mediaDevices?.getUserMedia) {
      setChecked(true);
      return;
    }
    let live = true;
    api
      .speechStatus()
      .then((s) => live && setSupported(!!s.available))
      .catch(() => undefined)
      .finally(() => live && setChecked(true));
    return () => {
      live = false;
    };
  }, []);

  const piece = useCallback(() => {
    if (!on.current || !stream.current) return;
    const type = MediaRecorder.isTypeSupported('audio/webm') ? 'audio/webm' : 'audio/mp4';
    const r = new MediaRecorder(stream.current, { mimeType: type });
    const parts: Blob[] = [];
    const began = Date.now();
    r.ondataavailable = (e) => e.data.size && parts.push(e.data);
    r.onstop = () => {
      if (on.current) piece();
      const blob = new Blob(parts, { type });
      if (blob.size < 2000) return;
      setInterim('Transcribing…');
      const voices = optsRef.current.voices;
      api
        .transcribeWho(blob, type === 'audio/webm' ? 'piece.webm' : 'piece.mp4', voices ? { speakers: `${voices}:mic`, prefix: 'Speaker' } : undefined)
        .then(({ text, speaker }) => {
          const t = text.trim();
          // Whisper names silence and noise ("[Music]", "[ Inaudible ]",
          // "(silence)"): not words anyone said.
          if (/^[\[(][^\])]*[\])]$/.test(t)) return;
          // Told apart by voice (when the voiceprint server runs): the first
          // voice on this mic is you, others in the room are Speaker 2, 3...
          const who = speaker ? (speaker === 'Speaker 1' ? (optsRef.current.who ?? 'Me') : speaker) : (optsRef.current.who ?? 'Me');
          if (t) cb.current({ who, text: t, at: Math.max(0, (began - optsRef.current.startedAt) / 1000) });
        })
        .catch((e: Error) => setError(`Could not transcribe: ${e.message}`))
        .finally(() => setInterim(''));
    };
    recorder.current = r;
    r.start();
    window.setTimeout(() => r.state === 'recording' && r.stop(), 12_000);
  }, []);

  const start = useCallback(async () => {
    setError(null);
    try {
      stream.current = await navigator.mediaDevices.getUserMedia({ audio: true });
    } catch {
      setError('Microphone access was refused. Allow it in System Settings → Privacy → Microphone.');
      return;
    }
    on.current = true;
    setRunning(true);
    piece();
  }, [piece]);

  const stop = useCallback(() => {
    on.current = false;
    setRunning(false);
    if (recorder.current?.state === 'recording') recorder.current.stop();
    stream.current?.getTracks().forEach((t) => t.stop());
    stream.current = null;
  }, []);

  useEffect(() => () => {
    on.current = false;
    stream.current?.getTracks().forEach((t) => t.stop());
  }, []);

  return {
    supported,
    running,
    interim,
    error: error ?? (supported ? null : 'No speech recognition here: use Chrome, Safari or a phone, or start the local speech server (VoiceMode Whisper) for the Mac app.'),
    start: () => void start(),
    stop,
    engine: 'local' as const,
    checked,
  };
}

/** 754 → "12:34"; 3754 → "1:02:34". */
export function clock(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, '0');
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`;
}
