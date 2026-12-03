import { useEffect, useState } from 'react';

/**
 * Whether the window is too narrow to show two panes at once.
 *
 * The Manager is a two-column tool: a 320px session list beside a transcript.
 * That is the right shape on a desktop and impossible on a phone, where 320px
 * of a 360px screen leaves forty pixels for the thing you came to read.
 *
 * This is a hook rather than a Tailwind `md:` class because the phone layout is
 * not a restyling of the desktop one, it is a different structure: the two panes
 * become one pane with history, and which of them is showing depends on whether
 * a session is open. CSS can hide a pane, but it cannot make "back" mean
 * something.
 *
 * 768px is Tailwind's `md`, so the JavaScript and the classes agree about where
 * the layout changes. Two different breakpoints would produce a band of widths
 * where the structure says one thing and the styling says another.
 */
const COMPACT = '(max-width: 767px)';

/** A tablet: wide enough for the two panes, not wide enough for three. */
export const TABLET = '(min-width: 768px) and (max-width: 1099px)';
export function matchesTablet(): boolean {
  return matches(TABLET);
}

/**
 * The same question, asked once outside React.
 *
 * Some decisions are made before a component can subscribe to anything: the
 * details panel picks its initial open state during `useState`'s initialiser,
 * and a hook cannot be called from there. Exported so both paths read one
 * breakpoint rather than two that could drift apart.
 */
export function matchesCompact(): boolean {
  return matches(COMPACT);
}

export function useIsCompact(): boolean {
  const [compact, setCompact] = useState(() => matches(COMPACT));

  useEffect(() => {
    // jsdom has no matchMedia unless a test provides one, and a desktop browser
    // still has to follow a window being resized across the breakpoint.
    if (typeof window === 'undefined' || !window.matchMedia) return;
    const query = window.matchMedia(COMPACT);
    const onChange = (event: MediaQueryListEvent) => setCompact(event.matches);

    // Re-read on subscribe: the width can have changed between the first render
    // and this effect, and a listener only reports changes after it is attached.
    setCompact(query.matches);
    query.addEventListener('change', onChange);
    return () => query.removeEventListener('change', onChange);
  }, []);

  return compact;
}

/**
 * Read a media query without assuming the platform has one.
 *
 * Server rendering and jsdom both lack matchMedia. Defaulting to false means an
 * environment that cannot answer gets the desktop layout, which is the same
 * thing every existing test already asserts against.
 */
function matches(query: string): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) return false;
  return window.matchMedia(query).matches;
}
