import type { ReactNode } from 'react';

/**
 * A count chip for the session tree.
 *
 * The sidebar had three different treatments for what is fundamentally the same
 * thing: a bare number after a project folder, another bare number after a group,
 * and icon-plus-digit pairs for the running and attention counts. A bare digit
 * floating at the end of a row does not read as a count at all; it reads as a
 * stray character, and next to another one it is ambiguous which is which.
 *
 * One chip shape, used everywhere, so a number in this pane always looks like a
 * number that means something. The tone carries the kind, and an icon is added
 * where the kind is not obvious from position alone.
 *
 * Every chip states its meaning in words for assistive technology and on hover,
 * because a digit in a pill is otherwise unexplained.
 */

export type ChipTone = 'neutral' | 'brand' | 'warning';

const tones: Record<ChipTone, string> = {
  // The total is the quietest: it is context, present on nearly every row, and
  // the eye should skip it while scanning for the exceptions.
  neutral: 'bg-bg-muted/60 text-fg-subtle',
  brand: 'bg-brand-500/15 text-brand-300',
  warning: 'bg-warning/15 text-warning',
};

export function CountChip({
  count,
  tone = 'neutral',
  label,
  icon,
}: {
  count: number;
  tone?: ChipTone;
  /** What the number counts, e.g. "running". Announced and shown on hover. */
  label: string;
  icon?: ReactNode;
}) {
  return (
    <span
      // min-w and centring keep single and double digit chips the same shape, so
      // a column of them does not jitter.
      className={[
        'inline-flex h-[18px] min-w-[18px] shrink-0 items-center justify-center gap-0.5 rounded-full px-1.5',
        'text-[12px] font-medium tabular-nums',
        tones[tone],
      ].join(' ')}
      title={`${count} ${label}`}
    >
      {icon}
      {count}
      <span className="sr-only">{label}</span>
    </span>
  );
}
