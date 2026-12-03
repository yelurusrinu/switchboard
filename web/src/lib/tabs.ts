/**
 * Tabs in the Sessions area (ROADMAP T1, decisions D1-D3).
 *
 * Pure state and transitions, so the rules can be tested without a DOM:
 *
 * - **Home** is a fixed first tab, not closable, not in `pinned`.
 * - One **preview** slot. Opening something that is not pinned puts it there,
 *   replacing whatever was previewed. That is the pre-tab behaviour, so casual
 *   browsing does not change.
 * - **Pinned** tabs stay until closed. Opening a pinned session focuses its tab.
 * - **Engaging** (sending, typing into a terminal) pins the preview tab.
 * - Each tab keeps its **own history** of sessions it has shown (Safari's
 *   model, question 6): prev/next walk the active tab's history, and switching
 *   tabs is not a step.
 * - Closing remembers the tab, so ⌘⇧T can bring it back.
 *
 * Persistence: pinned tabs, their order and the active tab. The preview is not
 * restored, as agreed, except that a URL naming a session opens it.
 */

export const HOME = 'home';

export interface TabHistory {
  /** Sessions this tab has shown, oldest first. */
  stack: string[];
  /** Index into `stack` of what it shows now. */
  index: number;
}

export interface TabsState {
  /** Pinned session ids, in strip order. */
  pinned: string[];
  /** The preview slot's session, if any. Never also in `pinned`. */
  preview: string | null;
  /** HOME, or a session id that is pinned or previewed. */
  active: string;
  /**
   * Per-tab history, keyed by a stable tab key: `pin:<n>` would shift as tabs
   * close, so keys are the tab's *current* session id plus the preview key.
   * Kept simple: keyed by session id for pinned tabs and `preview` for the slot.
   */
  history: Record<string, TabHistory>;
  /** Recently closed session ids, most recent last. */
  closed: string[];
}

export const PREVIEW_KEY = '__preview__';

/*
 * Page tabs (ROADMAP T3): one of a session's long side-panel sections at full
 * width. A tab key is the session id, or `<sessionId>::<page>` for a page, so
 * every rule above (preview, pin, close, reopen, order) applies unchanged. A
 * page tab is tied to its session (question 9): it never follows the active
 * one, which is what pinning exists to prevent.
 */
export const PAGE_KINDS = ['instructions', 'changes', 'files', 'docs', 'memory'] as const;
export type PageKind = (typeof PAGE_KINDS)[number];
const PAGE_SEP = '::';

export function pageTabKey(sessionId: string, page: PageKind): string {
  return `${sessionId}${PAGE_SEP}${page}`;
}

export function isPageKind(value: string): value is PageKind {
  return (PAGE_KINDS as readonly string[]).includes(value);
}

/*
 * Loop tabs: a loop is opened in the same strip as sessions, so every rule above (preview, pin, close, reopen, order,
 * ⌘-numbers) applies to it unchanged. Its key is `loop:<id>`, which has no page separator, so parseTabKey hands it
 * back whole as the "session" and nothing in the tab model needs to know the difference.
 */
const LOOP_PREFIX = 'loop:';
export const loopTabKey = (loopId: string) => `${LOOP_PREFIX}${loopId}`;
export const isLoopKey = (key: string | null | undefined): key is string => !!key && key.startsWith(LOOP_PREFIX);
export const loopIdOfKey = (key: string) => key.slice(LOOP_PREFIX.length);

/** Split a tab key into its session and, for a page tab, the page. */
export function parseTabKey(key: string): { sessionId: string; page: PageKind | null } {
  const at = key.lastIndexOf(PAGE_SEP);
  if (at > 0) {
    const page = key.slice(at + PAGE_SEP.length);
    if (isPageKind(page)) return { sessionId: key.slice(0, at), page };
  }
  return { sessionId: key, page: null };
}

export function initialTabs(): TabsState {
  return { pinned: [], preview: null, active: HOME, history: {}, closed: [] };
}

/** Every tab after Home, in strip order: pinned first, then the preview. */
export function tabOrder(state: TabsState): string[] {
  return state.preview ? [...state.pinned, state.preview] : [...state.pinned];
}

export function isPinned(state: TabsState, id: string): boolean {
  return state.pinned.includes(id);
}

function historyKey(state: TabsState, id: string): string {
  return state.preview === id && !state.pinned.includes(id) ? PREVIEW_KEY : id;
}

