import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Button, UIcon } from '@equal-work/ui';
import type { QueuedMessage } from '../lib/api';

/**
 * The list of prompts jcode refused mid-turn, behind the queue icon.
 *
 * A message sent while a turn is running does not fail, but it does not
 * arrive either: jcode acknowledges it and then silently drops it, so the
 * Manager holds it and resends it once the turn ends. Before this panel, the
 * only sign that happened was one line in the transcript that scrolled away,
 * with no way to see what was waiting, nudge it through sooner, or take it
 * back before it went out mistimed.
 *
 * Modelled on NotificationsPanel: a portal anchored to the button that opened
 * it, closed by a click outside or Escape, for the same reason that one is —
 * the header's own `backdrop-blur` makes it a containing block that clips a
 * non-portalled popover a few rows in.
 */

interface Props {
  messages: QueuedMessage[];
  /** The trigger, so the panel can be positioned under it. */
  anchorRef: React.RefObject<HTMLElement>;
  onForcePush: (id: string) => void;
  onDelete: (id: string) => void;
  /**
   * Correct a held prompt before it goes.
   *
   * A queued message is the one kind of message still worth fixing: it has not
   * reached the agent, so a typo or a wrong path costs nothing to correct,
   * whereas the same mistake noticed after sending costs a whole turn. Without
   * this the only options were to delete and retype it, which loses the text and
   * sends the replacement to the back of the queue.
   */
  onEdit: (id: string) => void;
  /** Ids currently mid-request, so a double-click cannot fire the same action twice. */
  pendingIds: Set<string>;
  onClose: () => void;
}

export function QueuePanel({
  messages,
  anchorRef,
  onForcePush,
  onDelete,
  onEdit,
  pendingIds,
  onClose,
}: Props) {
  const panelRef = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState<{ top: number; left: number } | null>(null);

  /**
   * Opens upward from the button, not downward.
   *
   * The button sits directly above the composer, which is itself pinned to
   * the bottom of the pane. A downward panel either grew underneath the
   * composer, invisible, or spilled past the bottom of the window; there is
   * rarely more than a sliver of room below this anchor. Above it there is
   * the whole transcript.
   */
  useLayoutEffect(() => {
    const place = () => {
      const anchor = anchorRef.current;
      const panel = panelRef.current;
      if (!anchor) return;
      const box = anchor.getBoundingClientRect();
      const panelWidth = panel?.offsetWidth ?? 320;
      const panelHeight = panel?.offsetHeight ?? 200;
      const left = Math.min(box.right - panelWidth, window.innerWidth - panelWidth - 8);
      const top = Math.max(8, box.top - panelHeight - 8);
      setPosition({ top, left: Math.max(8, left) });
    };
    place();
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [anchorRef, messages.length]);

  // Click-away and Escape both close it, for the same reason NotificationsPanel
  // does: a popover only the trigger can dismiss is one people leave open.
  useEffect(() => {
    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (panelRef.current?.contains(target)) return;
      if (anchorRef.current?.contains(target)) return;
      onClose();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [anchorRef, onClose]);

  return createPortal(
    <div
      ref={panelRef}
      role="dialog"
      aria-label="Queued messages"
      className="card fixed z-50 w-80 max-w-[calc(100vw-16px)] overflow-hidden p-0 shadow-xl"
      style={position ? { top: position.top, left: position.left } : { visibility: 'hidden' }}
    >
      <div className="border-b border-border px-3 py-2">
        <h2 className="text-[13px] font-medium text-fg">
          {messages.length} message{messages.length === 1 ? '' : 's'} queued
        </h2>
        <p className="mt-0.5 text-[12px] text-fg-muted">
          The agent is busy. These will send once it finishes, or push one
          through now.
        </p>
      </div>

      <ul className="max-h-80 overflow-y-auto">
        {messages.map((message) => {
          const busy = pendingIds.has(message.id);
          return (
            <li
              key={message.id}
              className="border-b border-border/60 px-3 py-2 last:border-b-0"
            >
              <p className="line-clamp-3 whitespace-pre-wrap break-words text-[13px] text-fg">
                {message.content}
              </p>
              <div className="mt-1.5 flex items-center gap-1.5">
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => onForcePush(message.id)}
                  className="!h-7 !px-2 !text-[12px]"
                >
                  <UIcon name="solar:bolt-bold-duotone" size={13} aria-hidden />
                  Force push
                </Button>
                {/* Between pushing it and deleting it, because that is the
                    order of severity and the middle option is the mildest. */}
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => onEdit(message.id)}
                  className="!h-7 !px-2 !text-[12px]"
                >
                  <UIcon name="solar:pen-2-bold-duotone" size={13} aria-hidden />
                  Edit
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => onDelete(message.id)}
                  className="!h-7 !px-2 !text-[12px] hover:!text-danger"
                >
                  <UIcon name="solar:trash-bin-minimalistic-bold-duotone" size={13} aria-hidden />
                  Delete
                </Button>
              </div>
            </li>
          );
        })}
      </ul>
    </div>,
    document.body,
  );
}
