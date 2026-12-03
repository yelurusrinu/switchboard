import { useEffect, useRef, useState } from 'react';
import { UIcon } from '@equal-work/ui';
import { clearPaint, findRanges, paint, regionOf } from '../lib/findInPage';

/**
 * ⌘F / Ctrl+F finds in the part of the window you are in: the last region
 * you clicked or focused (marked data-find-area).
 *
 *   list    the Inbox's own search box takes it (it already filters the list)
 *   rail    the left bar narrows to entries that match
 *   reader  and any other region: a find bar over it, every match
 *           highlighted, Enter / ⇧Enter (or ⌘G / ⇧⌘G) to step, Esc to close
 *
 * A region can name its own search box with data-find-input (an element id),
 * which is how the list hands Find to its search.
 */
export function FindBar() {
  const [region, setRegion] = useState<HTMLElement | null>(null);
  const [query, setQuery] = useState('');
  const [count, setCount] = useState(0);
  const [index, setIndex] = useState(0);
  const lastRegion = useRef<HTMLElement | null>(null);
  const ranges = useRef<Range[]>([]);
  const input = useRef<HTMLInputElement>(null);

  // Where you are: the region of the last click or focus.
  useEffect(() => {
    const note = (e: Event) => {
      const r = regionOf(e.target as Element);
      if (r && !r.closest('[data-find-bar]')) lastRegion.current = r;
    };
    document.addEventListener('pointerdown', note, true);
    document.addEventListener('focusin', note, true);
    return () => {
      document.removeEventListener('pointerdown', note, true);
      document.removeEventListener('focusin', note, true);
    };
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      if (mod && !e.altKey && e.key.toLowerCase() === 'g' && region) {
        e.preventDefault();
        step(e.shiftKey ? -1 : 1);
        return;
      }
      if (!mod || e.altKey || e.shiftKey || e.key.toLowerCase() !== 'f') return;
      const here = regionOf(document.activeElement) ?? lastRegion.current ?? (document.querySelector('[data-find-area="reader"]') as HTMLElement | null);
      if (!here || !document.contains(here)) return; // nothing to find in: the browser's own Find
      e.preventDefault();
      const own = here.getAttribute('data-find-input');
      const box = own ? (document.getElementById(own) as HTMLInputElement | null) : null;
      if (box) {
        box.focus();
        box.select();
        close();
        return;
      }
      if (here.getAttribute('data-find-area') === 'rail') {
        window.dispatchEvent(new CustomEvent('wm-rail-find'));
        close();
        return;
      }
      setRegion(here);
      window.requestAnimationFrame(() => {
        input.current?.focus();
        input.current?.select();
      });
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  });

  // Search as you type, and again when the region's content changes (a new message opens).
  useEffect(() => {
    if (!region) return;
    const run = () => {
      ranges.current = findRanges(region, query);
      setCount(ranges.current.length);
      setIndex((i) => Math.min(i, Math.max(0, ranges.current.length - 1)));
    };
    run();
    const obs = new MutationObserver(() => window.requestAnimationFrame(run));
    obs.observe(region, { childList: true, subtree: true, characterData: true });
    return () => obs.disconnect();
  }, [region, query]);

  useEffect(() => {
    if (region) paint(ranges.current, index);
  }, [region, count, index, query]);

  useEffect(() => () => clearPaint(), []);

  function step(d: number) {
    const n = ranges.current.length;
    if (!n) return;
    setIndex((i) => (i + d + n) % n);
  }
  function close() {
    clearPaint();
    ranges.current = [];
    setRegion(null);
    setCount(0);
    setIndex(0);
  }

  if (!region) return null;
  const rect = region.getBoundingClientRect();
  const name = region.getAttribute('data-find-label') ?? 'this page';
  return (
    <div
      data-find-bar
      role="search"
      style={{ top: Math.max(8, rect.top + 8), right: Math.max(8, window.innerWidth - rect.right + 16) }}
      className="fixed z-[60] flex w-[22rem] items-center gap-1.5 rounded-lg border border-border/80 bg-bg-subtle/95 px-2 py-1.5 shadow-lg backdrop-blur"
      data-testid="find-bar"
    >
      <UIcon name="solar:magnifer-linear" size={14} className="shrink-0 text-fg-subtle" aria-hidden />
      <input
        ref={input}
        value={query}
        onChange={(e) => {
          setQuery(e.target.value);
          setIndex(0);
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault();
            step(e.shiftKey ? -1 : 1);
          } else if (e.key === 'Escape') {
            e.preventDefault();
            close();
          }
        }}
        placeholder={`Find in ${name}`}
        aria-label={`Find in ${name}`}
        className="min-w-0 flex-1 bg-transparent text-[13px] text-fg placeholder:text-fg-subtle focus:outline-none"
      />
      <span className="shrink-0 text-[11.5px] tabular-nums text-fg-subtle" data-testid="find-count">
        {query.trim() ? (count ? `${index + 1} of ${count}` : 'No matches') : ''}
      </span>
      <button type="button" onClick={() => step(-1)} disabled={!count} aria-label="Previous match" title="Previous (⇧↵)" className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg disabled:opacity-40">
        <UIcon name="solar:alt-arrow-up-linear" size={14} aria-hidden />
      </button>
      <button type="button" onClick={() => step(1)} disabled={!count} aria-label="Next match" title="Next (↵)" className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg disabled:opacity-40">
        <UIcon name="solar:alt-arrow-down-linear" size={14} aria-hidden />
      </button>
      <button type="button" onClick={close} aria-label="Close find" title="Close (Esc)" className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
        <UIcon name="solar:close-circle-linear" size={14} aria-hidden />
      </button>
    </div>
  );
}
