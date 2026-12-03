import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, MarkdownView, UIcon } from '@equal-work/ui';
import { api, type PetBriefing } from '../lib/api';
import { sayInChat } from '../lib/petNotes';
import { PetCardShell } from './PetCardShell';
import { useInterrupt } from '../lib/interrupts';

/** How long a briefing stays up on its own before it counts as seen (it stays in the chat). */
const SHOW_MS = 3 * 60_000;
/** How often the pet looks for a new one. */
const LOOK_MS = 2 * 60_000;

/**
 * The pet's morning briefing, as a card beside the pet. The server makes it (at 09:00
 * by default, see api/petbriefing.go); this finds the one you have not seen, shows it
 * once, and keeps it in the chat as the pet's own message so closing the card never
 * loses it. Closing, opening the chat, or leaving it up for a few minutes marks it seen.
 *
 * Only the desktop app makes briefings, so elsewhere this finds nothing and shows nothing.
 */
export function usePetBriefing(active = true) {
  const queryClient = useQueryClient();
  const wanted = useInterrupt('briefing');
  active = active && wanted;
  const q = useQuery({
    queryKey: ['pet-briefing'],
    queryFn: api.petBriefing,
    refetchInterval: LOOK_MS,
    enabled: active,
    retry: 0,
    staleTime: 30_000,
  });
  const [hidden, setHidden] = useState<string | null>(null);
  const brief = wanted && q.data?.unseen && q.data.unseen.text && hidden !== `${q.data.unseen.day}:${q.data.unseen.createdAt}` ? q.data.unseen : null;
  const key = brief ? `${brief.day}:${brief.createdAt}` : null;

  // Kept in the chat once, as the pet's own message.
  const kept = useRef('');
  useEffect(() => {
    if (!brief || kept.current === key) return;
    kept.current = key!;
    sayInChat({ id: `briefing:${key}`, text: brief.text });
  }, [brief, key]);

  const seen = (b: PetBriefing) => {
    setHidden(`${b.day}:${b.createdAt}`);
    void api.petBriefingSeen(b.day).finally(() => void queryClient.invalidateQueries({ queryKey: ['pet-briefing'] }));
  };
  // Left up long enough: it counts as seen (the chat still has it).
  useEffect(() => {
    if (!brief) return;
    const t = window.setTimeout(() => seen(brief), SHOW_MS);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  return { brief, seen };
}

export function PetBriefingCard({ brief, onClose, onOpenChat, onCloseAll, closeAllCount, className = '' }: { brief: PetBriefing; onClose: () => void; onOpenChat?: () => void; onCloseAll?: () => void; closeAllCount?: number; className?: string }) {
  return (
    <PetCardShell
      className={className}
      onClose={onClose}
      closeTestId="pet-briefing-close"
      onCloseAll={onCloseAll}
      closeAllCount={closeAllCount}
      role="dialog"
      aria-label="Your morning briefing"
      data-testid="pet-briefing"
    >
      <p className="mb-1.5 flex items-center gap-1.5 pr-5 text-[11px] font-medium text-brand-600 dark:text-brand-400">
        <UIcon name="solar:sun-2-bold-duotone" size={13} aria-hidden />
        {brief.source === 'asked' ? 'Your briefing' : 'Good morning'}
      </p>
      <div className="assistant-md pr-1 text-[12.5px] leading-snug" data-testid="pet-briefing-text">
        <MarkdownView source={brief.text} className="md-compact" />
      </div>
      {onOpenChat && (
        <div className="mt-2 flex shrink-0 items-center gap-2">
          <Button size="sm" variant="ghost" onClick={onOpenChat} data-testid="pet-briefing-chat">
            Open chat
          </Button>
        </div>
      )}
    </PetCardShell>
  );
}
