import { Drawer } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import type { InboxItem } from '../lib/api';
import { loadInboxItem } from '../lib/inboxLoad';
import { MessageCard } from './TaskDrawer';

/**
 * A message, looked at from a view, in a drawer on the right.
 *
 * Clicking a row of a dashboard or a plan must not take the person out of the page they are reading, so the message opens beside
 * it: who wrote, what they said, and the way on (Open in the Inbox, or in Gmail, Slack and so on). The view stays where it is.
 * It only reads: nothing is marked, moved or sent by looking.
 */
export function ItemPeek({ id, onClose, onOpenInInbox }: { id: string | null; onClose: () => void; onOpenInInbox: (item: InboxItem) => void }) {
  const q = useQuery({ queryKey: ['inbox', 'peek', id], queryFn: () => loadInboxItem(id!), enabled: !!id, staleTime: 30_000, retry: 0 });
  return (
    <Drawer open={!!id} onClose={onClose} side="right" size="lg" title="Message">
      {id && (
        <div data-testid="item-peek" data-item={id}>
          <MessageCard item={q.data ?? null} loading={q.isLoading} onOpen={(item) => (onClose(), onOpenInInbox(item))} />
        </div>
      )}
    </Drawer>
  );
}
