/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, buildQueryString, onAuthLost, resetAuthLost, tokenStore } from './api';

/**
 * The API client is a public interface: every component depends on it, and a
 * wrong method or path here fails at runtime with a 404 or 405 that no
 * type checker can see. Each method is asserted against the contract in
 * docs/API.md rather than trusted.
 */

let calls: Array<{ url: string; init?: RequestInit }> = [];

function stubFetch(status = 200, body: unknown = {}) {
  const mock = vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url: String(url), init });
    return new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json', 'X-Request-Id': 'req_test' },
    });
  });
  vi.stubGlobal('fetch', mock);
  return mock;
}

const lastCall = () => calls[calls.length - 1];
const lastBody = () => JSON.parse(String(lastCall().init?.body ?? '{}'));

beforeEach(() => {
  calls = [];
  window.localStorage.clear();
});

afterEach(() => {
  vi.restoreAllMocks();
  resetAuthLost();
});

/**
 * Signing out when the server stops accepting the token.
 *
 * A token can die while the tab is open: a recreated database, a deleted
 * account, a release that changes how tokens are stored. The app had no answer
 * for it. Every query failed with "The token is not valid.", the socket
 * reconnected forever, and the shell offered a Retry that could not succeed;
 * the only way back in was to clear localStorage by hand.
 */
describe('a rejected token signs the user out', () => {
  it('clears the token and announces it on a 401', async () => {
    tokenStore.set('dead-token');
    stubFetch(401, { error: { code: 'PERMISSION_DENIED', message: 'The token is not valid.' } });
    const seen = vi.fn();
    const stop = onAuthLost(seen);

    await expect(api.sessions()).rejects.toBeInstanceOf(ApiError);

    expect(tokenStore.get()).toBeNull();
    expect(seen).toHaveBeenCalledTimes(1);
    stop();
  });

  /**
   * One sign-out, not one per request. A page load fires many queries at once
   * and a dead token fails all of them.
   */
  it('announces once however many requests fail', async () => {
    tokenStore.set('dead-token');
    stubFetch(401, { error: { code: 'PERMISSION_DENIED', message: 'The token is not valid.' } });
    const seen = vi.fn();
    const stop = onAuthLost(seen);

    await Promise.allSettled([api.sessions(), api.sessions(), api.groups()]);

    expect(seen).toHaveBeenCalledTimes(1);
    stop();
  });

  /**
   * A 401 on a request that carried no token is not an expiry.
   *
   * Signing out in response would bounce someone off the screen they are
   * already on. The test is whether a token was sent, not what the status
   * was: this used to be about a wrong password, and it still holds now that
   * passwords are gone and the unauthenticated endpoints are the SSO ones.
   */
  it('leaves an unauthenticated refusal alone', async () => {
    tokenStore.clear();
    stubFetch(401, {
      error: { code: 'PERMISSION_DENIED', message: 'Authentication is required.' },
    });
    const seen = vi.fn();
    const stop = onAuthLost(seen);

    await expect(api.sessions()).rejects.toBeInstanceOf(ApiError);

    expect(seen).not.toHaveBeenCalled();
    stop();
  });

  /**
   * 403 is a working token being told no. Signing out would throw away a valid
   * session over a button somebody should not have been shown.
   */
  it('does not sign out on a permission refusal', async () => {
    tokenStore.set('good-token');
    stubFetch(403, { error: { code: 'PERMISSION_DENIED', message: 'Your role does not allow this action.' } });
    const seen = vi.fn();
    const stop = onAuthLost(seen);

    await expect(api.sessions()).rejects.toBeInstanceOf(ApiError);

    expect(tokenStore.get()).toBe('good-token');
    expect(seen).not.toHaveBeenCalled();
    stop();
  });

  /** Re-arming after a real sign-in, so a later expiry is still noticed. */
  it('notices a second expiry after signing back in', async () => {
    tokenStore.set('dead-token');
    stubFetch(401, { error: { code: 'PERMISSION_DENIED', message: 'The token is not valid.' } });
    const seen = vi.fn();
    const stop = onAuthLost(seen);

    await expect(api.sessions()).rejects.toBeInstanceOf(ApiError);
    expect(seen).toHaveBeenCalledTimes(1);

    resetAuthLost();
    tokenStore.set('another-dead-token');
    await expect(api.sessions()).rejects.toBeInstanceOf(ApiError);

    expect(seen).toHaveBeenCalledTimes(2);
    stop();
  });
});

