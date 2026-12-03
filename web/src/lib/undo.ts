import { useSyncExternalStore } from 'react';

/**
 * Undo / redo for actions on things (an Inbox message marked done, snoozed,
 * a sender muted), not text: typing has the browser's own undo.
 *
 * Each action is pushed with how to reverse it and how to do it again; a new
 * action clears what could be redone, as in any editor. Kept for the app's
 * session, at most 50 deep. ⌘Z / ⇧⌘Z (Ctrl+Z / Ctrl+Shift+Z) run it when you
 * are not typing; the Mac app's Edit menu calls window.__wmUndo the same way.
 */
export type UndoEntry = {
  /** What was done, as the person would say it: "Marked done", "Muted priya@acme.com". */
  label: string;
  undo: () => Promise<unknown> | void;
  redo: () => Promise<unknown> | void;
};

type State = { past: UndoEntry[]; future: UndoEntry[]; busy: boolean; error: string | null };
let state: State = { past: [], future: [], busy: false, error: null };
const listeners = new Set<() => void>();
const set = (next: Partial<State>) => {
  state = { ...state, ...next };
  listeners.forEach((l) => l());
};

export function pushUndo(entry: UndoEntry) {
  set({ past: [...state.past, entry].slice(-50), future: [], error: null });
}

async function run(kind: 'undo' | 'redo'): Promise<UndoEntry | null> {
  if (state.busy) return null;
  const from = kind === 'undo' ? state.past : state.future;
  const entry = from[from.length - 1];
  if (!entry) return null;
  set({ busy: true, error: null });
  try {
    await (kind === 'undo' ? entry.undo() : entry.redo());
    set(
      kind === 'undo'
        ? { past: state.past.slice(0, -1), future: [...state.future, entry], busy: false }
        : { future: state.future.slice(0, -1), past: [...state.past, entry], busy: false },
    );
    return entry;
  } catch (e) {
    // Left where it was, so it can be tried again.
    set({ busy: false, error: `Could not ${kind} ${entry.label.toLowerCase()}: ${(e as Error).message}` });
    return null;
  }
}
export const undo = () => run('undo');
export const redo = () => run('redo');

export function resetUndo() {
  set({ past: [], future: [], busy: false, error: null });
}

export function useUndo() {
  const s = useSyncExternalStore(
    (l) => (listeners.add(l), () => listeners.delete(l)),
    () => state,
  );
  return {
    canUndo: s.past.length > 0 && !s.busy,
    canRedo: s.future.length > 0 && !s.busy,
    undoLabel: s.past[s.past.length - 1]?.label,
    redoLabel: s.future[s.future.length - 1]?.label,
    busy: s.busy,
    error: s.error,
  };
}

export function isTyping(el: Element | null): boolean {
  const t = el as HTMLElement | null;
  return !!t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable);
}

/**
 * The shortcut, once for the app. While typing, the keys stay the text's.
 * Returns whether it handled one (for the Mac menu, which falls back to the
 * web view's own text undo otherwise).
 */
export function installUndoKeys(onDone?: (kind: 'undo' | 'redo', e: UndoEntry) => void): () => void {
  const handle = (kind: 'undo' | 'redo') => {
    if (isTyping(document.activeElement)) return false;
    const can = kind === 'undo' ? state.past.length : state.future.length;
    if (!can) return false;
    void run(kind).then((e) => e && onDone?.(kind, e));
    return true;
  };
  const onKey = (e: KeyboardEvent) => {
    if (!(e.metaKey || e.ctrlKey) || e.altKey) return;
    const k = e.key.toLowerCase();
    const kind = k === 'z' ? (e.shiftKey ? 'redo' : 'undo') : k === 'y' && e.ctrlKey && !e.metaKey ? 'redo' : null;
    if (kind && handle(kind)) e.preventDefault();
  };
  window.addEventListener('keydown', onKey);
  const w = window as Window & { __wmUndo?: (kind: 'undo' | 'redo') => boolean };
  w.__wmUndo = handle;
  return () => {
    window.removeEventListener('keydown', onKey);
    if (w.__wmUndo === handle) delete w.__wmUndo;
  };
}
