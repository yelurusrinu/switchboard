/**
 * @vitest-environment jsdom
 */
import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { pushHistory, readHistory, usePromptHistory } from './promptHistory';

/**
 * Shell-style prompt recall. The behaviour people already expect from bash is
 * the specification here, so these check against that rather than against
 * whatever the implementation happens to do.
 */

beforeEach(() => {
  window.localStorage.clear();
});

describe('pushHistory', () => {
  it('puts the newest prompt first', () => {
    expect(pushHistory(['older'], 'newer')).toEqual(['newer', 'older']);
  });

  it('moves a repeat rather than duplicating it', () => {
    // Pressing up twice must reach something different, not the same line again.
    expect(pushHistory(['b', 'a'], 'a')).toEqual(['a', 'b']);
  });

  it('ignores an empty or whitespace-only prompt', () => {
    const existing = ['a'];
    expect(pushHistory(existing, '')).toBe(existing);
    expect(pushHistory(existing, '   \n ')).toBe(existing);
  });

  it('trims, so the recalled text matches what was sent', () => {
    expect(pushHistory([], '  spaced  ')).toEqual(['spaced']);
  });

  it('refuses an entry large enough to threaten the storage quota', () => {
    const existing = ['a'];
    // localStorage is a small shared budget; blowing it would take the drafts
    // down with it.
    expect(pushHistory(existing, 'x'.repeat(10_001))).toBe(existing);
  });

  it('keeps the history bounded', () => {
    let entries: string[] = [];
    for (let index = 0; index < 60; index += 1) entries = pushHistory(entries, `p${index}`);
    expect(entries).toHaveLength(50);
    expect(entries[0]).toBe('p59');
  });
});

describe('usePromptHistory', () => {
  it('walks back through prompts, newest first', () => {
    const { result } = renderHook(() => usePromptHistory('s1'));

    act(() => {
      result.current.remember('first');
      result.current.remember('second');
    });

    expect(result.current.previous('')).toBe('second');
    expect(result.current.previous('')).toBe('first');
  });

  it('stops at the oldest rather than wrapping round', () => {
    const { result } = renderHook(() => usePromptHistory('s1'));
    act(() => result.current.remember('only'));

    expect(result.current.previous('')).toBe('only');
    // Wrapping would make it impossible to tell you had reached the end.
    expect(result.current.previous('')).toBe('only');
  });

  it('returns null when there is nothing to recall, so the composer is untouched', () => {
    const { result } = renderHook(() => usePromptHistory('empty'));
    expect(result.current.previous('half-typed')).toBeNull();
  });

  it('restores what was being typed when stepping back down past the newest', () => {
    const { result } = renderHook(() => usePromptHistory('s1'));
    act(() => result.current.remember('sent'));

    expect(result.current.previous('half-typed')).toBe('sent');
    // Blanking the composer here would silently destroy unsent work.
    expect(result.current.next()).toBe('half-typed');
  });

  it('returns null going forward when not browsing', () => {
    const { result } = renderHook(() => usePromptHistory('s1'));
    act(() => result.current.remember('sent'));
    expect(result.current.next()).toBeNull();
  });

  it('reports whether the user is browsing, so Down knows to act', () => {
    const { result } = renderHook(() => usePromptHistory('s1'));
    act(() => result.current.remember('sent'));
    expect(result.current.browsing).toBe(false);

    act(() => {
      result.current.previous('');
    });
    expect(result.current.browsing).toBe(true);

    act(() => {
      result.current.reset();
    });
    expect(result.current.browsing).toBe(false);
  });

  it('sending a prompt returns the cursor to the newest end', () => {
    const { result } = renderHook(() => usePromptHistory('s1'));
    act(() => {
      result.current.remember('one');
      result.current.remember('two');
    });

    act(() => {
      result.current.previous('');
      result.current.previous('');
    });
    act(() => result.current.remember('three'));

    // Not left halfway down the old list.
    expect(result.current.previous('')).toBe('three');
  });

  it('keeps history per session, since prompts belong to their work', () => {
    const { result, rerender } = renderHook(({ id }) => usePromptHistory(id), {
      initialProps: { id: 's1' },
    });
    act(() => result.current.remember('for s1'));

    rerender({ id: 's2' });
    expect(result.current.previous('')).toBeNull();

    rerender({ id: 's1' });
    expect(result.current.previous('')).toBe('for s1');
  });

  it('survives a reload', () => {
    const first = renderHook(() => usePromptHistory('s1'));
    act(() => first.result.current.remember('persisted'));
    first.unmount();

    expect(readHistory('s1')).toEqual(['persisted']);
    const second = renderHook(() => usePromptHistory('s1'));
    expect(second.result.current.previous('')).toBe('persisted');
  });

  it('treats a corrupted entry as empty rather than throwing on every keystroke', () => {
    window.localStorage.setItem('jcode-manager.history.s1', '{"not":"an array"}');
    const { result } = renderHook(() => usePromptHistory('s1'));
    expect(result.current.previous('')).toBeNull();

    window.localStorage.setItem('jcode-manager.history.s2', 'not json at all');
    expect(readHistory('s2')).toEqual([]);
  });
});
