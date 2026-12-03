import { useEffect, useMemo, useState } from 'react';
import { VDots } from './VDots';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Popover, Spinner, UIcon } from '@equal-work/ui';
import { api, type InboxSettings, type InboxSource, type InboxSourceState } from '../lib/api';
import { AddMicrosoftAccount, useInbox } from './Inbox';
import { SourceIcon } from './SourceIcon';
import { canUseWhatsApp, onWhatsAppForgotten, whatsappWindow } from '../lib/whatsappBridge';
import { isStructured, leftOutBy } from '../lib/inboxQuery';
import { SetUpAppButton, ShareSetupLink, type SetupProvider } from './AppSetup';

/**
 * Connectors, in Preferences: connect a source and choose what it syncs.
 *
 * The Inbox shows what came in; this is where you decide what comes in.
 * Settings save as you change them and a sync follows, so the effect is
 * visible in the Inbox a moment later.
 */
/**
 * Connectors, in Preferences: one card per service (Gmail, Slack, Microsoft
 * 365), its accounts listed inside it. Each account is a row (who, status,
 * what is waiting) that opens to what it syncs; its own menu reconnects,
 * syncs or disconnects it. "Add account" belongs to the service, not to an
 * account, so it sits on the card's header. A service with no account yet is
 * one line and a Connect button.
 *
 * Outlook and Teams are one Microsoft 365 sign-in, so they are one card: an
 * account there is the sign-in, with both Outlook and Teams settings inside.
 */
type Service = { key: 'gmail' | 'slack' | 'microsoft' | 'github' | 'freshdesk' | 'whatsapp'; label: string; blurb: string; kinds: InboxSource[] };
const SERVICES: Service[] = [
  { key: 'gmail', label: 'Gmail', blurb: 'Threads waiting on you, in the labels you choose', kinds: ['gmail'] },
  { key: 'slack', label: 'Slack', blurb: 'DMs, @mentions and channels you watch', kinds: ['slack'] },
  { key: 'microsoft', label: 'Microsoft 365', blurb: 'Outlook mail and Teams chats, one sign-in per organisation', kinds: ['outlook', 'teams'] },
  { key: 'github', label: 'GitHub', blurb: 'Review requests, mentions and comments on your pull requests. Uses the GitHub CLI sign-in on this Mac', kinds: ['github'] },
  { key: 'whatsapp', label: 'WhatsApp', blurb: 'The chats you pick, read from WhatsApp Web in a window of this app. Read only: nothing is ever sent from your number', kinds: ['whatsapp'] },
  { key: 'freshdesk', label: 'Freshdesk', blurb: "Your team's open support tickets where the customer is waiting. Your helpdesk address and an agent's API key", kinds: ['freshdesk'] },
];

export function ConnectorsSection() {
  const inbox = useInbox();
  if (inbox.isLoading) return <Spinner size="sm" label="Reading connectors" />;
  if (!inbox.data?.available) {
    return <p className="text-[13px] text-fg-muted">Connectors are available in the desktop app, where the accounts are yours.</p>;
  }
  const sources = inbox.data.sources;
  // The hosted Manager offers only what the server lists (team sources).
  const offered = SERVICES.filter((svc) => sources.some((s) => svc.kinds.includes(s.source)));
  return (
    <div className="space-y-3" data-testid="connectors">
      {offered.map((svc) => (
        <ServiceCard key={svc.key} service={svc} sources={sources.filter((s) => svc.kinds.includes(s.source))} />
      ))}
      {inbox.data.shared ? (
        <p className="px-1 text-[11.5px] leading-relaxed text-fg-subtle" data-testid="connectors-shared">
          Team connectors: everyone signed in here sees and answers these tickets; an administrator connects them. Keys are kept encrypted on this server. Your own mail and chats are in the desktop app.
        </p>
      ) : (
        <p className="px-1 text-[11.5px] leading-relaxed text-fg-subtle">
          Your organisation&apos;s Google, Slack and Microsoft sign-in apps. Tokens stay in your macOS keychain; messages in this app&apos;s local database.{' '}
          <ShareSetupLink />
        </p>
      )}
    </div>
  );
}

/** One sign-in: for Microsoft, its Outlook and Teams connections together. */
type Account = { id: string; account: string; primary: InboxSourceState; parts: InboxSourceState[] };

