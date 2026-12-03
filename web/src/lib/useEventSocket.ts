import { useCallback, useEffect, useRef, useState } from 'react';
import { tokenStore } from './api';
import { socketBase } from './server';

/** A normalized Manager event. Seq is Manager-assigned; the harness has no ids. */
export interface ManagerEvent {
  type: string;
  seq: number;
  timestamp: string;
  serverId?: string;
  sessionId?: string;
  payload?: Record<string, unknown>;
}

export type SocketState = 'connecting' | 'open' | 'reconnecting' | 'closed';

interface Batch {
  type: string;
  events?: ManagerEvent[];
  dropped?: number;
  capabilities?: string[];
}

interface Options {
  /** Called with each batch, already ordered. */
  onEvents: (events: ManagerEvent[]) => void;
  /**
   * Whether this Manager trusts the local machine and issues no token.
   *
   * Answered by /bootstrap rather than inferred, and passed in rather than read
   * here, so the socket has one source of truth about it and the caller does
   * not have to ask twice.
   */
  localTrust?: boolean;
  /**
   * Called when the backend reports it dropped events for this client.
   *
   * Protocol v1 has no replay, so a gap cannot be filled: the only honest
   * response is to refetch authoritative state rather than render a transcript
   * with holes in it.
   */
  onGap?: () => void;
  onReady?: (capabilities: string[]) => void;
}

/**
 * Live event connection to the Manager.
 *
 * Reconnects with bounded exponential backoff, and never treats a quiet period
 * as failure: a long model turn can produce no events for minutes.
 */
export function useEventSocket({ onEvents, onGap, onReady, localTrust = false }: Options) {
  const [state, setState] = useState<SocketState>('connecting');
  const socketRef = useRef<WebSocket | null>(null);
  const attemptRef = useRef(0);
  const timerRef = useRef<number | null>(null);
  const closedRef = useRef(false);

  // Keep the latest callbacks without re-opening the socket on every render.
  const handlers = useRef({ onEvents, onGap, onReady });
  handlers.current = { onEvents, onGap, onReady };

  const connect = useCallback(() => {
    const token = tokenStore.get();
    /*
     * A locally trusted Manager issues no token, and the socket must still open.
     *
     * The desktop app skips the login for the person at the machine, so nothing
     * is ever stored here. Refusing to connect without a token meant the event
     * stream never opened in the desktop app at all: no streaming text, no
     * reasoning, no live tool rows. The transcript still filled in because
     * history is refetched when a turn completes, which is why this looked like
     * "the answer appears, a bit late" rather than like a broken socket.
     *
     * The server has always accepted this -- handleWebSocket takes the local
     * user when LocalTrust is set, on an address already known to be loopback.
     * Only the client was refusing to ask.
     */
    if (closedRef.current) return;
    if (!token && !localTrust) return;

    // socketBase() derives the origin from the same address the API uses, so
    // the stream and the requests can never end up on different Managers.
    const url = token
      ? `${socketBase()}/ws?token=${encodeURIComponent(token)}`
      : `${socketBase()}/ws`;
    const socket = new WebSocket(url);
    socketRef.current = socket;
    setState(attemptRef.current === 0 ? 'connecting' : 'reconnecting');

    socket.onopen = () => {
      attemptRef.current = 0;
      setState('open');
      socket.send(JSON.stringify({ type: 'subscribe_all' }));
    };

    socket.onmessage = (event) => {
      let batch: Batch;
      try {
        batch = JSON.parse(event.data as string);
      } catch {
        return;
      }
      if (batch.type === 'ready') {
        handlers.current.onReady?.(batch.capabilities ?? []);
        return;
      }
      if (batch.dropped && batch.dropped > 0) handlers.current.onGap?.();
      if (batch.events?.length) handlers.current.onEvents(batch.events);
    };

    socket.onclose = () => {
      socketRef.current = null;
      if (closedRef.current) return;

      /**
       * A token the server has rejected will be rejected again.
       *
       * The socket authenticates on connect and is closed before the upgrade
       * when the token is bad. Retrying that on a backoff is a loop that cannot
       * end, and it kept "Reconnecting" on screen forever behind a shell whose
       * every query had already failed. `request` clears the token when it sees
       * the same rejection, so treating a missing token as final is enough:
       * there is nothing left to authenticate with.
       */
      if (!tokenStore.get()) {
        setState('closed');
        return;
      }

      setState('reconnecting');

      // Bounded backoff, capped: never an unbounded retry loop.
      const delay = Math.min(1000 * 2 ** attemptRef.current, 15000);
      attemptRef.current += 1;
      timerRef.current = window.setTimeout(connect, delay);
    };

    socket.onerror = () => {
      // onclose always follows, which is where reconnect is handled.
    };
    /*
     * `localTrust` is a real dependency, unlike the handlers above.
     *
     * It arrives from /bootstrap after the first render, so a connect closed
     * over its initial `false` would decide "no token, do not connect" once and
     * never reconsider. The effect below re-runs when this changes, which is
     * what makes the socket open as soon as the answer arrives.
     */
  }, [localTrust]);

  useEffect(() => {
    closedRef.current = false;
    connect();
    return () => {
      closedRef.current = true;
      if (timerRef.current) window.clearTimeout(timerRef.current);
      socketRef.current?.close();
      setState('closed');
    };
  }, [connect]);

  return { state };
}
