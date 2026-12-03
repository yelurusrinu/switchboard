import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api, type RoutineRun } from '../lib/api';
import { PetCardShell } from './PetCardShell';
import { useInterrupt } from '../lib/interrupts';

/**
 * The pet's quiet card for a routine that ended (api/routines.go): once per run, never when it starts.
 * "Draft ready" opens the message (where the draft is); anything else says what happened and offers to open
 * the message too. It only opens: nothing is sent from here.
 */
const LOOK_MS = 15_000;

export function usePetRoutine(active = true) {
  const queryClient = useQueryClient();
  const wanted = useInterrupt('routines');
  active = active && wanted;
  const q = useQuery({
    queryKey: ['pet-routines'],
    queryFn: () => api.petRoutines().then((r) => (Array.isArray(r?.items) ? r.items : [])),
    refetchInterval: LOOK_MS,
    enabled: active,
    retry: 0,
  });
  const [closed, setClosed] = useState<string[]>([]);
  const open = (wanted ? (q.data ?? []) : []).filter((r) => !closed.includes(r.id));
  const dismiss = (r: RoutineRun) => {
    setClosed((c) => [...c, r.id]);
    void api.petRoutineSeen(r.id).finally(() => void queryClient.invalidateQueries({ queryKey: ['pet-routines'] }));
  };
  const dismissAll = () => open.forEach(dismiss);
  return { run: open[0] ?? null, more: Math.max(0, open.length - 1), dismiss, dismissAll, queue: open };
}

const WORDS: Record<string, { title: string; tone: string; icon: string }> = {
  draft_ready: { title: 'Draft ready', tone: 'text-success', icon: 'solar:pen-new-square-bold-duotone' },
  no_draft: { title: 'Finished, no draft', tone: 'text-warning', icon: 'solar:info-circle-bold-duotone' },
  reported: { title: 'Reported back', tone: 'text-success', icon: 'solar:checklist-minimalistic-bold-duotone' },
  failed: { title: 'Could not start', tone: 'text-danger', icon: 'solar:danger-triangle-bold-duotone' },
  timed_out: { title: 'Did not finish', tone: 'text-danger', icon: 'solar:danger-triangle-bold-duotone' },
};

export function PetRoutineCard({ run, more = 0, onClose, onOpen, onOpenSession, onCloseAll, closeAllCount, className = '' }: { run: RoutineRun; more?: number; onClose: () => void; onCloseAll?: () => void; closeAllCount?: number; onOpen: (itemId: string) => void; onOpenSession?: (sessionId: string) => void; className?: string }) {
  const w = WORDS[run.state] ?? WORDS.no_draft;
  return (
    <PetCardShell
      className={className}
      border="border-brand-500/40"
      onClose={onClose}
      closeTestId="pet-routine-close"
      onCloseAll={onCloseAll}
      closeAllCount={closeAllCount}
      role="dialog"
      aria-label="A routine finished"
      data-testid="pet-routine"
      data-state={run.state}
    >
      <div className="flex items-center gap-1.5 pr-5">
        <UIcon name={w.icon} size={14} className={`shrink-0 ${w.tone}`} aria-hidden />
        <span className={`font-medium ${w.tone}`} data-testid="pet-routine-title">{w.title}</span>
        {more > 0 && <span className="text-[11px] text-fg-subtle">· +{more} more</span>}
      </div>
      <p className="mt-1 truncate text-fg" title={run.subject} data-testid="pet-routine-subject">{run.subject || '(no subject)'}</p>
      <p className="truncate text-[11.5px] text-fg-subtle">{run.routineName ? `Routine: ${run.routineName}` : 'A routine'}</p>
      {run.state !== 'draft_ready' && run.note && <p className="mt-0.5 text-[11.5px] text-fg-muted" data-testid="pet-routine-note">{run.note}</p>}
      <div className="mt-2 flex items-center gap-2">
        <button
          type="button"
          // A report is in the agent's session, not on the message: that is where "Open the report" goes.
          onClick={() => (run.state === 'reported' && run.agentSession && onOpenSession ? onOpenSession(run.agentSession) : onOpen(run.itemId))}
          className="rounded-lg bg-brand-500 px-2.5 py-1 text-[12px] font-medium text-white"
          data-testid="pet-routine-open"
        >
          {run.state === 'draft_ready' ? 'Open draft' : run.state === 'reported' ? 'Open the report' : 'Open message'}
        </button>
        <button type="button" onClick={onClose} className="text-[11px] text-fg-subtle hover:text-fg" data-testid="pet-routine-dismiss">Not now</button>
      </div>
      <p className="mt-1.5 text-[11px] text-fg-subtle">Nothing is sent from here.</p>
    </PetCardShell>
  );
}
