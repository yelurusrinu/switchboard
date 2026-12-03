import { useCallback, useEffect, useState } from 'react';
import { isPageKind, pageTabKey, parseTabKey } from './tabs';

/**
 * The selected session, held in the URL rather than in component state.
 *
 * Reloading the page used to drop you back on "Select a session", and there was no
 * way to link to, or reopen, a particular agent. The session id now lives in the
 * path as `/s/<id>`, so a refresh restores what you were looking at, the browser's
 * back button walks your history of sessions, and a URL can be shared.
 *
 * The History API is used directly instead of adding a router: this is one route,
 * and a router would bring a dependency plus a provider for no other benefit.
 *
 * The id is encoded because session ids come from jcode, and while today they are
 * safe characters, treating them as opaque is what keeps this correct if that
 * changes.
 */
const PREFIX = '/s/';

/**
 * Read the tab key out of a path, or null when the path names no session.
 *
 * `/s/<id>` is a session; `/s/<id>/<page>` one of its pages at full width
 * (ROADMAP T3), keyed `<id>::<page>` as the tab model expects. An unknown
 * second segment is ignored, so an old or mistyped link still opens the
 * session.
 */
export function sessionIdFromPath(pathname: string): string | null {
  if (!pathname.startsWith(PREFIX)) return null;
  const [raw, page] = pathname.slice(PREFIX.length).split('/');
  if (!raw) return null;
  try {
    const id = decodeURIComponent(raw);
    return page && isPageKind(page) ? pageTabKey(id, page) : id;
  } catch {
    // A malformed escape should not blank the app; treat it as no selection.
    return null;
  }
}

/** The path that names a session (or one of its pages), or the root. */
export function pathForSession(key: string | null): string {
  if (!key) return '/';
  const { sessionId, page } = parseTabKey(key);
  return `${PREFIX}${encodeURIComponent(sessionId)}${page ? `/${page}` : ''}`;
}

/**
 * Where this tab sits in its own history of sessions.
 *
 * The History API does not say whether back or forward is possible, so each
 * entry this app pushes carries its position. `index` is the current entry's,
 * `top` the furthest pushed since the last branch: back is possible above 0,
 * forward below `top`. Kept in sessionStorage so a reload keeps the buttons
 * honest instead of greying them out on a history the tab still has.
 */
const NAV_KEY = 'jcode-manager.nav';
type NavPosition = { index: number; top: number };

function readNav(): NavPosition {
  const index = typeof window.history.state?.navIndex === 'number' ? window.history.state.navIndex : 0;
  try {
    const stored = JSON.parse(window.sessionStorage.getItem(NAV_KEY) ?? 'null') as NavPosition | null;
    if (stored && stored.index === index) return stored;
    return { index, top: Math.max(index, stored?.top ?? 0) };
  } catch {
    return { index, top: index };
  }
}

let nav: NavPosition = { index: 0, top: 0 };
const listeners = new Set<() => void>();
function setNav(next: NavPosition) {
  nav = next;
  try {
    window.sessionStorage.setItem(NAV_KEY, JSON.stringify(next));
  } catch {
    /* storage refused: the buttons still work, they just forget on reload */
  }
  listeners.forEach((listener) => listener());
}

/**
 * Back and forward through the sessions this tab has visited, in order.
 *
 * Used by the prev/next buttons beside the traffic lights. The browser's own
 * history does the work, so these agree with the back gesture, ⌘[ and ⌘],
 * and a browser's toolbar.
 */
export function useSessionHistory() {
  const [position, setPosition] = useState<NavPosition>(() => nav);
  useEffect(() => {
    const update = () => setPosition(nav);
    listeners.add(update);
    update();
    return () => {
      listeners.delete(update);
    };
  }, []);
  return {
    canBack: position.index > 0,
    canForward: position.index < position.top,
    back: () => window.history.back(),
    forward: () => window.history.forward(),
  };
}

export function useSessionRoute(): [string | null, (id: string | null) => void] {
  const [sessionId, setSessionId] = useState<string | null>(() =>
    sessionIdFromPath(window.location.pathname),
  );

  // Back and forward must move between sessions, which means listening for the
  // browser's own navigation rather than only pushing to it.
  useEffect(() => {
    // Stamp the entry the app was opened on, so position 0 is known.
    const start = readNav();
    if (typeof window.history.state?.navIndex !== 'number') {
      window.history.replaceState({ ...(window.history.state ?? {}), navIndex: start.index }, '');
    }
    setNav(start);
    const onPop = (event: PopStateEvent) => {
      // Back into another area (/library, /admin) is not "no session": Sessions
      // keeps what it had open underneath, for when you come back to it.
      const path = window.location.pathname;
      if (path === '/' || path.startsWith(PREFIX)) setSessionId(sessionIdFromPath(path));
      const index = typeof event.state?.navIndex === 'number' ? event.state.navIndex : 0;
      setNav({ index, top: Math.max(nav.top, index) });
    };
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  const select = useCallback((next: string | null) => {
    const path = pathForSession(next);
    // Only push when the path really changes, so repeated clicks on the same row
    // do not fill the history with duplicates. Done outside the state updater,
    // which React may call twice and must not have side effects.
    if (window.location.pathname !== path) {
      // A new entry discards anything ahead of it, as the browser does.
      const index = nav.index + 1;
      window.history.pushState({ sessionId: next, navIndex: index }, '', path);
      setNav({ index, top: index });
    }
    setSessionId(next);
  }, []);

  return [sessionId, select];
}
