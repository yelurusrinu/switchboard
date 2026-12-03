/**
 * The wand works on the text you selected, or on the whole message when
 * nothing is selected. These read the selection from the rich editor and put a
 * rewrite back where it came from.
 *
 * The editor (TipTap) keeps its own selection even after focus moves to a
 * button, so clicking the wand does not lose it. TipTap puts itself on its DOM
 * node (`.editor`), which is how the page reaches it without the UI library
 * having to export it.
 */

interface PMDoc {
  textBetween(from: number, to: number, block?: string, leaf?: string): string;
  content: { size: number };
  descendants(f: (node: { isText: boolean; text?: string | null }, pos: number) => boolean | void): void;
}
interface TipTapEditor {
  state: { selection: { from: number; to: number; empty: boolean }; doc: PMDoc };
  /** The editor's own HTML for the message (what it holds after rewriting a pasted or set value). */
  getHTML(): string;
  chain(): { focus(): { insertContentAt(range: { from: number; to: number }, content: string | object): { run(): boolean } } };
  on(event: string, fn: () => void): void;
  off(event: string, fn: () => void): void;
}

/** The editor inside a container, if it has mounted. */
export function editorIn(container: HTMLElement | null): TipTapEditor | null {
  const dom = container?.querySelector('.ProseMirror') as (HTMLElement & { editor?: TipTapEditor }) | null | undefined;
  return dom?.editor ?? null;
}

export interface MailSelection {
  from: number;
  to: number;
  text: string;
}

/** What is selected in the editor right now (null when it is only a cursor). */
export function selectionOf(container: HTMLElement | null): MailSelection | null {
  const ed = editorIn(container);
  if (!ed) return null;
  const { from, to, empty } = ed.state.selection;
  if (empty || to <= from) return null;
  const text = ed.state.doc.textBetween(from, to, '\n', '\n');
  return text.trim() ? { from, to, text } : null;
}

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

/** A rewrite as inline HTML: line breaks kept, nothing else interpreted. */
export function inlineHtml(text: string): string {
  return esc(text.trim()).replace(/\r?\n/g, '<br>');
}

/**
 * Put `replacement` where `picked` was. The message may have been edited while
 * the rewrite was being written: if the selected words are still at the same
 * place they are replaced there, otherwise the first place they now appear is
 * used, and if they are gone nothing is changed (false) rather than guessing.
 */
export function replacePicked(container: HTMLElement | null, picked: MailSelection, replacement: string): boolean {
  const ed = editorIn(container);
  if (!ed || !replacement.trim()) return false;
  const size = ed.state.doc.content.size;
  let at: { from: number; to: number } | null = null;
  if (picked.to <= size && ed.state.doc.textBetween(picked.from, picked.to, '\n', '\n') === picked.text) {
    at = { from: picked.from, to: picked.to };
  } else if (!picked.text.includes('\n')) {
    // Moved: look for the words inside one piece of text.
    // (Returning true keeps descending: the text sits inside a paragraph.)
    ed.state.doc.descendants((node, pos) => {
      if (at) return false;
      if (!node.isText || !node.text) return true;
      const i = node.text.indexOf(picked.text);
      if (i >= 0) at = { from: pos + i, to: pos + i + picked.text.length };
      return true;
    });
  }
  if (!at) return false;
  // Inserted as text nodes (with a hard break between lines), never as HTML: what the
  // writer returned cannot turn into markup in the message.
  const lines = replacement.trim().split(/\r?\n/);
  const nodes: { type: string; text?: string }[] = [];
  lines.forEach((l, i) => {
    if (i > 0) nodes.push({ type: 'hardBreak' });
    if (l) nodes.push({ type: 'text', text: l });
  });
  return ed.chain().focus().insertContentAt(at, nodes).run();
}

/**
 * The same replacement on an HTML string (when the box is no longer on screen
 * and the rewrite arrives for the kept draft). Only a plain, single-line
 * selection can be found in HTML reliably; anything else leaves it unchanged.
 */
export function replaceInHtml(html: string, selected: string, replacement: string): string {
  const s = selected.trim();
  if (!s || s.includes('\n') || !replacement.trim()) return html;
  const from = esc(s);
  const i = html.indexOf(from);
  return i < 0 ? html : html.slice(0, i) + inlineHtml(replacement) + html.slice(i + from.length);
}
