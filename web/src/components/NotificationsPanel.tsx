import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { UIcon } from '@equal-work/ui';
import type { AttentionReason, SessionSummary } from '../lib/api';
import { StateIndicator } from './StateIndicator';
import { sessionLabel } from './StateBadge';

/**
 * The notifications panel behind the bell.
 *
 * The header used to carry a sentence, "1 needs your attention", which does not
 * scale: at five it is still one line of prose competing with the product name,
 * and clicking it only applied a filter. It never said *which* agents wanted you
 * or *why*, so the next step was always to go hunting in the sidebar.
 *
 * A count on the bell and a list behind it answers both questions in one click.
 * The list is the notification, not a pointer to somewhere the notification might
 * be.
 *
 * The desktop-notification toggle lives here too. It was a second bell-ish icon
 * in the header doing something adjacent but different, which made two controls
 * out of one idea: this panel is about being told things, so the setting for how
 * you are told belongs inside it.
 */

/** Human wording per reason. The API's enum is not for reading. */
const REASONS: Record<AttentionReason, string> = {
  error: 'Hit an error',
  waiting: 'Waiting on you',
  tool_failure: 'A tool failed',
  no_reply: 'Ended without a reply',
  completed: 'Finished its turn',
  tasks: 'Has open tasks for you',
};

function describe(reasons: AttentionReason[] | undefined): string {
  if (!reasons?.length) return 'Needs you';
  // Most severe first, so a session that errored and completed reads as an error.
  const order: AttentionReason[] = ['error', 'tool_failure', 'no_reply', 'waiting', 'tasks', 'completed'];
  const worst = order.find((reason) => reasons.includes(reason));
  return worst ? REASONS[worst] : 'Needs you';
}

/** The indicator shape that matches the reason, reusing the shared set. */
function kindFor(reasons: AttentionReason[] | undefined) {
  if (reasons?.includes('error') || reasons?.includes('tool_failure') || reasons?.includes('no_reply')) return 'error' as const;
  if (reasons?.includes('completed')) return 'completed' as const;
  return 'attention' as const;
}

interface Props {
  /** Sessions currently asking for a human. */
  sessions: SessionSummary[];
  /** The trigger, so the panel can be positioned under it. */
  anchorRef: React.RefObject<HTMLElement>;
  onOpenSession: (sessionId: string) => void;
  /** Clear one session's attention. */
  onDismiss: (sessionId: string) => void;
  onDismissAll: () => void;
  onClose: () => void;

  /** Desktop-notification state, surfaced here rather than as a second icon. */
  notifyOn: boolean;
  onToggleNotify: () => void;
  notifyError: string | null;
}

