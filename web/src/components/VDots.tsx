import { UIcon } from '@equal-work/ui';

/**
 * The "more" mark: three dots in a column. Solar has only the horizontal set, so this turns it a quarter. One component, so
 * every More button in the app is the same shape and a later change is made once.
 */
export function VDots({ size = 16, className = '' }: { size?: number; className?: string }) {
  return <UIcon name="solar:menu-dots-bold" size={size} className={`rotate-90 ${className}`} aria-hidden data-testid="vdots" />;
}
