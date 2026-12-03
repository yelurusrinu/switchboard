import type { SidePanelPage } from './api';

/**
 * A side panel page, read as a checklist.
 *
 * The pages the agent maintains are markdown, and a pending tracker is written
 * the way a person writes one: headings for sections, a table where several
 * facts belong to each item, bullets where one sentence does. Rendering that
 * markdown verbatim in a 19rem column meant a five-column table that had to
 * scroll sideways, which is not how anyone reads a list of what is left to do.
 *
 * So the page is parsed back into what it describes: groups of items, each with
 * a state and the detail behind it. The markdown is still the source of truth
 * and is still available in full; this is a reading of it, not a replacement.
 *
 * Deliberately tolerant. The author owns this file and will write it differently
 * next week, so anything unrecognised becomes a plain item under its heading
 * rather than being dropped. A parser that discards what it does not understand
 * would quietly hide work.
 */

/** What a tick can say about an item. */
export type PendingState = 'open' | 'done' | 'waiting' | 'blocked';

export interface PendingItem {
  id: string;
  /** The item itself, as markdown: bold and code survive into the render. */
  text: string;
  state: PendingState;
  /**
   * Everything else the author wrote about it: a table's remaining columns, or
   * a continuation line under a bullet. Kept out of the headline so a row is
   * one line until asked to be more.
   */
  detail?: string;
  /** The owner column, where the page has one. */
  owner?: string;
}

export interface PendingGroup {
  id: string;
  title: string;
  items: PendingItem[];
  /**
   * Prose the author wrote under the heading rather than as a list item. Shown
   * with the group but never counted or ticked: it is context, not work.
   */
  note?: string;
}

export interface PendingList {
  /** Prose before the first group: the page's own preamble, kept as markdown. */
  preamble: string;
  groups: PendingGroup[];
  /** Total and done, for the section badge. */
  total: number;
  done: number;
}

/**
 * Words that mean an item is finished, waiting, or stuck.
 *
 * Read only from a state column or a group heading, never from the item's own
 * prose. Guessing from prose was tried and is not sound: "absent by 4 Sep"
 * contains "sent" and marked an open root-cause investigation as done, and
 * "Sid to send the screenshot" did the same to an item that is plainly waiting.
 * A tracker that reports open work as finished is worse than one that reports
 * nothing, so the guess is confined to the two places the author is actually
 * stating a state.
 *
 * Matched on whole words for the same reason. `includes` is what let "absent"
 * satisfy "sent".
 */
const STATE_WORDS: Array<[PendingState, RegExp]> = [
  ['waiting', /\b(waiting|awaiting|waiting on|waiting for)\b/],
  ['blocked', /\b(blocked|stuck|failed|abandoned)\b/],
  ['done', /\b(done|resolved|merged|complete|completed|shipped|fixed|sent|closed)\b/],
];

function stateFrom(text: string, fallback: PendingState): PendingState {
  const lower = text.toLowerCase();
  // "not started" and friends are explicitly open, and would otherwise be read
  // as done by the word inside them.
  if (/\bnot\s+(yet\s+)?(started|investigated|done|begun|sent|fixed)\b/.test(lower)) {
    return 'open';
  }
  // Waiting and blocked are checked before done: "waiting for X to be merged"
  // is waiting, and the item's fate is the earlier state.
  for (const [state, pattern] of STATE_WORDS) {
    if (pattern.test(lower)) return state;
  }
  return fallback;
}

/**
 * The format the Manager asks for, and why it also reads anything else.
 *
 * A page written as GitHub-style task lists needs no guessing at all:
 *
 *   ## Open now
 *   - [ ] Prod DRY RUN unexplained @B
 *         Windows: 29 Aug 10:35, 3 Sep 12:07
 *   - [x] PR #350 merged
 *   - [ ] (waiting) Vendor NOC @Sid
 *
 * A checkbox states the state, `@name` names the owner, an indented line is the
 * detail, and `(waiting)` or `(blocked)` refine an unchecked item. Everything
 * here is ordinary markdown, so the page still reads correctly in jcode, in an
 * editor and on GitHub: a format only this app understands would be a format
 * that rots.
 *
 * The tolerant reader stays because pages already exist. Asking the agent to
 * rewrite a tracker it has maintained for weeks, in order to be displayed,
 * would be the app dictating to the work rather than serving it.
 */

