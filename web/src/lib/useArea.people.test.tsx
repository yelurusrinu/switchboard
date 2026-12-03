import { describe, expect, it } from 'vitest';
import { areaFromPath, pathForArea } from './useArea';

describe('People and Admin are inside Preferences', () => {
  it('sends old People links to Preferences, at the section they named', () => {
    expect(areaFromPath('/people/teams')).toEqual({ area: 'preferences', section: 'teams' });
    expect(areaFromPath('/people')).toEqual({ area: 'preferences', section: 'users' });
  });
  it('sends old Admin links the same way, and an unknown one to Server', () => {
    expect(areaFromPath('/admin')).toEqual({ area: 'preferences', section: 'users' });
    expect(areaFromPath('/admin/runtimes')).toEqual({ area: 'preferences', section: 'runtimes' });
    expect(areaFromPath('/admin/server')).toEqual({ area: 'preferences', section: 'server' });
    expect(areaFromPath('/admin/whatever')).toEqual({ area: 'preferences', section: 'server' });
  });
  it('knows /preferences and /preferences/<section>, and writes them back', () => {
    expect(areaFromPath('/preferences')).toEqual({ area: 'preferences', section: null });
    expect(areaFromPath('/preferences/pet')).toEqual({ area: 'preferences', section: 'pet' });
    expect(pathForArea('preferences', 'pet')).toBe('/preferences/pet');
  });
  it('a remembered Admin or People area comes back as Preferences', () => {
    for (const old of ['admin', 'people']) {
      localStorage.setItem('jcode-manager.area', old);
      window.history.replaceState(null, '', '/');
    }
    // read through the hook's own initialiser
    return import('./useArea').then(async ({ useArea }) => {
      const { renderHook } = await import('@testing-library/react');
      const { result } = renderHook(() => useArea(() => true));
      expect(result.current.area).toBe('preferences');
      localStorage.clear();
    });
  });
});
