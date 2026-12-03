import { Spinner, StatusPill } from '@equal-work/ui';
import type { SessionSummary } from '../lib/api';
import { AttentionIcon, formatBytes, RuntimeMark, sessionLabel, StateIcon } from './StateBadge';
import { SESSION_MIME } from './GroupTree';
import { TreeIcon } from './TreeIcon';

/** One icon button on a session row. Sized to clear the 24px pointer minimum. */
const ROW_ICON_BUTTON =
  'grid h-7 w-7 place-items-center rounded text-fg-muted transition-colors ' +
  'hover:bg-bg-muted hover:text-fg focus:outline-none focus:ring-2 focus:ring-brand-500/40';

interface Props {
  sessions: SessionSummary[];
  selectedId: string | null;
  onSelect: (id: string) => void;
  loading: boolean;
  hasMore: boolean;
  onLoadMore: () => void;
  loadingMore: boolean;
  /** Forwarded to each row so search results offer the same actions as the tree. */
  onRename?: (session: SessionSummary) => void;
  onArchive?: (session: SessionSummary) => void;
  /**
   * Take the session out of its group.
   *
   * Passed only for rows that are actually in one, so the control is absent
   * rather than disabled where it would do nothing.
   */
  onUngroup?: (session: SessionSummary) => void;
  onRestore?: (session: SessionSummary) => void;
  /** Forwarded to each row, but only where `canShare` says so. */
  onShare?: (session: SessionSummary) => void;
  /**
   * Which rows may be shared.
   *
   * A predicate rather than a boolean, because the list holds many sessions
   * and ownership is per session: only the creator may share, and the server
   * answers 404 to anyone else. Absent means none of them.
   */
  canShare?: (session: SessionSummary) => boolean;
  /** Forwarded to each row; set where the container already names the project. */
  hideProject?: boolean;
}

/**
 * One session row, draggable onto a group.
 *
 * Exported because the group tree renders rows inside groups, and both places
 * must produce the same drag payload.
 *
 * The row is a div wrapping a button rather than one big button, because it now
 * carries its own actions menu, and a button nested inside a button is invalid
 * HTML that browsers resolve by dropping the inner control.
 */