/** `(waiting)` or `(blocked)` at the start of an item, which the author means literally. */
const EXPLICIT_STATE = /^\((waiting|blocked|open|done)\)\s*/i;

/** `@name` at the end of an item: the owner, stated rather than inferred. */
const TRAILING_OWNER = /\s+@([A-Za-z0-9_.-]{1,30})\s*$/;

/** A markdown table row split into cells, or null when the line is not one. */
function cells(line: string): string[] | null {
  const trimmed = line.trim();
  if (!trimmed.startsWith('|')) return null;
  const parts = trimmed.replace(/^\|/, '').replace(/\|$/, '').split('|');
  return parts.map((cell) => cell.trim());
}

/** The `|---|---|` line under a table's header. */
function isDivider(line: string): boolean {
  const parsed = cells(line);
  return parsed !== null && parsed.every((cell) => /^:?-{2,}:?$/.test(cell));
}

/**
 * Which column carries the item, and which the owner and state.
 *
 * Read from the header rather than assumed by position, because the tracker's
 * two tables do not agree: "# | Item | Owner | State | Next action" against
 * "Item | Waiting for". Guessing column 1 would put a row number in the
 * headline of one and the right text in the other.
 */
function columnRoles(header: string[]): {
  item: number;
  owner: number;
  state: number;
} {
  const lower = header.map((cell) => cell.toLowerCase());
  const find = (...names: string[]) =>
    lower.findIndex((cell) => names.some((name) => cell.includes(name)));

  const item = find('item', 'task', 'thing', 'what', 'description');
  const owner = find('owner', 'who', 'assignee');
  const state = find('state', 'status', 'waiting for', 'waiting on', 'progress');
  return {
    // No named column: the first cell that is not an index is the best guess.
    item: item >= 0 ? item : lower.findIndex((cell) => cell !== '#' && cell !== 'no'),
    owner,
    state,
  };
}

/**
 * Strip a leading bullet or checkbox marker.
 *
 * A page may already use `- [x]`, in which case the author has stated the
 * state and it is taken literally rather than inferred from wording.
 */
function bulletBody(line: string): { body: string; checked?: boolean } | null {
  const match = /^\s*[-*+]\s+(.*)$/.exec(line);
  if (!match) return null;
  const rest = match[1];
  const box = /^\[([ xX])\]\s*(.*)$/.exec(rest);
  if (box) return { body: box[2], checked: box[1].toLowerCase() === 'x' };
  return { body: rest };
}

/** A `## Heading` or a `**Bold line**` standing alone, both of which start a group. */
function headingOf(line: string): string | null {
  const hash = /^#{1,4}\s+(.*)$/.exec(line.trim());
  if (hash) return hash[1].trim();
  // The tracker uses a bold paragraph for its sub-sections ("**Done**",
  // "**Waiting on others**"), which are groups in every sense but the syntax.
  const bold = /^\*\*(.+?)\*\*:?$/.exec(line.trim());
  if (bold) return bold[1].trim();
  return null;
}

