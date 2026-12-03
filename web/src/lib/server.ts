/**
 * Where the Manager is.
 *
 * The web app never needed this: the Go binary serves the assets and the API
 * from one origin, so `/api/v1/...` and `ws://<this host>/ws` were always
 * correct, and hardcoding them was the honest thing to do.
 *
 * Packaging the same UI as a desktop and an Android app breaks that assumption
 * in two different ways. A Tauri window is served from `tauri://localhost` (or
 * `http://tauri.localhost` on Android), which is a real origin that is not the
 * Manager: a relative `/api/v1` there resolves to the app bundle and 404s
 * against the packaged assets. And a phone cannot host the Manager at all,
 * because jcode is not on it, so the address is not merely different, it is
 * something only the user knows.
 *
 * So the base address becomes a value rather than an assumption. The web build
 * resolves it to the empty string, which reproduces today's relative URLs byte
 * for byte, so nothing about the browser deployment changes.
 */

/**
 * Which shell the UI is running inside.
 *
 * `web` is a browser pointed at the Manager itself. `desktop` and `android` are
 * the Tauri builds, and they differ in one way that matters: the desktop app
 * starts its own Manager on loopback and can therefore guess the address,
 * whereas the phone has to be told.
 */
export type Shell = 'web' | 'desktop' | 'android';

/** The Manager the desktop app launches beside itself. */
export const DESKTOP_DEFAULT = 'http://127.0.0.1:7777';

const SERVER_KEY = 'jcode-manager.server';

declare global {
  interface Window {
    /** Present only inside a Tauri webview. Tauri v2 injects it before scripts run. */
    __TAURI_INTERNALS__?: unknown;
  }
}

/**
 * Detected once per load rather than per call.
 *
 * The value cannot change while the page is alive, and `detectShell` reads
 * `navigator`, which is not free in a hot path like every API request.
 */
let cachedShell: Shell | null = null;

export function detectShell(): Shell {
  if (cachedShell) return cachedShell;
  cachedShell = computeShell();
  return cachedShell;
}

function computeShell(): Shell {
  // An explicit build-time override wins, so a packaging step never has to rely
  // on sniffing. Vite inlines this at build time.
  const declared = import.meta.env?.VITE_SHELL as string | undefined;
  if (declared === 'web' || declared === 'desktop' || declared === 'android') {
    return declared;
  }

  if (typeof window === 'undefined' || !window.__TAURI_INTERNALS__) return 'web';

  // Inside Tauri. Android is the case that cannot assume a local Manager, so it
  // is the one worth identifying; everything else behaves like the desktop.
  const ua = typeof navigator === 'undefined' ? '' : navigator.userAgent;
  return /android/i.test(ua) ? 'android' : 'desktop';
}

/** Exported for tests, which need to run every branch in one process. */
export function resetShellCache(): void {
  cachedShell = null;
}

/** True when the UI is packaged as a native app rather than served by the Manager. */
export function isNativeShell(): boolean {
  return detectShell() !== 'web';
}

/**
 * Normalize what a person types into an address a fetch can use.
 *
 * People type `192.168.1.20:7777`, or paste a URL with a trailing slash, or
 * include the `/api/v1` they saw in the docs. Rejecting those is not helpful
 * when the intent is unambiguous, so each is repaired rather than refused.
 *
 * Returns null when there is nothing usable, so a caller can say "that is not
 * an address" instead of storing a value that fails later at fetch time.
 */
export function normalizeServerUrl(input: string): string | null {
  const raw = input.trim();
  if (!raw) return null;

  // A bare host or host:port has no scheme. Default to http rather than https:
  // the Manager serves plaintext on a LAN, and guessing https produces a
  // connection failure whose message says nothing about the real problem.
  const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(raw) ? raw : `http://${raw}`;

  let url: URL;
  try {
    url = new URL(withScheme);
  } catch {
    return null;
  }

  if (url.protocol !== 'http:' && url.protocol !== 'https:') return null;
  if (!url.hostname) return null;

  // Keep only the origin. A path is either the `/api/v1` someone copied out of
  // the documentation or a stray slash, and neither belongs in the base.
  // The one path that does belong is a relay's /r/<id>, the way to a Mac over
  // the internet.
  const relay = url.pathname.match(/^\/r\/[0-9a-f]{32}(?=\/|$)/);
  return relay ? url.origin + relay[0] : url.origin;
}

