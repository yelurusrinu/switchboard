import { useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Modal, UIcon } from '@equal-work/ui';
import { api } from '../lib/api';

/**
 * Setting up a sign-in app on a new install (no equal-focus on this Mac,
 * which is almost everyone). One button on a service that has no app yet,
 * "Set up", opens this:
 *
 *   Open a setup file   the dispatch-setup.json a teammate exported
 *                       (Preferences → Connectors → Share setup). One file
 *                       sets up Gmail, Slack and Microsoft at once.
 *   Enter it yourself   the app's client id and secret (and the tenant for
 *                       Microsoft), with the redirect to allow in the app.
 *   equal-focus         only offered when a checkout is on this Mac.
 *
 * Everything is kept in the macOS keychain.
 */
export type SetupProvider = 'google' | 'slack' | 'microsoft';

const NAMES: Record<SetupProvider, string> = { google: 'Google', slack: 'Slack', microsoft: 'Microsoft 365' };
const WHERE: Record<SetupProvider, string> = {
  google: 'Google Cloud console → APIs & Services → Credentials → OAuth client (Web application)',
  slack: 'api.slack.com/apps → your app → Basic Information → App Credentials',
  microsoft: 'Azure portal → App registrations → your app (Overview for the ids, Certificates & secrets for the secret)',
};

export function useAppSetup() {
  return useQuery({ queryKey: ['inbox-setup'], queryFn: api.inboxSetup, staleTime: 30_000, retry: 0 });
}

function readText(f: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result ?? ''));
    r.onerror = () => reject(new Error('Could not read that file.'));
    r.readAsText(f);
  });
}

export function SetUpAppButton({ provider }: { provider: SetupProvider }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button size="sm" variant="primary" onClick={() => setOpen(true)} data-testid={`setup-${provider}`} title={`Switchboard needs a ${NAMES[provider]} sign-in app once on this Mac`}>
        Set up
      </Button>
      {open && <AppSetupDialog provider={provider} onClose={() => setOpen(false)} />}
    </>
  );
}

