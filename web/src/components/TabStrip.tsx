import { useEffect, useRef, useState, type DragEvent, type MouseEvent } from 'react';
import { Tooltip, UIcon } from '@equal-work/ui';
import type { Loop, SessionSummary } from '../lib/api';
import { HOME, type TabsState, isLoopKey, loopIdOfKey, parseTabKey, tabOrder } from '../lib/tabs';
import { PAGE_META } from './SessionPage';
import { StateIcon, AttentionIcon, sessionLabel } from './StateBadge';
import { RuntimeIcon } from './RuntimeIcon';

/**
 * The tab strip above the session pane (ROADMAP T1).
 *
 * Home first and fixed; then pinned tabs in their order; then the preview tab,
 * in italics, which the next session you open replaces. Each tab carries the
 * same live state as the sidebar row (running spinner, needs-you dot, error),
 * which is what lets several pinned tabs be watched without opening them.
 *
 * Only presentation and gestures live here; every rule is in lib/tabs.ts.
 */
export function TabStrip({
  tabs,
  sessionsById,
  loopsById,
  onActivate,
  onClose,
  onTogglePin,
  onMove,
  onContextMenu,
}: {
  tabs: TabsState;
  sessionsById: Map<string, SessionSummary>;
  /** Loops by id, for the name and state on a loop's tab. */
  loopsById?: Map<string, Loop>;
  onActivate: (key: string) => void;
  onClose: (id: string) => void;
  onTogglePin: (id: string) => void;
  onMove: (id: string, toIndex: number) => void;
  /** Right-click on a tab: the session's actions (T7 moved them off the header). */
  onContextMenu?: (id: string, at: { x: number; y: number }) => void;
}) {
  const order = tabOrder(tabs);
  const dragging = useRef<string | null>(null);
  const [dropAt, setDropAt] = useState<number | null>(null);
  const strip = useRef<HTMLDivElement>(null);

  // With many tabs open the strip overflows. A mouse wheel only moves
  // vertically, so turn it into sideways travel. A trackpad's own horizontal
  // swipe (deltaX) is left alone.
  useEffect(() => {
    const el = strip.current;
    if (!el) return;
    const onWheel = (event: WheelEvent) => {
      if (el.scrollWidth <= el.clientWidth) return;
      if (Math.abs(event.deltaY) <= Math.abs(event.deltaX)) return;
      el.scrollLeft += event.deltaY;
      event.preventDefault();
    };
    el.addEventListener('wheel', onWheel, { passive: false });
    return () => el.removeEventListener('wheel', onWheel);
  }, []);

  // Activating a tab (a click in the sidebar, a shortcut) must bring it on screen.
  useEffect(() => {
    const active = strip.current?.querySelector<HTMLElement>('[aria-selected="true"]');
    active?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
  }, [tabs.active]);

  const onDragStart = (id: string) => (event: DragEvent) => {
    dragging.current = id;
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', id);
  };
  const onDragOver = (index: number) => (event: DragEvent) => {
    if (!dragging.current) return;
    event.preventDefault();
    const box = (event.currentTarget as HTMLElement).getBoundingClientRect();
    setDropAt(event.clientX < box.left + box.width / 2 ? index : index + 1);
  };
  const onDrop = (event: DragEvent) => {
    event.preventDefault();
    const id = dragging.current;
    dragging.current = null;
    if (id && dropAt !== null) {
      const from = tabs.pinned.indexOf(id);
      // Dropping past the pinned block pins at the end; a preview dragged in
      // is pinned where it lands.
      const target = Math.min(dropAt, tabs.pinned.length);
      onMove(id, from >= 0 && from < target ? target - 1 : target);
    }
    setDropAt(null);
  };

  return (
    <div
      role="tablist"
      aria-label="Open sessions"
      data-testid="tab-strip"
      ref={strip}
      onDragLeave={(event) => {
        if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node)) setDropAt(null);
      }}
      className="tab-strip flex min-w-0 shrink-0 items-end gap-0.5 overflow-x-auto border-b border-border/70 px-2 pt-1.5"
    >
      <Tab
        active={tabs.active === HOME}
        onClick={() => onActivate(HOME)}
        label="Home"
        title="Home: everything at a glance  ⌘1"
        icon={<UIcon name="solar:home-2-bold-duotone" size={14} aria-hidden />}
        testId="tab-home"
      />
      {order.map((id, index) => {
        const { sessionId, page } = parseTabKey(id);
        const loop = isLoopKey(id) ? loopsById?.get(loopIdOfKey(id)) : undefined;
        const session = sessionsById.get(sessionId);
        const pinned = tabs.pinned.includes(id);
        const name = isLoopKey(id) ? (loop?.name ?? 'Loop') : session ? sessionLabel(session) : shortId(sessionId);
        // A page tab names both, page first so it survives truncation (T3).
        const label = page ? `${PAGE_META[page].title} · ${name}` : name;
        const number = index + 2;
        return (
          <div
            key={id}
            className="relative flex"
            onDragOver={onDragOver(index)}
            onDrop={onDrop}
          >
            {dropAt === index && <DropMarker side="left" />}
            <Tab
              active={tabs.active === id}
              preview={!pinned}
              draggable
              onDragStart={onDragStart(id)}
              onClick={() => onActivate(id)}
              onDoubleClick={() => onTogglePin(id)}
              onMiddleClick={() => onClose(id)}
              onContextMenu={(event) => {
                if (!onContextMenu) return;
                event.preventDefault();
                onActivate(id);
                onContextMenu(id, { x: event.clientX, y: event.clientY });
              }}
              label={label}
              title={`${label}${pinned ? '' : ' (preview: double-click to keep)'}${number <= 9 ? `  ⌘${number}` : ''}`}
              testId={pinned ? 'tab-pinned' : 'tab-preview'}
              sessionId={id}
              icon={
                isLoopKey(id) ? (
                  <UIcon name="solar:refresh-circle-bold-duotone" size={13} className={loop && (loop.state === 'needs_approval' || loop.state === 'needs_you' || loop.state === 'max_rounds') ? 'text-warning' : 'text-fg-muted'} aria-hidden />
                ) : page ? (
                  <UIcon name={PAGE_META[page].icon} size={13} className="text-fg-muted" aria-hidden />
                ) : session ? (
                  <span className="flex items-center gap-1">
                    <StateIcon state={session.state} stateSource={session.stateSource} size={12} />
                    {session.runtime && session.runtime !== 'jcode' && (
                      <RuntimeIcon runtime={session.runtime} size={12} />
                    )}
                  </span>
                ) : (
                  <UIcon name="solar:chat-round-dots-linear" size={13} aria-hidden />
                )
              }
              trailing={
                <>
                  {!page && (session?.attention?.length ?? 0) > 0 && <AttentionIcon reasons={session?.attention} size={10} />}
                  <Tooltip content={pinned ? 'Unpin  ⌘P' : 'Keep open  ⌘P'} side="bottom">
                    <button
                      type="button"
                      aria-label={pinned ? `Unpin ${label}` : `Pin ${label}`}
                      aria-pressed={pinned}
                      onClick={(event) => {
                        event.stopPropagation();
                        onTogglePin(id);
                      }}
                      className={[
                        'grid h-4 w-4 place-items-center rounded transition-colors hover:bg-bg-muted',
                        pinned ? 'text-fg-muted' : 'text-fg-subtle opacity-0 group-hover:opacity-100',
                      ].join(' ')}
                    >
                      <UIcon name={pinned ? 'solar:pin-bold' : 'solar:pin-linear'} size={11} aria-hidden />
                    </button>
                  </Tooltip>
                  <Tooltip content="Close  ⌘W" side="bottom">
                    <button
                      type="button"
                      aria-label={`Close ${label}`}
                      onClick={(event) => {
                        event.stopPropagation();
                        onClose(id);
                      }}
                      className="grid h-4 w-4 place-items-center rounded text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg"
                    >
                      <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
                    </button>
                  </Tooltip>
                </>
              }
            />
            {dropAt === index + 1 && index === order.length - 1 && <DropMarker side="right" />}
          </div>
        );
      })}
    </div>
  );
}

