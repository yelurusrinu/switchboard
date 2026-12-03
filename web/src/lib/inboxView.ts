import type { InboxFilter } from '../components/Inbox';

/**
 * The Inbox view a message is in now, for opening it from a banner or the pet.
 *
 * A message may have been done, snoozed or filed since the banner appeared, and
 * asking the Waiting list for it then opens whatever else is selected there.
 * Unknown or still-waiting messages go to Waiting, as before.
 */
export function viewFor(status: string | undefined): InboxFilter['view'] {
  switch (status) {
    case 'done':
    case 'snoozed':
      return status;
    default:
      return 'waiting';
  }
}