export function AppSetupDialog({ provider, onClose }: { provider: SetupProvider; onClose: () => void }) {
  const queryClient = useQueryClient();
  const setup = useAppSetup();
  const file = useRef<HTMLInputElement>(null);
  const [manual, setManual] = useState(false);
  const [id, setId] = useState('');
  const [secret, setSecret] = useState('');
  const [tenant, setTenant] = useState('');
  const [note, setNote] = useState<string | null>(null);
  const done = (msg: string) => {
    void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    void queryClient.invalidateQueries({ queryKey: ['inbox-setup'] });
    void queryClient.invalidateQueries({ queryKey: ['microsoft-orgs'] });
    setNote(msg);
    window.setTimeout(onClose, 900);
  };
  const importFile = useMutation({
    mutationFn: async (f: File) => {
      let parsed: unknown;
      try {
        parsed = JSON.parse(await readText(f));
      } catch {
        throw new Error('That file is not a Switchboard setup file.');
      }
      return api.inboxImportSetup(parsed);
    },
    onSuccess: (r) => done(`Set up: ${r.imported.filter((p) => p !== 'organisations').map((p) => NAMES[p as SetupProvider] ?? p).join(', ') || 'organisations'}`),
  });
  const save = useMutation({
    mutationFn: () => api.inboxSaveCredentials(provider, id.trim(), secret.trim(), tenant.trim() || undefined),
    onSuccess: () => done(`${NAMES[provider]} is set up`),
  });
  const focus = useMutation({ mutationFn: api.inboxImportFocus, onSuccess: () => done('Copied from equal-focus') });
  const err = (importFile.error ?? save.error ?? focus.error) as Error | null;
  const redirect = setup.data?.redirects?.[provider];
  const needTenant = provider === 'microsoft';
  return (
    <Modal
      open
      onClose={onClose}
      title={`Set up ${NAMES[provider]}`}
      size="sm"
      footer={
        <div className="flex w-full items-center gap-2">
          <span className={`min-w-0 flex-1 text-[12px] ${err ? 'text-danger' : 'text-success'}`}>{err?.message ?? note}</span>
          <Button size="sm" variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          {manual && (
            <Button size="sm" variant="primary" disabled={!id.trim() || !secret.trim() || (needTenant && !tenant.trim()) || save.isPending} onClick={() => save.mutate()} data-testid="setup-save">
              Save
            </Button>
          )}
        </div>
      }
    >
      <div className="space-y-3" data-testid="app-setup">
        <p className="text-[12.5px] leading-relaxed text-fg-muted">
          Switchboard signs in to {NAMES[provider]} through your organisation&apos;s app. It is needed once on this Mac and kept in the keychain.
        </p>
        <input
          ref={file}
          type="file"
          accept="application/json,.json"
          className="hidden"
          data-testid="setup-file"
          onChange={(e) => {
            const f = e.target.files?.[0];
            if (f) importFile.mutate(f);
            e.target.value = '';
          }}
        />
        <button
          type="button"
          onClick={() => file.current?.click()}
          disabled={importFile.isPending}
          className="flex w-full items-center gap-3 rounded-lg border border-brand-500/50 bg-brand-500/8 px-3 py-2.5 text-left hover:bg-brand-500/12"
          data-testid="setup-open-file"
        >
          <UIcon name="solar:file-download-linear" size={18} className="shrink-0 text-brand-600" aria-hidden />
          <span className="min-w-0 flex-1">
            <span className="block text-[13px] font-medium text-fg">Open a setup file</span>
            <span className="block text-[12px] text-fg-muted">dispatch-setup.json from a teammate (their Connectors → Share setup). Sets up Gmail, Slack and Microsoft at once.</span>
          </span>
        </button>
        {setup.data?.focus && (
          <button
            type="button"
            onClick={() => focus.mutate()}
            disabled={focus.isPending}
            className="flex w-full items-center gap-3 rounded-lg border border-border px-3 py-2.5 text-left hover:bg-bg-muted/40"
            data-testid="setup-focus"
          >
            <UIcon name="solar:copy-linear" size={18} className="shrink-0 text-fg-muted" aria-hidden />
            <span className="min-w-0 flex-1">
              <span className="block text-[13px] font-medium text-fg">Copy from equal-focus</span>
              <span className="block text-[12px] text-fg-muted">An equal-focus checkout is on this Mac</span>
            </span>
          </button>
        )}
        {!manual ? (
          <button type="button" onClick={() => setManual(true)} className="text-[12px] text-fg-muted underline underline-offset-2 hover:text-fg" data-testid="setup-manual">
            Or enter the app&apos;s details yourself
          </button>
        ) : (
          <div className="space-y-2 rounded-lg border border-border/70 p-3">
            <p className="text-[11.5px] leading-relaxed text-fg-subtle">From {WHERE[provider]}.</p>
            {(
              [
                ['Client id', id, setId, 'text'],
                ['Client secret', secret, setSecret, 'password'],
                ...(needTenant ? [['Tenant id', tenant, setTenant, 'text'] as const] : []),
              ] as const
            ).map(([label, value, set, type]) => (
              <label key={label} className="block text-[12px] text-fg-muted">
                {label}
                <input
                  value={value}
                  onChange={(e) => set(e.target.value)}
                  type={type}
                  autoComplete="off"
                  aria-label={label}
                  className="mt-1 h-8 w-full rounded-lg border border-border bg-bg-subtle/60 px-2.5 font-mono text-[12px] text-fg focus:border-brand-500/50 focus:outline-none"
                />
              </label>
            ))}
            {redirect && (
              <p className="text-[11.5px] leading-relaxed text-fg-subtle">
                The app must allow this redirect: <code className="select-all rounded bg-bg-muted px-1 font-mono text-[11px] text-fg">{redirect}</code>
              </p>
            )}
          </div>
        )}
      </div>
    </Modal>
  );
}

/** Share setup: download this Mac's apps as a setup file for a teammate. */
export function ShareSetupLink() {
  const setup = useAppSetup();
  const any = !!setup.data?.apps && Object.values(setup.data.apps).some(Boolean);
  if (!any) return null;
  return (
    <a
      href={api.inboxSetupExportUrl()}
      download="dispatch-setup.json"
      className="inline-flex items-center gap-1 text-[11.5px] text-fg-muted underline underline-offset-2 hover:text-fg"
      title="Download a setup file with this Mac's sign-in apps, so a teammate's Switchboard can connect. It contains secrets: send it privately."
      data-testid="share-setup"
      onClick={(e) => {
        if (!window.confirm('The setup file contains your organisation\'s app secrets. Send it only to teammates, privately (not in a channel). Download it?')) e.preventDefault();
      }}
    >
      <UIcon name="solar:share-linear" size={13} aria-hidden />
      Share setup
    </a>
  );
}
