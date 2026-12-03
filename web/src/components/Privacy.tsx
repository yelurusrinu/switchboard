import { Dropdown, Switch, UIcon } from '@equal-work/ui';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, type InboxSourceState } from '../lib/api';
import { useInbox } from './Inbox';

/**
 * Preferences → Privacy (Inbox v2, A6).
 *
 * What stays on this Mac and for how long, and which accounts AI may read.
 * One row per connected account; the defaults (AI on, 90 days) are what the
 * app did before, so nothing changes until the person changes it.
 */

const KEEP: { value: string; label: string }[] = [
  { value: '30', label: '30 days' },
  { value: '90', label: '90 days' },
  { value: '365', label: '1 year' },
];

const KIND_LABEL: Record<string, string> = { gmail: 'Gmail', outlook: 'Outlook', slack: 'Slack', teams: 'Teams', github: 'GitHub', freshdesk: 'Freshdesk' };

export function PrivacySection() {
  const queryClient = useQueryClient();
  const inbox = useInbox();
  const accounts = (inbox.data?.sources ?? []).filter((s) => s.connected) as InboxSourceState[];
  const save = useMutation({
    mutationFn: ({ conn, patch }: { conn: string; patch: Record<string, unknown> }) => {
      const a = accounts.find((x) => (x.conn ?? x.source) === conn);
      return api.inboxSaveSettings(conn, { ...(a?.settings ?? {}), ...patch });
    },
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
  });
  const purge = useMutation({
    mutationFn: (conn: string) => api.inboxPurge(conn),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
  });

  return (
    <div className="space-y-5" data-testid="privacy">
      <ul className="space-y-1.5 text-[12.5px] text-fg-muted">
        <li className="flex gap-2"><UIcon name="solar:laptop-minimalistic-bold-duotone" size={15} className="mt-0.5 shrink-0 text-brand-400" aria-hidden />Your mail and chats are kept only on this Mac, and the message text is encrypted there. Switchboard's servers never see them.</li>
        <li className="flex gap-2"><UIcon name="solar:stars-bold-duotone" size={15} className="mt-0.5 shrink-0 text-brand-400" aria-hidden />AI features (triage, summaries, drafts, the assistant) send message text to your AI provider. Turn that off for any account below.</li>
      </ul>

      {accounts.length === 0 ? (
        <p className="text-[12.5px] text-fg-muted">No accounts connected yet.</p>
      ) : (
        <ul className="divide-y divide-border/60 overflow-hidden rounded-xl border border-border/70">
          {accounts.map((a) => {
            const conn = a.conn ?? a.source;
            const aiOn = !a.settings?.noAI;
            const keep = String(a.settings?.keepDays || 90);
            return (
              <li key={conn} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2.5" data-testid="privacy-account">
                <div className="min-w-[10rem] flex-1">
                  <p className="truncate text-[13px] font-medium text-fg">{a.account || KIND_LABEL[a.source] || a.source}</p>
                  <p className="text-[11.5px] text-fg-subtle">
                    {KIND_LABEL[a.source] ?? a.source} ·{' '}
                    <button type="button" className="underline-offset-2 hover:text-danger hover:underline disabled:opacity-50" disabled={purge.isPending}
                      onClick={() => window.confirm(`Delete everything Switchboard keeps from ${a.account || conn} on this Mac? Nothing is deleted in ${KIND_LABEL[a.source] ?? 'the account'} itself, and what is still waiting on you comes back at the next sync.`) && purge.mutate(conn)}>
                      Delete from this Mac
                    </button>
                  </p>
                </div>
                <label className="flex items-center gap-2 text-[12.5px] text-fg-muted">
                  <Switch checked={aiOn} switchSize="sm" aria-label={`Let AI read ${a.account || conn}`}
                    onChange={() => save.mutate({ conn, patch: { noAI: aiOn } })} />
                  Let AI read
                </label>
                {(a.source === 'gmail' || a.source === 'outlook' || a.source === 'github' || a.source === 'freshdesk') && (
                  <label className="flex items-center gap-2 text-[12.5px] text-fg-muted" title={a.source === 'freshdesk' ? 'Marking a ticket done here resolves it in Freshdesk; moving it back opens it again' : a.source === 'github' ? 'Marking an item done here also marks the notification done on GitHub' : `Marking an item done here also archives it in ${KIND_LABEL[a.source]}; moving it back puts it in the inbox again`}>
                    <Switch checked={!!a.settings?.archiveOnDone} switchSize="sm" aria-label={`Archive in ${KIND_LABEL[a.source]} when done`}
                      onChange={() => save.mutate({ conn, patch: { archiveOnDone: !a.settings?.archiveOnDone } })} />
                    {a.source === 'freshdesk' ? 'Resolve when done' : 'Archive when done'}
                  </label>
                )}
                <label className="flex items-center gap-2 text-[12.5px] text-fg-muted">
                  Keep
                  <Dropdown className="w-auto shrink-0 [&>button]:w-auto" triggerSize="sm" align="end" value={keep}
                    onChange={(v) => save.mutate({ conn, patch: { keepDays: Number(v) } })} options={KEEP} />
                </label>
              </li>
            );
          })}
        </ul>
      )}
      <p className="text-[11.5px] text-fg-subtle">"Keep" applies to messages you are done with; anything still waiting stays until you deal with it.</p>
    </div>
  );
}
