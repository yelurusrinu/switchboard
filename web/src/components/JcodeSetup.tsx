import { useEffect, useState } from 'react';
import { Button, CodeBlock, Input, Spinner, Tabs, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { API_KEY_PROVIDERS, api, ApiError, type ProviderAuth, type Runtime } from '../lib/api';
import { RuntimeIcon } from './RuntimeIcon';
import { RuntimeStatusMark } from './RuntimeStatusMark';

/**
 * The runtimes this machine can run sessions with, one tab each.
 *
 * This was a single scrolling column: jcode's install step, then its
 * providers, then a paragraph about Claude Code bolted on the end, and Codex
 * missing altogether even though the Manager had been able to drive it for a
 * while. That ordering said jcode was the subject and the others were
 * footnotes, which stopped being true at three runtimes.
 *
 * A tab each says what is actually the case: three peers, any of which a
 * session can be started with, each ready or not on its own terms. The tab
 * itself carries the runtime's mark and a tick, so the answer to "what can I
 * use right now" is visible without opening any of them.
 *
 * They are not equally optional, and the tabs do not pretend otherwise: jcode
 * is what the Manager falls back to, and its tab still leads with installing
 * it. The other two say plainly that without them sessions simply run through
 * jcode.
 */

const INSTALL_COMMAND = 'curl -fsSL https://jcode.sh/install | bash';
// Only shown by a server too old to say what it runs (the Windows app always says).
const CLAUDE_INSTALL_COMMAND = 'curl -fsSL https://claude.ai/install.sh | bash';
const CODEX_INSTALL_COMMAND = 'curl -fsSL https://chatgpt.com/codex/install.sh | sh';

/**
 * Install a runtime from here, rather than printing a command to paste.
 *
 * Copying a command into a terminal is fine on a laptop, where the terminal is
 * already in front of you. On a server it means an SSH detour for something
 * the Manager can do on the host it is already running on, and it is why a
 * fresh instance shows a setup screen that cannot be finished from the browser.
 *
 * The command is still shown. Installing software is not something to do to
 * someone silently, and seeing it is what makes the button approvable rather
 * than a leap of faith. What is gone is the requirement to run it yourself.
 *
 * Long-running by nature: npm and a download take minutes, so the button says
 * what it is doing and the output is kept on failure. "Installing" with no
 * further signal for two minutes reads as a hang.
 */
function InstallRuntimeButton({
  runtime,
  label,
  command,
  onInstalled,
}: {
  runtime: 'jcode' | 'codex' | 'claude-code';
  label: string;
  command: string;
  onInstalled: () => void;
}) {
  const install = useMutation({
    mutationFn: () => api.installRuntime(runtime),
    onSuccess: (result) => {
      // Only refresh when something actually changed. A failed install that
      // triggers a recheck makes the panel flicker for no reason.
      if (result.installed) onInstalled();
    },
  });

  const result = install.data;

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" onClick={() => install.mutate()} disabled={install.isPending}>
          {install.isPending ? `Installing ${label}…` : `Install ${label}`}
        </Button>
        <span className="text-xs text-fg-subtle">
          runs <code className="rounded bg-bg-subtle/60 px-1 py-0.5">{command}</code> on this machine
        </span>
      </div>

      {install.isPending && (
        <p className="text-xs text-fg-subtle">
          This downloads and can take a few minutes. Leaving the page does not stop it.
        </p>
      )}

      {/* A failure is worth more than a status: "npm not found" and a
          permission error on the global prefix are the two common ones, and
          both are obvious from the installer's own output and invisible
          without it. */}
      {install.isError && (
        <p className="text-xs text-danger">The install could not be started.</p>
      )}
      {result && !result.installed && (
        <div className="space-y-1">
          <p className="text-xs text-danger">{result.error ?? `${label} did not install.`}</p>
          {result.log && (
            <pre className="max-h-40 overflow-auto rounded bg-bg-subtle/60 p-2 font-mono text-[11px] leading-relaxed text-fg-muted">
              {result.log}
            </pre>
          )}
        </div>
      )}
      {result?.installed && (
        <p className="text-xs text-success">
          {result.alreadyPresent ? `${label} was already installed.` : `${label} installed.`}
        </p>
      )}
    </div>
  );
}

/**
 * What a runtime tab needs to draw its tick before you open it.
 *
 * `checking` is distinct from `absent` on purpose. Folding the two together
 * makes the panel say "Not installed" while the question is still in flight,
 * and that guess is wrong on exactly the machines that do have the runtime —
 * they see a flash of the wrong answer and may believe it.
 */
