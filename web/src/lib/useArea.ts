import { useCallback, useEffect, useState } from 'react';

/**
 * Which area of the app is showing: Sessions (called Agents), Inbox, Tasks, Toolkit (id "library"), Preferences.
 *
 * An area owns both the left bar and the main panel, and the dock at the bottom
 * of the left bar switches between them (ROADMAP N1). Sessions stays mounted
 * while another area is showing, hidden rather than unmounted, so coming back
 * finds the same session, scroll position and draft.
 *
 * The area lives in the URL like the session does: `/s/<id>` and `/` are
 * Sessions, `/library/<section>`, `/preferences/<section>` are the others
 * (`/admin/...` and `/people/...` still open: they are sections of Preferences now). A deep link lands in the right place and reload keeps it. The
 * last area is also remembered, so relaunching the app returns to it.
 */
export type Area = 'sessions' | 'voice' | 'inbox' | 'tasks' | 'library' | 'preferences';

export const AREA_PATHS: Record<Exclude<Area, 'sessions'>, string> = {
  voice: '/voice',
  inbox: '/inbox',
  tasks: '/tasks',
  library: '/library',
  preferences: '/preferences',
};

/**
 * Groups and Writing moved from Preferences to the Toolkit (the area whose id is still "library"): they are tuned as you work, not
 * set once. An old link, a bookmark or the pet's saved place to /preferences/groups opens them where they are now.
 */
const MOVED_TO_TOOLKIT = new Set(['groups', 'writing']);

/** Admin used to be its own area. Its sections are in Preferences now, so an old link goes to the one it named. */
const LEGACY_ADMIN_SECTION: Record<string, string> = { users: 'users', teams: 'teams', runtimes: 'runtimes', server: 'server' };
function legacyAdminRoute(rest: string): AreaRoute {
  const name = rest ? decodeURIComponent(rest) : 'users';
  return { area: 'preferences', section: LEGACY_ADMIN_SECTION[name] ?? 'server' };
}

const LAST_AREA_KEY = 'jcode-manager.area';

export interface AreaRoute {
  area: Area;
  /** The section within the area, e.g. "skills" in /library/skills. */
  section: string | null;
}

/** Read the area and section out of a path. Anything unrecognised is Sessions. */
export function areaFromPath(pathname: string): AreaRoute {
  if (pathname === '/talk' || pathname.startsWith('/talk/')) return { area: 'voice', section: null };
  // Old links: People and Admin are sections of Preferences now (/people/teams and /admin/teams both open Preferences, Teams).
  if (pathname === '/people' || pathname.startsWith('/people/')) return legacyAdminRoute(pathname.slice('/people/'.length).split('/')[0]);
  if (pathname === '/admin' || pathname.startsWith('/admin/')) return legacyAdminRoute(pathname.slice('/admin/'.length).split('/')[0]);
  for (const [area, prefix] of Object.entries(AREA_PATHS) as [Exclude<Area, 'sessions'>, string][]) {
    if (pathname === prefix || pathname.startsWith(prefix + '/')) {
      const rest = pathname.slice(prefix.length + 1).split('/')[0];
      const section = rest ? decodeURIComponent(rest) : null;
      if (area === 'preferences' && section && MOVED_TO_TOOLKIT.has(section)) return { area: 'library', section };
      return { area, section };
    }
  }
  return { area: 'sessions', section: null };
}

/** Whether a path belongs to an area other than Sessions. */
export function isNonSessionPath(pathname: string): boolean {
  return areaFromPath(pathname).area !== 'sessions';
}

export function pathForArea(area: Exclude<Area, 'sessions'>, section?: string | null): string {
  return section ? `${AREA_PATHS[area]}/${encodeURIComponent(section)}` : AREA_PATHS[area];
}

function readLastArea(): Area | null {
  try {
    const stored = window.localStorage.getItem(LAST_AREA_KEY);
    // "people" and "admin" were their own areas; they are sections of Preferences now.
    if (stored === 'people' || stored === 'admin') return 'preferences';
    return stored && ['sessions', 'voice', 'inbox', 'tasks', 'library', 'preferences'].includes(stored) ? (stored as Area) : null;
  } catch {
    return null;
  }
}

/**
 * The current area, and a way to go to one.
 *
 * `sessionPath` is where Sessions was last showing (a session or Home), so
 * switching back restores it rather than dropping you on Home: the whole
 * point of areas keeping their state.
 *
 * `allowed` filters areas the caller may not see (People for anyone but the
 * super administrator). A URL for a disallowed area falls back to Sessions,
 * so a link shared by an admin does not open a blank page for someone else.
 */
export function useArea(allowed: (area: Area) => boolean) {
  const [route, setRoute] = useState<AreaRoute>(() => {
    const fromUrl = areaFromPath(window.location.pathname);
    // A bare launch (the root) returns to the last area; anything more
    // specific in the URL wins, because it was asked for.
    if (window.location.pathname === '/' && fromUrl.area === 'sessions') {
      const last = readLastArea();
      if (last && last !== 'sessions') return { area: last, section: null };
      // Nothing remembered yet (the first time the app opens): the Inbox, which is what a new person comes for. Where the
      // Inbox does not exist (a server with none) the area is not allowed, and this falls back to Sessions below.
      if (!last) return { area: 'inbox', section: null };
    }
    return fromUrl;
  });
  const [sessionPath, setSessionPath] = useState<string>(() =>
    isNonSessionPath(window.location.pathname) ? '/' : window.location.pathname,
  );

  useEffect(() => {
    const onPop = () => {
      const next = areaFromPath(window.location.pathname);
      setRoute(next);
      if (next.area === 'sessions') setSessionPath(window.location.pathname);
    };
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  // Keep the URL in step when the initial area came from storage.
  useEffect(() => {
    if (route.area !== 'sessions' && !isNonSessionPath(window.location.pathname)) {
      window.history.replaceState(window.history.state, '', pathForArea(route.area, route.section));
    }
    // Only on mount.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    try {
      window.localStorage.setItem(LAST_AREA_KEY, route.area);
    } catch {
      /* storage refused */
    }
  }, [route.area]);

  const effective: AreaRoute = allowed(route.area) ? route : { area: 'sessions', section: null };

  const go = useCallback(
    (area: Area, section: string | null = null) => {
      const current = window.location.pathname;
      if (!isNonSessionPath(current)) setSessionPath(current);
      // Returning to Sessions restores where it was, unless the URL is already
      // a session path (a session was just opened from another area, and the
      // session route has pushed it): then that is where Sessions should be.
      const path =
        area === 'sessions'
          ? isNonSessionPath(current)
            ? sessionPath
            : current
          : pathForArea(area, section);
      if (path !== current) {
        window.history.pushState({ ...(window.history.state ?? {}), area }, '', path);
      }
      setRoute({ area, section });
    },
    [sessionPath],
  );

  return { area: effective.area, section: effective.section, go };
}