function accountsOf(service: Service, sources: InboxSourceState[]): Account[] {
  const connected = sources.filter((s) => s.connected);
  const by = new Map<string, Account>();
  for (const s of connected) {
    const conn = s.conn ?? s.source;
    const suffix = conn.includes('~') ? conn.slice(conn.indexOf('~')) : '';
    const id = service.key === 'microsoft' ? `microsoft${suffix}` : conn;
    const a = by.get(id) ?? { id, account: s.account ?? '', primary: s, parts: [] };
    a.parts.push(s);
    if (s.source === 'outlook') a.primary = s;
    if (!a.account && s.account) a.account = s.account;
    by.set(id, a);
  }
  return [...by.values()].sort((x, y) => x.id.length - y.id.length || x.id.localeCompare(y.id));
}

function ServiceCard({ service, sources }: { service: Service; sources: InboxSourceState[] }) {
  const queryClient = useQueryClient();
  const accounts = accountsOf(service, sources);
  const first = sources[0];
  const hasApp = sources.some((s) => s.hasCredentials);
  const [waitingFor, setWaitingFor] = useState(false);
  const [addingMs, setAddingMs] = useState(false);
  const [open, setOpen] = useState<string | null>(null);
  // Which domain or organisations this card is for (from the user's config).
  const orgs = useQuery({ queryKey: ['microsoft-orgs'], queryFn: api.microsoftOrgs, enabled: service.key === 'gmail' || service.key === 'microsoft', staleTime: 5 * 60_000, retry: 0 });
  const orgHint =
    service.key === 'gmail' && orgs.data?.googleDomain
      ? `For @${orgs.data.googleDomain}`
      : service.key === 'microsoft' && orgs.data?.items?.length
        ? `For ${orgs.data.items.map((o) => o.label).join(' or ')}`
        : '';
  const connect = useMutation({
    mutationFn: (opts: { another: boolean; conn?: string; app?: { org?: string; token?: string; domain?: string; key?: string } }) =>
      api.inboxConnect(opts.conn ?? accounts[0]?.primary.conn ?? first?.conn ?? service.kinds[0], opts.another, opts.app),
    onSuccess: ({ url }) => {
      if (service.key === 'whatsapp') {
        // Recorded. The window is where you sign in (scan the code with your phone), so show it.
        whatsappWindow('show');
        return void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      }
      setTokenAsk(false);
      setFdAsk(false);
      setFdKey('');
      // GitHub connects at once (no sign-in page).
      if (!url) return void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      window.open(url, '_blank', 'noopener');
      setWaitingFor(true);
      setAddingMs(false);
      // Look for the new account to land.
      let n = 0;
      const t = window.setInterval(() => {
        void queryClient.invalidateQueries({ queryKey: ['inbox'] });
        if (++n > 90) window.clearInterval(t);
      }, 2000);
    },
  });
  const [needsApp, setNeedsApp] = useState(false);
  const [tokenAsk, setTokenAsk] = useState(false);
  const [token, setToken] = useState('');
  // Freshdesk: the helpdesk address and an agent's API key, asked here.
  const [fdAsk, setFdAsk] = useState(false);
  const [fdDomain, setFdDomain] = useState('');
  const [fdKey, setFdKey] = useState('');
  const add = () => (service.key === 'whatsapp' && !canUseWhatsApp() ? setNeedsApp(true) : service.key === 'microsoft' ? setAddingMs(true) : service.key === 'freshdesk' ? setFdAsk(true) : connect.mutate({ another: accounts.length > 0 }));
  const problems = accounts.filter((a) => a.parts.some((p) => p.status === 'error')).length;
  const syncing = accounts.some((a) => a.parts.some((p) => p.syncing));
  const last = accounts.flatMap((a) => a.parts.map((p) => p.lastSyncAt)).filter(Boolean).sort().at(-1);
  const err = connect.error as Error | null;
  const icon = service.key === 'microsoft' ? (
    <span className="relative inline-block h-6 w-6">
      <SourceIcon source="outlook" size={18} className="absolute left-0 top-0" />
      <SourceIcon source="teams" size={15} className="absolute bottom-0 right-0" />
    </span>
  ) : (
    <SourceIcon source={service.kinds[0]} size={22} />
  );

  return (
    <section className="overflow-hidden rounded-xl border border-border/70 bg-bg-subtle/40" data-testid={`service-${service.key}`}>
      <header className="flex items-center gap-3 px-4 py-3">
        <span className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-bg/60 ring-1 ring-border/60">{icon}</span>
        <div className="min-w-0 flex-1">
          <p className="text-[14px] font-medium text-fg">{service.label}</p>
          <p className="truncate text-[12px] text-fg-muted">
            {accounts.length
              ? [
                  `${accounts.length} account${accounts.length > 1 ? 's' : ''}`,
                  syncing ? 'syncing' : last ? `synced ${relative(last)}` : '',
                  problems ? `${problems} need${problems > 1 ? '' : 's'} attention` : '',
                  orgHint,
                ]
                  .filter(Boolean)
                  .join(' · ')
              : orgHint
                ? `${service.blurb}. ${orgHint}`
                : service.blurb}
          </p>
          {err && <p className="mt-0.5 text-[12px] text-danger">{err.message}</p>}
          {needsApp && service.key === 'whatsapp' && (
            <p className="mt-0.5 text-[12px] text-warning" data-testid="whatsapp-needs-app">
              WhatsApp is read in a window of the Switchboard app on your Mac. Open this in the app to connect it.
            </p>
          )}
          {service.key === 'github' && err && !tokenAsk && (
            <button type="button" className="mt-0.5 text-[12px] text-fg-muted underline underline-offset-2 hover:text-fg" onClick={() => setTokenAsk(true)}>
              Use a personal access token instead
            </button>
          )}
          {tokenAsk && (
            <form
              className="mt-2 flex items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault();
                if (token.trim()) connect.mutate({ another: accounts.length > 0, app: { token: token.trim() } });
              }}
            >
              <input
                type="password"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                placeholder="ghp_… (notifications and repo access)"
                aria-label="GitHub personal access token"
                autoComplete="off"
                className="h-8 min-w-0 flex-1 rounded-lg border border-border bg-bg-subtle/60 px-2 text-[12.5px] text-fg"
              />
              <Button size="sm" variant="primary" type="submit" disabled={!token.trim() || connect.isPending}>
                Connect
              </Button>
            </form>
          )}
          {fdAsk && (
            <form
              className="mt-2 grid gap-2"
              data-testid="freshdesk-connect"
              onSubmit={(e) => {
                e.preventDefault();
                if (fdDomain.trim() && fdKey.trim()) connect.mutate({ another: accounts.length > 0, app: { domain: fdDomain.trim(), key: fdKey.trim() } });
              }}
            >
              <input
                value={fdDomain}
                onChange={(e) => setFdDomain(e.target.value)}
                placeholder="yourcompany.freshdesk.com"
                aria-label="Freshdesk helpdesk address"
                autoComplete="off"
                className="h-8 min-w-0 rounded-lg border border-border bg-bg-subtle/60 px-2 text-[12.5px] text-fg"
              />
              <input
                type="password"
                value={fdKey}
                onChange={(e) => setFdKey(e.target.value)}
                placeholder="API key (Profile settings → View API key)"
                aria-label="Freshdesk API key"
                autoComplete="off"
                className="h-8 min-w-0 rounded-lg border border-border bg-bg-subtle/60 px-2 text-[12.5px] text-fg"
              />
              <span className="flex justify-end gap-1">
                <Button size="sm" variant="primary" type="submit" disabled={!fdDomain.trim() || !fdKey.trim() || connect.isPending}>
                  {connect.isPending ? 'Checking…' : 'Connect'}
                </Button>
                <Button size="sm" variant="ghost" type="button" onClick={() => setFdAsk(false)}>
                  Cancel
                </Button>
              </span>
            </form>
          )}
          {waitingFor && connect.isSuccess && <p className="mt-0.5 text-[12px] text-fg-muted">Finish signing in in your browser; the account appears here.</p>}
        </div>
        {!hasApp && service.key !== 'github' && service.key !== 'freshdesk' ? (
          <SetUpAppButton provider={(service.key === 'gmail' ? 'google' : service.key) as SetupProvider} />
        ) : tokenAsk || fdAsk ? null : accounts.length ? (
          <Button size="sm" variant="ghost" onClick={add} disabled={connect.isPending} data-testid={`add-account-${service.key}`}>
            <UIcon name="solar:add-circle-linear" size={15} aria-hidden />
            Add account
          </Button>
        ) : (
          <Button size="sm" variant="primary" onClick={add} disabled={connect.isPending} data-testid={`connect-${service.key}`}>
            Connect
          </Button>
        )}
      </header>
      {accounts.length > 0 && (
        <ul className="border-t border-border/50">
          {accounts.map((a) => (
            <AccountRow
              key={a.id}
              service={service}
              account={a}
              open={open === a.id}
              onToggle={() => setOpen((cur) => (cur === a.id ? null : a.id))}
              onReconnect={() => connect.mutate({ another: false, conn: a.primary.conn ?? a.primary.source })}
            />
          ))}
        </ul>
      )}
      {addingMs && (
        <AddMicrosoftAccount
          busy={connect.isPending}
          error={connect.error ? (connect.error as Error).message : null}
          onClose={() => setAddingMs(false)}
          onConnect={(app) => connect.mutate({ another: accounts.length > 0, app })}
        />
      )}
    </section>
  );
}

