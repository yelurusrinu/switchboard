import { useCallback, useEffect, useRef, useState } from 'react';

/**
 * Prompt history for the composer, recalled with the up arrow.
 *
 * Every shell a developer uses does this, so the muscle memory already exists;
 * without it, re-sending a prompt with one word changed means retyping it. The
 * transcript technically holds what was sent, but scrolling back to copy text out
 * of it is not the same gesture at all.
 *
 * Per session, because prompts are about the work in that session, and stored in
 * localStorage so it survives a reload like the draft beside it.
 */
const PREFIX = 'jcode-manager.history.';

/** How many prompts to keep per session. */
const LIMIT = 50;

/**
 * A single entry cap, so one enormous paste cannot fill the quota.
 *
 * Pasted image paths make prompts longer than they used to be, and localStorage
 * is a shared, small budget: blowing it would take the drafts down with it.
 */
const MAX_ENTRY = 10_000;

export function readHistory(sessionId: string): string[] {
  try {
    const raw = window.localStorage.getItem(PREFIX + sessionId);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    // Anything else in this key is not ours; treat it as absent rather than
    // letting a bad value throw on every keystroke.
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((item): item is string => typeof item === 'string');
  } catch {
    return [];
  }
}

function writeHistory(sessionId: string, entries: string[]): void {
  try {
    if (entries.length) {
      window.localStorage.setItem(PREFIX + sessionId, JSON.stringify(entries));
    } else {
      window.localStorage.removeItem(PREFIX + sessionId);
    }
  } catch {
    // Out of quota. History is a convenience; losing it must never break sending.
  }
}

/**
 * Add a prompt to the front of a session's history.
 *
 * Exported for tests. A repeat of the most recent prompt moves rather than
 * duplicates, the way a shell's history does: pressing up twice should reach
 * something different, not the same line again.
 */
export function pushHistory(existing: string[], prompt: string): string[] {
  const trimmed = prompt.trim();
  if (!trimmed || trimmed.length > MAX_ENTRY) return existing;
  const without = existing.filter((entry) => entry !== trimmed);
  return [trimmed, ...without].slice(0, LIMIT);
}

export interface PromptHistory {
  /** Record a sent prompt. */
  remember: (prompt: string) => void;
  /**
   * Step back through history. Returns the prompt to show, or null when there is
   * nothing older, in which case the caller should leave the composer alone.
   */
  previous: (current: string) => string | null;
  /** Step forward. Returns the prompt to show, or '' at the newest end. */
  next: () => string | null;
  /** Abandon browsing, e.g. once the user types. */
  reset: () => void;
  /** Whether the user is currently walking the history. */
  browsing: boolean;
}

/**
 * Shell-style history navigation for one session.
 *
 * The cursor is deliberately not state: moving it must not re-render, and the
 * only thing the UI needs to know is the text to display, which the caller
 * already stores in the draft.
 */
export function usePromptHistory(sessionId: string): PromptHistory {
  const entries = useRef<string[]>([]);
  const cursor = useRef(-1);
  // What the composer held before browsing began, so stepping back down past the
  // newest entry restores the half-typed prompt rather than blanking it.
  const stashed = useRef('');
  const [browsing, setBrowsing] = useState(false);

  useEffect(() => {
    entries.current = readHistory(sessionId);
    cursor.current = -1;
    stashed.current = '';
    setBrowsing(false);
  }, [sessionId]);

  const remember = useCallback(
    (prompt: string) => {
      const next = pushHistory(entries.current, prompt);
      if (next === entries.current) return;
      entries.current = next;
      writeHistory(sessionId, next);
      cursor.current = -1;
      stashed.current = '';
      setBrowsing(false);
    },
    [sessionId],
  );

  const previous = useCallback((current: string) => {
    if (entries.current.length === 0) return null;
    if (cursor.current === -1) stashed.current = current;
    if (cursor.current >= entries.current.length - 1) {
      // Already at the oldest: stay there rather than wrapping, which would make
      // it impossible to tell you had reached the end.
      return entries.current[entries.current.length - 1];
    }
    cursor.current += 1;
    setBrowsing(true);
    return entries.current[cursor.current];
  }, []);

  const next = useCallback(() => {
    if (cursor.current <= -1) return null;
    cursor.current -= 1;
    if (cursor.current === -1) {
      setBrowsing(false);
      return stashed.current;
    }
    return entries.current[cursor.current];
  }, []);

  const reset = useCallback(() => {
    cursor.current = -1;
    stashed.current = '';
    setBrowsing(false);
  }, []);

  return { remember, previous, next, reset, browsing };
}
