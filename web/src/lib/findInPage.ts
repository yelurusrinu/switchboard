/**
 * Find within one part of the window (⌘F / Ctrl+F).
 *
 * Matches are Ranges over the container's text, including same-origin
 * iframes inside it (an email's own HTML renders in one), shown with the CSS
 * Custom Highlight API: nothing in the page is changed, so React's nodes are
 * never touched (wrapping text in <mark> would break its later updates).
 * Where the API is missing, the count and scrolling still work, without the
 * colour.
 */

const SKIP = new Set(['SCRIPT', 'STYLE', 'TEXTAREA', 'INPUT', 'SELECT', 'NOSCRIPT']);
const STYLE = `::highlight(wm-find){background:rgba(250,204,21,.38);color:inherit}::highlight(wm-find-current){background:rgba(249,115,22,.8);color:#fff}`;

function roots(container: HTMLElement): HTMLElement[] {
  const out: HTMLElement[] = [container];
  container.querySelectorAll('iframe').forEach((f) => {
    try {
      const body = (f as HTMLIFrameElement).contentDocument?.body;
      if (body) out.push(body);
    } catch {
      /* a cross-origin frame: not searchable */
    }
  });
  return out;
}

/** Every case-insensitive match of the query, in document order. */
export function findRanges(container: HTMLElement, query: string): Range[] {
  const q = query.trim().toLowerCase();
  if (!q) return [];
  const out: Range[] = [];
  for (const root of roots(container)) {
    const doc = root.ownerDocument;
    const walker = doc.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
      acceptNode(n) {
        const el = n.parentElement;
        if (!el || SKIP.has(el.tagName) || el.closest('[data-find-skip]')) return NodeFilter.FILTER_REJECT;
        return n.nodeValue && n.nodeValue.toLowerCase().includes(q) ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_REJECT;
      },
    });
    while (walker.nextNode()) {
      const node = walker.currentNode as Text;
      const text = (node.nodeValue ?? '').toLowerCase();
      for (let i = text.indexOf(q); i >= 0; i = text.indexOf(q, i + q.length)) {
        const r = doc.createRange();
        r.setStart(node, i);
        r.setEnd(node, i + q.length);
        out.push(r);
      }
    }
  }
  return out;
}

type HighlightWindow = Window & { CSS?: { highlights?: Map<string, unknown> }; Highlight?: new (...r: Range[]) => unknown };

function windowsOf(ranges: Range[]): Set<HighlightWindow> {
  const wins = new Set<HighlightWindow>([window as HighlightWindow]);
  for (const r of ranges) {
    const w = r.startContainer.ownerDocument?.defaultView as HighlightWindow | null;
    if (w) wins.add(w);
  }
  return wins;
}

let painted = new Set<HighlightWindow>();

/** Shows the matches, the current one stronger, and scrolls it into view. */
export function paint(ranges: Range[], current: number) {
  clearPaint();
  for (const w of windowsOf(ranges)) {
    if (!w.CSS?.highlights || !w.Highlight) continue;
    const doc = w.document;
    if (!doc.getElementById('wm-find-style')) {
      const st = doc.createElement('style');
      st.id = 'wm-find-style';
      st.textContent = STYLE;
      (doc.head ?? doc.documentElement).appendChild(st);
    }
    const mine = ranges.filter((r) => r.startContainer.ownerDocument?.defaultView === w);
    w.CSS.highlights.set('wm-find', new w.Highlight(...mine.filter((r) => r !== ranges[current])));
    if (ranges[current] && mine.includes(ranges[current])) w.CSS.highlights.set('wm-find-current', new w.Highlight(ranges[current]));
    painted.add(w);
  }
  const r = ranges[current];
  r?.startContainer.parentElement?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
}

export function clearPaint() {
  for (const w of painted) {
    try {
      w.CSS?.highlights?.delete('wm-find');
      w.CSS?.highlights?.delete('wm-find-current');
    } catch {
      /* the frame went away */
    }
  }
  painted = new Set();
}

export type FindArea = 'reader' | 'list' | 'rail' | 'page';

/** The marked region an element is in (the reading pane, the list, the left bar, a page). */
export function regionOf(el: Element | null): HTMLElement | null {
  return (el?.closest('[data-find-area]') as HTMLElement | null) ?? null;
}
