import { useRef, useState } from 'react';
import { Button, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type HubMember } from '../lib/api';

/**
 * The hub's administrator page (hosted Manager only): who may sign Macs in, the requests waiting, the Macs, what was pulled and by
 * whom, and the setup file the Macs pull. Every decision here is written to the hub's audit by the server, with who decided.
 */
const STATUS_CLASS: Record<HubMember['status'], string> = {
  approved: 'bg-success/10 text-success',
  requested: 'bg-warning/10 text-warning',
  denied: 'bg-bg-muted text-fg-muted',
  revoked: 'bg-danger/10 text-danger',
};
function Badge({ status }: { status: HubMember['status'] }) {
  return <span className={`shrink-0 rounded-md px-2 py-0.5 text-[12px] ${STATUS_CLASS[status]}`} data-testid="hub-status">{status === 'revoked' ? 'removed' : status}</span>;
}
const EVENT_WORDS: Record<string, string> = {
  login: 'Signed in', 'access.requested': 'Asked for access', 'device.signed-in': 'Mac signed in', 'config.pull': 'Pulled the setup file', 'config.updated': 'Setup file changed',
  'update.check': 'Checked for an update', 'update.download': 'Downloaded an update', publish: 'Published a release', 'publish.refused': 'Publish refused', 'token.refused': 'Token refused',
  'member.approved': 'Approved', 'member.denied': 'Denied', 'member.revoked': 'Removed', 'member.added': 'Added', 'device.ended': 'Mac ended', 'login.refused': 'Sign-in refused',
};

function readText(f: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result ?? ''));
    r.onerror = () => reject(r.error);
    r.readAsText(f);
  });
}

