import type { InboxItem } from './api';
import { spacesFromItems } from './inboxSpaces';

/**
 * The Inbox as a grouped list: the messages a view shows, under their space (client, partner, project)
 * and, inside it, their issue. The same grouping the Map uses (spacesFromItems), so a space means the
 * same thing in both, in the same order: the most pressing first, the catch-alls ("Other", "No group",
 * "Not sorted yet") last. The rows are the list's own InboxItems, in the order they were given inside
 * each group, so nothing about a row changes: only what it sits under.
 */

export interface GroupedIssue {
  name: string;
  items: InboxItem[];
  waiting: number;
  urgent: number;
}

export interface GroupedSpace {
  name: string;
  issues: GroupedIssue[];
  /** Every row, in the order they are drawn (issue by issue). */
  items: InboxItem[];
  waiting: number;
  urgent: number;
  total: number;
}

export function groupItems(items: InboxItem[]): GroupedSpace[] {
  const byId = new Map(items.map((i) => [i.id, i]));
  return spacesFromItems(items).map((s) => {
    const issues = s.issues.map((is) => ({
      name: is.name,
      items: is.items.map((x) => byId.get(x.id)).filter((x): x is InboxItem => !!x),
      waiting: is.waiting,
      urgent: is.urgent,
    }));
    return { name: s.name, issues, items: issues.flatMap((i) => i.items), waiting: s.waiting, urgent: s.urgent, total: s.total };
  });
}

/** The ids in the order the grouped list draws them (for j/k), skipping the groups that are folded away. */
export function groupedOrder(groups: GroupedSpace[], folded: ReadonlySet<string>): string[] {
  return groups.flatMap((g) => (folded.has(g.name) ? [] : g.issues.flatMap((is) => (folded.has(`${g.name}\u0000${is.name}`) ? [] : is.items.map((i) => i.id)))));
}

/** An issue that only repeats its single message's subject adds nothing: its row stands for it. */
export function showsIssueHeading(g: GroupedSpace, is: GroupedIssue): boolean {
  return !(is.items.length === 1 && g.issues.length > 0 && is.items[0].title === is.name);
}