type Readiness = { state: 'ready' | 'blocked' | 'absent' | 'checking'; detail: string };

export function JcodeSetup() {
  const queryClient = useQueryClient();
  const [tab, setTab] = useState<Runtime>('jcode');

  const status = useQuery({
    queryKey: ['jcode-status'],
    queryFn: api.jcodeStatus,
    staleTime: 15_000,
  });

  const auth = useQuery({
    queryKey: ['jcode-auth'],
    queryFn: api.jcodeAuth,
    // Asking jcode for provider status before it's even installed would just
    // be another way of learning "not installed".
    enabled: status.data?.installed === true,
    staleTime: 15_000,
  });

  const claude = useQuery({
    queryKey: ['claude', 'status'],
    queryFn: api.claudeStatus,
    // The CLI does not appear and disappear within a sitting.
    staleTime: 5 * 60 * 1000,
    // A Manager too old to know the endpoint answers 404, which is a fine
    // answer to "is this available" and not worth retrying.
    retry: false,
  });

  const codex = useQuery({
    queryKey: ['codex', 'status'],
    queryFn: api.codexStatus,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });

  const recheck = useMutation({
    mutationFn: api.recheckJcode,
    onSuccess: (result) => {
      queryClient.setQueryData(['jcode-status'], result);
      void queryClient.invalidateQueries({ queryKey: ['jcode-auth'] });
      void queryClient.invalidateQueries({ queryKey: ['claude', 'status'] });
      void queryClient.invalidateQueries({ queryKey: ['codex', 'status'] });
    },
  });

  if (status.isLoading) {
    return (
      <div className="flex items-center justify-center py-10">
        <Spinner size="md" label="Checking jcode" />
      </div>
    );
  }

  const installed = status.data?.installed ?? false;
  // The server says what its install buttons run, so a Windows machine never shows (or is asked to run) a curl line.
  const installCommands = status.data?.installCommands ?? {};
  const onWindows = status.data?.platform === 'windows';

  const jcodeReady: Readiness = !installed
    ? { state: 'blocked', detail: 'jcode is not installed on this machine' }
    : status.data?.connectionState !== 'CONNECTED'
      ? { state: 'blocked', detail: `jcode ${status.data?.version ?? ''} is installed but not reachable` }
      : auth.data?.anyAvailable === false
        ? { state: 'blocked', detail: 'jcode is installed, but no provider is signed in' }
        : { state: 'ready', detail: `jcode ${status.data?.version ?? ''} is installed and connected` };

  const claudeReady: Readiness = claude.isPending
    ? { state: 'checking', detail: 'Still checking for Claude Code' }
    : claude.data?.available
      ? { state: 'ready', detail: `Claude Code ${claude.data.version ?? ''} is installed` }
      : { state: 'absent', detail: 'Claude Code is not installed. It is optional.' };

  /*
   * Codex has two ways to be unready and they need different fixes, so they
   * get different marks: a missing CLI is "absent" like Claude Code, but one
   * that is installed and signed out is "blocked" — you have everything except
   * a command you have not run, and a session started now would die on its
   * first turn.
   */
  const codexReady: Readiness = codex.isPending
    ? { state: 'checking', detail: 'Still checking for Codex' }
    : !codex.data?.available
      ? { state: 'absent', detail: 'Codex is not installed. It is optional.' }
      : codex.data.loggedIn === false
        ? { state: 'blocked', detail: codex.data.authDetail ?? 'Codex is installed but signed out' }
        : { state: 'ready', detail: `Codex ${codex.data.version ?? ''} is installed and signed in` };

  const tabFor = (runtime: Runtime, label: string, ready: Readiness) => ({
    value: runtime,
    icon: <RuntimeIcon runtime={runtime} size={14} />,
    label: (
      <span className="flex items-center gap-1.5" data-runtime-tab={runtime}>
        {label}
        <RuntimeStatusMark
          state={ready.state}
          detail={ready.detail}
          size={13}
          inheritColor={tab === runtime}
        />
      </span>
    ),
  });

  return (
    <div className="space-y-5">
      <Tabs
        variant="pill"
        value={tab}
        onChange={(value) => setTab(value as Runtime)}
        items={[
          tabFor('jcode', 'jcode', jcodeReady),
          tabFor('claude-code', 'Claude Code', claudeReady),
          tabFor('codex', 'Codex', codexReady),
        ]}
      />

      {tab === 'jcode' ? (
        <JcodeTab
          installed={installed}
          version={status.data?.version}
          connected={status.data?.connectionState === 'CONNECTED'}
          auth={auth.data}
          authLoading={auth.isLoading}
          onRecheck={() => recheck.mutate()}
          rechecking={recheck.isPending}
          installCommand={installCommands.jcode ?? INSTALL_COMMAND}
          onWindows={onWindows}
        />
      ) : tab === 'claude-code' ? (
        <ClaudeCodeTab
          ready={claudeReady}
          version={claude.data?.version}
          onRecheck={() => recheck.mutate()}
          installCommand={installCommands['claude-code'] ?? CLAUDE_INSTALL_COMMAND}
        />
      ) : (
        <CodexTab
          ready={codexReady}
          version={codex.data?.version}
          installed={codex.data?.available === true}
          onRecheck={() => recheck.mutate()}
          installCommand={installCommands.codex ?? CODEX_INSTALL_COMMAND}
        />
      )}
    </div>
  );
}