export function parsePendingPage(page: SidePanelPage): PendingList {
  const lines = page.content.split('\n');

  const groups: PendingGroup[] = [];
  const preamble: string[] = [];
  let current: PendingGroup | null = null;
  let seenGroup = false;
  let counter = 0;

  const push = (item: Omit<PendingItem, 'id'>) => {
    if (!current) {
      // Items before any heading still belong somewhere.
      current = { id: 'group-0', title: '', items: [] };
      groups.push(current);
      seenGroup = true;
    }
    counter += 1;
    current.items.push({ ...item, id: `item-${counter}` });
  };

  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index];

    // A horizontal rule separates the tracker's major sections and carries no
    // content of its own.
    if (/^\s*-{3,}\s*$/.test(line) || /^\s*\*{3,}\s*$/.test(line)) continue;

    const heading = headingOf(line);
    if (heading !== null) {
      // The page's own title is not a group: it names the whole thing.
      if (!seenGroup && groups.length === 0 && /^#\s/.test(line.trim())) {
        preamble.push(line);
        continue;
      }
      current = { id: `group-${groups.length + 1}`, title: heading, items: [] };
      groups.push(current);
      seenGroup = true;
      continue;
    }

    const row = cells(line);
    if (row) {
      // A table: the header names the columns, the divider is skipped, and each
      // later row is an item.
      if (index + 1 < lines.length && isDivider(lines[index + 1])) {
        const roles = columnRoles(row);
        index += 1;
        for (let next = index + 1; next < lines.length; next += 1) {
          const body = cells(lines[next]);
          if (!body) break;
          index = next;
          const text = roles.item >= 0 ? (body[roles.item] ?? '') : body.join(' — ');
          if (!text) continue;
          const stateCell = roles.state >= 0 ? (body[roles.state] ?? '') : '';
          // Everything not already shown, so nothing the author wrote is lost.
          const rest = body
            .filter((_, cellIndex) => cellIndex !== roles.item && cellIndex !== roles.owner)
            .filter((cell) => cell && !/^\d+$/.test(cell))
            .join(' · ');
          push({
            text,
            owner: roles.owner >= 0 ? body[roles.owner] : undefined,
            // The heading decides the default: rows under "Done" are done even
            // when the row itself says nothing about state.
            // The state column if there is one, else the heading. Never the
            // item's own text: see the note on STATE_WORDS.
            state: stateCell
              ? stateFrom(stateCell, stateFrom(current?.title ?? '', 'open'))
              : stateFrom(current?.title ?? '', 'open'),
            detail: rest || undefined,
          });
        }
        continue;
      }
      // A stray table-looking line with no divider: treated as prose.
    }

    const bullet = bulletBody(line);
    if (bullet) {
      // A continuation line is indented and belongs to the bullet above it.
      const detail: string[] = [];
      for (let next = index + 1; next < lines.length; next += 1) {
        if (/^\s+\S/.test(lines[next]) && !bulletBody(lines[next])) {
          detail.push(lines[next].trim());
          index = next;
          continue;
        }
        break;
      }
      /**
       * The author's own markers win over anything inferred.
       *
       * A checkbox states done or not; `(waiting)` refines an unchecked item
       * into something nobody here can act on; `@name` names the owner. Only
       * when none of these are present does the group heading decide.
       */
      let body = bullet.body;
      let marked: PendingState | null = null;

      const explicit = EXPLICIT_STATE.exec(body);
      if (explicit) {
        marked = explicit[1].toLowerCase() as PendingState;
        body = body.slice(explicit[0].length);
      }

      let owner: string | undefined;
      const named = TRAILING_OWNER.exec(body);
      if (named) {
        owner = named[1];
        body = body.slice(0, named.index);
      }

      let state: PendingState;
      if (marked) {
        // `- [x] (waiting)` is contradictory; the checkbox is the stronger claim.
        state = bullet.checked ? 'done' : marked;
      } else if (bullet.checked !== undefined) {
        state = bullet.checked ? 'done' : 'open';
      } else {
        state = stateFrom(current?.title ?? '', 'open');
      }

      push({
        text: body.trim(),
        state,
        owner,
        detail: detail.length ? detail.join(' ') : undefined,
      });
      continue;
    }

    if (line.trim() === '') continue;

    /**
     * Prose is prose, not a task.
     *
     * An earlier version turned every stray paragraph into a checklist item,
     * which split the tracker's "Standing context" note across three ticked
     * rows, one per wrapped line, each reading as outstanding work. Text the
     * author did not write as a list item is kept as the group's note instead,
     * so it is still shown and still not counted.
     */
    if (!seenGroup) {
      preamble.push(line);
    } else if (current) {
      current.note = current.note ? `${current.note}\n${line.trim()}` : line.trim();
    }
  }

  const items = groups.flatMap((group) => group.items);
  return {
    preamble: preamble.join('\n').trim(),
    // A heading with neither items nor a note is one the author left empty.
    groups: groups.filter((group) => group.items.length > 0 || Boolean(group.note)),
    total: items.length,
    done: items.filter((item) => item.state === 'done').length,
  };
}
