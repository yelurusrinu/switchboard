import { describe, expect, it } from 'vitest';
import type { ProjectFile } from './api';
import { applyMention, filterFiles, findMentionToken, insertMention } from './mentions';

const file = (path: string): ProjectFile => {
  const parts = path.split('/');
  const name = parts[parts.length - 1];
  return { path, name, dir: parts.slice(0, -1).join('/') };
};

describe('findMentionToken', () => {
  it('finds a mention being typed at the start of the draft', () => {
    expect(findMentionToken('@api', 4)).toEqual({ start: 0, end: 4, query: 'api' });
  });

  it('opens on the bare sigil, so typing @ shows every file', () => {
    expect(findMentionToken('@', 1)).toEqual({ start: 0, end: 1, query: '' });
  });

  it('finds one after a space, because a mention is usually mid-sentence', () => {
    expect(findMentionToken('look at @web/src', 16)).toEqual({
      start: 8,
      end: 16,
      query: 'web/src',
    });
  });

  it('keeps the token open across slashes and dots, which paths contain', () => {
    expect(findMentionToken('@web/src/lib/api.ts', 19)?.query).toBe('web/src/lib/api.ts');
  });

  it('ignores an email address, where the at-sign is not a mention', () => {
    expect(findMentionToken('mail bhargava@equal.in', 22)).toBeNull();
  });

  it('ends the token at a space: prose after a mention is not the mention', () => {
    expect(findMentionToken('@api.ts and then', 16)).toBeNull();
  });

  it('is null when there is no at-sign at all', () => {
    expect(findMentionToken('just typing', 11)).toBeNull();
  });
});

describe('filterFiles', () => {
  const files = [
    file('docs/insights-notes.md'),
    file('backend/internal/insights.go'),
    file('web/src/insights/panel.tsx'),
  ];

  it('ranks a base-name prefix above a match inside the path', () => {
    const ranked = filterFiles(files, 'insights');
    expect(ranked[0]?.name.startsWith('insights')).toBe(true);
  });

  it('returns everything when nothing has been typed yet', () => {
    expect(filterFiles(files, '')).toHaveLength(3);
  });
});

describe('applyMention', () => {
  it('replaces the typed token with the full path and a trailing space', () => {
    const token = findMentionToken('@api', 4)!;
    const result = applyMention('@api', token, file('backend/internal/api.go'));
    expect(result.text).toBe('@backend/internal/api.go ');
    expect(result.caret).toBe(result.text.length);
  });

  it('leaves the rest of the draft alone', () => {
    const token = findMentionToken('read @api then stop', 9)!;
    const result = applyMention('read @api then stop', token, file('api.go'));
    expect(result.text).toBe('read @api.go  then stop');
  });
});

describe('insertMention', () => {
  it('separates the mention from the word before it', () => {
    const result = insertMention('read', 4, file('api.go'));
    expect(result.text).toBe('read @api.go ');
  });

  it('does not double a space that is already there', () => {
    const result = insertMention('read ', 5, file('api.go'));
    expect(result.text).toBe('read @api.go ');
  });
});