export function SessionRow({
  session,
  selected,
  onSelect,
  onRename,
  onArchive,
  onUngroup,
  onRestore,
  onShare,
  hideProject = false,
}: {
  session: SessionSummary;
  selected: boolean;
  onSelect: (id: string) => void;
  /** Omitted where actions are not wanted; the row then renders without a menu. */
  onRename?: (session: SessionSummary) => void;
  onArchive?: (session: SessionSummary) => void;
  /**
   * Take the session out of its group.
   *
   * Passed only for rows that are actually in one, so the control is absent
   * rather than disabled where it would do nothing.
   */
  onUngroup?: (session: SessionSummary) => void;
  onRestore?: (session: SessionSummary) => void;
  /**
   * Share a session, the same action the session menu offers.
   *
   * Absent where the viewer does not own the session: the server answers 404
   * to anyone else, so the button would open a dialog that could only show an
   * error.
   */
  onShare?: (session: SessionSummary) => void;
  /**
   * Set inside a project folder, where the heading already names the project and
   * repeating it costs a line on every row.
   */
  hideProject?: boolean;
}) {
  const needsAttention = (session.attention?.length ?? 0) > 0;
  const hasActions = Boolean(onRename || onArchive || onRestore || onShare || onUngroup);

  // Inside a project folder with no model reported, there is nothing left to put
  // on a second line, and an empty one still costs a row's worth of height down a
  // long list. So the line is rendered only when it carries something.
  const showProject = !hideProject && Boolean(session.project);
  // Attention is an icon on the title line now, so it no longer forces a second
  // line into existence on its own.
  const hasMetaLine = session.archived || showProject || Boolean(session.model);

  return (
    <div
      role="listitem"
      draggable
      onDragStart={(event) => {
        // The MIME type identifies the payload kind, which is all a drop target
        // can inspect during dragover.
        event.dataTransfer.setData(SESSION_MIME, session.sessionId);
        event.dataTransfer.effectAllowed = 'move';
      }}
      data-session-row={session.sessionId}
      // Selection lives on the row, not the inner button: this element is what a
      // screen reader announces as the row, and what tests treat as clickable.
      aria-current={selected}
      onClick={() => onSelect(session.sessionId)}
      className={[
        // A selected row gets a left rail rather than a full outline: it marks
        // the row without drawing a box inside a box, and it survives the row
        // being dense.
        'group relative cursor-grab rounded-lg border px-2.5 py-1.5 transition-all active:cursor-grabbing',
        selected
          ? 'border-brand-500/30 bg-brand-500/10 shadow-sm shadow-brand-500/5 before:absolute before:inset-y-1.5 before:left-0 before:w-0.5 before:rounded-full before:bg-brand-400'
          : 'border-transparent hover:bg-bg-subtle/60',
      ].join(' ')}
    >
      {hasActions ? (
        // Direct icon buttons rather than a menu: a handful of actions do not
        // justify the extra click, and an icon matches the tree's controls.
        // Revealed on hover or focus so a long list stays quiet, but always in
        // the tab order.
        <div
          // The row itself is clickable, so a click here must not bubble up and
          // select the session, which would navigate away from the row.
          onClick={(event) => event.stopPropagation()}
          // Overlaid on its own backdrop rather than given a reserved gutter. A
          // permanent 56px gutter for controls that only appear on hover was
          // truncating session names at half the pane's width; the backdrop is
          // what keeps the text underneath from showing through.
          className="absolute right-1 top-1 z-10 flex items-center gap-0.5 rounded-md bg-bg-subtle pl-1 opacity-0 shadow-sm transition-opacity focus-within:opacity-100 group-hover:opacity-100"
        >
          {onShare ? (
            <button
              type="button"
              onClick={() => onShare(session)}
              aria-label={`Share ${sessionLabel(session)}`}
              title="Share"
              className={ROW_ICON_BUTTON}
            >
              <TreeIcon name="share" size={14} />
            </button>
          ) : null}
          {onRename ? (
            <button
              type="button"
              onClick={() => onRename(session)}
              aria-label={`Rename ${sessionLabel(session)}`}
              title="Rename"
              className={ROW_ICON_BUTTON}
            >
              <TreeIcon name="rename" size={14} />
            </button>
          ) : null}
          {/* Only where it applies. Ungrouping a session that is not in a
              group is a no-op, and a control that does nothing teaches
              nothing. Dragging to the "remove from group" strip did this
              already, but a drag target is invisible until you are already
              dragging, which is a poor way to discover an action. */}
          {onUngroup ? (
            <button
              type="button"
              onClick={() => onUngroup(session)}
              aria-label={`Move ${sessionLabel(session)} out of its group`}
              title="Move out of group"
              className={ROW_ICON_BUTTON}
            >
              <TreeIcon name="ungroup" size={14} />
            </button>
          ) : null}
          {session.archived && onRestore ? (
            <button
              type="button"
              onClick={() => onRestore(session)}
              aria-label={`Restore ${sessionLabel(session)}`}
              title="Restore"
              className={ROW_ICON_BUTTON}
            >
              <TreeIcon name="restore" size={14} />
            </button>
          ) : onArchive ? (
            <button
              type="button"
              onClick={() => onArchive(session)}
              aria-label={`Archive ${sessionLabel(session)}`}
              title="Archive"
              className={`${ROW_ICON_BUTTON} hover:text-danger`}
            >
              <TreeIcon name="archive" size={14} />
            </button>
          ) : null}
        </div>
      ) : null}

      {/* A real button so the row is keyboard-reachable. The click handler on the
          wrapper covers pointer input, and this one covers Enter and Space. */}
      <button
        type="button"
        onClick={(event) => {
          // The wrapper already handles this click; without stopping it here the
          // selection callback would fire twice per click.
          event.stopPropagation();
          onSelect(session.sessionId);
        }}
        className="block w-full text-left"
      >
        {/* Two lines, not three. The state badge used to own a line of its own,
            which cost roughly a third of every row for one short word; it now sits
            beside the name it describes. The name still truncates rather than
            wrapping, so row height stays constant down a long list. */}
        {/* A fixed indicator gutter and a text column beside it.
            The metadata line lives inside the text column, so it aligns under the
            name automatically. A hand-tuned left padding was wrong the moment a
            row showed the attention icon as well, since the gutter is then two
            icons wide rather than one. */}
        <div className="flex min-w-0 items-start gap-1.5">
          {/* Icons, not worded pills: down a list of hundreds the word "Idle" is
              repeated noise, and a shape answers "which of these is different"
              faster. Each still carries its word for hover and screen readers. */}
          <span className="flex shrink-0 items-center pt-0.5">
            <StateIcon
              state={session.state}
              rawStatus={session.rawStatus}
              stateSource={session.stateSource}
            />
          </span>

          <div className="min-w-0 flex-1">
            <div className="flex min-w-0 items-center gap-1.5">
              {/* Named for tests: badge placement is about where this sits
                  relative to the icons, and a class-based guess at "the name"
                  picks up whichever span happens to look similar. */}
              <span
                data-session-name
                className="min-w-0 flex-1 truncate text-[13px] text-fg"
              >
                {sessionLabel(session)}
              </span>
              {/* Beside the name, not in the state gutter: which agent runs a
                  session is independent of whether it is working, and the
                  gutter stays one column with one meaning. */}
              <RuntimeMark runtime={session.runtime} />
              {/* Attention sits after the name, not before it.

                  The left gutter now answers one question only, "is this one
                  working", which is the question you scan a list for and the
                  only one whose answer every row has. Errors and requests for
                  input are exceptions: putting them in the same gutter made its
                  width vary per row, so names started at different places down
                  the list and the column stopped being scannable. */}
              {needsAttention && (
                <span className="flex shrink-0 items-center">
                  <AttentionIcon reasons={session.attention} />
                </span>
              )}
              {/* Transcript size rides here rather than owning a line. It is a
                  secondary fact, so it is muted and never pushes the name around. */}
              {!hasMetaLine && (
                <span className="shrink-0 text-[12px] tabular-nums text-fg-muted">
                  {formatBytes(session.transcriptBytes)}
                </span>
              )}
            </div>

            {/* Metadata: project, model, and transcript size. */}
            {hasMetaLine && (
              <div className="mt-0.5 flex items-center gap-1.5 text-[12px] text-fg-subtle">
                {session.archived ? (
                  <StatusPill tone="neutral" size="sm" className="text-[12px]">
                    Archived
                  </StatusPill>
                ) : null}
                {showProject && <span className="truncate">{session.project}</span>}
                {session.model && (
                  <>
                    {showProject && <span aria-hidden>·</span>}
                    <span className="truncate">{session.model}</span>
                  </>
                )}
                <span className="ml-auto shrink-0 tabular-nums">
                  {formatBytes(session.transcriptBytes)}
                </span>
              </div>
            )}

          </div>
        </div>
      </button>
    </div>
  );
}

