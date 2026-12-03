import { useState } from 'react';
import { Button, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import { HubSignIn } from './HubSignIn';

/**
 * Preferences → Account: one identity, one place.
 *
 * Before, "who are you" was asked three times: the hub (updates and connection settings), a Switchboard workspace, and pairing a phone,
 * each with its own card and its own sign-in. They are not three identities. The hub and the workspace both say "you are a person
 * at the company", and a phone is not a login at all: it is a device you own.
 *
 * So: one card for you (signed in once, to the hub, which is what this Mac needs). The workspace is the same person, shown under it
 * only when this Mac has one, and signed out with you. Your devices, this Mac and the phones paired to it, sit beneath.
 * What is not merged: the workspace and the hub are still two sign-in services behind the scenes (two pools), so a Mac that is
 * signed in to the hub but not yet to its workspace says so and offers that one step, instead of pretending it is done.
 */
export function YourAccount() {
  const qc = useQueryClient();
  const hub = useQuery({ queryKey: ['hub-mac'], queryFn: api.hubMac, refetchInterval: 15_000 });
  const ws = useQuery({ queryKey: ['dispatch'], queryFn: api.dispatchStatus, refetchInterval: 60_000 });
  const devices = useQuery({ queryKey: ['devices'], queryFn: api.devices, refetchInterval: 15_000 });
  const [waitingWs, setWaitingWs] = useState(false);
  const wsIn = useMutation({
    mutationFn: api.dispatchSignIn,
    onSuccess: ({ url }) => (window.open(url, '_blank', 'noopener'), setWaitingWs(true)),
  });
  const pull = useMutation({ mutationFn: api.hubPull, onSettled: () => void qc.invalidateQueries({ queryKey: ['hub-mac'] }) });
  const out = useMutation({
    // One sign-out: the hub, and the workspace if this Mac is in one.
    mutationFn: async () => {
      if (ws.data?.signedIn) await api.dispatchSignOut().catch(() => undefined);
      await api.hubSignOut();
    },
    onSuccess: () => {
      setWaitingWs(false);
      void qc.invalidateQueries({ queryKey: ['hub-mac'] });
      void qc.invalidateQueries({ queryKey: ['dispatch'] });
    },
  });
  const remove = useMutation({ mutationFn: api.deviceRemove, onSuccess: () => void qc.invalidateQueries({ queryKey: ['devices'] }) });

  const h = hub.data;
  if (!h?.available) return null;
  const st = h.status;
  const wsOn = !!ws.data?.configured;
  const who = st?.email;
  const phones = devices.data?.devices ?? [];

  if (!st?.signedIn) {
    return (
      <section className="rounded-xl border border-border/70 bg-bg-subtle/40 p-4" data-testid="your-account">
        <HubSignIn />
      </section>
    );
  }
  return (
    <div className="space-y-4" data-testid="your-account">
      <section className="rounded-xl border border-border/70 bg-bg-subtle/40 p-4" data-testid="account-you">
        <div className="flex items-start gap-3">
          <span className="grid h-10 w-10 shrink-0 place-items-center rounded-full bg-brand-500/15 text-brand-400">
            <UIcon name="solar:user-circle-bold-duotone" size={22} aria-hidden />
          </span>
          <div className="min-w-0 flex-1">
            <p className="truncate text-[14px] font-medium text-fg">{who}</p>
            <p className="text-[12px] text-fg-muted">Signed in at {st.domain}. Updates and your connection settings come from there.</p>
            {!st.configAt && st.configNone && <p className="mt-1 text-[12px] text-fg-muted" data-testid="hub-config-none">Your company has not published connection settings to the hub yet, so this Mac uses its own.</p>}
            {st.configAt && <p className="mt-1 text-[12px] text-fg-muted">Connection settings pulled {new Date(st.configAt).toLocaleString()}{st.configApplied?.length ? ` (${st.configApplied.join(', ')})` : ''}.</p>}
            {st.error && <p className="mt-1 text-[12px] text-danger" role="alert">{st.error}</p>}
          </div>
        </div>
        {wsOn && (
          <div className="mt-3 flex items-center gap-2 border-t border-border/50 pt-3 text-[12.5px]" data-testid="account-workspace">
            <UIcon name={ws.data?.signedIn ? 'solar:check-circle-bold' : 'solar:buildings-2-linear'} size={15} className={ws.data?.signedIn ? 'text-success' : 'text-fg-subtle'} aria-hidden />
            {ws.data?.signedIn ? (
              <span className="min-w-0 flex-1 text-fg-muted">
                In the <strong className="text-fg">{ws.data.label || 'company'}</strong> workspace{ws.data.identity?.role ? ` as ${ws.data.identity.role}` : ''}.
              </span>
            ) : (
              <>
                <span className="min-w-0 flex-1 text-fg-muted">{waitingWs ? 'Finish in your browser: this updates by itself.' : `One more step: join the ${ws.data?.label || 'company'} workspace.`}</span>
                <Button size="sm" variant="outline" onClick={() => wsIn.mutate()} disabled={wsIn.isPending} data-testid="account-workspace-join">{waitingWs ? 'Open again' : 'Continue'}</Button>
              </>
            )}
          </div>
        )}
        <div className="mt-3 flex flex-wrap gap-2">
          <Button size="sm" variant="outline" onClick={() => pull.mutate()} disabled={pull.isPending} data-testid="hub-pull">Pull connection settings now</Button>
          <Button size="sm" variant="ghost" onClick={() => out.mutate()} disabled={out.isPending} data-testid="account-signout">Sign out</Button>
        </div>
        {(pull.error || wsIn.error) && <p className="mt-2 text-[12px] text-danger" role="alert">{((pull.error ?? wsIn.error) as Error).message}</p>}
      </section>

      <section className="rounded-xl border border-border/70 bg-bg-subtle/40 p-4" data-testid="account-devices">
        <h3 className="text-[13px] font-medium text-fg">Your devices</h3>
        <ul className="mt-2 divide-y divide-border/50">
          <li className="flex items-center gap-3 py-2" data-testid="device-this-mac">
            <UIcon name="solar:laptop-minimalistic-linear" size={18} className="text-fg-muted" aria-hidden />
            <div className="min-w-0 flex-1">
              <p className="text-[13px] text-fg">This Mac</p>
              <p className="text-[11.5px] text-fg-subtle">Signed in as {who}</p>
            </div>
          </li>
          {phones.map((d) => (
            <li key={d.id} className="flex items-center gap-3 py-2" data-testid="device-phone">
              <UIcon name="solar:smartphone-2-linear" size={18} className="text-fg-muted" aria-hidden />
              <div className="min-w-0 flex-1">
                <p className="truncate text-[13px] text-fg">{d.name}</p>
                <p className="text-[11.5px] text-fg-subtle">Paired {new Date(d.createdAt).toLocaleDateString()}{d.lastSeenAt && !d.lastSeenAt.startsWith('0001') ? ` · last used ${new Date(d.lastSeenAt).toLocaleString()}` : ''}</p>
              </div>
              <Button size="sm" variant="ghost" onClick={() => remove.mutate(d.id)} data-testid="device-unpair">Unpair</Button>
            </li>
          ))}
        </ul>
        <p className="mt-2 text-[12px] text-fg-subtle">
          {phones.length === 0 ? 'No phone yet. ' : ''}
          <button type="button" className="text-brand-400 hover:underline" onClick={() => window.dispatchEvent(new CustomEvent('wm-open-preferences', { detail: { section: 'phone' } }))} data-testid="device-add-phone">Pair a phone</button>
        </p>
      </section>
    </div>
  );
}
