import { useEffect, useState } from 'react';

/**
 * A "still working" indicator for the composer.
 *
 * The gap between sending a prompt and the first token is the moment the app
 * feels slowest, because nothing on screen changes. An elapsed counter fixes
 * that: it says the app is still watching, and it says how long you have been
 * waiting, which is the one fact you actually want while waiting.
 *
 * It used to rotate through twenty verbs — "Pondering", "Marinating",
 * "Spelunking", "Noodling" — on the theory that a changing word reads as
 * liveness. In use it did the opposite. The word changes every 2.6 seconds
 * whatever the agent is doing, so it is not reporting anything: reading
 * "Spelunking… 8s" invites you to wonder what spelunking means here, decide it
 * means nothing, and distrust the number beside it. Motion that carries no
 * information is noise, and this sat directly above the box you type into.
 *
 * What is left is what was true: the agent is working, and for how long. The
 * pulsing dots beside it carry the liveness the words were reaching for, and
 * they cost no reading.
 */
export interface Working {
  /** The label, or null when nothing is running. */
  word: string | null;
  /** Whole seconds since the turn started, for "Working… 12s". */
  seconds: number;
}

/**
 * One word, not a vocabulary.
 *
 * Exported because two places render progress — the transcript banner and the
 * composer placeholder — and the tests that hold the label steady assert
 * against this rather than repeating the string, so there is one place to
 * change it and no way for a test to keep passing against a stale copy.
 */
export const WORKING_LABEL = 'Working';

/**
 * Tracks elapsed time while a turn runs.
 *
 * `startedAt` is derived from the caller's running flag rather than a prop so
 * that the timer resets exactly when a turn begins, and never drifts across
 * re-renders that have nothing to do with the turn.
 */
export function useWorkingLabel(running: boolean): Working {
  const [tick, setTick] = useState(0);
  const [startedAt, setStartedAt] = useState<number | null>(null);

  useEffect(() => {
    if (!running) {
      setStartedAt(null);
      setTick(0);
      return;
    }
    setStartedAt(Date.now());
    const timer = window.setInterval(() => setTick((current) => current + 1), 1000);
    return () => window.clearInterval(timer);
  }, [running]);

  if (!running || startedAt === null) return { word: null, seconds: 0 };
  return { word: WORKING_LABEL, seconds: tick };
}
