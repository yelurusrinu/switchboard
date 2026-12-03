import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api, ApiError, type UpdateState } from '../lib/api';
import { needsExternalOpen } from '../lib/openExternal';

/**
 * Self-update (ROADMAP M2), the design of equal-focus's NativeUpdater: the
 * server checks on launch and every six hours (signed packages from the
 * repo's releases); when a newer version exists, a card in the bottom-left
 * corner offers "Restart & install", which downloads it, checks its
 * signature, swaps the app in place and restarts. "Later" hides it for that
 * version until the next launch.
 */

type Bridge = { relaunch?: { postMessage: (m: unknown) => void } };
function shell(): Bridge | undefined {
  return (window as unknown as { webkit?: { messageHandlers?: Bridge } }).webkit?.messageHandlers;
}

/** Ask the native shell to restart into the new app; reload in a browser. */
export function relaunch() {
  // The Windows app is restarted by the installer it just ran (it stops the app, installs, starts it again). Reloading here
  // would only flash an error from a server that is about to be stopped.
  if (needsExternalOpen()) return;
  const bridge = shell()?.relaunch;
  if (bridge) bridge.postMessage({});
  else window.location.reload();
}

export function useUpdate() {
  return useQuery({ queryKey: ['update'], queryFn: api.updateState, refetchInterval: (q) => (q.state.data?.installing ? 1000 : 10 * 60_000), retry: 0 });
}

export function useInstallUpdate() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: api.updateInstall,
    onMutate: () => queryClient.setQueryData(['update'], (d: UpdateState | undefined) => (d ? { ...d, installing: true } : d)),
    onSuccess: (st) => {
      queryClient.setQueryData(['update'], st);
      if (st.ready) relaunch();
    },
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['update'] }),
  });
}

let laterFor: string | null = null;

export function NativeUpdater() {
  const update = useUpdate();
  const install = useInstallUpdate();
  const [later, setLater] = useState<string | null>(laterFor);
  const st = update.data;
  useEffect(() => {
    laterFor = later;
  }, [later]);
  if (!st || !st.installable || !st.latest || (!st.available && !st.ready && !st.installing)) return null;
  if (later === st.latest && !install.isPending) return null;
  const installing = install.isPending || st.installing;
  const error = install.error ? (install.error instanceof ApiError ? install.error.message : (install.error as Error).message) : null;
  return (
    <div
      className="fixed bottom-4 left-4 z-[200] max-w-[360px] rounded-xl border border-brand-500/40 bg-bg-elevated/95 p-4 text-fg shadow-lg backdrop-blur-md"
      role="status"
      data-testid="native-updater"
    >
      <div className="flex items-start gap-3">
        <UIcon name="solar:download-square-bold-duotone" size={20} className="mt-0.5 shrink-0 text-brand-400" aria-hidden />
        <div className="min-w-0 flex-1">
          <p className="mb-0.5 text-[13px] font-semibold">Update available · v{st.latest}</p>
          <p className="mb-2 text-[12px] leading-snug text-fg-muted">
            {installing
              ? st.progress
                ? `Downloading… ${Math.round(st.progress * 100)}%`
                : 'Preparing the update…'
              : error
                ? <span className="text-danger">{error}</span>
                : st.notes
                  ? st.notes.slice(0, 140)
                  : 'A new version is ready. Switchboard restarts after installing; your sessions keep running.'}
          </p>
          <div className="flex items-center gap-2">
            <Button size="sm" variant="primary" onClick={() => install.mutate()} disabled={installing} data-testid="update-install">
              {installing ? 'Installing…' : 'Restart & install'}
            </Button>
            {!installing && (
              <Button size="sm" variant="ghost" onClick={() => setLater(st.latest!)}>
                Later
              </Button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

/** Preferences → General: the running version, and Check for updates. */
export function UpdateSetting() {
  const queryClient = useQueryClient();
  const update = useUpdate();
  const install = useInstallUpdate();
  const check = useMutation({
    mutationFn: api.updateCheck,
    onSuccess: (st) => queryClient.setQueryData(['update'], st),
  });
  const st = update.data;
  if (!st) return null;
  const line = check.isPending
    ? 'Checking…'
    : st.error
      ? st.error
      : st.available
        ? `Version ${st.latest} is available.`
        : st.checkedAt
          ? `Up to date (checked ${new Date(st.checkedAt).toLocaleString(undefined, { hour: 'numeric', minute: '2-digit', day: 'numeric', month: 'short' })}).`
          : 'Checks on launch and every six hours.';
  return (
    <fieldset className="border-t border-border/60 pt-3" data-testid="update-setting">
      <legend className="text-[13px] font-medium text-fg">App updates</legend>
      <div className="mt-1.5 flex items-center gap-3">
        <div className="min-w-0 flex-1">
          <p className="text-[13px] text-fg">Switchboard {st.current}</p>
          <p className={`text-[12px] ${st.error ? 'text-warning' : 'text-fg-muted'}`}>{line}</p>
        </div>
        {st.available && st.installable ? (
          <Button size="sm" variant="primary" onClick={() => install.mutate()} disabled={install.isPending}>
            {install.isPending ? 'Installing…' : 'Restart & install'}
          </Button>
        ) : (
          <Button size="sm" variant="outline" onClick={() => check.mutate()} disabled={check.isPending}>
            Check for updates
          </Button>
        )}
      </div>
    </fieldset>
  );
}
