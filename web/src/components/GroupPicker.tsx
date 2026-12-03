import { useState } from 'react';
import { Dropdown, Input, UIcon } from '@equal-work/ui';
import type { Group } from '../lib/api';

/**
 * Where a new session will be filed.
 *
 * The dialog used to have no such control. Opened from a group's row it filed
 * the session there and said so in its title; opened from the sidebar header
 * it filed the session nowhere, and there was no way to say otherwise without
 * closing it, finding the group and starting again. The destination was
 * decided by which button you happened to press.
 *
 * A dropdown makes it a choice, and pre-selects whichever group you came from
 * so arriving that way still means what it did.
 *
 * "New group" lives in the same list rather than beside it as a second button.
 * Creating a group is not a different kind of act here, it is one more answer
 * to "where does this go", and the moment you want it is the moment you have
 * opened this list and found nothing that fits.
 */

/** The value standing for "no group", which is a real destination, not absence. */
export const NO_GROUP = '__none__';
/** The value that turns the row into a name field rather than selecting a group. */
const NEW_GROUP = '__new__';

/** Every group in the tree, flattened, with nesting shown by indent. */
function flatten(groups: Group[], depth = 0): { id: string; name: string; depth: number }[] {
  return groups.flatMap((group) => [
    { id: group.id, name: group.name, depth },
    ...flatten(group.children ?? [], depth + 1),
  ]);
}

export function GroupPicker({
  groups,
  value,
  onChange,
  newGroupName,
  onNewGroupNameChange,
}: {
  groups: Group[];
  /** A group id, or NO_GROUP. */
  value: string;
  onChange: (value: string) => void;
  /**
   * The name typed for a group that does not exist yet, or null when an
   * existing group is selected.
   *
   * Held by the caller rather than here because the caller is what creates the
   * group, and a name this component owned would have to be read back out of
   * it at submit time.
   */
  newGroupName: string | null;
  onNewGroupNameChange: (name: string | null) => void;
}) {
  const [flat] = useState(() => flatten(groups));

  const options = [
    {
      value: NO_GROUP,
      label: 'No group',
      icon: <UIcon name="solar:folder-open-bold-duotone" size={14} aria-hidden />,
    },
    ...flat.map((group) => ({
      value: group.id,
      // Indent rather than a path, because a group's own name is what you are
      // looking for and "A / B / C" buries it at the end of a line.
      label: (
        <span style={{ paddingLeft: group.depth * 12 }} className="block truncate">
          {group.name}
        </span>
      ),
      icon: <UIcon name="solar:folder-with-files-bold-duotone" size={14} aria-hidden />,
    })),
    {
      value: NEW_GROUP,
      label: 'New group…',
      icon: <UIcon name="solar:add-circle-bold-duotone" size={14} aria-hidden />,
    },
  ];

  const creating = newGroupName !== null;

  return (
    <div className="space-y-2">
      <label className="block text-[13px] font-medium text-fg" htmlFor="session-group">
        Group
      </label>
      <Dropdown
        className="w-full"
        triggerSize="md"
        align="start"
        // While naming a new group the trigger has to keep showing that row, or
        // it would fall back to whatever was selected before and the name field
        // below would look like it belonged to that group instead.
        value={creating ? NEW_GROUP : value}
        onChange={(next) => {
          if (next === NEW_GROUP) {
            onNewGroupNameChange('');
            return;
          }
          onNewGroupNameChange(null);
          onChange(next);
        }}
        options={options}
        // Long lists of groups are the normal case here, and scanning is what
        // the search box removes.
        searchable={flat.length > 8}
      />

      {creating && (
        <div className="flex items-center gap-2">
          <Input
            id="session-group"
            autoFocus
            value={newGroupName}
            onChange={(event) => onNewGroupNameChange(event.target.value)}
            placeholder="Group name"
            aria-label="New group name"
            className="flex-1"
          />
          {/* A way back out. Picking "New group…" by accident otherwise leaves
              the dialog demanding a name for a group you never wanted. */}
          <button
            type="button"
            onClick={() => onNewGroupNameChange(null)}
            className="rounded px-2 py-1 text-[12px] text-fg-muted transition-colors hover:bg-bg-subtle/60 hover:text-fg"
          >
            Cancel
          </button>
        </div>
      )}
    </div>
  );
}
