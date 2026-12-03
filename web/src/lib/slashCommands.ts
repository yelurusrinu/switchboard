/**
 * Slash-command handling for the composer.
 *
 * Kept apart from the component because this is the fiddly part: deciding
 * whether the caret is inside a `/skill` token, and rewriting the text once one
 * is chosen. Both are pure string questions, and testing them through a
 * rendered textarea would be testing React rather than the rule.
 */

import type { Skill } from './api';

/** A `/token` the caret is currently inside. */
export interface SlashToken {
  /** Index of the `/` itself. */
  start: number;
  /** Index just past the token, which is where the caret is. */
  end: number;
  /** The text after the slash, which may be empty right after typing `/`. */
  query: string;
}

/**
 * Find the slash command the caret sits in, or null.
 *
 * A slash only opens a command at the start of a line or after whitespace, so
 * paths (`src/lib/api.ts`), URLs, and closing tags never trigger the menu.
 * Once a space is typed the token has ended: `/deploy the app` is prose that
 * begins with a command, not a command still being chosen.
 */
export function findSlashToken(text: string, caret: number): SlashToken | null {
  if (caret < 0 || caret > text.length) return null;

  // Walk back from the caret to the slash, refusing anything that cannot be
  // part of a skill name.
  let index = caret;
  while (index > 0) {
    const char = text[index - 1];
    if (char === '/') {
      const before = index >= 2 ? text[index - 2] : '';
      // Start of input, start of line, or after a space. Anything else means
      // this slash is inside a path or a URL.
      if (before !== '' && !/\s/.test(before)) return null;
      return { start: index - 1, end: caret, query: text.slice(index, caret) };
    }
    // Skill names are words with dashes and underscores. A space ends the
    // token, and so does anything else that cannot appear in a name.
    if (!/[\w-]/.test(char)) return null;
    index--;
  }
  return null;
}

/**
 * Rank skills against what has been typed so far.
 *
 * Prefix matches come first because that is what someone typing a name expects,
 * then matches anywhere in the name, then matches in the description, so a
 * half-remembered skill is still findable by what it does. Ordering within each
 * tier stays alphabetical, which is the order the list already arrives in.
 */
export function filterSkills(skills: Skill[], query: string): Skill[] {
  const needle = query.trim().toLowerCase();
  if (!needle) return skills;

  const prefix: Skill[] = [];
  const infix: Skill[] = [];
  const described: Skill[] = [];

  for (const skill of skills) {
    const name = skill.name.toLowerCase();
    if (name.startsWith(needle)) prefix.push(skill);
    else if (name.includes(needle)) infix.push(skill);
    else if ((skill.description ?? '').toLowerCase().includes(needle)) described.push(skill);
  }

  return [...prefix, ...infix, ...described];
}

/** The text and caret position after choosing a skill. */
export interface SlashApplication {
  text: string;
  caret: number;
}

/**
 * Replace a slash token with the chosen skill's invocation.
 *
 * A trailing space is added so the user can carry straight on typing the
 * argument, which is almost always what a skill wants: `/daily-standup for
 * yesterday`. Without it every invocation began with the user pressing space.
 */
export function applySkill(text: string, token: SlashToken, skill: Skill): SlashApplication {
  const before = text.slice(0, token.start);
  const after = text.slice(token.end);
  const inserted = `/${skill.name} `;
  return {
    text: `${before}${inserted}${after}`,
    caret: token.start + inserted.length,
  };
}

/**
 * Insert a skill invocation at the caret, for the dropdown rather than typing.
 *
 * The dropdown has no token to replace, so this only has to avoid running words
 * together: a separating space is added when the character before the caret is
 * not already whitespace.
 */
export function insertSkill(text: string, caret: number, skill: Skill): SlashApplication {
  const before = text.slice(0, caret);
  const after = text.slice(caret);
  const needsSpace = before.length > 0 && !/\s$/.test(before);
  const inserted = `${needsSpace ? ' ' : ''}/${skill.name} `;
  return {
    text: `${before}${inserted}${after}`,
    caret: caret + inserted.length,
  };
}