function JcodeTab({
  installed,
  version,
  connected,
  auth,
  authLoading,
  onRecheck,
  rechecking,
  installCommand,
  onWindows,
}: {
  installCommand: string;
  onWindows: boolean;
  installed: boolean;
  version?: string;
  connected: boolean;
  auth?: { error?: string; providers: ProviderAuth[] };
  authLoading: boolean;
  onRecheck: () => void;
  rechecking: boolean;
}) {
  return (
    <div className="space-y-6">
      <section className="space-y-3">
        <h3 className="text-sm font-semibold text-fg">1. Install jcode</h3>
        {installed ? (
          <p className="flex items-center gap-2 text-sm text-fg-muted">
            <RuntimeStatusMark
              state={connected ? 'ready' : 'blocked'}
              detail={connected ? 'Installed and connected' : 'Installed but not reachable'}
            />
            jcode {version ?? ''} is installed and{' '}
            {connected ? 'connected.' : 'not currently reachable — try Recheck.'}
          </p>
        ) : null}
        {installed ? (
          <JcodeUpdate onUpdated={onRecheck} />
        ) : (
          <>
            <p className="text-sm text-fg-muted">
              jcode is the agent runtime this Manager controls — it isn't on this
              machine's <code className="rounded bg-bg-subtle/60 px-1 py-0.5 text-xs">PATH</code>{' '}
              yet. The Manager can install it here, on the machine it is running
              on, which is the same machine the sessions will run on.
            </p>
            <InstallRuntimeButton
              runtime="jcode"
              label="jcode"
              command={installCommand}
              onInstalled={onRecheck}
            />
            {/* Still offered for anyone who would rather run it themselves, or
                whose install needs a flag this does not pass. Not on Windows:
                the button downloads jcode into the app's own folder, and there
                is no shell line to paste. */}
            {onWindows ? null : (
              <details className="text-xs text-fg-subtle">
                <summary className="cursor-pointer">Run it myself instead</summary>
                <div className="mt-2">
                  <CodeBlock code={installCommand} lang="bash" showLineNumbers={false} />
                </div>
              </details>
            )}
          </>
        )}
        <Button variant={installed ? 'ghost' : 'primary'} size="sm" onClick={onRecheck} disabled={rechecking}>
          {rechecking ? 'Checking…' : 'Recheck'}
        </Button>
      </section>

      {installed && (
        <section className="space-y-3 border-t border-border pt-5">
          <h3 className="text-sm font-semibold text-fg">2. Connect a provider</h3>
          <p className="text-sm text-fg-muted">
            jcode needs at least one signed-in provider before it can run a
            session. Sign in to Claude or Codex with a button (your browser
            opens), or give any other provider an API key right here.
          </p>

          {authLoading ? (
            <Spinner size="sm" label="Checking providers" />
          ) : auth?.error ? (
            <p className="text-sm text-danger">{auth.error}</p>
          ) : (
            <div className="space-y-4">
              <OAuthProviderRow
                title="Claude"
                loginCommand="jcode login claude"
                provider={auth?.providers.find((p) => p.id === 'claude')}
              />
              <OAuthProviderRow
                title="Codex / OpenAI"
                loginCommand="jcode login openai"
                provider={auth?.providers.find((p) => p.id === 'openai')}
              />

              {/* Folded away: eight key fields under the two sign-in buttons made
                  this panel taller than a window. Opens by itself when a key is
                  already set, so a configured provider is never hidden. */}
              <details
                className="group space-y-2 border-t border-border pt-4"
                data-api-keys
                open={API_KEY_PROVIDERS.some((entry) => auth?.providers.find((p) => p.id === entry.authStatusId)?.status === 'available')}
              >
                <summary className="cursor-pointer text-xs font-medium uppercase tracking-wide text-fg-subtle">
                  Or add an API key
                </summary>
                <div className="mt-2 space-y-2">
                  {API_KEY_PROVIDERS.map((entry) => (
                    <ApiKeyProviderRow
                      key={entry.harnessId}
                      entry={entry}
                      provider={auth?.providers.find((p) => p.id === entry.authStatusId)}
                    />
                  ))}
                </div>
              </details>
            </div>
          )}
        </section>
      )}
    </div>
  );
}

