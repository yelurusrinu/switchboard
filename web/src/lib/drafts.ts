import { useCallback, useEffect, useRef, useState } from 'react';

/**
 * A per-session message draft that survives navigation and a page reload.
 *
 * The composer used to hold its text in component state keyed by session, so
 * switching sessions or refreshing threw away anything typed but not sent. That is
 * the kind of loss a user never forgives, and it is cheap to prevent.
 *
 * localStorage rather than sessionStorage: a draft should still be there tomorrow,
 * which is the whole point of not losing it.
 */
const PREFIX = 'jcode-manager.draft.';

/** All drafts, so a caller can show which sessions have unsent text. */
export function draftKeys(): string[] {
  const out: string[] = [];
  for (let index = 0; index < window.localStorage.length; index += 1) {
    const key = window.localStorage.key(index);
    if (key?.startsWith(PREFIX)) out.push(key.slice(PREFIX.length));
  }
  return out;
}

export function readDraft(sessionId: string): string {
  try {
    return window.localStorage.getItem(PREFIX + sessionId) ?? '';
  } catch {
    // Private browsing and full quotas both throw. A missing draft is better
    // than a blank screen.
    return '';
  }
}

export function writeDraft(sessionId: string, text: string): void {
  try {
    if (text) window.localStorage.setItem(PREFIX + sessionId, text);
    else window.localStorage.removeItem(PREFIX + sessionId);
  } catch {
    // Out of quota: keep the in-memory draft working rather than breaking typing.
  }
}

/**
 * Draft state for one session.
 *
 * Reads synchronously on mount so the text is present in the first paint rather
 * than flashing empty, and clears storage as soon as the draft is emptied.
 */
export function useDraft(sessionId: string): [string, (text: string) => void, () => void] {
  const [draft, setDraft] = useState(() => readDraft(sessionId));

  // Switching sessions must swap the draft, not carry the previous one across.
  useEffect(() => {
    setDraft(readDraft(sessionId));
  }, [sessionId]);

  const update = useCallback(
    (text: string) => {
      setDraft(text);
      writeDraft(sessionId, text);
    },
    [sessionId],
  );

  const clear = useCallback(() => {
    setDraft('');
    writeDraft(sessionId, '');
  }, [sessionId]);

  return [draft, update, clear];
}

/**
 * Grow a message box to fit what is typed (up to `max` pixels), touching its height only when the answer changes.
 *
 * The usual way, reset to `auto` then read `scrollHeight` then write it back, writes the height twice and forces the browser to lay
 * the box out twice for every letter. Typing forward on one line needs neither: the height is the same, so nothing is written. It
 * grows only when the text no longer fits, and shrinks (the one case that needs the reset) only when text was taken out.
 */
export function fitBox(el: HTMLTextAreaElement, max: number, shrink: boolean): void {
  if (shrink) el.style.height = 'auto';
  const want = Math.min(el.scrollHeight, max);
  if (!shrink && el.scrollHeight <= el.clientHeight) return; // still fits: leave the height alone
  const px = `${want}px`;
  if (el.style.height !== px) el.style.height = px;
}

/**
 * The only facts about a draft the session screen renders differently for:
 * whether there is anything to send, and whether the box is empty enough to
 * show a suggested reply.
 */
/**
 * `memory`: the draft starts with "# " and something after it, which saves it
 * as a memory instead of sending it (ROADMAP S5). A shape of its own so the
 * button can say "Remember" without the screen re-rendering on every key.
 */
export type DraftShape = 'empty' | 'blank' | 'text' | 'memory';

export function draftShape(text: string): DraftShape {
  if (text.length === 0) return 'empty';
  if (memoryText(text) !== null) return 'memory';
  return text.trim() ? 'text' : 'blank';
}

/**
 * The memory in a `# ...` draft, or null when the draft is a message.
 *
 * "#" then a space, as Claude Code does, so a message that merely starts with
 * a Markdown heading ("#Title", "## Plan") is not swallowed. One line only: a
 * multi-line draft starting "# " is a document with a heading, not a note.
 */
export function memoryText(text: string): string | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith('# ') || trimmed.includes('\n')) return null;
  const body = trimmed.slice(2).trim();
  return body ? body : null;
}

/**
 * A draft whose text lives in the textarea, not in React state.
 *
 * The session composer used `useDraft`, a controlled textarea, so every
 * keystroke re-rendered the whole session screen (header, transcript host,
 * menus, dialogs) just to hand the browser back the character it had already
 * drawn. Memoising the expensive children made each key cheaper but not free,
 * and on a busy machine the leftover render was still felt as jitter.
 *
 * Here the browser owns the text, as a plain textarea does. Typing costs a ref
 * write and a localStorage write, and re-renders only when the draft changes
 * `shape` (empty, whitespace, text), which is the only thing the screen shows
 * differently. Programmatic changes (history recall, a chosen skill,
 * dictation, clearing after send) go through `set`, which writes the textarea
 * directly and bumps `version` so caret placement can run after the commit.
 *
 * The textarea must be rendered with `defaultValue={text.current}` and call
 * `typed` from its onChange.
 */
export function useComposerDraft(
  sessionId: string,
  box: { current: HTMLTextAreaElement | null },
  /** Keep the text across a reload (a session's draft). The pet's box does not: it is a quick question, not a draft to come back to. */
  options: { persist?: boolean } = {},
) {
  const persist = options.persist !== false;
  const text = useRef(persist ? readDraft(sessionId) : '');
  const [shape, setShape] = useState<DraftShape>(() => draftShape(text.current));
  const shapeRef = useRef(shape);
  const [version, setVersion] = useState(0);

  const typed = useCallback(
    (value: string) => {
      text.current = value;
      if (persist) writeDraft(sessionId, value);
      const next = draftShape(value);
      // Guarded by a ref rather than relying on React's same-state bailout,
      // which can still render the component once.
      if (next !== shapeRef.current) {
        shapeRef.current = next;
        setShape(next);
      }
    },
    [sessionId, persist],
  );

  const set = useCallback(
    (value: string) => {
      typed(value);
      const node = box.current;
      if (node && node.value !== value) node.value = value;
      setVersion((v) => v + 1);
    },
    [typed, box],
  );

  const clear = useCallback(() => set(''), [set]);

  // Switching sessions swaps the draft. The screen is keyed by session, so this
  // is a safety net rather than the usual path.
  const firstSession = useRef(sessionId);
  useEffect(() => {
    if (firstSession.current === sessionId) return;
    firstSession.current = sessionId;
    set(persist ? readDraft(sessionId) : '');
  }, [sessionId, set, persist]);

  return { text, shape, version, typed, set, clear };
}
