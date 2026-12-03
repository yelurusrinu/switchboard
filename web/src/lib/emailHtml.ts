/**
 * The reply editor's HTML, made fit for someone else's mail client.
 *
 * The editor styles a table, a quote or code with the app's own CSS classes (border, padding, a tint). A mail client has
 * none of those classes, so a table pasted into a reply arrived as bare text in rows: no borders, no spacing, nothing
 * to tell the cells apart. Mail has to carry its look inline, so each element gets the style it needs and the classes
 * the app uses (which mean nothing outside it) are dropped.
 *
 * Only what the editor can make is styled; text a person typed keeps exactly the tags it had.
 */
const BORDER = '1px solid #cccccc';

const STYLE: Record<string, string> = {
  table: 'border-collapse:collapse;margin:8px 0',
  th: `border:${BORDER};padding:4px 8px;text-align:left;vertical-align:top;background-color:#f3f4f6;font-weight:bold`,
  td: `border:${BORDER};padding:4px 8px;text-align:left;vertical-align:top`,
  blockquote: `margin:0 0 0 0.8ex;border-left:${BORDER};padding-left:1ex;color:#555555`,
  pre: 'background-color:#f3f4f6;padding:8px 12px;border-radius:4px;font-family:Menlo,Consolas,monospace;font-size:12px;white-space:pre-wrap',
  code: 'background-color:#f3f4f6;padding:1px 4px;border-radius:3px;font-family:Menlo,Consolas,monospace;font-size:12px',
  hr: 'border:0;border-top:1px solid #cccccc;margin:12px 0',
  img: 'max-width:100%;height:auto',
};

export function emailHtml(html: string): string {
  if (!html) return html;
  const doc = new DOMParser().parseFromString(`<div>${html}</div>`, 'text/html');
  const root = doc.body.firstElementChild as HTMLElement;
  root.querySelectorAll('*').forEach((el) => {
    const tag = el.tagName.toLowerCase();
    el.removeAttribute('class');
    for (const a of Array.from(el.attributes)) if (a.name.startsWith('data-') || a.name === 'colspan' && a.value === '1' || a.name === 'rowspan' && a.value === '1') el.removeAttribute(a.name);
    // A code block's <code> sits inside its <pre>: the block carries the look, not each inner span.
    const inPre = tag === 'code' && el.parentElement?.tagName.toLowerCase() === 'pre';
    const add = inPre ? '' : STYLE[tag];
    if (add) {
      const had = (el.getAttribute('style') ?? '').trim().replace(/;?$/, ';');
      el.setAttribute('style', (had === ';' ? '' : had) + add);
    }
    // The editor's table-sizing leftovers mean nothing in a mail client.
    if (tag === 'table') el.setAttribute('style', (el.getAttribute('style') ?? '').replace(/min-width:\s*[^;]+;?/g, '').replace(/;;/g, ';'));
    if (tag === 'col' || tag === 'colgroup') el.remove();
    if (tag === 'a') {
      el.removeAttribute('target');
      el.removeAttribute('rel');
    }
  });
  // A cell's <p> adds a blank line under the text in most clients: a cell holds its text directly.
  root.querySelectorAll('td > p:only-child, th > p:only-child').forEach((p) => p.replaceWith(...Array.from(p.childNodes)));
  return root.innerHTML;
}
