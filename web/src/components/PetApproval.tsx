import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api, type Approval } from '../lib/api';
import { PetCardShell } from './PetCardShell';

/**
 * The pet's card for a send an AI app or agent asked for and that waits for your yes (MCP Phase 0).
 * One messenger: this is the only place such a request is shown in the Mac app (the old corner
 * toast, components/ApprovalsTray.tsx, only draws where there is no pet: a browser, a phone).
 *
 * It names who asked and what they would send, and offers Approve or Decline. Nothing is sent until
 * Approve. It comes before every other pet card, because an agent is blocked on it.
 */

/** How often the pet looks. */
const LOOK_MS = 3_000;

export function usePetApprovals(active = true) {
  const queryClient = useQueryClient();
  const q = useQuery({ queryKey: ['mcp-approvals'], queryFn: api.approvals, refetchInterval: LOOK_MS, enabled: active, retry: 0 });
  // What you just decided stays for a moment, so the answer is seen (the list drops it at once).
  const [done, setDone] = useState<{ a: Approval; text: string; ok: boolean } | null>(null);
  const decide = useMutation({
    mutationFn: ({ a, d }: { a: Approval; d: 'approve' | 'decline' }) => api.decideApproval(a.id, d),
    onSuccess: (r, { a, d }) => {
      const failed = r.status === 'failed';
      setDone({ a, ok: !failed, text: d === 'decline' ? 'Declined: nothing was sent.' : failed ? `Could not send: ${r.result || 'it failed'}` : 'Approved and sent.' });
    },
    onError: (e, { a }) => setDone({ a, ok: false, text: (e as Error).message || 'Could not record that.' }),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['mcp-approvals'] });
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    },
  });
  useEffect(() => {
    if (!done) return;
    const t = window.setTimeout(() => setDone(null), 4_000);
    return () => window.clearTimeout(t);
  }, [done]);
  const pending = (q.data?.items ?? []).filter((a) => a.status === 'pending' && a.id !== done?.a.id);
  const current = done?.a ?? pending[0] ?? null;
  return { current, done, pending: pending.length, more: Math.max(0, pending.length - (done ? 0 : 1)), busy: decide.isPending, decide: (a: Approval, d: 'approve' | 'decline') => decide.mutate({ a, d }), clear: () => setDone(null) };
}

/** The chat text kept for a request, so it can be read again after the card goes. */
export function approvalNoteText(a: Approval): string {
  return `**${a.client ?? 'An app'}** wants to ${a.tool.replace(/_/g, ' ')}:\n\n${a.summary}`;
}

export function PetApprovalCard({
  approval,
  done,
  more = 0,
  busy,
  onDecide,
  onClose,
  className = '',
}: {
  approval: Approval;
  done: { text: string; ok: boolean } | null;
  more?: number;
  busy: boolean;
  onDecide: (d: 'approve' | 'decline') => void;
  onClose: () => void;
  className?: string;
}) {
  return (
    <PetCardShell
      className={className}
      border="border-warning/50"
      onClose={done ? onClose : undefined}
      closeTestId="pet-approval-close"
      role="alertdialog"
      aria-label={`${approval.client ?? 'An app'} wants to send something`}
      data-testid="pet-approval"
      data-id={approval.id}
    >
      <div className="flex items-center gap-1.5 pr-5">
        <UIcon name="solar:shield-warning-bold-duotone" size={15} className="shrink-0 text-warning" aria-hidden />
        <span className="min-w-0 truncate font-medium">{approval.client ?? 'An app'}</span>
        <span className="shrink-0 text-[11px] text-fg-subtle">needs your yes{more > 0 ? ` · +${more} more` : ''}</span>
      </div>
      <p className="mt-1 font-medium" data-testid="pet-approval-what">Wants to {approval.tool.replace(/_/g, ' ')}</p>
      <div className="mt-0.5 whitespace-pre-wrap pr-1 leading-snug text-fg-muted" data-testid="pet-approval-summary">
        {approval.summary}
      </div>
      {done ? (
        <p className={`mt-2 flex items-center gap-2 ${done.ok ? '' : 'text-danger'}`} data-testid="pet-approval-done">
          <UIcon name={done.ok ? 'solar:check-circle-bold' : 'solar:danger-triangle-bold-duotone'} size={15} className={done.ok ? 'text-success' : 'text-danger'} aria-hidden />
          {done.text}
        </p>
      ) : (
        <div className="mt-2 flex gap-1.5">
          <button type="button" disabled={busy} onClick={() => onDecide('approve')} className="rounded-lg bg-brand-500 px-2.5 py-1 text-[12px] font-medium text-white disabled:opacity-50" data-testid="approval-approve">
            Approve
          </button>
          <button type="button" disabled={busy} onClick={() => onDecide('decline')} className="rounded-lg bg-bg-muted/70 px-2.5 py-1 text-[12px] font-medium text-fg-muted hover:text-fg disabled:opacity-50" data-testid="approval-decline">
            Decline
          </button>
        </div>
      )}
    </PetCardShell>
  );
}