/**
 * The stored Manager address, or null when there is none.
 *
 * Only meaningful in a native shell. The web build ignores it entirely, because
 * the page it was served from is by definition the right Manager, and honouring
 * a stale stored address there would let a bad value strand a working install.
 */
export function storedServerUrl(): string | null {
  try {
    return window.localStorage.getItem(SERVER_KEY);
  } catch {
    return null;
  }
}

export function setServerUrl(url: string): void {
  try {
    window.localStorage.setItem(SERVER_KEY, url);
  } catch {
    /* private mode: the address simply will not persist */
  }
}

export function clearServerUrl(): void {
  try {
    window.localStorage.removeItem(SERVER_KEY);
  } catch {
    /* ignore */
  }
}

/**
 * The origin every request is made against.
 *
 * The empty string is not a fallback, it is the correct answer for the browser:
 * it makes `${apiBase()}/api/v1${path}` collapse to the relative URL the app has
 * always used, so the web deployment is unaffected by any of this.
 */
export function apiBase(): string {
  if (!isNativeShell()) return '';
  return storedServerUrl() ?? (detectShell() === 'desktop' ? DESKTOP_DEFAULT : '');
}

/**
 * The WebSocket origin, derived from the same address as the API.
 *
 * Deriving it rather than storing it separately means the socket cannot end up
 * pointed at a different Manager than the requests, which would present as a
 * live-looking UI serving another machine's sessions.
 */
export function socketBase(): string {
  const base = apiBase();
  if (!base) {
    // Same-origin: the page's own scheme decides, exactly as before.
    const scheme = window.location.protocol === 'https:' ? 'wss' : 'ws';
    return `${scheme}://${window.location.host}`;
  }
  return base.replace(/^http/, 'ws');
}

/**
 * Whether the app still needs to be told where the Manager is.
 *
 * True only on a phone with nothing stored. The desktop app has a default worth
 * trying, and the browser is already talking to the right server.
 */
export function needsServerAddress(): boolean {
  return isNativeShell() && !storedServerUrl() && detectShell() !== 'desktop';
}

/**
 * Ask a candidate address whether a Manager is there.
 *
 * `/api/v1/health` is unauthenticated and cheap, which makes it the one endpoint
 * that can distinguish "wrong address" from "wrong credentials". Without this
 * check a typo would surface much later as a sign-in failure, and the user would
 * spend their attention on the password.
 *
 * The timeout matters more than it looks: a LAN address with nothing listening
 * does not refuse, it hangs until the platform gives up, which can be over a
 * minute on Android. A bounded wait turns that into an answer.
 */
export async function probeServer(
  base: string,
  timeoutMs = 5000,
): Promise<{ ok: true; version: string } | { ok: false; error: string }> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetch(`${base}/api/v1/health`, { signal: controller.signal });
    if (!response.ok) {
      return { ok: false, error: `The server answered with status ${response.status}.` };
    }
    const body = (await response.json()) as { status?: string; version?: string };
    if (body?.status !== 'ok') {
      return { ok: false, error: 'Something answered, but it is not Switchboard.' };
    }
    return { ok: true, version: body.version ?? 'unknown' };
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') {
      return { ok: false, error: 'No answer within 5 seconds. Check the address and that both devices are on the same network.' };
    }
    // A failed fetch to another origin is deliberately opaque in the browser, so
    // the cause cannot be reported honestly. Say what is actionable instead.
    return { ok: false, error: 'Could not reach a Manager at that address.' };
  } finally {
    clearTimeout(timer);
  }
}