describe('token storage', () => {
  it('stores only the Manager token, never a provider secret', () => {
    tokenStore.set('abc123');
    expect(tokenStore.get()).toBe('abc123');

    // Nothing else may be persisted: provider credentials belong to jcode.
    const keys = Object.keys(window.localStorage);
    expect(keys).toEqual(['jcode-manager.token']);

    tokenStore.clear();
    expect(tokenStore.get()).toBeNull();
  });

  it('survives storage being unavailable', () => {
    const original = window.localStorage;
    Object.defineProperty(window, 'localStorage', {
      configurable: true,
      get() {
        throw new Error('blocked');
      },
    });
    // Private browsing must degrade, not crash the app on first paint.
    expect(() => tokenStore.get()).not.toThrow();
    expect(tokenStore.get()).toBeNull();
    expect(() => tokenStore.set('x')).not.toThrow();
    Object.defineProperty(window, 'localStorage', { configurable: true, value: original });
  });
});

describe('request construction', () => {
  it('sends the bearer token when one is stored', async () => {
    tokenStore.set('tok');
    stubFetch(200, { status: 'ok' });

    await api.health();

    const headers = new Headers(lastCall().init?.headers);
    expect(headers.get('Authorization')).toBe('Bearer tok');
  });

  it('omits the header when no token is stored', async () => {
    stubFetch(200, { initialized: false });

    await api.bootstrapStatus();

    const headers = new Headers(lastCall().init?.headers);
    expect(headers.get('Authorization')).toBeNull();
  });

  it('prefixes every path with /api/v1', async () => {
    stubFetch();
    await api.health();
    expect(lastCall().url).toBe('/api/v1/health');
  });

  it('sets a JSON content type only when there is a body', async () => {
    stubFetch();
    await api.sendMessage('s1', 'hi');
    expect(new Headers(lastCall().init?.headers).get('Content-Type')).toBe('application/json');

    await api.interrupt('s1');
    expect(new Headers(lastCall().init?.headers).get('Content-Type')).toBeNull();
  });

  it('encodes a session id that contains awkward characters', async () => {
    stubFetch();
    // Session ids are opaque, so they must be encoded rather than interpolated.
    await api.openSession('a/b?c=d');
    expect(lastCall().url).toBe('/api/v1/sessions/a%2Fb%3Fc%3Dd/open');
  });
});

describe('session endpoints match docs/API.md', () => {
  it.each([
    ['sessions', () => api.sessions(), 'GET', '/api/v1/sessions'],
    ['session', () => api.session('s1'), 'GET', '/api/v1/sessions/s1'],
    ['history', () => api.history('s1'), 'GET', '/api/v1/sessions/s1/history'],
    ['models', () => api.models('s1'), 'GET', '/api/v1/sessions/s1/models'],
    ['metadata', () => api.metadata('s1'), 'GET', '/api/v1/sessions/s1/metadata'],
    ['servers', () => api.servers(), 'GET', '/api/v1/servers'],
    ['diagnostics', () => api.diagnostics(), 'GET', '/api/v1/diagnostics'],
    ['projects', () => api.projects(), 'GET', '/api/v1/projects'],
    ['users', () => api.users(), 'GET', '/api/v1/users'],
    ['me', () => api.me(), 'GET', '/api/v1/me'],
  ])('%s', async (_name, call, method, path) => {
    stubFetch(200, { items: [] });
    await call();
    expect(lastCall().url).toBe(path);
    expect(lastCall().init?.method ?? 'GET').toBe(method);
  });

  it.each([
    ['openSession', () => api.openSession('s1'), '/api/v1/sessions/s1/open'],
    ['closeSession', () => api.closeSession('s1'), '/api/v1/sessions/s1/close'],
    ['interrupt', () => api.interrupt('s1'), '/api/v1/sessions/s1/interrupt'],
    ['acknowledge', () => api.acknowledge('s1'), '/api/v1/sessions/s1/acknowledge'],
    ['archive', () => api.archive('s1'), '/api/v1/sessions/s1/archive'],
    ['restore', () => api.restore('s1'), '/api/v1/sessions/s1/restore'],
  ])('%s posts to the right path', async (_name, call, path) => {
    stubFetch();
    await call();
    expect(lastCall().url).toBe(path);
    expect(lastCall().init?.method).toBe('POST');
  });

  it('sendMessage posts the content', async () => {
    stubFetch(200, { accepted: true });
    await api.sendMessage('s1', 'do the thing');
    expect(lastCall().url).toBe('/api/v1/sessions/s1/message');
    expect(lastBody()).toEqual({ content: 'do the thing' });
  });

  it('steer is a separate endpoint from sendMessage', async () => {
    // jcode distinguishes a normal turn from steering a running one; collapsing
    // them into one call would misrepresent its queue semantics.
    stubFetch();
    await api.steer('s1', 'actually do this instead', true);
    expect(lastCall().url).toBe('/api/v1/sessions/s1/steer');
    expect(lastBody()).toEqual({ content: 'actually do this instead', urgent: true });
  });

  it('createSession sends the working directory and optional prompt', async () => {
    stubFetch(201, { sessionId: 's9' });
    await api.createSession('/work/dir', 'first prompt');
    expect(lastCall().url).toBe('/api/v1/sessions');
    expect(lastBody()).toEqual({ workingDir: '/work/dir', prompt: 'first prompt' });

    await api.createSession('/work/dir');
    expect(lastBody()).toEqual({ workingDir: '/work/dir', prompt: '' });
  });

  it('patchMetadata uses PATCH and sends only the supplied fields', async () => {
    stubFetch(200, { sessionId: 's1', tags: [] });
    await api.patchMetadata('s1', { favorite: true });
    expect(lastCall().init?.method).toBe('PATCH');
    // Sending untouched fields would clear the user's other metadata.
    expect(lastBody()).toEqual({ favorite: true });
  });

  it('deleteProject and deleteUser use DELETE', async () => {
    stubFetch();
    await api.deleteProject('p1');
    expect(lastCall().init?.method).toBe('DELETE');
    await api.deleteUser('u1');
    expect(lastCall().init?.method).toBe('DELETE');
  });
});