/**
 * Claude Code, reported rather than required.
 *
 * It is a second runtime, not a dependency: the Manager runs sessions through
 * jcode whether or not this CLI exists, and the new-session dialog simply does
 * not offer the choice when it is absent. Saying so is still worth a tab,
 * because the alternative is a user who has it installed and never discovers
 * it is supported, or one who expects it and cannot tell why the option is
 * missing.
 */
function ClaudeCodeTab({
  ready,
  version,
  onRecheck,
  installCommand,
}: {
  ready: Readiness;
  version?: string;
  onRecheck: () => void;
  installCommand: string;
}) {
  return (
    <section className="space-y-3">
      <h3 className="flex items-center gap-2 text-sm font-semibold text-fg">
        <RuntimeIcon runtime="claude-code" size={15} className="text-fg-muted" />
        Claude Code (optional)
      </h3>
      {ready.state === 'checking' ? (
        <Spinner size="sm" label="Checking for Claude Code" />
      ) : ready.state === 'ready' ? (
        <p className="flex items-center gap-2 text-sm text-fg-muted">
          <RuntimeStatusMark state="ready" detail={ready.detail} />
          Claude Code {version ?? ''} was found, so new sessions can choose it as
          their runtime.
        </p>
      ) : (
        <div className="space-y-3">
          <p className="text-sm text-fg-muted">
            Not installed. This is a second runtime the Manager can drive; without
            it, sessions simply run through jcode.
          </p>
          <InstallRuntimeButton
            runtime="claude-code"
            label="Claude Code"
            command={installCommand}
            onInstalled={onRecheck}
          />
        </div>
      )}
    </section>
  );
}

/**
 * Codex, which can fail in a way Claude Code cannot.
 *
 * Installed-and-signed-out is its own state: everything is present and a
 * session started now would still die on its first turn. It gets the exact
 * command that fixes it rather than a chip saying "not set up", because the
 * sign-in has to happen in a terminal and no button here can do it.
 */
function CodexTab({
  ready,
  version,
  installed,
  onRecheck,
  installCommand,
}: {
  ready: Readiness;
  version?: string;
  installed: boolean;
  onRecheck: () => void;
  installCommand: string;
}) {
  return (
    <section className="space-y-3">
      <h3 className="flex items-center gap-2 text-sm font-semibold text-fg">
        <RuntimeIcon runtime="codex" size={15} className="text-fg-muted" />
        Codex (optional)
      </h3>

      {ready.state === 'checking' ? (
        <Spinner size="sm" label="Checking for Codex" />
      ) : ready.state === 'ready' ? (
        <p className="flex items-center gap-2 text-sm text-fg-muted">
          <RuntimeStatusMark state="ready" detail={ready.detail} />
          Codex {version ?? ''} was found and is signed in, so new sessions can
          choose it as their runtime.
        </p>
      ) : installed ? (
        <>
          <p className="flex items-center gap-2 text-sm text-fg-muted">
            <RuntimeStatusMark state="blocked" detail={ready.detail} />
            Codex {version ?? ''} is installed, but signed out — a session would
            fail on its first turn.
          </p>
          <CodeBlock code="codex login" lang="bash" showLineNumbers={false} />
        </>
      ) : (
        <div className="space-y-3">
          <p className="text-sm text-fg-muted">
            Not installed. This is a third runtime the Manager can drive; without
            it, sessions simply run through jcode.
          </p>
          <InstallRuntimeButton
            runtime="codex"
            label="Codex"
            command={installCommand}
            onInstalled={onRecheck}
          />
        </div>
      )}
    </section>
  );
}

