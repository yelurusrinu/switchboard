/**
 * Generate (an AI-written reply) runs for its message, not for the box on
 * screen: look at another message while it writes, and the text is waiting
 * in that message's reply when you come back (still "Writing…" if not done).
 * Cancel stops it (the server stops the model too); Discard or Send drops it.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { writeReplyDraft, type InboxReplyDraft } from './replyDrafts';

interface Running {
  abort: AbortController;
}
const running = new Map<string, Running>();
export const GENERATE_EVENT = 'dispatch:generate';
interface GenerateDetail {
  itemId: string;
  text?: string;
  error?: string;
}

export function generating(itemId: string): boolean {
  return running.has(itemId);
}

/** Stop a generation still running (Cancel, or the reply was discarded or sent). */
export function dropGeneration(itemId: string): void {
  const r = running.get(itemId);
  if (!r) return;
  running.delete(itemId);
  r.abort.abort();
  window.dispatchEvent(new CustomEvent<GenerateDetail>(GENERATE_EVENT, { detail: { itemId } }));
}

/**
 * Start writing for itemId. `keep` turns the text into what is saved with the
 * message's reply (so it is there when you come back).
 */
export function startGeneration(itemId: string, run: (signal: AbortSignal) => Promise<{ text: string }>, keep: (text: string) => Partial<InboxReplyDraft>): void {
  const mine: Running = { abort: new AbortController() };
  running.set(itemId, mine);
  window.dispatchEvent(new CustomEvent<GenerateDetail>(GENERATE_EVENT, { detail: { itemId } }));
  run(mine.abort.signal).then(
    (r) => {
      if (running.get(itemId) !== mine) return;
      running.delete(itemId);
      writeReplyDraft(itemId, keep(r.text));
      window.dispatchEvent(new CustomEvent<GenerateDetail>(GENERATE_EVENT, { detail: { itemId, text: r.text } }));
    },
    (e: unknown) => {
      if (running.get(itemId) !== mine) return;
      running.delete(itemId);
      window.dispatchEvent(new CustomEvent<GenerateDetail>(GENERATE_EVENT, { detail: { itemId, error: e instanceof Error ? e.message : String(e) } }));
    },
  );
}

/**
 * For a reply box: start writing, cancel it, whether it is writing now (also
 * when it was started before you looked away), and the text when it arrives
 * while open.
 */
export function useGeneration<A extends unknown[]>(
  itemId: string,
  run: (signal: AbortSignal, ...a: A) => Promise<{ text: string }>,
  keep: (text: string) => Partial<InboxReplyDraft>,
  onText: (text: string) => void,
) {
  const [isPending, setPending] = useState(() => running.has(itemId));
  const [error, setError] = useState<Error | null>(null);
  const [data, setData] = useState<{ text: string } | undefined>(undefined);
  const ref = useRef(onText);
  ref.current = onText;
  useEffect(() => {
    setPending(running.has(itemId));
    const on = (e: Event) => {
      const d = (e as CustomEvent<GenerateDetail>).detail;
      if (!d || d.itemId !== itemId) return;
      setPending(running.has(itemId));
      if (d.text !== undefined) {
        setData({ text: d.text });
        ref.current(d.text);
      }
      if (d.error) setError(new Error(d.error));
    };
    window.addEventListener(GENERATE_EVENT, on);
    return () => window.removeEventListener(GENERATE_EVENT, on);
  }, [itemId]);
  const run_ = useRef(run);
  run_.current = run;
  const keep_ = useRef(keep);
  keep_.current = keep;
  const mutate = useCallback(
    (...a: A) => {
      if (running.has(itemId)) return;
      setError(null);
      startGeneration(itemId, (signal) => run_.current(signal, ...a), (t) => keep_.current(t));
    },
    [itemId],
  );
  const cancel = useCallback(() => dropGeneration(itemId), [itemId]);
  return { mutate, cancel, isPending, error, data };
}
