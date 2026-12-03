/**
 * @vitest-environment jsdom
 */
import { beforeEach, describe, expect, it } from 'vitest';
import { pathForSession, sessionIdFromPath } from './useSessionRoute';
import { readDraft, writeDraft, draftKeys } from './drafts';

describe('session routing', () => {
  beforeEach(() => {
    window.history.replaceState(null, '', '/');
  });

  it('reads a session id out of the path', () => {
    expect(sessionIdFromPath('/s/session_turkey_123')).toBe('session_turkey_123');
  });

  it('treats the root as no selection', () => {
    expect(sessionIdFromPath('/')).toBeNull();
    expect(sessionIdFromPath('/s/')).toBeNull();
    expect(sessionIdFromPath('/something-else')).toBeNull();
  });

  it('round-trips an id that needs escaping', () => {
    // Session ids come from jcode. They are simple today, but treating them as
    // opaque is what keeps a link correct if that ever changes.
    const awkward = 'weird id/with?chars';
    const path = pathForSession(awkward);
    expect(path).not.toContain(' ');
    expect(sessionIdFromPath(path)).toBe(awkward);
  });

  it('survives a malformed escape rather than blanking the app', () => {
    // "%" alone is not a valid escape sequence; decodeURIComponent throws on it.
    expect(sessionIdFromPath('/s/%')).toBeNull();
  });

  it('maps no selection back to the root', () => {
    expect(pathForSession(null)).toBe('/');
  });
});

describe('per-session drafts', () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it('keeps drafts separate per session', () => {
    writeDraft('a', 'hello from a');
    writeDraft('b', 'hello from b');

    expect(readDraft('a')).toBe('hello from a');
    expect(readDraft('b')).toBe('hello from b');
  });

  it('returns an empty string for a session with no draft', () => {
    expect(readDraft('never-typed')).toBe('');
  });

  it('removes the draft when it is emptied, rather than storing empty text', () => {
    writeDraft('a', 'something');
    expect(draftKeys()).toContain('a');

    writeDraft('a', '');
    expect(readDraft('a')).toBe('');
    // An empty draft must not linger as a stored key, or "which sessions have
    // unsent text" would be wrong.
    expect(draftKeys()).not.toContain('a');
  });

  it('survives a storage failure without throwing', () => {
    // Private browsing and a full quota both throw here. Losing a draft is
    // acceptable; breaking every keystroke is not. The whole storage object is
    // swapped because the test harness defines its methods as non-configurable.
    const original = window.localStorage;
    Object.defineProperty(window, 'localStorage', {
      configurable: true,
      value: {
        getItem: () => {
          throw new Error('denied');
        },
        setItem: () => {
          throw new Error('quota exceeded');
        },
        removeItem: () => {
          throw new Error('denied');
        },
        length: 0,
        key: () => null,
        clear: () => undefined,
      } as unknown as Storage,
    });

    expect(() => writeDraft('a', 'text')).not.toThrow();
    // A read must also degrade to "no draft" rather than propagating.
    expect(readDraft('a')).toBe('');

    Object.defineProperty(window, 'localStorage', { configurable: true, value: original });
  });
});

describe('page routes (T3)', () => {
  it('maps /s/<id>/<page> to a page tab key and back', () => {
    expect(sessionIdFromPath('/s/session_x/changes')).toBe('session_x::changes');
    expect(pathForSession('session_x::memory')).toBe('/s/session_x/memory');
    // An unknown page still opens the session.
    expect(sessionIdFromPath('/s/session_x/nope')).toBe('session_x');
  });
});
