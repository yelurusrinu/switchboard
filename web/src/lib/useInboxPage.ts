import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { type InboxPageQuery } from './api';
import { loadInboxPage } from './inboxLoad';

/**
 * One page of an Inbox view, from the server (GET /inbox/page): the newest `limit` messages from `offset`, how
 * many the whole view holds, and how many fall on each day.
 *
 * Search, tabs, accounts and folders are all asked of the server, so they cover the whole view and not just
 * what is loaded. A new view, filter, tab or search starts at the first page; changing page keeps the old rows
 * on screen until the new ones arrive.
 *
 * On a server without paging it reads the whole list and cuts the page here (lib/inboxLoad.ts), so an older Mac
 * or a server that has not been updated still works.
 */
export const INBOX_PAGE_SIZE = 100;

export const inboxPageKey = (q: InboxPageQuery) => ['inbox', 'page', q] as const;

export function useInboxPage(q: InboxPageQuery, enabled = true, syncing = false) {
  return useQuery({
    queryKey: inboxPageKey(q),
    queryFn: () => loadInboxPage(q),
    enabled,
    placeholderData: keepPreviousData,
    // The same cadence as the whole list was read: quicker while a sync runs.
    refetchInterval: syncing ? 3_000 : 30_000,
    retry: 1,
  });
}

/**
 * The newest waiting messages (the first page of Waiting): what the banners and the pet look at to spot new
 * arrivals, which always land at the top. One shared answer, refreshed as often as the whole list used to be.
 */
export function useNewestWaiting(enabled = true) {
  return useInboxPage({ view: 'waiting', offset: 0, limit: INBOX_PAGE_SIZE }, enabled);
}
