import { useEffect, useRef, useState } from 'react';
import { Button, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type HubMacStatus } from '../lib/api';

/**
 * Signing in to the hub (manager.dev.equal.in), the one place this app gets updates and its sign-in apps' setup file from.
 *
 * First open: the domain is filled in (change it only for another hub), then Sign in opens the browser. A person who is not on the
 * hub's list is added as a request, and this screen says so and waits by itself: the app asks the hub every few seconds, so when an
 * administrator approves, it moves on without anyone pressing anything.
 */
const WORDS = {
  title: 'Sign in to Switchboard',
  lead: 'Updates and your connection settings come from your company\u2019s hub, so there is nothing to install or paste.',
};

export function HubSignIn({ onDone, onSkip, compact = false }: { onDone?: () => void; onSkip?: () => void; compact?: boolean }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ['hub-mac'], queryFn: api.hubMac, refetchInterval: (query) => (query.state.data?.status?.waiting ? 3000 : 15_000) });
  const st: HubMacStatus | undefined = q.data?.status;
  const [domain, setDomain] = useState<string | null>(null);
  const [opened, setOpened] = useState(false);
  const shown = domain ?? st?.domain ?? q.data?.defaultDomain ?? '';

  const setDom = useMutation({ mutationFn: (d: string) => api.hubSetDomain(d), onSuccess: () => void qc.invalidateQueries({ queryKey: ['hub-mac'] }) });
  const signIn = useMutation({
    mutationFn: async () => {
      if (shown && shown !== st?.domain) await api.hubSetDomain(shown);
      return api.hubSignIn();
    },
    onSuccess: ({ url }) => {
      window.open(url, '_blank', 'noopener');
      setOpened(true);
      void qc.invalidateQueries({ queryKey: ['hub-mac'] });
    },
  });
  const done = useRef(false);
  useEffect(() => {
    if (st?.signedIn && !done.current) {
      done.current = true;
      onDone?.();
    }
  }, [st?.signedIn, onDone]);

  // Nothing until the Mac has said where it stands: an empty domain box for a moment would invite typing over the default.
  if (!q.data || !q.data.available) return null;
  const err = signIn.error ? (signIn.error as Error).message : setDom.error ? (setDom.error as Error).message : st?.error;

  if (st?.signedIn) {
    return (
      <section className="space-y-2" data-testid="hub-signed-in">
        <p className="text-[13px] text-fg">
          <UIcon name="solar:check-circle-bold" size={15} className="mr-1 inline text-success" aria-hidden />
          Signed in as <strong>{st.email}</strong> at {st.domain}
        </p>
        {!st.configAt && st.configNone && <p className="text-[12px] text-fg-muted" data-testid="hub-config-none">Your company has not published connection settings to the hub yet, so this Mac uses its own.</p>}
        {st.configAt && <p className="text-[12px] text-fg-muted">Connection settings pulled {new Date(st.configAt).toLocaleString()}{st.configApplied?.length ? ` (${st.configApplied.join(', ')})` : ''}.</p>}
        {!compact && <p className="text-[12px] text-fg-muted">Every sign-in and every pull of your connection settings is kept in the hub&rsquo;s audit log.</p>}
      </section>
    );
  }

  return (
    <section className={compact ? 'space-y-3' : 'space-y-4'} data-testid="hub-signin">
      {!compact && (
        <div>
          <h2 className="text-lg font-semibold text-fg">{WORDS.title}</h2>
          <p className="mt-1 text-sm text-fg-muted">{WORDS.lead}</p>
        </div>
      )}
      {st?.waiting ? (
        <div className="rounded-xl border border-border/70 bg-bg-subtle/40 p-4" data-testid="hub-waiting" role="status">
          <p className="text-sm font-medium text-fg">Access requested</p>
          <p className="mt-1 text-[13px] text-fg-muted">
            {st.email ? <>An administrator has been asked to let <strong>{st.email}</strong> in.</> : 'An administrator has been asked to let you in.'} This screen moves on by itself once they do. You can leave it open or close the app and come back.
          </p>
          <div className="mt-3 flex gap-2">
            <Button size="sm" variant="outline" onClick={() => signIn.mutate()} disabled={signIn.isPending} data-testid="hub-retry">Use another account</Button>
          </div>
        </div>
      ) : st?.denied ? (
        <div className="rounded-xl border border-danger/40 bg-danger/5 p-4" data-testid="hub-denied" role="alert">
          <p className="text-sm font-medium text-fg">No access</p>
          <p className="mt-1 text-[13px] text-fg-muted">An administrator has not given this account access. Ask them, then sign in again.</p>
          <Button size="sm" className="mt-3" onClick={() => signIn.mutate()} disabled={signIn.isPending} data-testid="hub-retry">Sign in again</Button>
        </div>
      ) : (
        <div className="space-y-3">
          <label className="block space-y-1">
            <span className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Domain</span>
            <input
              value={shown}
              onChange={(e) => setDomain(e.target.value)}
              spellCheck={false}
              autoCapitalize="off"
              className="w-full rounded-lg border border-border/70 bg-bg px-2.5 py-1.5 text-[13px] focus:border-brand-500/50 focus:outline-none"
              aria-label="Hub domain"
              data-testid="hub-domain"
            />
          </label>
          <div className="flex items-center gap-2">
            <Button size="sm" variant="primary" onClick={() => signIn.mutate()} disabled={signIn.isPending || !shown.trim()} data-testid="hub-signin-button">
              {opened ? 'Open the sign-in again' : 'Sign in'}
            </Button>
            {onSkip && <Button size="sm" variant="ghost" onClick={onSkip} data-testid="hub-skip">Not now</Button>}
          </div>
          {opened && <p className="text-[12px] text-fg-muted" role="status">Finish signing in in your browser. This moves on by itself.</p>}
        </div>
      )}
      {err && !st?.waiting && <p className="text-[12px] text-danger" role="alert" data-testid="hub-error">{err}</p>}
    </section>
  );
}
