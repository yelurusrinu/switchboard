import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  DESKTOP_DEFAULT,
  apiBase,
  clearServerUrl,
  detectShell,
  needsServerAddress,
  normalizeServerUrl,
  probeServer,
  resetShellCache,
  setServerUrl,
  socketBase,
  storedServerUrl,
} from './server';

/**
 * These cover the decision that says which machine the app talks to. Getting it
 * wrong is not a cosmetic bug: a stale or mistyped address presents as a working
 * app showing another Manager's sessions, or as a sign-in failure that blames
 * the password for a network problem.
 */

/** Enter a Tauri webview for one test. `delete` restores the browser case. */
function enterShell(kind: 'desktop' | 'android'): void {
  (window as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__ = {};
  Object.defineProperty(navigator, 'userAgent', {
    configurable: true,
    value:
      kind === 'android'
        ? 'Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36'
        : 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36',
  });
  resetShellCache();
}

afterEach(() => {
  delete (window as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__;
  resetShellCache();
  clearServerUrl();
  vi.unstubAllGlobals();
});

describe('detectShell', () => {
  it('reports web when there is no Tauri runtime', () => {
    expect(detectShell()).toBe('web');
  });

  it('reports android from the user agent inside Tauri', () => {
    enterShell('android');
    expect(detectShell()).toBe('android');
  });

  it('reports desktop inside Tauri on a non-Android user agent', () => {
    enterShell('desktop');
    expect(detectShell()).toBe('desktop');
  });
});

describe('apiBase', () => {
  /**
   * The single most important assertion here. Every request in the app is built
   * as `${apiBase()}/api/v1${path}`, so an apiBase that returned an absolute URL
   * in the browser would turn every same-origin call into a cross-origin one and
   * the CORS allowlist would reject it. The empty string is what keeps the web
   * deployment byte-identical to before this module existed.
   */
  it('is empty in the browser, so URLs stay relative', () => {
    expect(apiBase()).toBe('');
  });

  it('ignores a stored address in the browser', () => {
    // A value left behind by a native build on the same machine, or by a user
    // experimenting, must not be able to strand a working browser install.
    setServerUrl('http://192.168.1.20:7777');
    expect(apiBase()).toBe('');
  });

  it('falls back to loopback on the desktop, where the app starts its own Manager', () => {
    enterShell('desktop');
    expect(apiBase()).toBe(DESKTOP_DEFAULT);
  });

  it('has no default on Android, because a phone cannot host a Manager', () => {
    enterShell('android');
    expect(apiBase()).toBe('');
  });

  it('prefers a stored address over the desktop default', () => {
    enterShell('desktop');
    setServerUrl('http://10.0.0.5:9999');
    expect(apiBase()).toBe('http://10.0.0.5:9999');
  });
});

describe('socketBase', () => {
  it('follows the page in the browser', () => {
    // jsdom serves http://localhost, so the socket must be ws, not wss.
    expect(socketBase()).toBe(`ws://${window.location.host}`);
  });

  it('derives ws from a stored http address', () => {
    enterShell('android');
    setServerUrl('http://192.168.1.20:7777');
    expect(socketBase()).toBe('ws://192.168.1.20:7777');
  });

  it('derives wss from https, so a TLS Manager is not downgraded', () => {
    enterShell('android');
    setServerUrl('https://manager.example.com');
    expect(socketBase()).toBe('wss://manager.example.com');
  });
});

describe('normalizeServerUrl', () => {
  it('adds http to a bare host and port', () => {
    // Typing the scheme on a phone keyboard is friction for no information.
    expect(normalizeServerUrl('192.168.1.20:7777')).toBe('http://192.168.1.20:7777');
  });

  it('assumes http rather than https, matching how the Manager serves a LAN', () => {
    expect(normalizeServerUrl('mac.local:7777')).toBe('http://mac.local:7777');
  });

  it('keeps an explicit https', () => {
    expect(normalizeServerUrl('https://manager.example.com')).toBe('https://manager.example.com');
  });

  it('strips a trailing slash', () => {
    expect(normalizeServerUrl('http://127.0.0.1:7777/')).toBe('http://127.0.0.1:7777');
  });

  it('strips a pasted /api/v1, which is the documented path and not part of the base', () => {
    expect(normalizeServerUrl('http://127.0.0.1:7777/api/v1')).toBe('http://127.0.0.1:7777');
  });

  it('trims surrounding whitespace picked up from a paste', () => {
    expect(normalizeServerUrl('  http://127.0.0.1:7777  ')).toBe('http://127.0.0.1:7777');
  });

  it('rejects an empty entry', () => {
    expect(normalizeServerUrl('   ')).toBeNull();
  });

  it('rejects a scheme that cannot carry the API', () => {
    // Refused rather than repaired: there is no honest guess at what was meant.
    expect(normalizeServerUrl('ftp://127.0.0.1')).toBeNull();
    expect(normalizeServerUrl('javascript:alert(1)')).toBeNull();
  });
});

describe('needsServerAddress', () => {
  it('is false in the browser, which is already talking to its Manager', () => {
    expect(needsServerAddress()).toBe(false);
  });

  it('is false on the desktop, which has a default worth trying', () => {
    enterShell('desktop');
    expect(needsServerAddress()).toBe(false);
  });

  it('is true on a phone with nothing stored', () => {
    enterShell('android');
    expect(needsServerAddress()).toBe(true);
  });

  it('is false once the phone has been told', () => {
    enterShell('android');
    setServerUrl('http://192.168.1.20:7777');
    expect(needsServerAddress()).toBe(false);
    expect(storedServerUrl()).toBe('http://192.168.1.20:7777');
  });
});

describe('probeServer', () => {
  it('accepts a healthy Manager and reports its version', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        json: async () => ({ status: 'ok', version: '0.1.0-dev' }),
      }),
    );
    await expect(probeServer('http://127.0.0.1:7777')).resolves.toEqual({
      ok: true,
      version: '0.1.0-dev',
    });
  });

  it('asks the health endpoint, which is the only unauthenticated one', async () => {
    // Probing an authenticated endpoint could not tell a wrong address apart
    // from a missing token, which is the whole reason this check exists.
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ status: 'ok', version: '1' }),
    });
    vi.stubGlobal('fetch', fetchMock);
    await probeServer('http://127.0.0.1:7777');
    expect(fetchMock.mock.calls[0][0]).toBe('http://127.0.0.1:7777/api/v1/health');
  });

  it('rejects something that answers but is not a Manager', async () => {
    // A home router or a printer will happily return 200 and some HTML.
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, json: async () => ({ hello: 'world' }) }),
    );
    const result = await probeServer('http://192.168.1.1');
    expect(result.ok).toBe(false);
    expect(result).toHaveProperty('error', expect.stringContaining('not Switchboard'));
  });

  it('reports an unreachable address without inventing a cause', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));
    const result = await probeServer('http://192.168.1.99:7777');
    expect(result.ok).toBe(false);
    expect(result).toHaveProperty('error', expect.stringContaining('Could not reach'));
  });

  it('gives up on a silent address instead of hanging', async () => {
    // An address with nothing listening does not refuse, it hangs until the
    // platform gives up, which is over a minute on Android. The bound is what
    // turns that into an answer the user can act on.
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (_url: string, init?: { signal?: AbortSignal }) =>
          new Promise((_resolve, reject) => {
            init?.signal?.addEventListener('abort', () =>
              reject(new DOMException('Aborted', 'AbortError')),
            );
          }),
      ),
    );
    const result = await probeServer('http://192.168.1.99:7777', 10);
    expect(result.ok).toBe(false);
    expect(result).toHaveProperty('error', expect.stringContaining('No answer'));
  });
});

describe('a relay address (a Mac reached through the internet)', () => {
  const id = 'a'.repeat(32);
  it('keeps the /r/<id> path, and nothing else of a path', () => {
    expect(normalizeServerUrl(`https://manager.example.com/r/${id}`)).toBe(`https://manager.example.com/r/${id}`);
    expect(normalizeServerUrl(`https://manager.example.com/r/${id}/`)).toBe(`https://manager.example.com/r/${id}`);
    expect(normalizeServerUrl(`https://manager.example.com/r/${id}/api/v1`)).toBe(`https://manager.example.com/r/${id}`);
    expect(normalizeServerUrl('https://manager.example.com/r/short')).toBe('https://manager.example.com');
  });
});
