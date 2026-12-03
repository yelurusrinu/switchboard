import { Button, Drawer, UIcon } from '@equal-work/ui';
import type { ManagerEvent } from '../lib/useEventSocket';
import { SessionDetail } from './SessionDetail';

/**
 * A session opened from somewhere else (the Inbox's "Open session"), in a
 * drawer on the right: the whole conversation, live, with its composer, so you
 * can check on or steer the agent and close it to be back where you were.
 * "Open in Sessions" takes it full screen, in its own tab.
 */
export function SessionDrawer({
  sessionId,
  title,
  events,
  rehydrateKey,
  onClose,
  onOpenFull,
}: {
  sessionId: string | null;
  title?: string;
  events: ManagerEvent[];
  rehydrateKey: number;
  onClose: () => void;
  onOpenFull: (sessionId: string) => void;
}) {
  return (
    <Drawer
      open={!!sessionId}
      onClose={onClose}
      side="right"
      size="xl"
      // Escape belongs to the session (it stops a running turn); close with
      // the button or by clicking outside.
      closeOnEscape={false}
      header={
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <UIcon name="solar:programming-linear" size={15} className="shrink-0 text-fg-subtle" aria-hidden />
          <span className="min-w-0 flex-1 truncate text-sm font-semibold text-fg">{title ?? 'Session'}</span>
          {sessionId && (
            <Button size="sm" variant="ghost" onClick={() => onOpenFull(sessionId)} title="Open it full screen in Sessions" data-testid="session-drawer-full">
              Open in Sessions
              <UIcon name="solar:arrow-right-up-linear" size={13} aria-hidden />
            </Button>
          )}
        </div>
      }
      // The session scrolls itself; no padding around it.
      className="w-[960px] [&>div]:overflow-hidden [&>div]:p-0"
    >
      {sessionId && (
        <div className="h-full" data-testid="session-drawer">
          <SessionDetail key={sessionId} sessionId={sessionId} events={events} rehydrateKey={rehydrateKey} />
        </div>
      )}
    </Drawer>
  );
}