describe('query parameters', () => {
  it('serializes filters and omits empty values', async () => {
    stubFetch(200, { items: [] });
    await api.sessions({
      status: 'RUNNING',
      project: 'alpha',
      q: 'search text',
      limit: 25,
      cursor: 50,
      favorite: true,
      includeArchived: false,
      tag: '',
    });

    const url = new URL(lastCall().url, 'http://x');
    expect(url.searchParams.get('status')).toBe('RUNNING');
    expect(url.searchParams.get('project')).toBe('alpha');
    expect(url.searchParams.get('q')).toBe('search text');
    expect(url.searchParams.get('limit')).toBe('25');
    expect(url.searchParams.get('cursor')).toBe('50');
    expect(url.searchParams.get('favorite')).toBe('true');
    // False and empty must not appear, or the backend receives a filter the user
    // did not ask for.
    expect(url.searchParams.has('includeArchived')).toBe(false);
    expect(url.searchParams.has('tag')).toBe(false);
  });

  it('sends no query string when there are no filters', async () => {
    stubFetch(200, { items: [] });
    await api.sessions();
    expect(lastCall().url).toBe('/api/v1/sessions');
  });
});

describe('error handling', () => {
  it('throws ApiError carrying the stable code and request id', async () => {
    stubFetch(404, {
      error: {
        code: 'SESSION_NOT_FOUND',
        message: 'This session is no longer available on the jcode server.',
        requestId: 'req_abc',
        retryable: false,
      },
    });

    await expect(api.openSession('gone')).rejects.toThrow(ApiError);
    try {
      await api.openSession('gone');
    } catch (error) {
      const apiError = error as ApiError;
      // The UI branches on code, shows message, and reports requestId.
      expect(apiError.code).toBe('SESSION_NOT_FOUND');
      expect(apiError.message).toContain('no longer available');
      expect(apiError.requestId).toBe('req_abc');
      expect(apiError.status).toBe(404);
    }
  });

  it('falls back to the response request id when the body omits it', async () => {
    stubFetch(500, {});
    try {
      await api.health();
    } catch (error) {
      expect((error as ApiError).code).toBe('UNKNOWN');
      expect((error as ApiError).requestId).toBe('req_test');
    }
  });

  it('handles a 204 with no body', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(null, { status: 204 })),
    );
    await expect(api.closeSession('s1')).resolves.toBeUndefined();
  });

  it('propagates a network failure rather than swallowing it', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new Error('connection refused'); }));
    await expect(api.health()).rejects.toThrow('connection refused');
  });
});

describe('query serialization', () => {
  // onlyActive defaults to true on the server, so the only way to see everything
  // is to send false. A blanket "skip falsy" made that impossible.
  it('sends onlyActive=false rather than dropping it', () => {
    expect(buildQueryString({ onlyActive: false })).toBe('?onlyActive=false');
    expect(buildQueryString({ onlyActive: true })).toBe('?onlyActive=true');
  });

  it('still drops other false flags', () => {
    expect(buildQueryString({ favorite: false })).toBe('');
  });

  it('sends a recency window', () => {
    expect(buildQueryString({ sinceHours: 24 })).toBe('?sinceHours=24');
  });
});
