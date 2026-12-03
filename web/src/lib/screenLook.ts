/**
 * "Look at my screen" in the Mac app's floating pet.
 *
 * The native shell reads the window in front of Switchboard as text, only when
 * asked (a question sent with the switch on). Nothing is stored, here or there.
 * The switch is remembered on this Mac and starts off.
 */

export interface ScreenText {
  app: string;
  title: string;
  text: string;
  truncated?: boolean;
}

export type LookResult =
  | { ok: true; screen: ScreenText }
  | { ok: false; needsPermission?: boolean; error?: string };

type Shell = { postMessage: (m: unknown) => Promise<unknown> };

function shell(): Shell | undefined {
  return (window as unknown as { webkit?: { messageHandlers?: { petAsk?: Shell } } }).webkit?.messageHandlers?.petAsk;
}

/** Only the Mac app's pet can look at the screen. */
export function canLookAtScreen(): boolean {
  return !!shell();
}

const KEY = 'dispatch.look-at-screen';

export function lookSwitchOn(): boolean {
  try {
    return window.localStorage.getItem(KEY) === '1';
  } catch {
    return false;
  }
}

export function setLookSwitch(on: boolean): void {
  try {
    if (on) window.localStorage.setItem(KEY, '1');
    else window.localStorage.removeItem(KEY);
  } catch {
    /* private mode: the switch lasts until the pet closes */
  }
}

export async function screenAllowed(): Promise<boolean> {
  const h = shell();
  if (!h) return false;
  try {
    return !!((await h.postMessage({ op: 'screen-status' })) as { allowed?: boolean })?.allowed;
  } catch {
    return false;
  }
}

/** Asks macOS for the permission (its prompt, or System Settings if it was refused). */
export async function askScreenPermission(): Promise<boolean> {
  const h = shell();
  if (!h) return false;
  try {
    return !!((await h.postMessage({ op: 'screen-permission' })) as { allowed?: boolean })?.allowed;
  } catch {
    return false;
  }
}

/** Opens System Settings at Screen Recording (only when the person asks). */
export async function openScreenSettings(): Promise<void> {
  const h = shell();
  if (!h) return;
  try {
    await h.postMessage({ op: 'screen-settings' });
  } catch {
    /* nothing to do: the note says where to go */
  }
}

/** The window in front, as text. */
export async function lookAtScreen(): Promise<LookResult> {
  const h = shell();
  if (!h) return { ok: false, error: 'Only the Mac app can look at the screen.' };
  try {
    const r = (await h.postMessage({ op: 'screen-look' })) as {
      ok?: boolean;
      needsPermission?: boolean;
      error?: string;
      app?: string;
      title?: string;
      text?: string;
      truncated?: boolean;
    };
    if (r?.ok) return { ok: true, screen: { app: r.app ?? '', title: r.title ?? '', text: r.text ?? '', truncated: r.truncated } };
    return { ok: false, needsPermission: !!r?.needsPermission, error: r?.error };
  } catch (e) {
    return { ok: false, error: (e as Error).message };
  }
}