function AccountRow({
  service,
  account,
  open,
  onToggle,
  onReconnect,
}: {
  service: Service;
  account: Account;
  open: boolean;
  onToggle: () => void;
  onReconnect: () => void;
}) {
  const queryClient = useQueryClient();
  const disconnect = useMutation({
    mutationFn: () => api.inboxDisconnect(account.primary.conn ?? account.primary.source),
    onSuccess: () => {
      // WhatsApp: the window's own sign-in goes too, so nothing stays signed in once it is disconnected here.
      if (service.key === 'whatsapp') whatsappWindow('forget');
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    },
  });
  const sync = useMutation({
    mutationFn: async () => {
      for (const p of account.parts) await api.inboxSync(p.conn ?? p.source);
    },
    onSettled: () => window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 1500),
  });
  const error = account.parts.find((p) => p.status === 'error')?.error;
  const syncing = account.parts.some((p) => p.syncing) || sync.isPending;
  const waiting = account.parts.reduce((n, p) => n + (p.lastSyncCount ?? 0), 0);
  const last = account.parts.map((p) => p.lastSyncAt).filter(Boolean).sort().at(-1);
  const dot = error ? 'bg-warning' : syncing ? 'bg-brand-400 animate-pulse' : 'bg-success';
  const status = error ? 'Needs attention' : syncing ? 'Syncing…' : last ? `Synced ${relative(last)}` : 'Connected';
  // Nothing missed (Inbox v2 A5): a sync that could not read its whole
  // window says so, quietly, rather than looking complete.
  const partial = !error && !syncing && account.parts.some((p) => p.lastComplete === false);
  const summary =
    service.key === 'microsoft'
      ? account.parts.map((p) => `${p.source === 'outlook' ? 'Outlook' : 'Teams'} · ${describe(p.source, p.settings ?? {})}`).join('  ·  ')
      : describe(account.primary.source, account.primary.settings ?? {});
  const who = account.account || 'Connected account';
  return (
    <li className="border-b border-border/40 last:border-b-0" data-testid="account-row">
      <div className="flex items-center gap-3 px-4 py-2.5">
        <button type="button" onClick={onToggle} aria-expanded={open} className="flex min-w-0 flex-1 items-center gap-3 text-left" title="What this account syncs">
          <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={13} className="shrink-0 text-fg-subtle" aria-hidden />
          <span className="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-brand-500/15 text-[12px] font-semibold uppercase text-brand-300">{who[0]}</span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[13px] text-fg">{who}</span>
            <span className="flex items-center gap-1.5 truncate text-[12px] text-fg-muted">
              <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${dot}`} aria-hidden />
              {status}
              {waiting ? ` · ${waiting} waiting` : ''}
              {partial && (
                <span className="text-warning" title="The last sync stopped before reading everything in its window (more mail than it reads at once). Leave-out rules for busy senders help; older items show at the next sync.">
                  {' '}· some may be missing
                </span>
              )}
              {!open && <span className="truncate text-fg-subtle"> · {summary}</span>}
            </span>
          </span>
        </button>
        <Popover
          align="end"
          trigger={({ toggle, ref }) => (
            <button
              ref={ref as React.RefObject<HTMLButtonElement>}
              type="button"
              onClick={toggle}
              aria-label={`Actions for ${who}`}
              className="grid h-7 w-7 shrink-0 place-items-center rounded-md text-fg-subtle hover:bg-bg-muted hover:text-fg"
              data-testid="account-menu"
            >
              <VDots size={16} />
            </button>
          )}
        >
          {(close) => (
            <div className="min-w-[11rem] py-1 text-[13px]" role="menu">
              {[
                { label: 'Sync now', icon: 'solar:refresh-linear', run: () => sync.mutate() },
                { label: 'Reconnect', icon: 'solar:link-round-linear', run: onReconnect },
                {
                  label: 'Disconnect',
                  icon: 'solar:link-broken-linear',
                  danger: true,
                  run: () =>
                    window.confirm(
                      service.key === 'microsoft'
                        ? `Disconnect ${who}? Outlook and Teams share this sign-in, so both stop, and their messages leave the Inbox.`
                        : service.key === 'whatsapp'
                          ? `Disconnect WhatsApp? What Switchboard kept of your chats is deleted, and the window is signed out. Your WhatsApp itself is not touched.`
                          : `Disconnect ${who}? Its messages leave the Inbox.`,
                    ) && disconnect.mutate(),
                },
              ].map((item) => (
                <button
                  key={item.label}
                  type="button"
                  role="menuitem"
                  onClick={() => {
                    close();
                    item.run();
                  }}
                  className={`flex w-full items-center gap-2 px-3 py-1.5 text-left hover:bg-bg-muted ${item.danger ? 'text-danger' : 'text-fg'}`}
                >
                  <UIcon name={item.icon} size={14} aria-hidden />
                  {item.label}
                </button>
              ))}
            </div>
          )}
        </Popover>
      </div>
      {error && (
        <p className="-mt-1 px-4 pb-2 pl-[4.25rem] text-[12px] text-warning" data-testid="account-error">
          {error}{' '}
          <button type="button" onClick={onReconnect} className="underline underline-offset-2 hover:text-fg">
            Reconnect
          </button>
        </p>
      )}
      {open && (
        <div className="space-y-4 border-t border-border/40 bg-bg/40 px-4 py-4 pl-[4.25rem]">
          {account.parts.map((p) => (
            <div key={p.conn ?? p.source}>
              {service.key === 'microsoft' && (
                <p className="mb-2 flex items-center gap-1.5 text-[12px] font-medium text-fg">
                  <SourceIcon source={p.source} size={13} /> {p.source === 'outlook' ? 'Outlook' : 'Teams'}
                </p>
              )}
              <ConnectorSettings state={p} />
            </div>
          ))}
        </div>
      )}
    </li>
  );
}

function relative(iso: string): string {
  const m = Math.round((Date.now() - new Date(iso).getTime()) / 60000);
  if (m < 1) return 'just now';
  if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60);
  return h < 24 ? `${h}h ago` : `${Math.round(h / 24)}d ago`;
}

export function ConnectorSettings({ state }: { state: InboxSourceState }) {
  const queryClient = useQueryClient();
  const settings: InboxSettings = state.settings ?? {};
  const save = useMutation({
    mutationFn: (next: InboxSettings) => api.inboxSaveSettings(state.conn ?? state.source, next),
    onMutate: async (next) => {
      queryClient.setQueryData(['inbox'], (d: { sources: InboxSourceState[] } | undefined) =>
        d ? { ...d, sources: d.sources.map((s) => ((s.conn ?? s.source) === (state.conn ?? state.source) ? { ...s, settings: next } : s)) } : d,
      );
    },
    onSettled: () => window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 1500),
  });
  const set = (patch: Partial<InboxSettings>) => save.mutate({ ...settings, ...patch });
  return (
    <div data-testid={`settings-${state.conn ?? state.source}`}>
      {(
        <div className="space-y-4">
          {state.source === 'outlook' || state.source === 'teams' ? (
            <p className="text-[12px] text-fg-muted">
              {state.source === 'outlook'
                ? 'Every folder of your mailbox (Focused Inbox users keep real mail in subfolders), grouped into conversations.'
                : '1:1, group and meeting chats where someone else spoke last. Channel messages need your IT admin to allow them, so they are left out.'}
            </p>
          ) : state.source === 'whatsapp' ? (
            <WhatsAppSettings state={state} settings={settings} set={set} />
          ) : state.source === 'freshdesk' ? (
            <p className="text-[12px] text-fg-muted">
              Open tickets where the customer wrote last, by who has them (Unassigned first). A reply here is a reply on the ticket, emailed to the customer by Freshdesk; tick Private note for agents only.
            </p>
          ) : state.source === 'github' ? (
            <p className="text-[12px] text-fg-muted">
              Your GitHub notifications: review requests, mentions, assignments and comments on your pull requests and issues. A reply here is a comment on GitHub.
            </p>
          ) : state.source === 'gmail' ? (
            <OptionPicker
              conn={state.conn ?? 'gmail'}
              source="gmail"
              title="Labels"
              hint="Threads waiting on you in these labels. Inbox is used when none are chosen."
              selected={settings.labels?.length ? settings.labels : ['INBOX']}
              names={settings.names}
              onChange={(ids, names) => set({ labels: ids, names: { ...settings.names, ...names } })}
            />
          ) : (
            <>
              <div className="space-y-2">
                <Toggle label="Direct messages" hint="DMs where the other person spoke last" on={!settings.noDMs} onChange={(on) => set({ noDMs: !on })} />
                <Toggle label="@mentions" hint="Anywhere you were tagged and have not replied or reacted" on={!settings.noMentions} onChange={(on) => set({ noMentions: !on })} />
                <Toggle label="@here / @channel" hint="Announcements to everyone in channels you are in, until you reply or react" on={!settings.noGroupMentions} onChange={(on) => set({ noGroupMentions: !on })} />
              </div>
              <OptionPicker
                conn={state.conn ?? 'slack'}
                source="slack"
                title="Watched channels"
                hint="Every unanswered message in these channels, even without a mention (support, on-call)."
                selected={settings.channels ?? []}
                names={settings.names}
                onChange={(ids, names) => set({ channels: ids, names: { ...settings.names, ...names } })}
              />
            </>
          )}
          <label className="flex items-center justify-between gap-3 text-[13px]">
            <span>
              <span className="text-fg">Look back</span>
              <span className="block text-[11.5px] text-fg-subtle">Older messages are left out</span>
            </span>
            <select
              // Freshdesk looks back a month unless set (tickets outlive chats).
              value={settings.windowDays || (state.source === 'freshdesk' ? 30 : 7)}
              onChange={(e) => set({ windowDays: Number(e.target.value) })}
              aria-label="Look back"
              className="h-8 rounded-lg border border-border bg-bg-subtle/60 px-2 text-[12.5px] text-fg"
            >
              {[1, 3, 7, 14, 30].map((d) => (
                <option key={d} value={d}>
                  {d === 1 ? '1 day' : `${d} days`}
                </option>
              ))}
            </select>
          </label>
          <Muted list={settings.muted ?? []} onChange={(muted) => set({ muted })} source={state.source} />
          {save.isError && <p className="text-[12px] text-danger">{(save.error as Error).message}</p>}
        </div>
      )}
    </div>
  );
}

export function describe(source: InboxSource, s: InboxSettings): string {
  const days = `${s.windowDays || 7} days${s.muted?.length ? ` · ${s.muted.length} leave-out rule${s.muted.length > 1 ? 's' : ''}` : ''}`;
  if (source === 'outlook') return `Whole mailbox · ${days}`;
  if (source === 'teams') return `1:1 and group chats · ${days}`;
  if (source === 'github') return `Notifications · ${days}`;
  if (source === 'freshdesk') return `Open tickets · ${s.windowDays || 30} days${s.muted?.length ? ` · ${s.muted.length} leave-out rule${s.muted.length > 1 ? 's' : ''}` : ''}`;
  if (source === 'whatsapp') {
    // Chats, not channels, and no look-back: what is read is what the window shows, for the chats you picked.
    const n = s.channels?.length ?? 0;
    return n ? `${n} chat${n > 1 ? 's' : ''} picked · read only` : 'No chats picked yet · read only';
  }
  if (source === 'gmail') {
    const labels = s.labels?.length ? s.labels.map((l) => s.names?.[l] ?? prettyLabel(l)) : ['Inbox'];
    return `${labels.slice(0, 3).join(', ')}${labels.length > 3 ? ` +${labels.length - 3}` : ''} · ${days}`;
  }
  const parts = [!s.noDMs && 'DMs', !s.noMentions && 'mentions', !s.noGroupMentions && '@here', s.channels?.length ? `${s.channels.length} channel${s.channels.length > 1 ? 's' : ''}` : ''].filter(Boolean);
  return `${parts.join(', ') || 'Nothing'} · ${days}`;
}

function prettyLabel(id: string): string {
  return ({ INBOX: 'Inbox', IMPORTANT: 'Important', STARRED: 'Starred' } as Record<string, string>)[id] ?? id;
}

function OptionPicker({
  conn,
  source,
  title,
  hint,
  selected,
  names,
  onChange,
}: {
  conn: string;
  source: InboxSource;
  title: string;
  hint: string;
  selected: string[];
  names?: Record<string, string>;
  onChange: (ids: string[], names: Record<string, string>) => void;
}) {
  const [filter, setFilter] = useState('');
  const [browsing, setBrowsing] = useState(false);
  const options = useQuery({
    queryKey: ['inbox-options', conn],
    queryFn: () => api.inboxOptions(conn),
    enabled: browsing,
    staleTime: 5 * 60_000,
  });
  const list = useMemo(() => {
    const needle = filter.trim().toLowerCase();
    return (options.data?.items ?? []).filter((o) => !needle || o.name.toLowerCase().includes(needle));
  }, [options.data, filter]);
  const toggle = (id: string, name: string) => {
    const next = selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id];
    onChange(next, { [id]: name });
  };
  const label = (id: string) => names?.[id] ?? options.data?.items.find((o) => o.id === id)?.name ?? prettyLabel(id);

  return (
    <div className="space-y-2">
      <div>
        <p className="text-[13px] text-fg">{title}</p>
        <p className="text-[11.5px] text-fg-subtle">{hint}</p>
      </div>
      <div className="flex flex-wrap gap-1.5">
        {selected.map((id) => (
          <span key={id} className="inline-flex items-center gap-1 rounded-full border border-border/70 bg-bg-subtle/60 py-0.5 pl-2.5 pr-1 text-[12px] text-fg">
            {source === 'slack' ? '#' : ''}
            {label(id)}
            <button
              type="button"
              aria-label={`Remove ${label(id)}`}
              onClick={() => onChange(selected.filter((x) => x !== id), {})}
              className="grid h-4 w-4 place-items-center rounded-full text-fg-subtle hover:bg-bg-muted hover:text-fg"
            >
              <UIcon name="solar:close-circle-linear" size={12} aria-hidden />
            </button>
          </span>
        ))}
        <button
          type="button"
          onClick={() => setBrowsing((v) => !v)}
          className="inline-flex items-center gap-1 rounded-full border border-dashed border-border px-2.5 py-0.5 text-[12px] text-fg-muted hover:text-fg"
        >
          <UIcon name="solar:add-circle-linear" size={12} aria-hidden />
          {browsing ? 'Done' : `Add ${source === 'gmail' ? 'labels' : source === 'whatsapp' ? 'chats' : 'channels'}`}
        </button>
      </div>
      {browsing && (
        <div className="rounded-lg border border-border/70">
          <input
            autoFocus
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder={source === 'gmail' ? 'Filter labels' : source === 'whatsapp' ? 'Filter chats' : 'Filter channels'}
            aria-label={source === 'gmail' ? 'Filter labels' : source === 'whatsapp' ? 'Filter chats' : 'Filter channels'}
            className="w-full border-b border-border/60 bg-transparent px-3 py-2 text-[12.5px] text-fg placeholder:text-fg-subtle focus:outline-none"
          />
          <ul className="max-h-56 overflow-y-auto py-1" role="listbox" aria-multiselectable>
            {options.isLoading && (
              <li className="px-3 py-2">
                <Spinner size="sm" label="Reading" />
              </li>
            )}
            {options.isError && <li className="px-3 py-2 text-[12px] text-danger">{(options.error as Error).message}</li>}
            {list.map((o) => (
              <li key={o.id}>
                <label className="flex cursor-pointer items-center gap-2 px-3 py-1.5 text-[12.5px] text-fg hover:bg-bg-muted">
                  <input type="checkbox" checked={selected.includes(o.id)} onChange={() => toggle(o.id, o.name)} />
                  <span className="min-w-0 flex-1 truncate">
                    {source === 'slack' ? (o.private ? '🔒 ' : '#') : ''}
                    {o.name}
                  </span>
                  {o.system && <span className="text-[10.5px] text-fg-subtle">Gmail</span>}
                  {typeof o.members === 'number' && o.members > 0 && <span className="text-[10.5px] tabular-nums text-fg-subtle">{o.members}</span>}
                </label>
              </li>
            ))}
            {options.data && list.length === 0 && <li className="px-3 py-2 text-[12px] text-fg-muted">Nothing matches.</li>}
          </ul>
        </div>
      )}
    </div>
  );
}

function Toggle({ label, hint, on, onChange }: { label: string; hint: string; on: boolean; onChange: (on: boolean) => void }) {
  return (
    <label className="flex cursor-pointer items-center justify-between gap-3 text-[13px]">
      <span>
        <span className="text-fg">{label}</span>
        <span className="block text-[11.5px] text-fg-subtle">{hint}</span>
      </span>
      <input type="checkbox" role="switch" checked={on} onChange={(e) => onChange(e.target.checked)} aria-label={label} />
    </label>
  );
}

/**
 * Rules that keep items out of the Inbox, in the search box's Gmail-style
 * syntax (from:support@acme.com, subject:"weekly report", in:#random). A plain
 * name or address, as older mutes were written, means who sent it. Each rule
 * shows how many items it catches right now, so a too-wide one is obvious.
 */
function Muted({ list, onChange, source }: { list: string[]; onChange: (l: string[]) => void; source: InboxSource }) {
  const [draft, setDraft] = useState('');
  const inbox = useQuery({ queryKey: ['inbox', 'all-for-rules', source], queryFn: () => api.inboxAll(), staleTime: 30_000 });
  const items = (inbox.data?.items ?? []).filter((i) => i.source === source);
  const count = (rule: string) => items.filter((i) => leftOutBy(rule, i)).length;
  const add = () => {
    const v = draft.trim();
    if (v && !list.includes(v)) onChange([...list, v]);
    setDraft('');
  };
  return (
    <div className="space-y-1.5" data-testid={`leave-out-${source}`}>
      <p className="text-[13px] text-fg">Leave out</p>
      <p className="text-[11.5px] text-fg-subtle">
        Filters like Gmail&apos;s. <code className="font-mono text-fg-muted">from:support@acme.com</code>,{' '}
        <code className="font-mono text-fg-muted">subject:&quot;weekly report&quot;</code>, <code className="font-mono text-fg-muted">in:#random</code>. A plain name or address means who sent it.
      </p>
      <ul className="space-y-1">
        {list.map((m) => {
          const n = count(m);
          return (
            <li key={m} className="flex items-center gap-2 rounded-lg border border-border/60 bg-bg-muted/30 px-2.5 py-1">
              <UIcon name="solar:filter-linear" size={12} className="text-fg-subtle" aria-hidden />
              <code className="min-w-0 flex-1 truncate font-mono text-[12px] text-fg">{isStructured(m) ? m : `from:${m}`}</code>
              <span className="shrink-0 text-[11px] tabular-nums text-fg-subtle" title="Items this rule is keeping out of the Inbox now">
                {inbox.data ? `${n} hidden` : ''}
              </span>
              <button type="button" aria-label={`Remove rule ${m}`} onClick={() => onChange(list.filter((x) => x !== m))} className="grid h-5 w-5 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
                <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
              </button>
            </li>
          );
        })}
      </ul>
      <form
        className="flex items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          add();
        }}
      >
        <input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder="from:noreply@  or  subject:&quot;newsletter&quot;"
          aria-label="Add a leave-out rule"
          className="h-7 min-w-0 flex-1 rounded-md border border-border/70 bg-transparent px-2.5 font-mono text-[12px] text-fg placeholder:font-sans placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
        />
        {draft.trim() && <span className="shrink-0 text-[11px] tabular-nums text-fg-subtle">{count(draft.trim())} would be hidden</span>}
        <Button size="sm" variant="ghost" type="submit" disabled={!draft.trim()}>
          Add rule
        </Button>
      </form>
    </div>
  );
}

export { SourceIcon };
export function ConnectorsHint({ onOpen }: { onOpen: () => void }) {
  return (
    <Button size="sm" variant="ghost" onClick={onOpen}>
      <UIcon name="solar:settings-linear" size={14} aria-hidden />
      Connectors
    </Button>
  );
}


/**
 * WhatsApp's settings: what the window says, and which chats to bring in.
 *
 * Read only. The window is WhatsApp Web, signed in by you, and Switchboard looks at what it shows. It never sends, reacts,
 * marks anything read or opens a chat, so your number is not at risk from it. Only the chats you pick here are kept.
 */
function WhatsAppSettings({ state, settings, set }: { state: InboxSourceState; settings: InboxSettings; set: (patch: Partial<InboxSettings>) => void }) {
  const queryClient = useQueryClient();
  const status = useQuery({ queryKey: ['whatsapp-state'], queryFn: api.whatsappState, refetchInterval: 5000, retry: 0 });
  useEffect(() => onWhatsAppForgotten(() => void queryClient.invalidateQueries({ queryKey: ['whatsapp-state'] })), [queryClient]);
  const inApp = canUseWhatsApp();
  const page = status.data?.state ?? '';
  const words =
    !inApp ? 'Open Switchboard on your Mac to use WhatsApp.'
    : page === 'ready' && (status.data?.rows ?? 0) === 0 ? 'Signed in, but Switchboard could not read the chat list (WhatsApp may have changed its page, or it is still loading). Nothing is read until it can.'
    : page === 'ready' ? 'Signed in. Switchboard is reading the chats you pick.'
    : page === 'qr' ? 'Waiting for you to scan the code with your phone (WhatsApp → Linked devices).'
    : page === 'unsupported' ? 'WhatsApp Web did not accept this window. Nothing is read.'
    : 'Not open yet. Show the window to sign in.';
  const dot = page === 'ready' && (status.data?.rows ?? 0) > 0 ? 'bg-success' : page === 'unsupported' ? 'bg-warning' : 'bg-fg-subtle';
  return (
    <div className="space-y-3" data-testid="whatsapp-settings">
      <p className="flex items-center gap-2 text-[12.5px] text-fg">
        <span className={`h-1.5 w-1.5 rounded-full ${dot}`} aria-hidden />
        <span data-testid="whatsapp-status">{words}</span>
      </p>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="ghost" onClick={() => whatsappWindow('show')} disabled={!inApp} data-testid="whatsapp-show">
          Show the WhatsApp window
        </Button>
      </div>
      <p className="text-[12px] text-fg-muted">
        Read only. Switchboard looks at what WhatsApp Web shows, like you would, and never sends, reacts, marks as read or opens a chat. Chats you do not pick are not kept. New messages show here while the window is open, in the background, or the app is running.
      </p>
      <OptionPicker
        conn={state.conn ?? 'whatsapp'}
        source="whatsapp"
        title="Chats to bring in"
        hint="Pick the groups or people to read. Only these are kept. The list is what the window has shown so far: scroll your chat list in the window to add more names."
        selected={settings.channels ?? []}
        names={settings.names}
        onChange={(ids, names) => set({ channels: ids, names: { ...settings.names, ...names } })}
      />
    </div>
  );
}
