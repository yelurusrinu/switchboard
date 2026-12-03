import type { QueryClient } from '@tanstack/react-query';

/**
 * A tool run outside the page (the pet, an agent, a routine) changed the Inbox: a draft made, a thread answered,
 * filed or finished. The server says so with an `inbox.changed` event, and these are the lists that then read
 * again. Without it a draft the pet saved showed in the Inbox only at the next scheduled refresh (up to 5
 * minutes), as if it had not been saved.
 */
export const INBOX_CHANGED = 'inbox.changed';

export function refreshOnInboxChange(incoming: { type: string }[], queryClient: QueryClient): boolean {
  if (!incoming.some((e) => e.type === INBOX_CHANGED)) return false;
  void queryClient.invalidateQueries({ queryKey: ['inbox'] });
  void queryClient.invalidateQueries({ queryKey: ['inbox-drafts'] });
  void queryClient.invalidateQueries({ queryKey: ['inbox-full'] });
  // A routine the pet made (routine_save) shows in the routines list at once.
  void queryClient.invalidateQueries({ queryKey: ['routines'] });
  return true;
}
