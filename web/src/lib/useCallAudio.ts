import { useEffect, useRef, useState } from 'react';
import { api, type MeetingLine } from './api';

/**
 * The call's own audio as "Them" (docs/MEETINGS_PLAN.md, M2), in the Mac app.
 *
 * The shell taps what this Mac plays (CallAudio in main.swift) and hands the
 * page 12 s WAV pieces through `window.__callAudio({ wav, at })`, plus status
 * updates `{ status: 'on' | 'off' | 'quiet' | 'error', message }`. Each piece
 * goes to the speech server on this Mac and only the text is kept, as a line
 * from "Them". Elsewhere (a browser, a phone) there is no tap: `available` is
 * false and the mic alone is heard.
 */

type Handler = { postMessage: (m: unknown) => void };

function shell(): Handler | undefined {
  return (window as unknown as { webkit?: { messageHandlers?: { callAudio?: Handler } } }).webkit?.messageHandlers?.callAudio;
}

export type CallAudioState = 'unavailable' | 'off' | 'starting' | 'on' | 'quiet' | 'error';

export interface CallAudio {
  available: boolean;
  state: CallAudioState;
  error: string | null;
}

function wavBlob(b64: string): Blob {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return new Blob([bytes], { type: 'audio/wav' });
}

/** Whisper's names for noise and silence ("[Music]", "(silence)"). */
const noise = (t: string) => /^[[(][^\])]*[\])]$/.test(t);

export function useCallAudio(active: boolean, onLine: (line: MeetingLine) => void, opts: { startedAt: number; voices?: string }): CallAudio {
  const available = !!shell();
  const [state, setState] = useState<CallAudioState>(available ? 'off' : 'unavailable');
  const [error, setError] = useState<string | null>(null);
  const cb = useRef(onLine);
  cb.current = onLine;
  const startedAt = useRef(opts.startedAt);
  startedAt.current = opts.startedAt;
  const voices = useRef(opts.voices);
  voices.current = opts.voices;

  useEffect(() => {
    const h = shell();
    if (!h || !active) return;
    const w = window as unknown as { __callAudio?: (m: { wav?: string; at?: number; status?: string; message?: string }) => void };
    // The shell's clock starts when the tap does; the meeting's may be earlier.
    const offset = Math.max(0, (Date.now() - startedAt.current) / 1000);
    w.__callAudio = (m) => {
      if (m.status) {
        setState(m.status as CallAudioState);
        setError(m.status === 'error' ? (m.message ?? 'Could not hear the call.') : null);
        return;
      }
      if (!m.wav) return;
      setState('on');
      api
        .transcribeWho(wavBlob(m.wav), 'call.wav', voices.current ? { speakers: `${voices.current}:call`, prefix: 'Them' } : undefined)
        .then(({ text, speaker }) => {
          const t = text.trim();
          // Each voice on the call is its own "Them n" when told apart.
          if (t && !noise(t)) cb.current({ who: speaker ?? 'Them', text: t, at: offset + (m.at ?? 0) });
        })
        .catch((e: Error) => setError(`Could not transcribe the call: ${e.message}`));
    };
    setState('starting');
    h.postMessage({ on: true });
    return () => {
      h.postMessage({ on: false });
      delete w.__callAudio;
      setState('off');
    };
  }, [active]);

  return { available, state, error };
}
