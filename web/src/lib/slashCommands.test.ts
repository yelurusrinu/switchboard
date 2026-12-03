import { describe, expect, it } from 'vitest';
import { applySkill, filterSkills, findSlashToken, insertSkill } from './slashCommands';
import type { Skill } from './api';

const skill = (name: string, description = ''): Skill => ({
  name,
  description,
  source: 'user',
  path: `/skills/${name}/SKILL.md`,
});

describe('findSlashToken', () => {
  it('finds a slash at the start of the input', () => {
    expect(findSlashToken('/dep', 4)).toEqual({ start: 0, end: 4, query: 'dep' });
  });

  it('finds a bare slash with nothing typed yet', () => {
    expect(findSlashToken('/', 1)).toEqual({ start: 0, end: 1, query: '' });
  });

  it('finds a slash after a space', () => {
    expect(findSlashToken('please run /dep', 15)).toEqual({ start: 11, end: 15, query: 'dep' });
  });

  it('finds a slash at the start of a later line', () => {
    expect(findSlashToken('context\n/dep', 12)).toEqual({ start: 8, end: 12, query: 'dep' });
  });

  // The reason the "after whitespace" rule exists: a path is not a command.
  it('ignores a slash inside a path', () => {
    expect(findSlashToken('web/src/lib/api.ts', 18)).toBeNull();
  });

  it('ignores a slash inside a URL', () => {
    expect(findSlashToken('https://example.com/docs', 24)).toBeNull();
  });

  it('ends the token at a space, so a command with an argument is prose', () => {
    expect(findSlashToken('/deploy the app', 15)).toBeNull();
  });

  it('returns null when there is no slash before the caret', () => {
    expect(findSlashToken('just typing', 11)).toBeNull();
  });

  it('reads the token at the caret, not at the end of the text', () => {
    // Caret sits mid-token, with more text after it.
    expect(findSlashToken('/dep loy', 4)).toEqual({ start: 0, end: 4, query: 'dep' });
  });
});

describe('filterSkills', () => {
  const skills = [
    skill('deploy', 'Ship the service'),
    skill('daily-standup', 'Generate a standup summary'),
    skill('undeploy', 'Roll it back'),
    skill('release', 'Cut a deploy tag'),
  ];

  it('returns everything for an empty query', () => {
    expect(filterSkills(skills, '')).toHaveLength(4);
  });

  it('puts prefix matches before matches elsewhere in the name', () => {
    const names = filterSkills(skills, 'deploy').map((item) => item.name);
    expect(names[0]).toBe('deploy');
    expect(names).toContain('undeploy');
  });

  it('falls back to the description, so a half-remembered skill is findable', () => {
    const names = filterSkills(skills, 'standup').map((item) => item.name);
    expect(names).toEqual(['daily-standup']);
  });

  it('ranks a name match above a description match', () => {
    const names = filterSkills(skills, 'deploy').map((item) => item.name);
    expect(names.indexOf('deploy')).toBeLessThan(names.indexOf('release'));
  });

  it('is case insensitive', () => {
    expect(filterSkills(skills, 'DEPLOY').map((item) => item.name)).toContain('deploy');
  });

  it('returns nothing when nothing matches', () => {
    expect(filterSkills(skills, 'zzzz')).toEqual([]);
  });
});

describe('applySkill', () => {
  it('replaces the typed token and leaves a trailing space to type into', () => {
    const token = findSlashToken('/dep', 4)!;
    expect(applySkill('/dep', token, skill('deploy'))).toEqual({
      text: '/deploy ',
      caret: 8,
    });
  });

  it('keeps the text on either side of the token', () => {
    const text = 'first /dep rest';
    const token = findSlashToken('first /dep', 10)!;
    expect(applySkill(text, token, skill('deploy'))).toEqual({
      text: 'first /deploy  rest',
      caret: 14,
    });
  });
});

describe('insertSkill', () => {
  it('inserts at the caret in empty text without a leading space', () => {
    expect(insertSkill('', 0, skill('deploy'))).toEqual({ text: '/deploy ', caret: 8 });
  });

  it('separates the command from a preceding word', () => {
    expect(insertSkill('run', 3, skill('deploy'))).toEqual({ text: 'run /deploy ', caret: 12 });
  });

  it('does not double a space that is already there', () => {
    expect(insertSkill('run ', 4, skill('deploy'))).toEqual({ text: 'run /deploy ', caret: 12 });
  });

  it('inserts mid-text and keeps the tail', () => {
    expect(insertSkill('ab cd', 3, skill('x'))).toEqual({ text: 'ab /x cd', caret: 6 });
  });
});
