import { useEffect, useRef } from 'react';

/**
 * Scrolling a list while you drag something over it.
 *
 * A drag over a scrolling list needs the list to move when you hold the item near its top or bottom edge, or you
 * can never reach a group that is off screen: you would have to drop, scroll, and pick it up again. Browsers do
 * this for some drags and not others (the Mac app's web view does not for a drag started inside the page), so the
 * list does it itself.
 */

/** How close to an edge, in pixels, the scrolling starts, and the fastest it goes, in pixels per frame. */
export const EDGE_ZONE = 56;
export const MAX_SPEED = 18;

/**
 * How far to scroll this frame for a pointer at `y`, in a box that spans `top` to `bottom`.
 * Negative is up, positive is down, 0 is nothing. It speeds up the closer to the edge, and holds at the maximum
 * past the edge (a drag held above the box keeps scrolling, which is where people overshoot).
 */
export function edgeScrollSpeed(y: number, top: number, bottom: number, zone = EDGE_ZONE, max = MAX_SPEED): number {
  if (bottom <= top) return 0;
  // A box shorter than two zones would have the zones overlap; each gets at most a third of it.
  const z = Math.min(zone, (bottom - top) / 3);
  if (y < top + z) return -Math.round(max * Math.min(1, (top + z - y) / z));
  if (y > bottom - z) return Math.round(max * Math.min(1, (y - (bottom - z)) / z));
  return 0;
}

/** Whether the scrollbox can still move that way, so the loop stops instead of spinning at the end. */
export function canScroll(el: Pick<HTMLElement, 'scrollTop' | 'scrollHeight' | 'clientHeight'>, speed: number): boolean {
  if (speed < 0) return el.scrollTop > 0;
  if (speed > 0) return el.scrollTop + el.clientHeight < el.scrollHeight - 1;
  return false;
}

/**
 * Attach to a scroll container: while one of `types` is being dragged over it, it scrolls toward the edge the
 * pointer is near. Returns the ref to put on the container.
 *
 * Drives itself from dragover (which browsers send every ~50 ms even when the pointer is still, so holding at the
 * edge keeps scrolling) and stops on its own when those stop, on drop and on drag end.
 */
export function useDragAutoScroll<T extends HTMLElement>(types: string[]) {
  const ref = useRef<T>(null);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    let y = 0;
    let lastOver = 0;
    let raf = 0;

    const stop = () => {
      if (raf) cancelAnimationFrame(raf);
      raf = 0;
    };
    const tick = () => {
      raf = 0;
      // dragover stopped arriving (the drag left, ended or was cancelled): stop.
      if (performance.now() - lastOver > 250) return;
      const box = el.getBoundingClientRect();
      const speed = edgeScrollSpeed(y, box.top, box.bottom);
      if (speed !== 0 && canScroll(el, speed)) el.scrollTop += speed;
      raf = requestAnimationFrame(tick);
    };
    const over = (event: DragEvent) => {
      const dragged = event.dataTransfer?.types ?? [];
      if (!types.some((t) => dragged.includes(t))) return;
      y = event.clientY;
      lastOver = performance.now();
      if (!raf) raf = requestAnimationFrame(tick);
    };
    // Capture, so a child that handles the drag (and stops it) cannot hide it from here.
    el.addEventListener('dragover', over, true);
    window.addEventListener('dragend', stop);
    window.addEventListener('drop', stop);
    return () => {
      stop();
      el.removeEventListener('dragover', over, true);
      window.removeEventListener('dragend', stop);
      window.removeEventListener('drop', stop);
    };
    // The types are constants at every call site.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return ref;
}
