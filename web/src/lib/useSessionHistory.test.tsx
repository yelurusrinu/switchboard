/**
 * @vitest-environment jsdom
 */
import { act, renderHook } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { useSessionHistory, useSessionRoute } from './useSessionRoute';

/**
 * The prev/next buttons beside the traffic lights are enabled from this state,
 * so it has to agree with where the browser actually is: back after moving,
 * forward only after going back, and forward gone again once a new session is
 * opened from the middle of the history (as a browser discards it).
 */
describe('session history', () => {
  it('tracks whether back and forward are possible', async () => {
    window.history.replaceState(null, '', '/');
    window.sessionStorage.clear();
    const { result } = renderHook(() => ({ route: useSessionRoute(), nav: useSessionHistory() }));
    expect(result.current.nav.canBack).toBe(false);
    expect(result.current.nav.canForward).toBe(false);

    act(() => result.current.route[1]('a'));
    act(() => result.current.route[1]('b'));
    expect(result.current.nav.canBack).toBe(true);
    expect(result.current.nav.canForward).toBe(false);

    // Going back is a popstate from the browser; simulate it with the state it would restore.
    await act(async () => {
      window.history.replaceState({ sessionId: 'a', navIndex: 1 }, '', '/s/a');
      window.dispatchEvent(new PopStateEvent('popstate', { state: { sessionId: 'a', navIndex: 1 } }));
    });
    expect(result.current.route[0]).toBe('a');
    expect(result.current.nav.canBack).toBe(true);
    expect(result.current.nav.canForward).toBe(true);

    // A new session from here drops the forward entries.
    act(() => result.current.route[1]('c'));
    expect(result.current.nav.canForward).toBe(false);
    expect(result.current.nav.canBack).toBe(true);
  });
});
