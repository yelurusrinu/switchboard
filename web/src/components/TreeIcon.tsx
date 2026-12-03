import { UIcon } from '@equal-work/ui';

/**
 * Icons for the session tree.
 *
 * Text glyphs were the reason several rounds of "make it bigger" did not land: a
 * 15px "✕" character carries only about 8px of actual ink, is vertically
 * off-centre, and has different optical weight from a "+" at the same font size,
 * which is what made the pair look uneven.
 *
 * These are real vector icons from the Solar set bundled offline inside
 * @equal-work/ui, so they scale predictably and share one weight.
 */
export const ICONS = {
  add: 'solar:add-circle-bold-duotone',
  // A folder, not a generic plus. "New group" and "New session" sit side by
  // side in the sidebar, and two identical plus icons would make the pair
  // meaningless: what distinguishes them is what is being created.
  newGroup: 'solar:folder-with-files-bold-duotone',
  remove: 'solar:trash-bin-trash-bold-duotone',
  // The SAME glyph the sidebar header's "New session" uses. It was a chat
  // bubble here and a plus-circle there, for one action, so the control you
  // learned in the header was not the control you met on a group row.
  //
  // This does not collide with `newGroup`: the pair that must stay distinct is
  // session-vs-group, and that is still a plus against a folder. What was
  // wrong was the same thing drawn two ways.
  newSession: 'solar:add-circle-bold-duotone',
  rename: 'solar:pen-bold-duotone',
  archive: 'solar:archive-bold-duotone',
  // No undo/restore glyph in the bundled subset; 'inbox' reads as putting
  // something back into the list, which is exactly what restore does.
  restore: 'solar:inbox-bold-duotone',
  // The same glyph the session menu's "Share session" uses, so the control
  // learned in one place is recognisable in the other.
  share: 'solar:users-group-rounded-bold-duotone',
  // Leaving a container, not deleting anything. A folder glyph would read as
  // "move to a group" and the trash would read as destructive, where this only
  // takes the session out of the group it is filed under.
  ungroup: 'solar:logout-2-bold-duotone',
} as const;

export function TreeIcon({
  name,
  size = 18,
  className,
}: {
  name: keyof typeof ICONS;
  size?: number;
  className?: string;
}) {
  return <UIcon name={ICONS[name]} size={size} className={className} aria-hidden />;
}

/**
 * Disclosure triangle for expand and collapse.
 *
 * Drawn here rather than taken from the icon set. The Solar duotone arrows for
 * "right" and "down" are the same wedge at a different angle, wrapped in a faint
 * duotone backing shape, and at 18px the two states were reported as looking
 * identical. A solid triangle with no backing reads unambiguously: pointing right
 * means closed, pointing down means open, which is the convention every file tree
 * already uses.
 */
export function Disclosure({ open, size = 12 }: { open: boolean; size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 12 12"
      aria-hidden
      // The rotation is animated so the change of state is visible even to someone
      // who reads the two orientations as similar.
      style={{
        transform: open ? 'rotate(90deg)' : 'none',
        transition: 'transform 120ms ease',
      }}
    >
      <path d="M4 2.2 L9.2 6 L4 9.8 Z" fill="currentColor" />
    </svg>
  );
}
