import { createContext, useContext, type HTMLAttributes, type ReactNode, type Ref } from 'react';
import { UIcon } from '@equal-work/ui';

/**
 * The frame every pet card shares: the rounded card, its close button and its tail.
 *
 * The card is as tall as the pet's window allows (everything below the top edge, less the pet itself)
 * and the WHOLE of what is inside scrolls together: the message and the buttons under it. Before, only
 * the message had a scrollbar, so a long message left the buttons off to one side, and a tall widget
 * (a question with many options) was cut off at the card's edge with no way to reach the rest.
 *
 * The close button and the tail sit outside the scrolling part, so they stay put while it scrolls.
 */
export const PET_CARD_MAX_H = 'max-h-[calc(100vh-7rem)]';
const PET_CARD_MAX_H_WITH_BAR = 'max-h-[calc(100vh-9.25rem)]';

/**
 * Which side of the screen the pet is on. The shell opens cards toward the middle, so on the left of the screen they open
 * to the pet's right, and the tail (the little point toward the pet) has to be on the card's LEFT corner, not always on
 * its right. FloatingPet provides it; anywhere else (a card shown in a window of its own) it is the right side.
 */
export type PetSide = 'left' | 'right';
export const PetSideContext = createContext<PetSide>('right');

/**
 * A card drawn inside the pet's chat (as one of its messages) rather than floating beside the pet: no tail pointing at the pet,
 * and no height limit of its own, since the chat already scrolls.
 */
export const PetInChatContext = createContext(false);

/** The tail's place: a corner on the pet's side, in line with the pet's picture. */
export function tailClass(side: PetSide): string {
  return side === 'left' ? 'left-[22px]' : 'right-6';
}

export function PetCardShell({
  border = 'border-border/80',
  onClose,
  closeTestId,
  scrollRef,
  onCloseAll,
  closeAllCount,
  className = '',
  children,
  ...rest
}: {
  /** The border colour class. */
  border?: string;
  /** Shows a close button at the top right, which stays while the card scrolls. */
  onClose?: () => void;
  closeTestId?: string;
  /** The scrolling part, for a card that wants to scroll itself to a place. */
  scrollRef?: Ref<HTMLDivElement>;
  /** When several notifications are waiting: closes every one of them at once. Shown under the card, outside the scroll. */
  onCloseAll?: () => void;
  /** How many that would close, for the button's label. */
  closeAllCount?: number;
  className?: string;
  children: ReactNode;
} & Omit<HTMLAttributes<HTMLDivElement>, 'className' | 'children'>) {
  const side = useContext(PetSideContext);
  const inChat = useContext(PetInChatContext);
  return (
    <div
      data-tail={side}
      data-in-chat={inChat || undefined}
      className={`relative w-[19.5rem] max-w-full rounded-2xl border ${border} bg-bg-elevated/95 text-[12.5px] text-fg shadow-2xl backdrop-blur ${className}`}
      {...rest}
    >
      <div
        ref={scrollRef}
        // With the "Close all" bar under it the scrolling part is a little shorter, so the card as a whole still fits the window.
        className={`${inChat ? '' : onCloseAll ? PET_CARD_MAX_H_WITH_BAR : PET_CARD_MAX_H} overflow-y-auto overscroll-contain ${onCloseAll ? 'rounded-t-2xl' : 'rounded-2xl'} p-3`}
        data-testid="pet-card-scroll"
      >
        {children}
      </div>
      {onCloseAll && (
        <div className="flex justify-end rounded-b-2xl border-t border-border/60 px-3 py-1" data-testid="pet-close-all-bar">
          <button type="button" onClick={onCloseAll} className="rounded px-1.5 py-0.5 text-[11.5px] font-medium text-fg-subtle hover:bg-bg-muted hover:text-fg" data-testid="pet-close-all">
            Close all{closeAllCount && closeAllCount > 1 ? ` (${closeAllCount})` : ''}
          </button>
        </div>
      )}
      {onClose && (
        <button type="button" onClick={onClose} aria-label="Close" className="absolute right-2 top-2 grid h-5 w-5 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg" data-testid={closeTestId}>
          <UIcon name="solar:close-circle-linear" size={14} aria-hidden />
        </button>
      )}
      {!inChat && <span aria-hidden className={`absolute -bottom-1.5 ${tailClass(side)} h-3 w-3 rotate-45 border-b border-r border-border/80 bg-bg-elevated`} data-testid="pet-card-tail" />}
    </div>
  );
}