/**
 * Open a session: focus its pinned tab, or show it in the preview slot.
 *
 * `fromTab` true means navigation inside the active tab (following a link, a
 * prev/next step is handled by `back`/`forward`), so the active preview tab's
 * history grows. Opening from outside (sidebar, palette, notification) also
 * grows the preview's history, which is what makes prev/next in the preview
 * behave like today's global back/forward.
 */
export function openSession(state: TabsState, id: string): TabsState {
  if (state.pinned.includes(id)) {
    return { ...state, active: id };
  }
  if (state.preview === id) {
    return { ...state, active: id };
  }
  const prev = state.history[PREVIEW_KEY] ?? { stack: [], index: -1 };
  // A new step discards anything ahead of it, as a browser does.
  const stack = [...prev.stack.slice(0, prev.index + 1), id];
  return {
    ...state,
    preview: id,
    active: id,
    history: { ...state.history, [PREVIEW_KEY]: { stack, index: stack.length - 1 } },
  };
}

export function goHome(state: TabsState): TabsState {
  return { ...state, active: HOME };
}

/** Focus an existing tab. Anything unknown is ignored. */
export function activate(state: TabsState, key: string): TabsState {
  if (key === HOME || tabOrder(state).includes(key)) return { ...state, active: key };
  return state;
}

/**
 * Pin a session's tab. Pinning the preview moves it into `pinned` (at the end)
 * and empties the slot; its history goes with it.
 */
export function pin(state: TabsState, id: string): TabsState {
  if (state.pinned.includes(id)) return state;
  const history = { ...state.history };
  if (state.preview === id) {
    history[id] = history[PREVIEW_KEY] ?? { stack: [id], index: 0 };
    delete history[PREVIEW_KEY];
  } else {
    history[id] = { stack: [id], index: 0 };
  }
  return {
    ...state,
    pinned: [...state.pinned, id],
    preview: state.preview === id ? null : state.preview,
    history,
  };
}

/** Unpin: the tab becomes the preview, replacing any other preview. */
export function unpin(state: TabsState, id: string): TabsState {
  if (!state.pinned.includes(id)) return state;
  const history = { ...state.history };
  history[PREVIEW_KEY] = history[id] ?? { stack: [id], index: 0 };
  delete history[id];
  return {
    ...state,
    pinned: state.pinned.filter((p) => p !== id),
    preview: id,
    history,
  };
}

export function togglePin(state: TabsState, id: string): TabsState {
  return state.pinned.includes(id) ? unpin(state, id) : pin(state, id);
}

/**
 * Engagement (a message sent, a keystroke into a terminal): the preview tab
 * becomes pinned so clicking the next session does not take it away (D3).
 */
export function engage(state: TabsState, id: string): TabsState {
  return state.preview === id ? pin(state, id) : state;
}

/**
 * Close a tab. Closing the active one activates its right neighbour, or its
 * left one, or Home. Remembered for reopen.
 */
export function closeTab(state: TabsState, id: string): TabsState {
  const order = tabOrder(state);
  const at = order.indexOf(id);
  if (at < 0) return state;
  const rest = order.filter((t) => t !== id);
  let active = state.active;
  if (state.active === id) {
    active = rest[at] ?? rest[at - 1] ?? HOME;
  }
  const history = { ...state.history };
  delete history[historyKey(state, id)];
  return {
    ...state,
    pinned: state.pinned.filter((p) => p !== id),
    preview: state.preview === id ? null : state.preview,
    active,
    history,
    closed: [...state.closed.filter((c) => c !== id), id].slice(-20),
  };
}

/** Close every tab but one, which becomes active. */
export function closeOthers(state: TabsState, keep: string): TabsState {
  let next = state;
  for (const id of tabOrder(state)) if (id !== keep) next = closeTab(next, id);
  return { ...next, active: tabOrder(next).includes(keep) ? keep : next.active };
}

/** Bring back the most recently closed tab, pinned (it was worth reopening). */
export function reopenClosed(state: TabsState): TabsState {
  const closed = [...state.closed];
  const id = closed.pop();
  if (!id) return state;
  const opened = pin(openSession({ ...state, closed }, id), id);
  return { ...opened, active: id };
}

/** Drag reorder among pinned tabs. The preview always sits last. */
export function movePinned(state: TabsState, id: string, toIndex: number): TabsState {
  const from = state.pinned.indexOf(id);
  if (from < 0) return state;
  const next = state.pinned.filter((p) => p !== id);
  const clamped = Math.max(0, Math.min(toIndex, next.length));
  next.splice(clamped, 0, id);
  return { ...state, pinned: next };
}

