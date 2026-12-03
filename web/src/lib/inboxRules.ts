import type { InboxFilter } from '../components/Inbox';
import { isMailSource, type InboxItem } from './api';

/**
 * What is in an Inbox view, which folder a message shows under, and the tab counts: the rules the Go server
 * applies for the paged list (backend/internal/api/inbox_page.go), kept here in one place for the page, the
 * left bar and the fallback to the whole list on a server that has no paging.
 */

/**
 * Whether an item belongs in a view. "Awaiting" is mail where you wrote last
 * and they have not answered: done for you, but worth a look if it has been
 * a while ("Sent, awaiting reply").
 */
export function inView(i: InboxItem, view: InboxFilter['view']): boolean {
  // Meetings and notes: all of them, newest first, whatever their status.
  if (view === 'meetings') return i.source === 'meetings';
  if (view === 'tasks') return false;
  if (i.source === 'meetings' && view !== 'saved') return false;
  if (view === 'awaiting') return !!i.awaitingSince && i.status === 'done';
  // Drafts are read live from each account (useDrafts); stored rows only
  // stand in for them while that loads.
  if (view === 'drafts') return !!i.hasDraft && isMailSource(i.source);
  // Saved (C7): starred mail and saved chats, whatever their status.
  if (view === 'saved') return !!i.starred;
  return i.status === (view === 'waiting' ? 'pending' : view);
}

export function folderOf(item: InboxItem): string {
  if (item.folder) return item.folder;
  if (item.source === 'gmail' || item.source === 'outlook') return 'Inbox';
  if (item.channel === 'Direct message' || item.channel?.startsWith('Group')) return 'Direct messages';
  return 'Mentions';
}

export function splitCounts(items: InboxItem[]) {
  const kinds: Record<string, number> = {};
  // You is its own tab: mail that is in it is not repeated under Mentions or Other.
  let mentions = 0;
  let you = 0;
  let other = 0;
  for (const i of items) {
    if (i.addressed) you++;
    else if (i.mentioned) mentions++;
    else {
      other++;
      kinds[i.kind ?? 'other'] = (kinds[i.kind ?? 'other'] ?? 0) + 1;
    }
  }
  // forYou is You and Mentions together: the simple Inbox's one tab for what is for you (the other is Other).
  return { all: items.length, you, mentions, forYou: you + mentions, other, kinds };
}
