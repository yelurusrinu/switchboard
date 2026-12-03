/**
 * Helpers for the rich composers: text ⇄ HTML for email (the text part is
 * always sent, for clients that show only text, and for search), files as
 * base64 for the API, and Slack's mrkdwn formatting on a textarea selection.
 */

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

/** Plain text as editor HTML: paragraphs on blank lines, <br> inside one. */
export function textToHtml(text: string): string {
  const t = text.replace(/\r\n/g, '\n').trim();
  if (!t) return '';
  return t
    .split(/\n{2,}/)
    .map((p) => `<p>${esc(p).replace(/\n/g, '<br>')}</p>`)
    .join('');
}

const BLOCK = new Set(['P', 'DIV', 'H1', 'H2', 'H3', 'H4', 'BLOCKQUOTE', 'PRE', 'UL', 'OL', 'TABLE', 'TR', 'HR']);

/** Editor HTML as the text part: paragraphs, "- " and "1. " for lists, links as "text (url)", "> " quotes. */
export function htmlToText(html: string): string {
  if (!html.trim()) return '';
  const doc = new DOMParser().parseFromString(`<div>${html}</div>`, 'text/html');
  const out: string[] = [];
  const walk = (n: Node, quote: string, inLi = false) => {
    if (n.nodeType === Node.TEXT_NODE) {
      out.push((n.textContent ?? '').replace(/\s+/g, ' '));
      return;
    }
    if (!(n instanceof Element)) return;
    const tag = n.tagName;
    if (tag === 'BR') return void out.push('\n' + quote);
    // A picture is its own block in the editor.
    if (tag === 'IMG') return void out.push(`\n\n[${n.getAttribute('alt') || 'image'}]\n\n`);
    if (tag === 'LI') {
      const parent = n.parentElement;
      const i = parent ? Array.from(parent.children).indexOf(n) + 1 : 1;
      out.push('\n' + quote + (parent?.tagName === 'OL' ? `${i}. ` : '- '));
      // The editor wraps an item's text in <p>: inline here, not a paragraph.
      n.childNodes.forEach((c) => walk(c, quote, true));
      return;
    }
    const q = tag === 'BLOCKQUOTE' ? quote + '> ' : quote;
    const block = BLOCK.has(tag) && !(inLi && tag === 'P');
    if (block) out.push('\n\n' + q);
    n.childNodes.forEach((c) => walk(c, q, inLi && tag === 'P'));
    if (tag === 'A') {
      const href = n.getAttribute('href') ?? '';
      if (href && href !== n.textContent && !href.startsWith('mailto:')) out.push(` (${href})`);
    }
    if (block) out.push('\n\n' + quote);
  };
  doc.body.firstChild?.childNodes.forEach((c) => walk(c, ''));
  return out
    .join('')
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n(> )+\n/g, '\n\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

/** True when the HTML has something text cannot carry (so it is worth sending as HTML). */
export function hasFormatting(html: string): boolean {
  return /<(b|strong|i|em|s|code|a|ul|ol|blockquote|h[1-6]|img|pre|table)\b/i.test(html);
}

export type OutFile = { name: string; mimetype: string; data: string; size: number };

export async function fileToOut(f: File): Promise<OutFile> {
  const url = await new Promise<string>((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result));
    r.onerror = () => reject(r.error ?? new Error(`${f.name} could not be read`));
    r.readAsDataURL(f);
  });
  return { name: f.name || 'file', mimetype: f.type || 'application/octet-stream', data: url.slice(url.indexOf(',') + 1), size: f.size };
}

export function fmtSize(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

/* ─────────── Slack mrkdwn on a textarea ─────────── */

export type Mrkdwn = 'bold' | 'italic' | 'strike' | 'code' | 'codeblock' | 'quote' | 'bullets' | 'numbers' | 'link';

/**
 * Applies a Slack format to the selection: marks wrap it (*bold*, _italic_,
 * ~strike~, `code`, ```block```), line formats prefix each selected line
 * ("> ", "- ", "1. "), a link becomes <url|text>. Toggles off when the
 * selection is already wrapped. Returns the new text and selection.
 */
export function applyMrkdwn(text: string, start: number, end: number, f: Mrkdwn, url?: string): { text: string; start: number; end: number } {
  // Marks hug the words: Slack does not format "*it *" (a space before the
  // closing mark), so spaces at the edges of the selection stay outside.
  if (['bold', 'italic', 'strike', 'code'].includes(f)) {
    while (end > start && /\s/.test(text[end - 1])) end--;
    while (start < end && /\s/.test(text[start])) start++;
  }
  const sel = text.slice(start, end);
  const wrap = (l: string, r = l) => {
    if (sel.startsWith(l) && sel.endsWith(r) && sel.length >= l.length + r.length) {
      const inner = sel.slice(l.length, sel.length - r.length);
      return { text: text.slice(0, start) + inner + text.slice(end), start, end: start + inner.length };
    }
    if (text.slice(start - l.length, start) === l && text.slice(end, end + r.length) === r) {
      return { text: text.slice(0, start - l.length) + sel + text.slice(end + r.length), start: start - l.length, end: end - l.length };
    }
    return { text: text.slice(0, start) + l + sel + r + text.slice(end), start: start + l.length, end: end + l.length };
  };
  switch (f) {
    case 'bold':
      return wrap('*');
    case 'italic':
      return wrap('_');
    case 'strike':
      return wrap('~');
    case 'code':
      return wrap('`');
    case 'codeblock':
      return wrap('```\n', '\n```');
    case 'link': {
      if (!url) return { text, start, end };
      const label = sel || url;
      const ins = `<${url}|${label}>`;
      return { text: text.slice(0, start) + ins + text.slice(end), start: start + ins.length, end: start + ins.length };
    }
    default: {
      // Line formats: from the start of the first selected line.
      const ls = text.lastIndexOf('\n', start - 1) + 1;
      const block = text.slice(ls, end);
      const lines = block.split('\n');
      const prefix = (i: number) => (f === 'quote' ? '> ' : f === 'bullets' ? '- ' : `${i + 1}. `);
      const re = f === 'quote' ? /^> / : f === 'bullets' ? /^[-•] / : /^\d+\. /;
      const all = lines.every((l) => re.test(l));
      const next = lines.map((l, i) => (all ? l.replace(re, '') : prefix(i) + l)).join('\n');
      return { text: text.slice(0, ls) + next + text.slice(end), start: ls, end: ls + next.length };
    }
  }
}

/** The `:name` being typed at the cursor (two letters at least), for emoji suggestions. */
export function emojiAt(text: string, cursor: number): { start: number; query: string } | null {
  const m = /(^|[\s(])(:[a-z0-9_+'-]{2,})$/i.exec(text.slice(0, cursor));
  if (!m) return null;
  return { start: cursor - m[2].length, query: m[2].slice(1).toLowerCase() };
}
