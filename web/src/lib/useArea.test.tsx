/**
 * @vitest-environment jsdom
 */
import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { areaFromPath, useArea, type Area } from './useArea';

const all = () => true;

describe('areas', () => {
  beforeEach(() => {
    window.history.replaceState(null, '', '/');
    window.localStorage.clear();
  });

  it('reads the area and section from the URL', () => {
    expect(areaFromPath('/')).toEqual({ area: 'sessions', section: null });
    expect(areaFromPath('/s/abc')).toEqual({ area: 'sessions', section: null });
    expect(areaFromPath('/library/skills')).toEqual({ area: 'library', section: 'skills' });
    expect(areaFromPath('/preferences/pet')).toEqual({ area: 'preferences', section: 'pet' });
    expect(areaFromPath('/administrator')).toEqual({ area: 'sessions', section: null });
  });

  it('returns to the session that was open, after visiting another area', () => {
    window.history.replaceState(null, '', '/s/one');
    const { result } = renderHook(() => useArea(all));
    act(() => result.current.go('library', 'skills'));
    expect(window.location.pathname).toBe('/library/skills');
    expect(result.current.area).toBe('library');
    act(() => result.current.go('sessions'));
    expect(window.location.pathname).toBe('/s/one');
    expect(result.current.area).toBe('sessions');
  });

  it('reopens the last area on a bare launch, but a specific URL wins', () => {
    window.localStorage.setItem('jcode-manager.area', 'library');
    const bare = renderHook(() => useArea(all));
    expect(bare.result.current.area).toBe('library');
    bare.unmount();
    window.history.replaceState(null, '', '/s/two');
    const deep = renderHook(() => useArea(all));
    expect(deep.result.current.area).toBe('sessions');
  });

  it('never shows an area the caller may not see', () => {
    window.history.replaceState(null, '', '/preferences/users');
    // A caller who may not see an area gets Sessions, not a blank page.
    const { result } = renderHook(() => useArea((a: Area) => a !== 'preferences'));
    expect(result.current.area).toBe('sessions');
  });
});

describe('the first launch', () => {
  beforeEach(() => {
    window.history.replaceState(null, '', '/');
    window.localStorage.clear();
  });

  it('opens on the Inbox when nothing is remembered yet (a new person comes for their mail)', () => {
    const { result } = renderHook(() => useArea(all));
    expect(result.current.area).toBe('inbox');
    expect(window.location.pathname).toBe('/inbox');
  });

  it('a person who last used Sessions is returned to Sessions, not pushed to the Inbox', () => {
    window.localStorage.setItem('jcode-manager.area', 'sessions');
    const { result } = renderHook(() => useArea(all));
    expect(result.current.area).toBe('sessions');
  });

  it('a link to a session still opens that session on the first launch', () => {
    window.history.replaceState(null, '', '/s/abc');
    const { result } = renderHook(() => useArea(all));
    expect(result.current.area).toBe('sessions');
  });

  it('with no Inbox (it is not allowed) the first launch is Sessions, never a blank page', () => {
    const { result } = renderHook(() => useArea((a: Area) => a !== 'inbox'));
    expect(result.current.area).toBe('sessions');
  });
});
