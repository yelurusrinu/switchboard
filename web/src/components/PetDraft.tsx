import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api, type PetDraft } from '../lib/api';
import { PetCardShell } from './PetCardShell';
import { useInterrupt } from '../lib/interrupts';

/**
 * The pet's card for a draft an agent left for you (api/petdrafts.go finds them): "Draft ready", the
 * subject and who it is to, and Open. It only opens the draft: sending, editing and deleting stay in the
 * mail view. Closing it, or opening the draft, is remembered until the draft goes.
 */

/** How often the pet looks. */
const LOOK_MS = 15_000;

export function usePetDraft(active = true) {
  const queryClient = useQueryClient();
  const wanted = useInterrupt('drafts');
  active = active && wanted;
  const q = useQuery({
    queryKey: ['pet-drafts'],
    queryFn: () => api.petDrafts().then((r) => (Array.isArray(r?.items) ? r.items : [])),
    refetchInterval: LOOK_MS,
    enabled: active,
    retry: 0,
  });
  const [closed, setClosed] = useState<string[]>([]);
  const key = (d: PetDraft) => `${d.itemId}:${d.at}`;
  const open = (wanted ? (q.data ?? []) : []).filter((d) => !closed.includes(key(d)));
  const dismiss = (d: PetDraft) => {
    setClosed((c) => [...c, key(d)]);
    void api.petDraftDismiss(d.itemId).finally(() => void queryClient.invalidateQueries({ queryKey: ['pet-drafts'] }));
  };
  const dismissAll = () => open.forEach(dismiss);
  return { draft: open[0] ?? null, more: Math.max(0, open.length - 1), dismiss, dismissAll, queue: open };
}

export function PetDraftCard({ draft, more = 0, onClose, onOpen, onCloseAll, closeAllCount, className = '' }: { draft: PetDraft; more?: number; onClose: () => void; onCloseAll?: () => void; closeAllCount?: number; onOpen: (itemId: string) => void; className?: string }) {
  return (
    <PetCardShell
      className={className}
      border="border-brand-500/40"
      onClose={onClose}
      closeTestId="pet-draft-close"
      onCloseAll={onCloseAll}
      closeAllCount={closeAllCount}
      role="dialog"
      aria-label="A draft is ready"
      data-testid="pet-draft"
      data-item={draft.itemId}
    >
      <div className="flex items-center gap-1.5 pr-5">
        <UIcon name="solar:pen-new-square-bold-duotone" size={14} className="shrink-0 text-brand-400" aria-hidden />
        <span className="font-medium">Draft ready</span>
        {more > 0 && <span className="text-[11px] text-fg-subtle">· +{more} more</span>}
      </div>
      <p className="mt-1 truncate text-fg" title={draft.subject} data-testid="pet-draft-subject">{draft.subject || '(no subject)'}</p>
      {draft.to && <p className="truncate text-[11.5px] text-fg-subtle">To {draft.to}</p>}
      <div className="mt-2 flex items-center gap-2">
        <button type="button" onClick={() => onOpen(draft.itemId)} className="rounded-lg bg-brand-500 px-2.5 py-1 text-[12px] font-medium text-white" data-testid="pet-draft-open">
          Open draft
        </button>
        <button type="button" onClick={onClose} className="text-[11px] text-fg-subtle hover:text-fg" data-testid="pet-draft-dismiss">Not now</button>
      </div>
      <p className="mt-1.5 text-[11px] text-fg-subtle">Nothing is sent from here.</p>
    </PetCardShell>
  );
}