/**
 * A session that no longer exists (archived) drops out of every tab, its page
 * tabs included (a page tab follows its session).
 */
export function forget(state: TabsState, id: string): TabsState {
  const doomed = tabOrder(state).filter((key) => parseTabKey(key).sessionId === id);
  let next = state;
  for (const key of doomed) next = closeTab(next, key);
  // Not reopenable: it is gone, and reopening would show an error page.
  const gone = (key: string) => parseTabKey(key).sessionId === id;
  return doomed.length ? { ...next, closed: next.closed.filter((c) => !gone(c)) } : state;
}

/** ⌃Tab / ⌃⇧Tab: cycle Home and the tabs. */
export function cycle(state: TabsState, step: 1 | -1): TabsState {
  const all = [HOME, ...tabOrder(state)];
  const at = Math.max(0, all.indexOf(state.active));
  const next = all[(at + step + all.length) % all.length];
  return { ...state, active: next };
}

/** ⌘1-9: 1 is Home, 2 the first tab, and 9 always the last (browser rule). */
export function byNumber(state: TabsState, n: number): TabsState {
  const all = [HOME, ...tabOrder(state)];
  if (n === 9) return { ...state, active: all[all.length - 1] };
  const target = all[n - 1];
  return target ? { ...state, active: target } : state;
}

/* ─────────── per-tab history (prev / next) ─────────── */

function activeHistory(state: TabsState): { key: string; h: TabHistory } | null {
  if (state.active === HOME) return null;
  const key = historyKey(state, state.active);
  const h = state.history[key];
  return h ? { key, h } : null;
}

export function canBack(state: TabsState): boolean {
  const a = activeHistory(state);
  return !!a && a.h.index > 0;
}

export function canForward(state: TabsState): boolean {
  const a = activeHistory(state);
  return !!a && a.h.index < a.h.stack.length - 1;
}

/**
 * Step the active tab's history. For a pinned tab the tab itself changes
 * session (it is re-keyed), which is what a browser tab does.
 */
function step(state: TabsState, delta: 1 | -1): TabsState {
  const a = activeHistory(state);
  if (!a) return state;
  const index = a.h.index + delta;
  if (index < 0 || index >= a.h.stack.length) return state;
  const target = a.h.stack[index];
  const h = { ...a.h, index };
  const history = { ...state.history };
  if (a.key === PREVIEW_KEY) {
    history[PREVIEW_KEY] = h;
    // A pinned tab already showing the target just takes focus.
    if (state.pinned.includes(target)) return { ...state, history, active: target };
    return { ...state, history, preview: target, active: target };
  }
  // Pinned tab: swap its id in place, keep order.
  if (state.pinned.includes(target) && target !== state.active) {
    return { ...state, active: target };
  }
  delete history[a.key];
  history[target] = h;
  return {
    ...state,
    pinned: state.pinned.map((p) => (p === state.active ? target : p)),
    preview: state.preview === target ? null : state.preview,
    active: target,
    history,
  };
}

export const back = (state: TabsState) => step(state, -1);
export const forward = (state: TabsState) => step(state, 1);

/* ─────────── persistence ─────────── */

export const TABS_STORAGE_KEY = 'jcode-manager.tabs.v1';

export function serialise(state: TabsState): string {
  return JSON.stringify({
    pinned: state.pinned,
    active: state.pinned.includes(state.active) ? state.active : HOME,
  });
}

/** Restore pinned tabs, and open `fromUrl` (a deep link) on top. */
export function restore(raw: string | null, fromUrl: string | null): TabsState {
  let state = initialTabs();
  try {
    const parsed = raw ? (JSON.parse(raw) as { pinned?: unknown; active?: unknown }) : null;
    const pinned = Array.isArray(parsed?.pinned)
      ? [...new Set(parsed.pinned.filter((p): p is string => typeof p === 'string' && p !== ''))]
      : [];
    for (const id of pinned) state = pin(state, id);
    if (typeof parsed?.active === 'string' && pinned.includes(parsed.active)) {
      state = { ...state, active: parsed.active };
    }
  } catch {
    /* unreadable: start clean */
  }
  if (fromUrl) state = openSession(state, fromUrl);
  else if (!raw) state = { ...state, active: HOME };
  return state;
}
