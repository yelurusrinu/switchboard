import { createContext, useContext, type ReactNode } from 'react';
import { UIcon } from '@equal-work/ui';

/**
 * The phone's back button, placed in a page's own title row.
 *
 * On a phone the folders, the list and the message are one pane at a time. The
 * way back used to be a "‹ Folders" or "‹ List" bar above the title, which
 * cost a row and a word. It is now an icon in the same row as the title: the
 * App provides what "back" does for the area on screen, and each page puts
 * <PhoneBack /> at the start of its header. Nothing renders off a phone, where
 * the folders are always beside the list.
 */
export interface PhoneBackAction {
  label: string;
  run: () => void;
}

const Ctx = createContext<PhoneBackAction | null>(null);

export function PhoneBackProvider({ back, children }: { back: PhoneBackAction | null; children: ReactNode }) {
  return <Ctx.Provider value={back}>{children}</Ctx.Provider>;
}

/** Icon-only back, for the start of a page's title row. Nothing when there is nowhere to go back to. */
export function PhoneBack({ back, className = '' }: { back?: PhoneBackAction | null; className?: string }) {
  const fromContext = useContext(Ctx);
  const b = back ?? fromContext;
  if (!b) return null;
  return (
    <button
      type="button"
      onClick={b.run}
      aria-label={b.label}
      title={b.label}
      className={`-ml-1 grid h-9 w-9 shrink-0 place-items-center rounded-full text-brand-400 active:bg-bg-muted ${className}`}
      data-testid="phone-back"
    >
      <UIcon name="solar:alt-arrow-left-linear" size={22} aria-hidden />
    </button>
  );
}
