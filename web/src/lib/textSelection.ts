/**
 * The wand on a plain text box (a <textarea>): the selected text if there is any,
 * otherwise the whole message. The rich email editor has its own (mailSelection.ts);
 * this is the same idea for the boxes that hold plain text (Slack, Teams, GitHub,
 * Freshdesk, New message, the session message box).
 */

export interface TextPick {
  start: number;
  end: number;
  text: string;
}

/** What is selected in a text box right now, or null when it is only a cursor. */
export function pickOf(box: HTMLTextAreaElement | null): TextPick | null {
  if (!box) return null;
  const start = box.selectionStart ?? 0;
  const end = box.selectionEnd ?? 0;
  if (end <= start) return null;
  const text = box.value.slice(start, end);
  return text.trim() ? { start, end, text } : null;
}

/**
 * Put `replacement` where `pick` was in `value`. If the text was edited while the rewrite
 * was being written, the selected words are looked for again, and if they are gone nothing
 * changes (null) rather than a guess. Returns the new value and where the cursor goes.
 */
export function applyPick(value: string, pick: TextPick, replacement: string): { value: string; caret: number } | null {
  const r = replacement.trim();
  if (!r) return null;
  let at = -1;
  if (value.slice(pick.start, pick.end) === pick.text) at = pick.start;
  else at = value.indexOf(pick.text);
  if (at < 0) return null;
  // The space the selection started or ended with (a double click often takes the one after the word)
  // stays, so the rewrite never glues itself to the next word.
  const lead = /^\s*/.exec(pick.text)?.[0] ?? '';
  const tail = /\s*$/.exec(pick.text)?.[0] ?? '';
  const put = lead + r + tail;
  const next = value.slice(0, at) + put + value.slice(at + pick.text.length);
  return { value: next, caret: at + put.length - tail.length };
}
