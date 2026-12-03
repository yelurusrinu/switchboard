/**
 * When a paste is long enough to attach as a file rather than type inline.
 *
 * A 2,000-line log pasted into the message costs the agent that much context
 * on every turn it stays in the conversation, and fills the composer with text
 * nobody is going to edit. As a file the agent reads it once, when it needs
 * to, and the message stays readable. Either threshold is enough: a few very
 * long lines (minified JSON) are as costly as many short ones.
 */
export const LONG_PASTE_LINES = 50;
export const LONG_PASTE_CHARS = 4000;

export function isLongPaste(text: string): boolean {
  if (text.length >= LONG_PASTE_CHARS) return true;
  let lines = 1;
  for (let i = 0; i < text.length; i += 1) {
    if (text.charCodeAt(i) === 10 && ++lines >= LONG_PASTE_LINES) return true;
  }
  return false;
}

/**
 * A name that tells the agent what it is looking at: a guess at the kind of
 * text from its first line, so a stack trace arrives as `pasted-log.txt`
 * rather than an anonymous blob.
 */
export function pasteFileName(text: string): string {
  const head = text.slice(0, 2000);
  if (/^\s*[{[]/.test(head)) {
    try {
      JSON.parse(text);
      return 'pasted.json';
    } catch {
      /* not JSON after all */
    }
  }
  if (/^diff --git |^--- a\/|^@@ /m.test(head)) return 'pasted.diff';
  if (/\b(Traceback|Exception|Error:|at .+:\d+|panic:|FAILED|ERROR)\b/.test(head)) return 'pasted-log.txt';
  return 'pasted.txt';
}

/** Short description for the notice: "1,204 lines". */
export function describePaste(text: string): string {
  const lines = text.split('\n').length;
  return `${lines.toLocaleString()} ${lines === 1 ? 'line' : 'lines'}`;
}
