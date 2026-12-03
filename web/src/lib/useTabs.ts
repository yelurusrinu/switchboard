import { useCallback, useEffect, useRef, useState } from 'react';
import {
  HOME,
  TABS_STORAGE_KEY,
  byNumber,
  closeOthers,
  closeTab,
  cycle,
  engage,
  forget,
  movePinned,
  openSession,
  pin,
  reopenClosed,
  restore,
  serialise,
  togglePin,
  type TabsState,
} from './tabs';
import { sessionIdFromPath } from './useSessionRoute';

/**
 * Tabs wired to the URL.
 *
 * The URL stays the source of truth for what is showing (`/s/<id>` or Home),
 * as it was before tabs: deep links, reload, the prev/next buttons, ⌘[ ⌘] and
 * every caller that opens a session keep working untouched. This hook follows
 * the selected session into the tab model (preview or focus), and tab
 * gestures navigate by calling `select`, so the two cannot disagree.
 *
 * Prev/next walk the browser history, which records every session shown in
 * this window. Question 6 proposed per-tab history (Safari's model); the tab
 * model supports it (`back`/`forward` in tabs.ts), but switching tabs is also
 * a URL change here, so a per-tab walk would fight the browser's own back
 * gesture. Global history is kept until that is designed properly.
 */
export function useTabs(selectedId: string | null, select: (id: string | null) => void) {
  const [tabs, setTabs] = useState<TabsState>(() => {
    let raw: string | null = null;
    try {
      raw = window.localStorage.getItem(TABS_STORAGE_KEY);
    } catch {
      /* storage refused */
    }
    return restore(raw, sessionIdFromPath(window.location.pathname));
  });

  // Follow the URL: whatever is selected is the active tab.
  useEffect(() => {
    setTabs((current) => {
      if (!selectedId) return current.active === HOME ? current : { ...current, active: HOME };
      if (current.active === selectedId) return current;
      return openSession(current, selectedId);
    });
  }, [selectedId]);

  // Persist pinned tabs and the active one.
  useEffect(() => {
    try {
      window.localStorage.setItem(TABS_STORAGE_KEY, serialise(tabs));
    } catch {
      /* storage refused: tabs just do not survive a relaunch */
    }
  }, [tabs]);

  // Navigate to whatever a transition made active.
  const tabsRef = useRef(tabs);
  tabsRef.current = tabs;
  const apply = useCallback(
    (next: TabsState) => {
      setTabs(next);
      const target = next.active === HOME ? null : next.active;
      if (target !== selectedId) select(target);
    },
    [select, selectedId],
  );

  return {
    tabs,
    activate: (key: string) => apply({ ...tabsRef.current, active: key }),
    close: (id: string) => apply(closeTab(tabsRef.current, id)),
    closeOthers: (id: string) => apply(closeOthers(tabsRef.current, id)),
    togglePin: (id: string) => apply(togglePin(tabsRef.current, id)),
    pin: (id: string) => apply(pin(tabsRef.current, id)),
    /**
     * Open a session straight into a pinned tab and show it. A previewed tab
     * is pinned first, so the new one sits beside it instead of replacing it
     * (a fork next to its original).
     */
    openPinned: (id: string) => {
      let next = tabsRef.current;
      if (next.preview && next.preview !== id) next = pin(next, next.preview);
      apply({ ...pin(openSession(next, id), id), active: id });
    },
    move: (id: string, to: number) => {
      // A preview dragged into the pinned block is pinned there.
      const pinned = tabsRef.current.pinned.includes(id) ? tabsRef.current : pin(tabsRef.current, id);
      apply(movePinned(pinned, id, to));
    },
    /** Engagement (a sent message, terminal input) keeps the preview open. */
    engage: (id: string) => {
      const next = engage(tabsRef.current, id);
      if (next !== tabsRef.current) setTabs(next);
    },
    /** An archived session leaves every tab, and is not offered for reopen. */
    forget: (id: string) => apply(forget(tabsRef.current, id)),
    reopen: () => apply(reopenClosed(tabsRef.current)),
    byNumber: (n: number) => apply(byNumber(tabsRef.current, n)),
    cycle: (step: 1 | -1) => apply(cycle(tabsRef.current, step)),
  };
}

export type TabsApi = ReturnType<typeof useTabs>;