export function NotificationsPanel({
  sessions,
  anchorRef,
  onOpenSession,
  onDismiss,
  onDismissAll,
  onClose,
  notifyOn,
  onToggleNotify,
  notifyError,
}: Props) {
  const panelRef = useRef<HTMLDivElement>(null);
  /**
   * Rendered in a portal, positioned by measurement.
   *
   * The header sets `backdrop-blur`, which makes it a containing block for
   * fixed-position descendants and clips anything taller than the bar itself:
   * the panel was cut off a few rows in. A portal escapes that, at the cost of
   * having to place the panel by hand.
   */
  const [position, setPosition] = useState<{ top: number; left: number } | null>(null);

  useLayoutEffect(() => {
    const place = () => {
      const anchor = anchorRef.current;
      if (!anchor) return;
      const box = anchor.getBoundingClientRect();
      // Anchored on the bell's left edge, not its right: the bell sits near
      // the left end of a row that also holds the avatar, so aligning the
      // panel's right edge to the bell's right edge opened it leftward, off
      // the sidebar and toward the window's own left edge. The panel is
      // wider than the sidebar regardless (a portal, not clipped by it), so
      // there is no reason it should not simply grow to the right of the
      // button that opened it. Clamped to the viewport, since the sidebar
      // is narrower than the panel on some layouts and an unclamped left
      // would push it half off the right edge of the window.
      const panelWidth = panelRef.current?.offsetWidth ?? 352;
      const left = Math.min(box.left, window.innerWidth - panelWidth - 8);
      setPosition({ top: box.bottom + 8, left: Math.max(8, left) });
    };
    place();
    // Re-measure rather than close on scroll or resize: the panel is anchored to
    // a sticky header, so it should follow it rather than vanish.
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [anchorRef]);

  // Click-away and Escape both close it. A popover that can only be dismissed by
  // clicking the button again is a popover people leave open by accident.
  useEffect(() => {
    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (panelRef.current?.contains(target)) return;
      // The trigger toggles on its own click; closing here as well would reopen
      // and immediately close it.
      if ((target as HTMLElement).closest?.('[data-notifications-trigger]')) return;
      onClose();
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [onClose]);

  if (!position) return null;

  return createPortal(
    <div
      ref={panelRef}
      role="dialog"
      aria-label="Notifications"
      style={{ top: position.top, left: position.left }}
      /* `.card` rather than a hand-rolled shadow-2xl: this genuinely
         floats above the page, and the library shadow is tuned per theme
         where a flat 2xl is the same weight in both. */
      className="card fixed z-50 w-[22rem] overflow-hidden"
    >
      <div className="flex items-center justify-between border-b border-border/70 px-3 py-2">
        <span className="text-[13px] font-medium text-fg">Notifications</span>
        {sessions.length > 0 && (
          <button
            type="button"
            onClick={onDismissAll}
            className="text-[12px] text-fg-subtle hover:text-fg"
          >
            Clear all
          </button>
        )}
      </div>

      {sessions.length === 0 ? (
        // Saying "nothing needs you" is worth a line: an empty panel with no
        // words reads as something that failed to load.
        <p className="px-3 py-6 text-center text-[12px] text-fg-subtle">
          Nothing needs you right now.
        </p>
      ) : (
        <ul className="max-h-80 overflow-y-auto py-1">
          {sessions.map((session) => (
            <li key={session.sessionId}>
              <div className="group flex items-start gap-2 px-2 py-1.5 hover:bg-bg-subtle/60">
                <button
                  type="button"
                  onClick={() => {
                    onOpenSession(session.sessionId);
                    onClose();
                  }}
                  className="flex min-w-0 flex-1 items-start gap-2 text-left"
                >
                  <span className="pt-0.5">
                    <StateIndicator kind={kindFor(session.attention)} size={12} />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[13px] text-fg">
                      {sessionLabel(session)}
                    </span>
                    <span className="block truncate text-[12px] text-fg-subtle">
                      {describe(session.attention)}
                      {session.project ? ` · ${session.project}` : ''}
                    </span>
                  </span>
                </button>
                <button
                  type="button"
                  onClick={() => onDismiss(session.sessionId)}
                  aria-label={`Dismiss ${sessionLabel(session)}`}
                  title="Dismiss"
                  className="mt-0.5 shrink-0 rounded p-0.5 text-fg-subtle opacity-0 transition-opacity hover:text-fg focus:opacity-100 group-hover:opacity-100"
                >
                  <UIcon name="solar:close-circle-bold-duotone" size={14} aria-hidden />
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {/* The setting for how you are told, inside the thing that tells you. */}
      <div className="border-t border-border/70 px-3 py-2">
        <button
          type="button"
          onClick={onToggleNotify}
          aria-pressed={notifyOn}
          className="flex w-full items-center justify-between gap-2 text-left"
        >
          <span className="min-w-0">
            <span className="block text-[13px] text-fg">Desktop notifications</span>
            <span className="block text-[12px] text-fg-subtle">
              {notifyOn ? 'On, even when this tab is hidden' : 'Off'}
            </span>
          </span>
          {/* A drawn switch: the state has to be legible without reading. */}
          <span
            aria-hidden
            className={[
              'relative h-[18px] w-8 shrink-0 rounded-full transition-colors',
              notifyOn ? 'bg-brand-500' : 'bg-bg-muted',
            ].join(' ')}
          >
            <span
              className={[
                'absolute top-[2px] h-[14px] w-[14px] rounded-full bg-white transition-all',
                notifyOn ? 'left-[16px]' : 'left-[2px]',
              ].join(' ')}
            />
          </span>
        </button>
        {notifyError && <p className="mt-1 text-[12px] text-warning">{notifyError}</p>}
      </div>
    </div>,
    document.body,
  );
}
