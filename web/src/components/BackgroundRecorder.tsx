import { useEffect } from 'react';
import { startRecording, stopRecording } from '../lib/liveRecording';

/**
 * Recording started from the pet's chat (its record button) or a calendar
 * meeting's Join + take notes: it runs in the main window whatever page is
 * open (lib/liveRecording.tsx owns the mic, the call audio and the lines),
 * with no page of its own. One at a time: asked while one runs, nothing new
 * starts and the running one carries on.
 *
 * Started by `dispatch:record-start`, stopped (and written up) by
 * `dispatch:record-stop`; both come from the shell when the pet asks.
 */
export function BackgroundRecorder() {
  useEffect(() => {
    const start = (e: Event) => {
      // From a calendar meeting's Join + take notes: named, with its people.
      const ev = (e as CustomEvent<{ title?: string; attendees?: string[] } | undefined>).detail;
      void startRecording({ template: 'auto', ...(ev?.title ? { title: ev.title, kind: 'meeting' as const, template: 'general', attendees: ev.attendees ?? [] } : {}) }).catch(() => undefined);
    };
    const stop = () => stopRecording(true);
    window.addEventListener('dispatch:record-start', start);
    window.addEventListener('dispatch:record-stop', stop);
    return () => (window.removeEventListener('dispatch:record-start', start), window.removeEventListener('dispatch:record-stop', stop));
  }, []);
  return null;
}