export function SessionList({
  sessions,
  selectedId,
  onSelect,
  loading,
  hasMore,
  onLoadMore,
  loadingMore,
  onRename,
  onArchive,
  onUngroup,
  onRestore,
  onShare,
  canShare,
  hideProject,
}: Props) {
  if (loading) {
    return (
      <div className="flex justify-center py-8">
        <Spinner size="sm" label="Loading sessions" />
      </div>
    );
  }

  if (!sessions.length) {
    return <p className="px-2 py-6 text-center text-sm text-fg-muted">No sessions match these filters.</p>;
  }

  return (
    <div className="space-y-1" role="list">
      {sessions.map((session) => (
        <SessionRow
          key={session.sessionId}
          session={session}
          selected={session.sessionId === selectedId}
          onSelect={onSelect}
          onRename={onRename}
          onShare={onShare && (!canShare || canShare(session)) ? onShare : undefined}
          onArchive={onArchive}
          onUngroup={onUngroup}
          onRestore={onRestore}
          hideProject={hideProject}
        />
      ))}

      {hasMore && (
        <button
          type="button"
          onClick={onLoadMore}
          disabled={loadingMore}
          className="btn-elevated mt-2 w-full rounded-lg border border-border bg-bg-subtle/60 py-2 text-xs text-fg-muted transition-colors hover:bg-bg-muted"
        >
          {loadingMore ? 'Loading…' : 'Load more sessions'}
        </button>
      )}
    </div>
  );
}
