import { Button, UIcon } from '@equal-work/ui';
import { StatusTabs } from './StatusTabs';
import { CountChip } from './CountChip';
import { StateIndicator } from './StateIndicator';

/**
 * What is in the list, and the two things you can add to it.
 *
 * This replaced a sentence: "1 running · 45 of 64 sessions in the last 3 days".
 * That line was doing three jobs at once and doing the important one badly:
 * the only number worth glancing at while working is how many agents are
 * running, and it sat mid-phrase behind a word that never changes.
 *
 * The counts use the same chips the group rows use, so a number in this pane
 * always looks like a number that means something, whichever row it is on. The
 * running chip is only drawn when something is running, because a permanent
 * zero is a thing the eye learns to skip.
 *
 * Filter left, counts right. The two sides are different kinds of thing:
 * what you are looking at, and how much of it there is.
 *
 * The create actions used to be on this row and have moved down beside the
 * Groups label, next to the other thing you can make. That freed the row for
 * the status tabs, which used to be a dropdown on a second row of their own,
 * and the sidebar header is now one row instead of two.
 */
export function SessionListHeader({
  running,
  shown,
  total,
  onLoadMore,
  status,
  onStatusChange,
  filters,
}: {
  /** Sessions working right now; the one number that changes on its own. */
  running: number;
  /** How many are listed. */
  shown: number;
  /**
   * How many match the current filters.
   *
   * The same number as `shown` unless the page limit is holding some back,
   * which is the only case where the pair means anything. It used to differ
   * routinely because the server counted rows it then filtered out, so the
   * sidebar advertised sessions that were never coming.
   */
  total: number;
  /** Present only when the page limit is actually holding rows back. */
  onLoadMore?: () => void;
  /** The current status tab. */
  status: string;
  onStatusChange: (key: string) => void;
  /**
   * The filter menu, rendered by the caller.
   *
   * Passed in rather than built here because it owns the time window and the
   * two visibility toggles, which are the caller's state. This row only
   * decides where it sits: beside the counts, because both describe the shape
   * of the list rather than the work in it.
   */
  filters?: React.ReactNode;
}) {
  return (
    <div className="flex items-center gap-1.5">
      {/* The coarse cut of the list: all, live, settled. */}
      <StatusTabs value={status} onChange={onStatusChange} />

      {/* Pushed right, so the counts read as a unit and the actions as another
          rather than as one row of unrelated controls. */}
      <span
        className="ml-auto flex min-w-0 items-center gap-1"
        // One label for the group. Read out piecemeal, "1" and "45" are two
        // numbers with no nouns attached to them.
        aria-label={`${running} running, ${shown} of ${total} sessions`}
      >
        {onLoadMore && (
          <Button size="sm" variant="ghost" onClick={onLoadMore}>
            <UIcon name="solar:alt-arrow-down-linear" size={14} aria-hidden />
            {total - shown} more
          </Button>
        )}
        {/* Only when something is running. A chip that reads 0 all day is one
            nobody looks at, which costs the moment it finally says 1. */}
        {running > 0 && (
          <CountChip
            count={running}
            tone="brand"
            label="running"
            icon={<StateIndicator kind="running" size={10} inheritColor />}
          />
        )}
        {/*
          Just what is listed. The "of 64" beside it was answering a question
          nobody had: the count of rows withheld by the page limit is already
          on the button that loads them, and stated twice it read as a target
          to reach rather than a fact.
        */}
        <CountChip count={shown} label="sessions listed" />
        {/* The filter menu sits with the counts because both are about the
            shape of the list. It used to be on the row below, which existed
            almost entirely to hold it. */}
        {filters}
      </span>
    </div>
  );
}
