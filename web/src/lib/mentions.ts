/**
 * `@file` mention handling for the composer.
 *
 * Same shape and the same reasoning as slashCommands: deciding whether the
 * caret sits inside an `@` token, and rewriting the text once a file is
 * chosen, are pure string questions. Testing them through a rendered textarea
 * would be testing React rather than the rule.
 *
 * Kept separate from slashCommands rather than generalised over both sigils.
 * The two differ in what may appear inside a token: a skill name is a word,
 * while a path carries slashes and dots, and folding that into one function
 * would mean a flag that changes the meaning of every branch.
 */

import type { ProjectFile } from './api';

/** An `@token` the caret is currently inside. */
export interface MentionToken {
  /** Index of the `@` itself. */
  start: number;
  /** Index just past the token, which is where the caret is. */
  end: number;
  /** The text after the at-sign, which may be empty right after typing `@`. */
  query: string;
}

/**
 * Find the mention the caret sits in, or null.
 *
 * An `@` only opens the picker at the start of a line or after whitespace, so
 * email addresses and decorators never trigger it. A space ends the token,
 * because `@src/api.ts and then` is prose that begins with a mention rather
 * than a mention still being chosen.
 */
export function findMentionToken(text: string, caret: number): MentionToken | null {
  if (caret < 0 || caret > text.length) return null;

  let index = caret;
  while (index > 0) {
    const char = text[index - 1];
    if (char === '@') {
      const before = index >= 2 ? text[index - 2] : '';
      // Start of input, start of line, or after a space. Anything else means
      // this at-sign is inside an email address or an annotation.
      if (before !== '' && !/\s/.test(before)) return null;
      return { start: index - 1, end: caret, query: text.slice(index, caret) };
    }
    // A path may contain slashes, dots, dashes, and underscores. Whitespace or
    // anything else ends the token.
    if (!/[\w./\-@]/.test(char) || /\s/.test(char)) return null;
    index--;
  }
  return null;
}

/**
 * Rank files against what has been typed.
 *
 * The server already ranks, so this only re-ranks a list held locally, which
 * matters while a keystroke's request is still in flight: the previous
 * response is filtered immediately rather than showing stale rows.
 */
export function filterFiles(files: ProjectFile[], query: string): ProjectFile[] {
  const needle = query.trim().toLowerCase();
  if (!needle) return files;

  const prefix: ProjectFile[] = [];
  const named: ProjectFile[] = [];
  const anywhere: ProjectFile[] = [];

  for (const file of files) {
    const name = file.name.toLowerCase();
    const path = file.path.toLowerCase();
    if (name.startsWith(needle)) prefix.push(file);
    else if (name.includes(needle)) named.push(file);
    else if (path.includes(needle)) anywhere.push(file);
  }

  return [...prefix, ...named, ...anywhere];
}

/** The text and caret position after choosing a file. */
export interface MentionApplication {
  text: string;
  caret: number;
}

/**
 * Replace a mention token with the chosen path.
 *
 * The `@` is kept, because it is how the agent and the reader both recognise
 * a file reference in the sent message. A trailing space follows so typing can
 * continue without first pressing space.
 */
export function applyMention(
  text: string,
  token: MentionToken,
  file: ProjectFile,
): MentionApplication {
  const before = text.slice(0, token.start);
  const after = text.slice(token.end);
  const inserted = `@${file.path} `;
  return { text: `${before}${inserted}${after}`, caret: token.start + inserted.length };
}

/**
 * Insert a mention at the caret, for an entry point with no token to replace.
 *
 * A separating space is added when the character before the caret is not
 * already whitespace, so words do not run together.
 */
export function insertMention(text: string, caret: number, file: ProjectFile): MentionApplication {
  const before = text.slice(0, caret);
  const after = text.slice(caret);
  const needsSpace = before.length > 0 && !/\s$/.test(before);
  const inserted = `${needsSpace ? ' ' : ''}@${file.path} `;
  return { text: `${before}${inserted}${after}`, caret: caret + inserted.length };
}
