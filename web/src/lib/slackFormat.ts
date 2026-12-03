/**
 * Slack's message markup ("mrkdwn") cut into pieces the reader can draw: *bold*, _italic_, ~strike~, `code` and
 * ```code blocks```. Line breaks and • bullets need nothing here: a Slack message is shown as pre-wrapped text, which
 * already keeps both. What was wrong was the marks themselves, shown as stray asterisks.
 *
 * What counts as a mark is deliberately narrow, so ordinary text is not mangled: the mark must hug its words (no space
 * just inside), must not sit inside a word (snake_case, 2*3), and must close on the same line. A "~" before a number
 * ("~550/min", "about ~7 minutes") is an approximation, not a strike-through. Code is never read for marks.
 */

export type SlackToken =
  | { kind: 'text'; text: string }
  | { kind: 'bold' | 'italic' | 'strike'; children: SlackToken[] }
  | { kind: 'code'; text: string }
  | { kind: 'block'; text: string };

const MARKS: { kind: 'bold' | 'italic' | 'strike'; re: RegExp }[] = [
  { kind: 'bold', re: /(^|[^\w*\\])\*(?=\S)((?:[^*\n])*?[^\s*])\*(?![\w*])/g },
  { kind: 'italic', re: /(^|[^\w_\\])_(?=\S)((?:[^_\n])*?[^\s_])_(?![\w_])/g },
  // The opener may not be followed by a digit: "~550" is "about 550", not the start of a strike-through.
  { kind: 'strike', re: /(^|[^\w~\\])~(?=[^\s\d~])((?:[^~\n])*?[^\s~])~(?![\w~])/g },
];

/** Marks in a stretch of text that holds no code. */
function marks(text: string): SlackToken[] {
  const out: SlackToken[] = [];
  let at = 0;
  while (at <= text.length) {
    // The earliest mark from here on, whichever kind it is.
    let best: { kind: 'bold' | 'italic' | 'strike'; start: number; end: number; inner: string } | null = null;
    for (const { kind, re } of MARKS) {
      re.lastIndex = at;
      const m = re.exec(text);
      if (!m) continue;
      const start = m.index + m[1].length;
      if (!best || start < best.start) best = { kind, start, end: m.index + m[0].length, inner: m[2] };
    }
    if (!best) break;
    if (best.start > at) out.push({ kind: 'text', text: text.slice(at, best.start) });
    out.push({ kind: best.kind, children: marks(best.inner) });
    at = best.end;
  }
  if (at < text.length) out.push({ kind: 'text', text: text.slice(at) });
  return out;
}

export function slackTokens(text: string): SlackToken[] {
  if (!text) return [];
  const out: SlackToken[] = [];
  // Fenced blocks first, then inline code in what is left; both are copied through as they are.
  for (const [i, part] of text.split(/(```[\s\S]*?```)/g).entries()) {
    if (i % 2 === 1) {
      out.push({ kind: 'block', text: part.slice(3, -3).replace(/^\n/, '').replace(/\n$/, '') });
      continue;
    }
    for (const [j, piece] of part.split(/(`[^`\n]+`)/g).entries()) {
      if (j % 2 === 1) out.push({ kind: 'code', text: piece.slice(1, -1) });
      else if (piece) out.push(...marks(piece));
    }
  }
  return out;
}

const flat = (tokens: SlackToken[]): string =>
  tokens.map((t) => (t.kind === 'text' || t.kind === 'code' || t.kind === 'block' ? t.text : flat(t.children))).join('');

/** The text without its marks, for a list row's one-line preview, which shows text and not formatting. */
export function slackPlain(text: string): string {
  return text ? flat(slackTokens(text)) : text;
}
