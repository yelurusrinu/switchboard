import { Tooltip, UIcon } from '@equal-work/ui';

/**
 * The status filter, as three icon tabs rather than a dropdown.
 *
 * A dropdown for three mutually exclusive options costs two clicks to change
 * and hides the other two behind the first. These are the coarsest cut of the
 * list and they get looked at constantly, so they are worth the width: one
 * click, and the current one is visible without opening anything.
 *
 * Icon-only because the row also carries the create actions and the counts,
 * and three words would not fit a 320px sidebar. Each has a tooltip and an
 * accessible name, so the meaning is one hover or one screen reader away
 * rather than absent.
 *
 * Three, not five. The old dropdown listed Running and Needs attention
 * separately, which is a distinction the API makes and a person rarely does:
 * both mean "this one is live". They are one tab, and everything settled is
 * the other.
 */
export interface StatusTab {
  /** The filter key sent to the API. */
  key: string;
  label: string;
  icon: string;
}

export const STATUS_TABS: StatusTab[] = [
  { key: 'ALL', label: 'All sessions', icon: 'solar:list-bold-duotone' },
  {
    // Running and attention together: both are "happening now", and splitting
    // them made the user classify their own question before asking it.
    //
    // A bolt rather than a bell. The bell is already the titlebar's
    // notifications control a few pixels above, and this codebase has learned
    // once already that one glyph for two meanings is a bug worth a test:
    // CountChip asserts the old shared bell never comes back. A bolt also
    // says "live" rather than "you have mail", which is the actual sense here
    // since a running session with nothing to answer belongs in this tab too.
    //
    // Specifically a bolt and not one of Solar's pulse glyphs, which were
    // tried first and looked wrong for a reason only the browser showed: each
    // draws its trace inside a filled rounded-square plate, so the unselected
    // tab carried a solid block while the selected one was an outline, and
    // the glyph read as more selected than the selection did. The other two
    // tabs are plate-less, so this one has to be too.
    key: 'ACTIVE',
    label: 'Running or needs you',
    icon: 'solar:bolt-bold-duotone',
  },
  { key: 'OTHER', label: 'Everything settled', icon: 'solar:moon-sleep-bold-duotone' },
];

export function StatusTabs({
  value,
  onChange,
}: {
  value: string;
  onChange: (key: string) => void;
}) {
  return (
    <div
      role="tablist"
      aria-label="Filter sessions by status"
      /*
       * A segmented control, not three loose buttons.
       *
       * The track is inset and bordered so the group reads as one control with
       * three positions rather than as a row of unrelated icons: the border is
       * what says "these three are alternatives, and exactly one is on".
       *
       * The selected tab is a raised white pill. It carries the lift, so the
       * current state survives without relying on colour alone, which matters
       * because the difference between a duotone glyph at full and at muted
       * opacity is not much on its own.
       */
      className="inline-flex items-center gap-0.5 rounded-lg border border-border bg-bg-subtle p-[3px]"
    >
      {STATUS_TABS.map((tab) => {
        const selected = value === tab.key;
        return (
          <Tooltip key={tab.key} side="bottom" content={tab.label}>
            <button
              type="button"
              role="tab"
              aria-selected={selected}
              aria-label={tab.label}
              onClick={() => onChange(tab.key)}
              className={[
                'grid h-[22px] w-[30px] place-items-center rounded-md border transition-all duration-150',
                selected
                  ? // White pill, brand glyph, and a real border. The first
                    // attempt used only a shadow and a tint, and in the
                    // browser the selected tab was the faintest thing in the
                    // group: a duotone glyph carries enough weight of its own
                    // to out-shout a soft shadow, so the selection needs an
                    // edge to win.
                    //
                    // `brand-500`, not `brand`: there is no bare `brand` text
                    // token in this theme, so the first version of this line
                    // silently produced no colour at all. The class name
                    // looked plausible, compiled fine, and did nothing.
                    'border-border bg-bg text-brand-500 shadow-sm'
                  : // Transparent border to match, so nothing shifts by a
                    // pixel when selection moves. The hover only lightens, so
                    // it never looks like a second selection.
                    'border-transparent text-fg-subtle hover:bg-bg/60 hover:text-fg',
              ].join(' ')}
            >
              <UIcon name={tab.icon} size={15} aria-hidden />
            </button>
          </Tooltip>
        );
      })}
    </div>
  );
}
