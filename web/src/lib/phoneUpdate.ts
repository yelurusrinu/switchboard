import { apiBase, detectShell } from './server';

/**
 * The phone app's own update: newer screens from the paired Mac.
 *
 * The native shell (DispatchUpdater.kt) does the checking, downloading and
 * signature work; this is the page's side of it. It can only ask the shell to
 * look, read how it is getting on, and ask it to switch (which reloads the
 * page). It never sees the downloaded files, so a page that misbehaves cannot
 * widen what gets installed.
 *
 * Absent outside the Android app, so everything here is a no-op in a browser
 * and in the Mac app.
 */

/** The build running right now (injected by Vite from package.json). */
export const RUNNING_VERSION: string = import.meta.env.VITE_APP_VERSION ?? '';

export type PhoneUpdatePhase =
  | 'idle'
  | 'checking'
  | 'current'
  | 'downloading'
  | 'ready'
  | 'needs-apk'
  | 'error';

export interface PhoneUpdateStatus {
  phase: PhoneUpdatePhase;
  /** The version being fetched or waiting. */
  version: string;
  /** A downloaded, verified bundle waiting for a restart, or ''. */
  pending: string;
  /** The downloaded bundle running now, or '' for the built-in screens. */
  active: string;
  message: string;
  progress: number;
}

interface NativeBridge {
  status(): string;
  check(base: string, running: string): void;
  confirm(): void;
  apply(): void;
}

function native(): NativeBridge | undefined {
  if (detectShell() !== 'android') return undefined;
  const n = (window as unknown as { DispatchNative?: NativeBridge }).DispatchNative;
  return n && typeof n.status === 'function' ? n : undefined;
}

/** True only inside an Android app that has the updater in it. */
export function phoneUpdateAvailable(): boolean {
  return native() !== undefined;
}

export function phoneUpdateStatus(): PhoneUpdateStatus | null {
  const n = native();
  if (!n) return null;
  try {
    const j = JSON.parse(n.status()) as Partial<PhoneUpdateStatus>;
    return {
      phase: (j.phase as PhoneUpdatePhase) ?? 'idle',
      version: j.version ?? '',
      pending: j.pending ?? '',
      active: j.active ?? '',
      message: j.message ?? '',
      progress: typeof j.progress === 'number' ? j.progress : 0,
    };
  } catch {
    return null;
  }
}

/** Ask the shell to look at the paired Mac for newer screens. */
export function checkForPhoneUpdate(): boolean {
  const n = native();
  const base = apiBase();
  if (!n || !base) return false;
  n.check(base, RUNNING_VERSION);
  return true;
}

/** Tell the shell the screens running now work. */
export function confirmPhoneUi(): void {
  native()?.confirm();
}

/** Switch to the downloaded screens now. The page reloads. */
export function applyPhoneUpdate(): void {
  native()?.apply();
}

/** How long the page must have been running before it vouches for itself. */
export const CONFIRM_AFTER_MS = 6_000;

/**
 * Vouch for the screens running now, once they have stayed up for a while.
 *
 * Called from the page's root (main.tsx), not from a screen: a downloaded
 * bundle that stops on the pairing screen, or on an error page, is still a
 * bundle that runs, and must not be mistaken for a broken one. Returns a
 * function that cancels it (for tests).
 */
export function vouchWhenRunning(): () => void {
  if (!phoneUpdateAvailable()) return () => {};
  const t = window.setTimeout(confirmPhoneUi, CONFIRM_AFTER_MS);
  return () => window.clearTimeout(t);
}
