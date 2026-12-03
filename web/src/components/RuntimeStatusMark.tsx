import { Tooltip, UIcon } from '@equal-work/ui';

/**
 * Whether a runtime is ready, as a mark rather than a sentence.
 *
 * These used to be `Chip`s reading "Connected" / "Not set up". Once there is a
 * row per runtime and a row per provider, that is a column of repeated words
 * where the only thing being asked is "is this one fine". A tick or a cross
 * answers it at a glance, and the tooltip carries the sentence for anyone who
 * wants it.
 *
 * The tooltip is not the only copy of that sentence: it is also the mark's
 * accessible name, because a tooltip that appears on hover is unreachable by
 * touch and by keyboard-only reading. Colour is likewise never the only
 * signal — tick, cross and dash are three different shapes.
 */
export function RuntimeStatusMark({
  state,
  detail,
  size = 16,
  /**
   * Take the surrounding text's colour instead of the state's.
   *
   * For the selected tab, which is white on a filled brand pill: a green tick
   * there is green on green and the mark all but disappears. Safe to do
   * because colour was never carrying the meaning on its own — tick, cross and
   * dash are three different shapes, and the name says it in words.
   */
  inheritColor = false,
}: {
  state: 'ready' | 'blocked' | 'absent' | 'checking';
  /** The whole sentence, e.g. "Signed in as you@example.com". */
  detail: string;
  size?: number;
  inheritColor?: boolean;
}) {
  const icon =
    state === 'ready'
      ? 'solar:check-circle-bold'
      : state === 'blocked'
        ? 'solar:close-circle-bold'
        : state === 'checking'
          ? 'solar:hourglass-line-duotone'
          : 'solar:minus-circle-linear';
  const tone = inheritColor
    ? 'text-current'
    : state === 'ready'
      ? 'text-success'
      : state === 'blocked'
        ? 'text-danger'
        : 'text-fg-subtle';

  return (
    <Tooltip content={detail}>
      <span
        role="img"
        aria-label={detail}
        data-status={state}
        className={`inline-flex shrink-0 items-center ${tone}`}
      >
        <UIcon name={icon} size={size} aria-hidden />
      </span>
    </Tooltip>
  );
}
