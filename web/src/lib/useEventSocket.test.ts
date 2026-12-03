/**
 * @vitest-environment jsdom
 */
import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useEventSocket, type ManagerEvent } from './useEventSocket';
import { tokenStore } from './api';

/**
 * The event socket carries every requirement about live behaviour: ordering,
 * gap reporting, and bounded reconnection. It had no direct tests, so this covers
 * it against a controllable fake socket.
 */

class FakeWebSocket {
  static instances: FakeWebSocket[] = [];
  static OPEN = 1;

  onopen: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  sent: string[] = [];
  closed = false;

  constructor(readonly url: string) {
    FakeWebSocket.instances.push(this);
  }

  send(data: string) {
    this.sent.push(data);
  }

  close() {
    this.closed = true;
    this.onclose?.();
  }

  open() {
    this.onopen?.();
  }

  deliver(payload: unknown) {
    this.onmessage?.({ data: JSON.stringify(payload) });
  }

  /** Simulate an unexpected drop, which is what triggers reconnection. */
  drop() {
    this.onclose?.();
  }
}

const latest = () => FakeWebSocket.instances[FakeWebSocket.instances.length - 1];

function event(type: string, seq: number): ManagerEvent {
  return { type, seq, timestamp: new Date().toISOString(), sessionId: 's1' };
}

beforeEach(() => {
  FakeWebSocket.instances = [];
  vi.stubGlobal('WebSocket', FakeWebSocket as unknown as typeof WebSocket);
  tokenStore.set('test-token');
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  tokenStore.clear();
});

describe('connection', () => {
  it('connects with the token in the query string', () => {
    // A browser cannot set headers on a WebSocket upgrade, so the token must
    // travel in the URL. This is the only place that is acceptable.
    renderHook(() => useEventSocket({ onEvents: () => {} }));

    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(latest().url).toContain('token=test-token');
    expect(latest().url).toMatch(/\/ws\?/);
  });

  it('does not connect without a token', () => {
    tokenStore.clear();
    renderHook(() => useEventSocket({ onEvents: () => {} }));
    // Connecting unauthenticated would just be refused by the backend.
    expect(FakeWebSocket.instances).toHaveLength(0);
  });

  it('subscribes to everything once open', async () => {
    const { result } = renderHook(() => useEventSocket({ onEvents: () => {} }));

    latest().open();

    await waitFor(() => expect(result.current.state).toBe('open'));
    expect(latest().sent).toContainEqual(JSON.stringify({ type: 'subscribe_all' }));
  });

  it('reports the ready frame capabilities', async () => {
    const onReady = vi.fn();
    renderHook(() => useEventSocket({ onEvents: () => {}, onReady }));

    latest().open();
    latest().deliver({ type: 'ready', user: 'u', role: 'admin', capabilities: ['sessions'] });

    await waitFor(() => expect(onReady).toHaveBeenCalledWith(['sessions']));
  });

  it('closes the socket on unmount', () => {
    const { unmount } = renderHook(() => useEventSocket({ onEvents: () => {} }));
    const socket = latest();
    unmount();
    // Leaking a socket per mount would accumulate connections on every navigation.
    expect(socket.closed).toBe(true);
  });
});

describe('event delivery', () => {
  it('delivers a batch in order', async () => {
    const onEvents = vi.fn();
    renderHook(() => useEventSocket({ onEvents }));

    latest().open();
    latest().deliver({
      type: 'events',
      events: [event('session.text_delta', 1), event('session.text_delta', 2), event('session.turn_completed', 3)],
    });

    await waitFor(() => expect(onEvents).toHaveBeenCalled());
    const delivered = onEvents.mock.calls[0][0] as ManagerEvent[];
    // Ordering within a batch is the only ordering guarantee the backend makes.
    expect(delivered.map((e) => e.seq)).toEqual([1, 2, 3]);
  });

  it('ignores an empty batch', async () => {
    const onEvents = vi.fn();
    renderHook(() => useEventSocket({ onEvents }));

    latest().open();
    latest().deliver({ type: 'events', events: [] });

    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(onEvents).not.toHaveBeenCalled();
  });

  it('survives a malformed frame', async () => {
    const onEvents = vi.fn();
    renderHook(() => useEventSocket({ onEvents }));

    latest().open();
    // A frame that is not JSON must not kill the connection.
    expect(() => latest().onmessage?.({ data: 'not json at all' })).not.toThrow();

    latest().deliver({ type: 'events', events: [event('session.text_delta', 1)] });
    await waitFor(() => expect(onEvents).toHaveBeenCalled());
  });

  it('reports a gap when the backend drops events', async () => {
    const onGap = vi.fn();
    renderHook(() => useEventSocket({ onEvents: () => {}, onGap }));

    latest().open();
    latest().deliver({ type: 'events', dropped: 12, events: [event('session.text_delta', 40)] });

    // Protocol v1 cannot replay, so a gap must trigger a refetch rather than be
    // rendered as a hole in the transcript.
    await waitFor(() => expect(onGap).toHaveBeenCalled());
  });

  it('does not report a gap when nothing was dropped', async () => {
    const onGap = vi.fn();
    renderHook(() => useEventSocket({ onEvents: () => {}, onGap }));

    latest().open();
    latest().deliver({ type: 'events', dropped: 0, events: [event('session.text_delta', 1)] });

    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(onGap).not.toHaveBeenCalled();
  });
});

