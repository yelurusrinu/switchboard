/**
 * Put formatted text on the clipboard: the HTML (so a table, bold and links paste into Gmail, Word or a reply box as
 * they look) and the plain text (so a terminal or a plain field gets words, not markup). Nothing else in the app copied
 * formatting, so a message's design was lost the moment it was copied.
 *
 * Tried in order, because each environment allows a different one:
 *   1. the modern clipboard (ClipboardItem), which carries both flavours;
 *   2. a copy command on a hidden element that holds the HTML, which carries both in older WebKit;
 *   3. plain text only, which is always better than nothing.
 */
export async function copyRich(html: string, text: string): Promise<'rich' | 'plain' | false> {
  try {
    if (typeof ClipboardItem !== 'undefined' && navigator.clipboard?.write) {
      await navigator.clipboard.write([
        new ClipboardItem({
          'text/html': new Blob([html], { type: 'text/html' }),
          'text/plain': new Blob([text], { type: 'text/plain' }),
        }),
      ]);
      return 'rich';
    }
  } catch {
    /* fall through */
  }
  try {
    const holder = document.createElement('div');
    holder.setAttribute('contenteditable', 'true');
    holder.style.cssText = 'position:fixed;left:-9999px;top:0;opacity:0;white-space:normal';
    holder.innerHTML = html;
    document.body.appendChild(holder);
    const range = document.createRange();
    range.selectNodeContents(holder);
    const sel = window.getSelection();
    const kept = sel && sel.rangeCount ? sel.getRangeAt(0) : null;
    sel?.removeAllRanges();
    sel?.addRange(range);
    const ok = document.execCommand('copy');
    sel?.removeAllRanges();
    if (kept) sel?.addRange(kept);
    holder.remove();
    if (ok) return 'rich';
  } catch {
    /* fall through */
  }
  try {
    await navigator.clipboard.writeText(text);
    return 'plain';
  } catch {
    return false;
  }
}