export function HubAdmin() {
  const qc = useQueryClient();
  const [who, setWho] = useState('');
  const [newEmail, setNewEmail] = useState('');
  const q = useQuery({ queryKey: ['hub-admin', who], queryFn: () => api.hubAdmin(who || undefined), refetchInterval: 10_000 });
  const refresh = () => void qc.invalidateQueries({ queryKey: ['hub-admin'] });
  const decide = useMutation({ mutationFn: (v: { email: string; d: 'approved' | 'denied' | 'revoked' | 'add' }) => api.hubDecide(v.email, v.d), onSuccess: refresh });
  const end = useMutation({ mutationFn: (id: string) => api.hubEndDevice(id), onSuccess: refresh });
  const file = useRef<HTMLInputElement>(null);
  const [fileMsg, setFileMsg] = useState<string>('');
  const put = useMutation({
    mutationFn: (text: string) => api.hubSetConfig(text),
    onSuccess: (r) => (setFileMsg(`Saved. Macs will pick up version ${r.version}.`), refresh()),
    onError: (e) => setFileMsg((e as Error).message),
  });
  const d = q.data;
  if (q.isLoading) return <p className="text-[13px] text-fg-muted">Loading the hub…</p>;
  if (q.error || !d) return <p className="text-[13px] text-danger" role="alert">{(q.error as Error)?.message ?? 'The hub is not available here.'}</p>;
  const waiting = d.members.filter((m) => m.status === 'requested');
  const rest = d.members.filter((m) => m.status !== 'requested');
  const err = (decide.error ?? end.error) as Error | null;

  return (
    <div className="space-y-6" data-testid="hub-admin">
      <section aria-labelledby="hub-req" className="space-y-2">
        <h3 id="hub-req" className="text-[13px] font-semibold text-fg">Waiting for you <span className="font-normal text-fg-muted">({waiting.length})</span></h3>
        {waiting.length === 0 ? <p className="text-[12.5px] text-fg-muted" data-testid="hub-no-requests">No one is waiting.</p> : (
          <ul className="divide-y divide-border/60 rounded-xl border border-border/70" data-testid="hub-requests">
            {waiting.map((m) => (
              <li key={m.email} className="flex items-center gap-3 px-3 py-2" data-testid="hub-request">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-[13px] text-fg">{m.name || m.email}</p>
                  <p className="truncate text-[12px] text-fg-muted">{m.name ? `${m.email} · ` : ''}asked {m.requestedAt ? new Date(m.requestedAt).toLocaleString() : ''}</p>
                </div>
                <Button size="sm" variant="primary" disabled={decide.isPending} onClick={() => decide.mutate({ email: m.email, d: 'approved' })} data-testid="hub-approve">Approve</Button>
                <Button size="sm" variant="ghost" disabled={decide.isPending} onClick={() => decide.mutate({ email: m.email, d: 'denied' })} data-testid="hub-deny">Deny</Button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="hub-people" className="space-y-2">
        <h3 id="hub-people" className="text-[13px] font-semibold text-fg">People</h3>
        <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); const v = newEmail.trim(); if (v) decide.mutate({ email: v, d: 'add' }, { onSuccess: () => setNewEmail('') }); }}>
          <input value={newEmail} onChange={(e) => setNewEmail(e.target.value)} placeholder="Let someone in before they ask: name@company.com" aria-label="Email to add" data-testid="hub-add-email"
            className="min-w-0 flex-1 rounded-lg border border-border/70 bg-bg px-2.5 py-1.5 text-[13px] focus:border-brand-500/50 focus:outline-none" />
          <Button size="sm" type="submit" variant="outline" disabled={!newEmail.trim() || decide.isPending} data-testid="hub-add">Add</Button>
        </form>
        <ul className="divide-y divide-border/60 rounded-xl border border-border/70" data-testid="hub-people-list">
          {rest.map((m) => (
            <li key={m.email} className="flex items-center gap-3 px-3 py-2" data-testid="hub-person">
              <div className="min-w-0 flex-1">
                <p className="truncate text-[13px] text-fg">{m.name || m.email}</p>
                <p className="truncate text-[12px] text-fg-muted">{m.name ? `${m.email} · ` : ''}{m.devices} Mac{m.devices === 1 ? '' : 's'}{m.lastLoginAt ? ` · last in ${new Date(m.lastLoginAt).toLocaleDateString()}` : ''}</p>
              </div>
              <Badge status={m.status} />
              <Button size="sm" variant="ghost" onClick={() => setWho(who === m.email ? '' : m.email)} data-testid="hub-history">{who === m.email ? 'All history' : 'History'}</Button>
              {m.status === 'approved' ? (
                <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => decide.mutate({ email: m.email, d: 'revoked' })} data-testid="hub-remove">Remove access</Button>
              ) : (
                <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => decide.mutate({ email: m.email, d: 'approved' })} data-testid="hub-approve-again">Allow</Button>
              )}
            </li>
          ))}
        </ul>
      </section>

      <section aria-labelledby="hub-macs" className="space-y-2">
        <h3 id="hub-macs" className="text-[13px] font-semibold text-fg">Macs signed in</h3>
        {d.devices.filter((x) => !x.revoked).length === 0 ? <p className="text-[12.5px] text-fg-muted">None yet.</p> : (
          <ul className="divide-y divide-border/60 rounded-xl border border-border/70" data-testid="hub-devices">
            {d.devices.filter((x) => !x.revoked).map((x) => (
              <li key={x.id} className="flex items-center gap-3 px-3 py-2">
                <UIcon name="solar:laptop-minimalistic-linear" size={16} className="text-fg-subtle" aria-hidden />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-[13px] text-fg">{x.deviceName || 'A Mac'} <span className="text-fg-muted">· {x.email}</span></p>
                  <p className="truncate text-[12px] text-fg-muted">Switchboard {x.appVersion || '?'}{x.lastSeenAt ? ` · last seen ${new Date(x.lastSeenAt).toLocaleString()}` : ''}</p>
                </div>
                <Button size="sm" variant="ghost" disabled={end.isPending} onClick={() => end.mutate(x.id)} data-testid="hub-end">Sign this Mac out</Button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="hub-cfg" className="space-y-2">
        <h3 id="hub-cfg" className="text-[13px] font-semibold text-fg">Connection settings file</h3>
        <p className="text-[12.5px] text-fg-muted" data-testid="hub-config-state">
          {d.config.set ? `Set by ${d.config.updatedBy || 'someone'} on ${d.config.updatedAt ? new Date(d.config.updatedAt).toLocaleString() : ''}. Signed-in Macs pull it by themselves.` : 'Nothing is set yet, so Macs have nothing to pull.'}
        </p>
        <input ref={file} type="file" accept="application/json,.json" className="sr-only" data-testid="hub-file" aria-label="Setup file"
          onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) { setFileMsg(''); readText(f).then((t) => put.mutate(t), () => setFileMsg('Could not read that file.')); } }} />
        <Button size="sm" variant="outline" disabled={put.isPending} onClick={() => file.current?.click()} data-testid="hub-upload">{d.config.set ? 'Replace the file…' : 'Upload the file…'}</Button>
        <p className="text-[12px] text-fg-muted">The file from Preferences, Connectors, Export on a Mac that has the apps. It holds secrets: it is kept sealed and is only given to approved Macs.</p>
        {fileMsg && <p className="text-[12px] text-fg-muted" role="status" data-testid="hub-file-msg">{fileMsg}</p>}
      </section>

      <section aria-labelledby="hub-audit" className="space-y-2">
        <h3 id="hub-audit" className="text-[13px] font-semibold text-fg">Who did what{who ? <span className="font-normal text-fg-muted"> · {who}</span> : null}</h3>
        <ul className="divide-y divide-border/60 rounded-xl border border-border/70" data-testid="hub-audit-list">
          {d.audit.length === 0 && <li className="px-3 py-2 text-[12.5px] text-fg-muted">Nothing yet.</li>}
          {d.audit.map((a) => (
            <li key={a.id} className="flex items-baseline gap-3 px-3 py-1.5 text-[12.5px]" data-testid="hub-audit-row">
              <time className="w-40 shrink-0 text-fg-muted" dateTime={a.at}>{new Date(a.at).toLocaleString()}</time>
              <span className="w-44 shrink-0 truncate text-fg">{EVENT_WORDS[a.event] ?? a.event}</span>
              <span className="min-w-0 flex-1 truncate text-fg-muted" title={a.detail}>{a.email}{a.detail ? ` · ${a.detail}` : ''}{a.ip ? ` · ${a.ip}` : ''}</span>
            </li>
          ))}
        </ul>
      </section>
      {err && <p className="text-[12px] text-danger" role="alert">{err.message}</p>}
    </div>
  );
}
