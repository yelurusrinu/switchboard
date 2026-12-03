/**
 * Drawing a long list a page at a time.
 *
 * The Inbox keeps the WHOLE filtered list in memory (counts, select all, j/k, "next after done" and search
 * all read it), but drawing every row cost a page of 800 rows and 22 000 elements for Done, and froze it. So
 * only the first `limit` rows are drawn, and "Show more" draws another page. Nothing is hidden from the keys:
 * a row the keys move to is always drawn (the window grows to include it).
 */
export const PAGE = 50;

/** How many rows to draw: the page the person has opened, grown to include the open row and any picked ones. */
export function rowsToDraw(total: number, pages: number, reach: number): number {
  const base = Math.min(total, Math.max(1, pages) * PAGE);
  // `reach` is the index of the furthest row that must be on screen (-1 for none).
  return Math.min(total, Math.max(base, reach + 1));
}

/** Cut a list of [heading, rows] sections after `limit` rows in all. Headings with no rows left are dropped. */
export function windowSections<T>(sections: [string, T[]][], limit: number): [string, T[]][] {
  const out: [string, T[]][] = [];
  let left = limit;
  for (const [name, rows] of sections) {
    if (left <= 0) break;
    out.push([name, rows.length <= left ? rows : rows.slice(0, left)]);
    left -= rows.length;
  }
  return out;
}