function OAuthProviderRow({
  title,
  loginCommand,
  provider,
}: {
  title: string;
  loginCommand: string;
  provider?: ProviderAuth;
}) {
  const available = provider?.status === 'available';
  const queryClient = useQueryClient();
  const id = (loginCommand.endsWith('claude') ? 'claude' : 'openai') as 'claude' | 'openai';
  // Waiting for the browser: the status is re-read every 2 s until it is in.
  const [waiting, setWaiting] = useState(false);
  // On a server the browser cannot be opened there: the link opens here and
  // the address it lands on is pasted back.
  const [link, setLink] = useState<string | null>(null);
  const [pasted, setPasted] = useState('');
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    if (!waiting || available) {
      if (available) setWaiting(false);
      return;
    }
    const iv = window.setInterval(() => void queryClient.invalidateQueries({ queryKey: ['jcode-auth'] }), 2000);
    const stop = window.setTimeout(() => setWaiting(false), 5 * 60_000);
    return () => (window.clearInterval(iv), window.clearTimeout(stop));
  }, [waiting, available, queryClient]);
  const signIn = useMutation({
    mutationFn: async () => {
      setError(null);
      try {
        await api.providerLoginLocal(id);
        setWaiting(true);
      } catch (e) {
        // Not on this computer: open the link here instead.
        if (e instanceof ApiError && e.status === 409) {
          const r = await api.providerLoginStart(id);
          setLink(r.authUrl);
          window.open(r.authUrl, '_blank', 'noopener');
          return;
        }
        throw e;
      }
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : 'Could not start the sign-in.'),
  });
  const finish = useMutation({
    mutationFn: () => api.providerLoginComplete(id, pasted),
    onSuccess: (r) => {
      if (r.signedIn) (setLink(null), setPasted(''), void queryClient.invalidateQueries({ queryKey: ['jcode-auth'] }));
      else setError(r.error ?? 'That did not work.');
    },
  });
  return (
    <div className="space-y-2 rounded-lg border border-border p-3" data-testid={`provider-login-${id}`}>
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <p className="text-sm font-medium text-fg">{title}</p>
          {!available && (
            <p className="mt-0.5 text-xs text-fg-muted">
              {waiting ? 'Finish signing in in your browser; this updates by itself.' : 'Sign in with your subscription. Your browser opens; nothing to type here.'}
            </p>
          )}
        </div>
        {available ? (
          <RuntimeStatusMark state="ready" detail={`${title} is connected`} />
        ) : (
          <Button size="sm" variant="primary" onClick={() => signIn.mutate()} disabled={signIn.isPending || waiting} data-testid={`provider-signin-${id}`}>
            {waiting ? <Spinner size="sm" label="Waiting for the browser" /> : signIn.isPending ? 'Opening…' : `Sign in to ${title.split(' ')[0]}`}
          </Button>
        )}
      </div>
      {link && !available && (
        <div className="flex items-center gap-2">
          <Input value={pasted} onChange={(e) => setPasted(e.target.value)} placeholder="Paste the address the browser landed on (or the code)" className="h-8 flex-1 text-xs" aria-label={`${title} sign-in address`} />
          <Button size="sm" onClick={() => finish.mutate()} disabled={!pasted.trim() || finish.isPending}>
            {finish.isPending ? 'Checking…' : 'Done'}
          </Button>
        </div>
      )}
      {error && <p className="text-xs text-danger">{error}</p>}
      {!available && (
        <details className="text-xs text-fg-subtle">
          <summary className="cursor-pointer">Or run it in a terminal</summary>
          <code className="mt-1 inline-block rounded bg-bg-subtle/60 px-1 py-0.5">{loginCommand}</code>
        </details>
      )}
    </div>
  );
}

