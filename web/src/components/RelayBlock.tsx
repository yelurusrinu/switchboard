import { Button, UIcon } from '@equal-work/ui';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';

/**
 * Preferences → Phone → From anywhere: the Mac dials out to a Switchboard server
 * that runs the relay, and a phone reaches it through that server's address.
 * Needs the server's address and its access key (from whoever runs it). The
 * relay forwards and keeps nothing, but it does see the traffic as it passes
 * (it is not end-to-end encrypted), so it should be a server you trust.
 */
export function RelayBlock() {
  const queryClient = useQueryClient();
  const status = useQuery({ queryKey: ['relay'], queryFn: api.relayStatus, refetchInterval: 4000, retry: false });
  const [editing, setEditing] = useState(false);
  const [url, setUrl] = useState('');
  const [key, setKey] = useState('');
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['relay'] });
  const save = useMutation({
    mutationFn: () => api.relaySave(url, key),
    onSuccess: () => (setEditing(false), setKey(''), refresh()),
  });
  const remove = useMutation({ mutationFn: api.relayRemove, onSuccess: () => (setEditing(false), refresh()) });
  const s = status.data;
  const form = editing || !s?.configured;
  return (
    <div className="rounded-xl border border-border/70 bg-bg-subtle/40 p-4" data-testid="relay-block">
      <div className="mb-1 flex items-center gap-2">
        <UIcon name="solar:global-linear" size={16} className="text-fg-muted" aria-hidden />
        <h3 className="text-[13px] font-medium text-fg">From anywhere</h3>
        {s?.configured && !s.off && (
          <span className={`ml-auto flex items-center gap-1.5 text-[12px] ${s.connected ? 'text-success' : 'text-warning'}`} data-testid="relay-state">
            <span className={`h-2 w-2 rounded-full ${s.connected ? 'bg-success' : 'bg-warning'}`} />
            {s.connected ? 'Connected' : 'Connecting…'}
          </span>
        )}
        {s?.configured && s.off && <span className="ml-auto text-[12px] text-fg-subtle">Phone access is off</span>}
      </div>
      <p className="text-[12px] leading-relaxed text-fg-muted">
        Reach this Mac from your phone on mobile data or any Wi-Fi. This Mac connects out to a Switchboard server and your phone goes through it. Your phone
        still needs to be paired, and the server only passes messages along and keeps nothing. It can see them as they pass, so use one you trust.
      </p>
      {form ? (
        <form
          className="mt-3 space-y-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (url.trim() && (key.trim() || s?.configured)) save.mutate();
          }}
        >
          <input
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder={s?.url || 'https://manager.example.com'}
            aria-label="Relay address"
            autoCapitalize="none"
            className="w-full rounded-lg border border-border/70 bg-bg px-3 py-2 text-[13px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          />
          <input
            value={key}
            onChange={(e) => setKey(e.target.value)}
            type="password"
            placeholder={s?.configured ? 'Access key (leave empty to keep it)' : 'Access key'}
            aria-label="Relay access key"
            autoComplete="off"
            className="w-full rounded-lg border border-border/70 bg-bg px-3 py-2 text-[13px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          />
          {save.error && <p className="text-[12px] text-danger" role="alert">{(save.error as Error).message}</p>}
          <div className="flex gap-2">
            <Button size="sm" variant="primary" type="submit" disabled={save.isPending || !url.trim()} data-testid="relay-save">
              {save.isPending ? 'Connecting…' : 'Connect'}
            </Button>
            {s?.configured && <Button size="sm" variant="ghost" type="button" onClick={() => setEditing(false)}>Cancel</Button>}
          </div>
        </form>
      ) : (
        <div className="mt-3 space-y-1.5">
          <p className="truncate font-mono text-[12px] text-fg-muted">{s?.url}</p>
          {!s?.connected && s?.error && !s.off && <p className="text-[12px] text-warning" role="status">{s.error}</p>}
          <div className="flex gap-2 pt-1">
            <Button size="sm" variant="ghost" onClick={() => (setUrl(s?.url ?? ''), setEditing(true))}>Change</Button>
            <Button size="sm" variant="ghost" onClick={() => remove.mutate()} data-testid="relay-remove">Remove</Button>
          </div>
        </div>
      )}
    </div>
  );
}
