import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from './api';
import { detectShell } from './server';

/**
 * Voice dictation for the composer.
 *
 * Records from the microphone with MediaRecorder and sends the clip to the
 * Manager, which forwards it to a local speech server. Nothing is streamed: an
 * utterance is recorded, stopped, then transcribed, which is both simpler and
 * what a "hold to dictate" button actually needs.
 *
 * The microphone is opened when recording starts and released the moment it
 * stops. Holding the stream open would leave the system recording indicator lit
 * for the life of the app, which would be a fair thing for a user to distrust.
 */
export type DictationState = 'idle' | 'recording' | 'transcribing';

export interface Dictation {
  /** Whether a local speech server answered, so the button can be hidden. */
  available: boolean;
  state: DictationState;
  /** Human-readable reason the last attempt failed, if it did. */
  error: string | null;
  start: () => Promise<void>;
  stop: () => void;
  toggle: () => void;
  clearError: () => void;
}

export function useDictation(
  onText: (text: string) => void,
  /** Session terms used to bias recognition. Read at stop time, not capture. */
  vocabulary?: string,
  /**
   * Whether this instance is in use. Defaults to true.
   *
   * A dictation button now exists inside the expanded prompt editors, which are
   * mounted closed for the whole life of a session view. Probing the speech
   * server from each of them would mean several requests on every session open
   * to decide whether to show a button nobody can see yet, so a closed editor
   * stays dormant and asks when it is first opened.
   */
  enabled = true,
): Dictation {
  const onPhone = detectShell() === 'android';
  const [available, setAvailable] = useState(false);
  const [state, setState] = useState<DictationState>('idle');
  const [error, setError] = useState<string | null>(null);

  const recorderRef = useRef<MediaRecorder | null>(null);
  const chunksRef = useRef<Blob[]>([]);
  // Held in a ref so the stop handler always sees the current callback rather
  // than the one captured when recording began.
  const onTextRef = useRef(onText);
  onTextRef.current = onText;
  const vocabularyRef = useRef(vocabulary);
  vocabularyRef.current = vocabulary;

  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    // A missing speech server is the common case for someone who has not set
    // one up, so this asks once rather than failing at the point of use.
    api
      .speechStatus()
      .then((status) => {
        if (cancelled) return;
        // A phone keeps the microphone even when the Mac's speech server is not
        // answering (the Mac asleep, Switchboard closed): a button that vanishes
        // reads as "no such feature", where pressing it can say what is wrong.
        setAvailable(status.available || onPhone);
      })
      .catch(() => {
        if (cancelled) return;
        setAvailable(onPhone);
      });
    return () => {
      cancelled = true;
    };
    // Depends on `enabled` so a dormant instance asks the first time it is
    // opened. Without it, an editor mounted closed would never probe and its
    // dictation button would never appear.
  }, [enabled]);

  const stop = useCallback(() => {
    const recorder = recorderRef.current;
    if (recorder && recorder.state !== 'inactive') recorder.stop();
  }, []);

  const start = useCallback(async () => {
    if (state !== 'idle') return;
    setError(null);
    // On the phone, ask the Mac every time (it may have gone to sleep since the
    // last look) and say why instead of recording into nothing.
    if (onPhone) {
      const now = await api.speechStatus().then((r) => r.available).catch(() => false);
      if (!now) {
        setError('Your Mac is not answering. Open Switchboard on the Mac (and check Preferences, Dictation) so your phone can use its speech engine.');
        return;
      }
    }

    let stream: MediaStream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    } catch {
      setError('Microphone access was refused.');
      return;
    }

    const release = () => {
      for (const track of stream.getTracks()) track.stop();
    };

    let recorder: MediaRecorder;
    try {
      recorder = new MediaRecorder(stream);
    } catch {
      release();
      setError('This browser cannot record audio.');
      return;
    }

    chunksRef.current = [];
    recorder.ondataavailable = (event) => {
      if (event.data.size > 0) chunksRef.current.push(event.data);
    };

    recorder.onstop = async () => {
      release();
      recorderRef.current = null;
      const audio = new Blob(chunksRef.current, { type: recorder.mimeType || 'audio/webm' });
      chunksRef.current = [];

      // A tap that records nothing is not an error worth a message.
      if (audio.size < 1024) {
        setState('idle');
        return;
      }

      setState('transcribing');
      try {
        const extension = (recorder.mimeType || '').includes('mp4') ? 'mp4' : 'webm';
        const text = await api.transcribe(audio, `speech.${extension}`, vocabularyRef.current);
        if (text) onTextRef.current(text);
        else setError('Nothing was recognised.');
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Transcription failed.');
      } finally {
        setState('idle');
      }
    };

    recorderRef.current = recorder;
    recorder.start();
    setState('recording');
  }, [state, onPhone]);

  const toggle = useCallback(() => {
    if (state === 'recording') stop();
    else if (state === 'idle') void start();
  }, [state, start, stop]);

  // A recording must not outlive the composer that owns it.
  useEffect(() => stop, [stop]);

  return {
    available,
    state,
    error,
    start,
    stop,
    toggle,
    clearError: useCallback(() => setError(null), []),
  };
}
