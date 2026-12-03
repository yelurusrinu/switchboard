import { describe, expect, it } from 'vitest';
import {
  HOME,
  activate,
  back,
  byNumber,
  canBack,
  canForward,
  closeOthers,
  closeTab,
  cycle,
  engage,
  forget,
  forward,
  initialTabs,
  movePinned,
  openSession,
  pin,
  reopenClosed,
  restore,
  serialise,
  tabOrder,
  togglePin,
} from './tabs';

describe('tabs', () => {
  it('opens into one preview slot that the next open replaces', () => {
    let s = openSession(initialTabs(), 'a');
    s = openSession(s, 'b');
    expect(tabOrder(s)).toEqual(['b']);
    expect(s.active).toBe('b');
  });

  it('keeps pinned tabs and focuses one when it is opened again', () => {
    let s = pin(openSession(initialTabs(), 'a'), 'a');
    s = openSession(s, 'b');
    expect(tabOrder(s)).toEqual(['a', 'b']);
    s = openSession(s, 'a');
    expect(s.active).toBe('a');
    expect(tabOrder(s)).toEqual(['a', 'b']);
  });

  it('pins the preview on engagement and not otherwise', () => {
    let s = openSession(initialTabs(), 'a');
    s = engage(s, 'a');
    expect(s.pinned).toEqual(['a']);
    expect(s.preview).toBeNull();
    // Engaging an already pinned tab changes nothing.
    expect(engage(s, 'a')).toBe(s);
  });

  it('closing the active tab activates its right neighbour, then left, then Home', () => {
    let s = initialTabs();
    for (const id of ['a', 'b', 'c']) s = pin(openSession(s, id), id);
    s = activate(s, 'b');
    s = closeTab(s, 'b');
    expect(s.active).toBe('c');
    s = closeTab(s, 'c');
    expect(s.active).toBe('a');
    s = closeTab(s, 'a');
    expect(s.active).toBe(HOME);
  });

  it('closes every other tab, keeping one active', () => {
    let s = initialTabs();
    for (const id of ['a', 'b', 'c']) s = pin(openSession(s, id), id);
    s = openSession(s, 'p');
    s = closeOthers(s, 'b');
    expect(tabOrder(s)).toEqual(['b']);
    expect(s.active).toBe('b');
  });

  it('reopens the last closed tab, pinned', () => {
    let s = pin(openSession(initialTabs(), 'a'), 'a');
    s = closeTab(s, 'a');
    s = reopenClosed(s);
    expect(s.pinned).toEqual(['a']);
    expect(s.active).toBe('a');
    expect(reopenClosed(s).pinned).toEqual(['a']);
  });

  it('forgets an archived session without offering to reopen it', () => {
    let s = pin(openSession(initialTabs(), 'a'), 'a');
    s = forget(s, 'a');
    expect(tabOrder(s)).toEqual([]);
    expect(s.closed).toEqual([]);
  });

  it('reorders pinned tabs', () => {
    let s = initialTabs();
    for (const id of ['a', 'b', 'c']) s = pin(openSession(s, id), id);
    expect(movePinned(s, 'c', 0).pinned).toEqual(['c', 'a', 'b']);
    expect(movePinned(s, 'a', 99).pinned).toEqual(['b', 'c', 'a']);
  });

  it('toggles pin: unpinning makes it the preview', () => {
    let s = pin(openSession(initialTabs(), 'a'), 'a');
    s = openSession(s, 'b');
    s = togglePin(s, 'a');
    expect(s.pinned).toEqual([]);
    expect(s.preview).toBe('a');
  });

  it('cycles and jumps by number, 9 being the last', () => {
    let s = initialTabs();
    for (const id of ['a', 'b']) s = pin(openSession(s, id), id);
    s = openSession(s, 'c');
    expect(byNumber(s, 1).active).toBe(HOME);
    expect(byNumber(s, 2).active).toBe('a');
    expect(byNumber(s, 9).active).toBe('c');
    expect(byNumber(s, 7)).toBe(s);
    expect(cycle(s, 1).active).toBe(HOME);
    expect(cycle(activate(s, HOME), -1).active).toBe('c');
  });

  it('keeps history per tab: switching tabs is not a step', () => {
    let s = openSession(initialTabs(), 'a');
    s = openSession(s, 'b');
    s = openSession(s, 'c');
    expect(canBack(s)).toBe(true);
    s = back(s);
    expect(s.active).toBe('b');
    expect(s.preview).toBe('b');
    expect(canForward(s)).toBe(true);
    s = forward(s);
    expect(s.active).toBe('c');
    // Home has no history of its own.
    expect(canBack(activate(s, HOME))).toBe(false);
  });

  it('a pinned tab carries its history with it', () => {
    let s = openSession(initialTabs(), 'a');
    s = openSession(s, 'b');
    s = pin(s, 'b');
    s = openSession(s, 'x'); // new preview, own history
    s = activate(s, 'b');
    expect(canBack(s)).toBe(true);
    s = back(s);
    // The pinned tab now shows a, in the same place in the strip.
    expect(s.pinned).toEqual(['a']);
    expect(s.active).toBe('a');
    expect(tabOrder(s)).toEqual(['a', 'x']);
  });

  it('persists pinned tabs and the active one, not the preview', () => {
    let s = initialTabs();
    for (const id of ['a', 'b']) s = pin(openSession(s, id), id);
    s = openSession(s, 'p');
    s = activate(s, 'a');
    const restored = restore(serialise(s), null);
    expect(restored.pinned).toEqual(['a', 'b']);
    expect(restored.preview).toBeNull();
    expect(restored.active).toBe('a');
  });

  it('opens a deep-linked session on top of restored tabs', () => {
    const restored = restore(JSON.stringify({ pinned: ['a'], active: 'a' }), 'z');
    expect(tabOrder(restored)).toEqual(['a', 'z']);
    expect(restored.active).toBe('z');
    expect(restore(JSON.stringify({ pinned: ['a'] }), 'a').active).toBe('a');
  });

  it('survives unreadable storage', () => {
    expect(restore('{not json', null).pinned).toEqual([]);
    expect(restore(JSON.stringify({ pinned: [1, '', 'a', 'a'] }), null).pinned).toEqual(['a']);
  });
});

describe('page tabs (T3)', () => {
  it('round-trips a page key and leaves plain session ids alone', async () => {
    const { pageTabKey, parseTabKey } = await import('./tabs');
    expect(parseTabKey(pageTabKey('session_a_1', 'changes'))).toEqual({ sessionId: 'session_a_1', page: 'changes' });
    expect(parseTabKey('session_a_1')).toEqual({ sessionId: 'session_a_1', page: null });
    // An unknown suffix is not a page.
    expect(parseTabKey('x::bogus')).toEqual({ sessionId: 'x::bogus', page: null });
  });

  it('archiving a session closes its page tabs too, and none come back on reopen', async () => {
    const { pageTabKey, forget, openSession, pin, tabOrder, reopenClosed, initialTabs } = await import('./tabs');
    let s = initialTabs();
    s = pin(openSession(s, 'a'), 'a');
    s = pin(openSession(s, pageTabKey('a', 'changes')), pageTabKey('a', 'changes'));
    s = pin(openSession(s, 'b'), 'b');
    s = forget(s, 'a');
    expect(tabOrder(s)).toEqual(['b']);
    expect(tabOrder(reopenClosed(s))).toEqual(['b']);
  });
});
