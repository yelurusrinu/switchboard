import { Button, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { api } from '../lib/api';
import { petIsAlive } from '../lib/petAlive';

/**
 * Sends an AI app asked for, waiting for your yes (MCP Phase 0).
 *
 * Shown only while something is waiting, bottom-centre above the app, one
 * card per request: who asked, what it would send, Approve or Decline. The
 * ⌘J assistant's own drafts are approved in its chat, so they never show here.
 *
 * Only when there is no pet. With the pet up (the Mac app) the request is in the pet's bubble
 * (PetApproval.tsx) and nowhere else: one messenger. Without a pet (a browser, a phone, the pet
 * switched off) this is the only place it would show, so it must.
 */
export function ApprovalsTray() {
  const queryClient = useQueryClient();
  const [petUp, setPetUp] = useState(petIsAlive());
  useEffect(() => {
    const t = window.setInterval(() => setPetUp(petIsAlive()), 2_000);
    return () => window.clearInterval(t);
  }, []);
  const q = useQuery({ queryKey: ['mcp-approvals'], queryFn: api.approvals, refetchInterval: 3000, retry: 0 });
  const decide = useMutation({
    mutationFn: ({ id, d }: { id: string; d: 'approve' | 'decline' }) => api.decideApproval(id, d),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['mcp-approvals'] });
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    },
  });
  const pending = (q.data?.items ?? []).filter((a) => a.status === 'pending');
  if (!pending.length || petUp) return null;
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-5 z-50 flex flex-col items-center gap-2" data-testid="approvals">
      {pending.slice(0, 3).map((a) => (
        <div key={a.id} role="alertdialog" aria-label={`${a.client ?? 'An app'} wants to send something`}
          className="pointer-events-auto flex w-[min(34rem,calc(100vw-2rem))] items-start gap-3 rounded-2xl border border-warning/40 bg-bg-elevated p-3 shadow-2xl">
          <UIcon name="solar:shield-warning-bold-duotone" size={20} className="mt-0.5 shrink-0 text-warning" aria-hidden />
          <div className="min-w-0 flex-1">
            <p className="text-[13px] font-medium text-fg">{a.client ?? 'An app'} wants to {a.tool.replace(/_/g, ' ')}</p>
            <p className="mt-0.5 line-clamp-3 whitespace-pre-wrap text-[12.5px] text-fg-muted">{a.summary}</p>
          </div>
          <div className="flex shrink-0 gap-1.5">
            <Button size="sm" variant="ghost" disabled={decide.isPending} onClick={() => decide.mutate({ id: a.id, d: 'decline' })} data-testid="approval-decline">Decline</Button>
            <Button size="sm" variant="primary" disabled={decide.isPending} onClick={() => decide.mutate({ id: a.id, d: 'approve' })} data-testid="approval-approve">Approve</Button>
          </div>
        </div>
      ))}
      {pending.length > 3 && <p className="pointer-events-auto rounded-full bg-bg-elevated px-3 py-1 text-[12px] text-fg-muted shadow">and {pending.length - 3} more waiting</p>}
    </div>
  );
}
