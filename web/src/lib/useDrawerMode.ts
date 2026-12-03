import { useEffect, useState } from 'react';

/**
 * Below this width the Inbox shows two panels (the left bar and the list), and the message opens in a drawer from the right,
 * over the list. At and above it, all three sit side by side. The left bar is about 310px wide, so under 1500 the message
 * would be left with less than it needs to read.
 */
export const DRAWER_BELOW = 1500;
const QUERY = `(max-width: ${DRAWER_BELOW - 1}px)`;

function matches(): boolean {
  // jsdom and server rendering have no matchMedia: the wide layout, like the compact check beside it.
  if (typeof window === 'undefined' || !window.matchMedia) return false;
  return window.matchMedia(QUERY).matches;
}

/** The same question once, outside React (for a state initialiser). */
export function drawerNow(): boolean {
  return matches();
}

/** Whether the window is narrower than the three-panel layout needs; follows the window being resized. */
export function useDrawerMode(): boolean {
  const [narrow, setNarrow] = useState(matches);
  useEffect(() => {
    if (typeof window === 'undefined' || !window.matchMedia) return;
    const q = window.matchMedia(QUERY);
    const on = (e: MediaQueryListEvent) => setNarrow(e.matches);
    setNarrow(q.matches);
    q.addEventListener('change', on);
    return () => q.removeEventListener('change', on);
  }, []);
  return narrow;
}
