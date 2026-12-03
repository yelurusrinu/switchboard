/**
 * A dashboard the pet wrote, made safe to show inside the app.
 *
 * The server already cleans it (backend/internal/api/views_dashboard.go). This is the second lock, in the browser: the page is
 * parsed, and only an allow-list of plain layout tags and attributes is rebuilt from it. Anything else (script, frames, forms,
 * event handlers, remote files, javascript: addresses) is not carried over, whatever the server did or did not catch.
 * What comes out is a style sheet and a body, ready for a shadow root, where its styles cannot leak into the app and the app's
 * cannot reach it.
 */
const TAGS = new Set([
  'a', 'abbr', 'article', 'aside', 'b', 'br', 'caption', 'circle', 'code', 'dd', 'div', 'dl', 'dt', 'em', 'footer', 'g', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
  'header', 'hr', 'i', 'li', 'line', 'main', 'mark', 'nav', 'ol', 'p', 'path', 'polygon', 'polyline', 'rect', 'section', 'small', 'span', 'strong', 'sub',
  'sup', 'svg', 'table', 'tbody', 'td', 'tfoot', 'th', 'thead', 'time', 'tr', 'u', 'ul', 'title', 'text', 'tspan', 'defs', 'lineargradient', 'stop',
]);
const ATTRS = new Set([
  'class', 'id', 'title', 'role', 'aria-label', 'aria-hidden', 'datetime', 'colspan', 'rowspan', 'href', 'style',
  'viewbox', 'd', 'fill', 'stroke', 'stroke-width', 'stroke-linecap', 'stroke-linejoin', 'cx', 'cy', 'r', 'x', 'y', 'x1', 'x2', 'y1', 'y2', 'width', 'height',
  'rx', 'ry', 'points', 'transform', 'offset', 'stop-color', 'opacity', 'xmlns', 'preserveaspectratio', 'text-anchor', 'font-size', 'font-weight',
]);

/** A link may only be a message of the app (dispatch:item/<id>), a same-page anchor, or nothing. Never the web, never a script. */
export function safeHref(v: string): string | null {
  const t = v.trim();
  // What a real message id is made of: letters and digits, and . _ ~ : % - = @ (Outlook ids end in = and ~2, Teams ids carry @ and :).
  // Nothing that could open a tag, close an attribute, or start another address.
  const m = /^dispatch:item\/([A-Za-z0-9._~:%@=+-]{1,200})$/.exec(t);
  if (m) return `#item:${encodeURIComponent(m[1])}`;
  return null;
}

/** A style block with the things that reach out removed: imports, remote urls, behaviors, expressions. */
export function safeCss(css: string): string {
  return css
    .replace(/@import[^;]*;?/gi, '')
    .replace(/url\(\s*(['"]?)\s*(?!data:image\/(png|jpeg|gif|svg\+xml|webp))[^)]*\)/gi, 'none')
    .replace(/expression\s*\([^)]*\)/gi, '')
    .replace(/behavior\s*:[^;}]*/gi, '')
    .replace(/-moz-binding\s*:[^;}]*/gi, '')
    .replace(/<\/?style[^>]*>/gi, '');
}

export interface SafeDashboard { css: string; html: string }

export function cleanDashboardHtml(source: string): SafeDashboard {
  if (typeof DOMParser === 'undefined') return { css: '', html: '' };
  const doc = new DOMParser().parseFromString(source, 'text/html');
  const css = [...doc.querySelectorAll('style')].map((s) => safeCss(s.textContent ?? '')).join('\n');
  const out = document.createElement('div');
  const copy = (from: Node, into: Node) => {
    from.childNodes.forEach((n) => {
      if (n.nodeType === Node.TEXT_NODE) return void into.appendChild(document.createTextNode(n.textContent ?? ''));
      if (n.nodeType !== Node.ELEMENT_NODE) return;
      const el = n as Element;
      const tag = el.tagName.toLowerCase();
      if (!TAGS.has(tag)) {
        // An unknown wrapper keeps its text and its allowed children, so a stray tag does not blank the widget around it.
        if (!['script', 'style', 'iframe', 'object', 'embed', 'form', 'input', 'button', 'textarea', 'select', 'link', 'meta', 'base', 'template', 'noscript'].includes(tag)) copy(el, into);
        return;
      }
      const isSvg = ['svg', 'circle', 'g', 'line', 'path', 'polygon', 'polyline', 'rect', 'text', 'tspan', 'defs', 'lineargradient', 'stop'].includes(tag);
      const clone = isSvg ? document.createElementNS('http://www.w3.org/2000/svg', tag === 'lineargradient' ? 'linearGradient' : tag) : document.createElement(tag);
      for (const a of Array.from(el.attributes)) {
        const name = a.name.toLowerCase();
        if (!ATTRS.has(name) || name.startsWith('on')) continue;
        if (name === 'href') {
          const h = safeHref(a.value);
          if (h) clone.setAttribute('href', h);
          continue;
        }
        if (name === 'style') {
          clone.setAttribute('style', safeCss(a.value));
          continue;
        }
        clone.setAttribute(a.name, a.value);
      }
      copy(el, clone);
      into.appendChild(clone);
    });
  };
  copy(doc.body ?? doc, out);
  return { css, html: out.innerHTML };
}
