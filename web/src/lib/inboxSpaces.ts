import type { InboxItem, InboxSpace, InboxSpaceItem } from './api';

/*
 * Any Inbox list as a map: the messages the list shows (Waiting, a provider,
 * a folder, Done, a search, a person), grouped by the space and issue each
 * is filed under. So the map shows exactly what the list would, whatever
 * view or filter you are in.
 */

const UNSORTED = 'Not sorted yet';
const NO_GROUP = 'No group';
const LAST: Record<string, number> = { Other: 1, [NO_GROUP]: 2, [UNSORTED]: 3 };

export function spacesFromItems(items: InboxItem[]): InboxSpace[] {
  const groups = new Map<string, Map<string, InboxSpaceItem[]>>();
  for (const it of items) {
    const f = it.space;
    const space = f?.space ? f.space : f?.byPerson ? NO_GROUP : UNSORTED;
    const issue = (f?.space && f.issue) || it.title || '(no subject)';
    const waiting = it.status === 'pending';
    const t = it.triage;
    const si: InboxSpaceItem = {
      id: it.id,
      source: it.source,
      title: it.title,
      sender: it.sender ?? '',
      ask: t && !t.stale ? t.ask : undefined,
      urgency: t && !t.stale ? t.urgency : undefined,
      waiting,
      unread: !it.read,
      at: it.sourceTime,
      suggestion: t?.suggestion,
    };
    if (!groups.has(space)) groups.set(space, new Map());
    const g = groups.get(space)!;
    if (!g.has(issue)) g.set(issue, []);
    g.get(issue)!.push(si);
  }
  const rank = (u: number, w: number, l: string) => [u, w, l] as const;
  const before = (a: readonly [number, number, string], b: readonly [number, number, string]) =>
    a[0] !== b[0] ? b[0] - a[0] : a[1] !== b[1] ? b[1] - a[1] : b[2].localeCompare(a[2]);
  const out: InboxSpace[] = [];
  for (const [name, issues] of groups) {
    const list = [...issues].map(([iname, its]) => {
      its.sort((a, b) => (a.waiting !== b.waiting ? (a.waiting ? -1 : 1) : b.at.localeCompare(a.at)));
      const waiting = its.filter((x) => x.waiting).length;
      const urgent = its.filter((x) => x.waiting && x.urgency === 'high').length;
      const latest = its.reduce((m, x) => (x.at > m ? x.at : m), '');
      return { name: iname, waiting, urgent, latest, items: its };
    });
    list.sort((a, b) => before(rank(a.urgent, a.waiting, a.latest), rank(b.urgent, b.waiting, b.latest)));
    out.push({
      name,
      issues: list,
      waiting: list.reduce((n, i) => n + i.waiting, 0),
      urgent: list.reduce((n, i) => n + i.urgent, 0),
      total: list.reduce((n, i) => n + i.items.length, 0),
      latest: list.reduce((m, i) => (i.latest > m ? i.latest : m), ''),
    });
  }
  // Most pressing first; the catch-alls last, in a fixed order.
  out.sort((a, b) => {
    const la = LAST[a.name] ?? 0;
    const lb = LAST[b.name] ?? 0;
    if (la || lb) return la - lb;
    return before(rank(a.urgent, a.waiting, a.latest), rank(b.urgent, b.waiting, b.latest));
  });
  return out;
}
