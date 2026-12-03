import { IconDropdown, UIcon } from '@equal-work/ui';

/**
 * Everything that shapes the list, behind one icon.
 *
 * This used to be a row of its own: two dropdowns and a menu, sitting above a
 * second row that held the create actions and the counts. Two rows of controls
 * over a list that is itself the point of the pane.
 *
 * What was on the row and where it went:
 *
 * - Status became icon tabs in the header row, because it is switched often
 *   and is worth the width.
 * - The time window came in here, because it is set once and then lived with.
 *   It keeps its labels as menu items, and the chosen one is ticked, so the
 *   current window is still readable without guessing from the list.
 * - The two visibility toggles were already here.
 *
 * The items name the action rather than the state ("Show archived sessions"),
 * since the item itself is the state's only control.
 *
 * The trigger carries a dot whenever a filter is actually withholding rows or
 * reaching outside the default. A filter you cannot see is how a user comes to
 * believe sessions have gone missing, and that risk went up when the window
 * moved into a menu. There was a summary line here meant to carry that
 * warning, but nothing ever passed it a value, so it had never once rendered:
 * a dot that is wired up beats a sentence that is not.
 */
interface Props<R extends number> {
  windows: readonly { key: R; label: string }[];
  sinceHours: R;
  onSinceChange: (value: R) => void;
  showEmpty: boolean;
  onShowEmptyChange: (value: boolean) => void;
  showArchived: boolean;
  onShowArchivedChange: (value: boolean) => void;
}

export function SidebarFilters<R extends number>({
  windows,
  sinceHours,
  onSinceChange,
  showEmpty,
  onShowEmptyChange,
  showArchived,
  onShowArchivedChange,
}: Props<R>) {
  // "All time" is the default and hides nothing, so only a bounded window
  // counts as narrowing. The two toggles widen rather than narrow, but they
  // equally mean the list is not showing what it usually would.
  const narrowed = sinceHours > 0 || showEmpty || showArchived;
  return (
    <IconDropdown
      align="end"
      ariaLabel={narrowed ? 'Filters (active)' : 'Filters'}
      icon={
        <span className="relative inline-flex">
          <UIcon name="solar:tuning-2-bold-duotone" size={16} />
          {narrowed && (
            <span
              className="absolute -right-0.5 -top-0.5 h-1.5 w-1.5 rounded-full bg-brand"
              aria-hidden
            />
          )}
        </span>
      }
      items={[
        ...windows.map((option) => ({
          label: option.label,
          // A tick on the current window, blank space on the others, so the
          // labels stay aligned and the chosen one is found by scanning one
          // column rather than reading every line.
          icon:
            option.key === sinceHours ? (
              <UIcon name="solar:check-circle-bold-duotone" size={15} aria-hidden />
            ) : (
              <span className="inline-block h-[15px] w-[15px]" aria-hidden />
            ),
          onClick: () => onSinceChange(option.key),
        })),
        {
          label: showEmpty ? 'Hide never-used sessions' : 'Show never-used sessions',
          // The eye states which way the toggle will go, matching the words
          // rather than repeating them.
          icon: (
            <UIcon
              name={showEmpty ? 'solar:eye-closed-bold-duotone' : 'solar:eye-bold-duotone'}
              size={15}
              aria-hidden
            />
          ),
          onClick: () => onShowEmptyChange(!showEmpty),
        },
        {
          label: showArchived ? 'Hide archived sessions' : 'Show archived sessions',
          icon: <UIcon name="solar:archive-bold-duotone" size={15} aria-hidden />,
          onClick: () => onShowArchivedChange(!showArchived),
        },
      ]}
    />
  );
}
