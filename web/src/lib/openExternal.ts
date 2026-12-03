/**
 * Links that must open in the person's own browser, from inside the Windows app.
 *
 * The Windows app is a Tauri window around this page. Its webview ignores `window.open(url, '_blank')` and
 * `<a target="_blank">`, so "Sign in", the connector sign-ins and every "Open in Gmail" did nothing. The shell has one
 * command for it (`open_external`, app/src-tauri/src/lib.rs); this routes those two kinds of open through it.
 *
 * Only the Tauri app on Windows is touched. The Mac app (a Swift shell with its own handling), the browser and the
 * phone keep the ordinary behaviour, so nothing here can change them.
 */

type Invoke = (cmd: string, args?: Record<string, unknown>) => Promise<unknown>;

function tauriInvoke(): Invoke | null {
  const w = window as unknown as { __TAURI_INTERNALS__?: { invoke?: Invoke } };
  return w.__TAURI_INTERNALS__?.invoke ?? null;
}

/** True only inside the Tauri app on Windows. */
export function needsExternalOpen(): boolean {
  if (typeof window === 'undefined' || typeof navigator === 'undefined') return false;
  return !!tauriInvoke() && /windows/i.test(navigator.userAgent);
}

function isWebUrl(url: string): boolean {
  return /^https?:\/\//i.test(url);
}

/** Open url in the default browser. Resolves false when it could not (the caller may then fall back). */
export async function openExternal(url: string): Promise<boolean> {
  const invoke = tauriInvoke();
  if (!invoke || !isWebUrl(url)) return false;
  try {
    await invoke('open_external', { url });
    return true;
  } catch {
    return false;
  }
}

/** Install the two hooks. Safe to call anywhere: it does nothing outside the Windows app. */
export function installExternalOpen(): void {
  if (!needsExternalOpen()) return;

  const original = window.open.bind(window);
  window.open = ((url?: string | URL, target?: string, features?: string) => {
    const href = url ? String(url) : '';
    if (isWebUrl(href) && target !== '_self') {
      void openExternal(href);
      return null;
    }
    return original(url, target, features);
  }) as typeof window.open;

  document.addEventListener(
    'click',
    (e) => {
      if (e.defaultPrevented || e.button !== 0) return;
      const a = (e.target as Element | null)?.closest?.('a[href]') as HTMLAnchorElement | null;
      if (!a || a.target !== '_blank' || !isWebUrl(a.href)) return;
      e.preventDefault();
      void openExternal(a.href);
    },
    true,
  );
}