function DropMarker({ side }: { side: 'left' | 'right' }) {
  return (
    <span
      aria-hidden
      className={`pointer-events-none absolute top-1 bottom-1 z-10 w-0.5 rounded bg-brand-400 ${side === 'left' ? '-left-0.5' : '-right-0.5'}`}
    />
  );
}

function Tab({
  active,
  preview,
  label,
  title,
  icon,
  trailing,
  onClick,
  onDoubleClick,
  onMiddleClick,
  onContextMenu,
  draggable,
  onDragStart,
  testId,
  sessionId,
}: {
  active: boolean;
  preview?: boolean;
  label: string;
  title: string;
  icon?: React.ReactNode;
  trailing?: React.ReactNode;
  onClick: () => void;
  onDoubleClick?: () => void;
  onMiddleClick?: () => void;
  onContextMenu?: (event: MouseEvent) => void;
  draggable?: boolean;
  onDragStart?: (event: DragEvent) => void;
  testId: string;
  sessionId?: string;
}) {
  return (
    <div
      role="tab"
      aria-selected={active}
      tabIndex={active ? 0 : -1}
      title={title}
      data-testid={testId}
      data-session-tab={sessionId}
      draggable={draggable}
      onDragStart={onDragStart}
      onClick={onClick}
      onDoubleClick={onDoubleClick}
      onAuxClick={(event) => {
        if (event.button === 1 && onMiddleClick) {
          event.preventDefault();
          onMiddleClick();
        }
      }}
      onKeyDown={(event) => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          onClick();
        }
      }}
      onContextMenu={onContextMenu}
      className={[
        // A readable minimum, and a cap so one long name cannot take the strip.
        'group flex h-8 min-w-[7.5rem] max-w-[14rem] cursor-default select-none items-center gap-1.5 rounded-t-lg border border-b-0 px-2.5 text-[12.5px] transition-colors',
        active
          ? 'border-border/80 bg-bg-subtle/80 text-fg'
          : 'border-transparent text-fg-muted hover:bg-bg-subtle/40 hover:text-fg',
      ].join(' ')}
    >
      {icon && <span className="flex shrink-0 items-center">{icon}</span>}
      <span className={`min-w-0 flex-1 truncate ${preview ? 'italic' : ''}`}>{label}</span>
      {trailing && <span className="flex shrink-0 items-center gap-0.5">{trailing}</span>}
    </div>
  );
}

function shortId(id: string): string {
  const parts = id.split('_');
  return parts.length > 1 ? parts[1] : id.slice(0, 10);
}