function ApiKeyProviderRow({
  entry,
  provider,
}: {
  entry: { harnessId: string; authStatusId: string; label: string };
  provider?: ProviderAuth;
}) {
  const queryClient = useQueryClient();
  const [key, setKey] = useState('');
  const [error, setError] = useState<string | null>(null);
  const configured = provider?.status === 'available';

  const afterChange = () => {
    setKey('');
    setError(null);
    void queryClient.invalidateQueries({ queryKey: ['jcode-auth'] });
  };
  const onError = (err: unknown) =>
    setError(err instanceof ApiError ? err.message : 'That did not work.');

  const save = useMutation({
    mutationFn: () => api.setProviderApiKey(entry.harnessId, key.trim()),
    onSuccess: afterChange,
    onError,
  });
  const clear = useMutation({
    mutationFn: () => api.clearProviderApiKey(entry.harnessId),
    onSuccess: afterChange,
    onError,
  });

  return (
    <div className="rounded-lg border border-border p-3">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm font-medium text-fg">{entry.label}</p>
        {configured ? (
          <div className="flex items-center gap-2">
            <RuntimeStatusMark state="ready" detail={`${entry.label} key is saved`} />
            <Button size="sm" variant="ghost" onClick={() => clear.mutate()} disabled={clear.isPending}>
              Remove
            </Button>
          </div>
        ) : (
          <RuntimeStatusMark state="absent" detail={`No ${entry.label} key saved`} />
        )}
      </div>
      {!configured && (
        <form
          className="mt-2 flex gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (!key.trim() || save.isPending) return;
            save.mutate();
          }}
        >
          <Input
            type="password"
            value={key}
            onChange={(event) => setKey(event.target.value)}
            placeholder="API key"
            aria-label={`${entry.label} API key`}
            className="flex-1"
          />
          <Button type="submit" size="sm" disabled={!key.trim() || save.isPending}>
            {save.isPending ? 'Saving…' : 'Save'}
          </Button>
        </form>
      )}
      {error && <p className="mt-1 text-xs text-danger">{error}</p>}
    </div>
  );
}

/**
 * Is there a newer jcode, and install it. Installed is asked of the binary,
 * latest is the newest GitHub release; updating runs `jcode update`.
 */
function JcodeUpdate({ onUpdated }: { onUpdated: () => void }) {
  const queryClient = useQueryClient();
  const check = useQuery({ queryKey: ['jcode-update'], queryFn: () => api.jcodeUpdateCheck(), staleTime: 5 * 60_000 });
  const recheck = useMutation({
    mutationFn: () => api.jcodeUpdateCheck(true),
    onSuccess: (data) => queryClient.setQueryData(['jcode-update'], data),
  });
  const update = useMutation({
    mutationFn: api.jcodeUpdate,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['jcode-update'] });
      onUpdated();
    },
  });
  const d = check.data;
  const busy = check.isFetching || recheck.isPending;
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border/60 bg-bg-subtle/40 px-3 py-2.5 text-[13px]" data-testid="jcode-update">
      <UIcon
        name={d?.available ? 'solar:download-minimalistic-bold-duotone' : 'solar:verified-check-bold-duotone'}
        size={18}
        className={d?.available ? 'text-brand-400' : 'text-success'}
        aria-hidden
      />
      <div className="min-w-0 flex-1">
        {update.isPending ? (
          <p className="text-fg">Updating jcode…</p>
        ) : update.data?.updated ? (
          <p className="text-fg">
            Updated from {update.data.before} to {update.data.after}. New sessions use it; running ones keep theirs.
          </p>
        ) : d?.available ? (
          <p className="text-fg">
            jcode {d.latest} is available (you have {d.installed}).{' '}
            {d.releaseUrl && (
              <a href={d.releaseUrl} target="_blank" rel="noreferrer" className="text-fg-muted underline decoration-dotted hover:text-fg">
                What changed
              </a>
            )}
          </p>
        ) : d?.error ? (
          <p className="text-fg-muted">{d.error}</p>
        ) : d ? (
          <p className="text-fg-muted">jcode {d.installed} is the latest release.</p>
        ) : (
          <p className="text-fg-muted">Checking for updates…</p>
        )}
        {(update.data?.error || update.error) && (
          <p className="mt-0.5 text-[12px] text-danger">{update.data?.error ?? (update.error as Error).message}</p>
        )}
        {d?.checkedAt && !update.isPending && (
          <p className="mt-0.5 text-[11px] text-fg-subtle">Checked {new Date(d.checkedAt).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })}</p>
        )}
      </div>
      {d?.available && !update.data?.updated ? (
        <Button size="sm" variant="primary" onClick={() => update.mutate()} disabled={update.isPending}>
          {update.isPending ? 'Updating…' : `Update to ${d.latest}`}
        </Button>
      ) : (
        <Button size="sm" variant="ghost" onClick={() => recheck.mutate()} disabled={busy || update.isPending}>
          {busy ? 'Checking…' : 'Check for updates'}
        </Button>
      )}
    </div>
  );
}