describe('reconnection', () => {
  it('reconnects after an unexpected drop', async () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useEventSocket({ onEvents: () => {} }));

    act(() => latest().open());
    expect(FakeWebSocket.instances).toHaveLength(1);

    // act() so the state update is flushed before it is read.
    act(() => latest().drop());
    expect(result.current.state).toBe('reconnecting');

    // First retry is ~1s.
    await vi.advanceTimersByTimeAsync(1100);
    expect(FakeWebSocket.instances.length).toBeGreaterThan(1);
  });

  it('backs off exponentially and stops growing at the cap', async () => {
    vi.useFakeTimers();
    renderHook(() => useEventSocket({ onEvents: () => {} }));

    const attemptTimes: number[] = [];
    let previous = 1;

    // Fail every attempt and record how long each wait was.
    for (let i = 0; i < 6; i += 1) {
      latest().drop();
      let waited = 0;
      // Step forward until a new socket appears, so the delay is measured rather
      // than assumed.
      while (FakeWebSocket.instances.length === previous && waited < 40000) {
        await vi.advanceTimersByTimeAsync(250);
        waited += 250;
      }
      attemptTimes.push(waited);
      previous = FakeWebSocket.instances.length;
    }

    // Delays must grow, then stop: an unbounded loop would hammer the backend.
    expect(attemptTimes[1]).toBeGreaterThanOrEqual(attemptTimes[0]);
    expect(Math.max(...attemptTimes)).toBeLessThanOrEqual(16000);
  });

  it('stops retrying once unmounted', async () => {
    vi.useFakeTimers();
    const { unmount } = renderHook(() => useEventSocket({ onEvents: () => {} }));

    latest().drop();
    unmount();
    const count = FakeWebSocket.instances.length;

    await vi.advanceTimersByTimeAsync(30000);
    // A retry after unmount would resurrect a dead component's connection.
    expect(FakeWebSocket.instances).toHaveLength(count);
  });

  it('resets the backoff after a successful connection', async () => {
    vi.useFakeTimers();
    renderHook(() => useEventSocket({ onEvents: () => {} }));

    latest().drop();
    await vi.advanceTimersByTimeAsync(1100);
    latest().open();

    // A fresh drop after success should retry quickly again, not continue from
    // the previous delay.
    const before = FakeWebSocket.instances.length;
    latest().drop();
    await vi.advanceTimersByTimeAsync(1100);
    expect(FakeWebSocket.instances.length).toBeGreaterThan(before);
  });
});

/**
 * A token the server has rejected will be rejected again.
 *
 * The socket authenticates on connect, so a dead token closes it before the
 * upgrade. Retrying that is a loop that cannot end: it kept "Reconnecting" on
 * screen indefinitely behind a shell whose every query had already failed.
 */
describe('a rejected token stops the socket', () => {
  it('does not retry once the token has been cleared', async () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useEventSocket({ onEvents: () => {} }));
    const count = FakeWebSocket.instances.length;

    // What `request` does when the server answers 401.
    act(() => {
      tokenStore.clear();
      latest().drop();
    });

    await vi.advanceTimersByTimeAsync(30000);
    expect(FakeWebSocket.instances).toHaveLength(count);
    expect(result.current.state).toBe('closed');
  });

  /** A network blip with a good token must still reconnect. */
  it('still retries when the token is intact', async () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useEventSocket({ onEvents: () => {} }));
    const count = FakeWebSocket.instances.length;

    act(() => latest().drop());
    await vi.advanceTimersByTimeAsync(1100);

    expect(FakeWebSocket.instances.length).toBeGreaterThan(count);
    expect(result.current.state).toBe('reconnecting');
  });
});

/**
 * A locally trusted Manager issues no token, and the socket must still open.
 *
 * The desktop app skips the login for the person at the machine, so nothing is
 * ever stored. Refusing to connect without a token meant the event stream
 * never opened in the desktop app at all: no streaming text, no reasoning, no
 * live tool rows. It looked like "the answer appears, a bit late" rather than
 * a broken socket, because history is refetched when a turn completes and
 * filled the transcript in afterwards.
 *
 * The server has always accepted this: handleWebSocket takes the local user
 * when LocalTrust is set, on an address already known to be loopback. Only the
 * client was refusing to ask.
 */
describe('a Manager that trusts the local machine', () => {
  it('connects with no token at all', () => {
    tokenStore.clear();

    renderHook(() => useEventSocket({ onEvents: () => {}, localTrust: true }));

    expect(latest()).toBeTruthy();
    // No token to send, so none is in the URL.
    expect(latest().url).not.toContain('token=');
  });

  it('still refuses to connect when a token is required and missing', () => {
    tokenStore.clear();

    renderHook(() => useEventSocket({ onEvents: () => {}, localTrust: false }));

    // Nothing to authenticate with, and this server wants authentication.
    expect(FakeWebSocket.instances).toHaveLength(0);
  });

  /**
   * localTrust arrives from /bootstrap after the first render, so a connect
   * closed over its initial `false` would decide "no token, do not connect"
   * once and never reconsider.
   */
  it('connects once it learns the Manager is locally trusted', () => {
    tokenStore.clear();

    const { rerender } = renderHook(
      ({ trusted }: { trusted: boolean }) =>
        useEventSocket({ onEvents: () => {}, localTrust: trusted }),
      { initialProps: { trusted: false } },
    );
    expect(FakeWebSocket.instances).toHaveLength(0);

    rerender({ trusted: true });
    expect(latest()).toBeTruthy();
  });
})
