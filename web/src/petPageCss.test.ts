import { describe, expect, it } from 'vitest';
import indexCss from './index.css?raw';

// The floating pet is a fixed-size panel with nothing for the PAGE to scroll. Its cards and the closed chat are
// laid out taller than the small window, and the web view drew a scrollbar down the right and along the bottom
// (27 Oct). jsdom does not load the app's CSS, so this reads the stylesheet: a guard that the rule is still
// there, not a measurement of the scrollbars (that was done in a real browser at each panel size).
// Comments out first: a comment before a rule would otherwise be read as part of its selector.
const css = indexCss.replace(/\/\*[\s\S]*?\*\//g, '');

/** The declarations of every rule whose selector list mentions all of `selectors`. */
function declarations(selectors: string[]): string[] {
  const out: string[] = [];
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const sel = m[1].split(',').map((s) => s.trim());
    if (selectors.every((s) => sel.includes(s))) out.push(m[2]);
  }
  return out;
}

describe('the pet panel page', () => {
  it('does not scroll the page: html, body and #root are overflow hidden', () => {
    const rules = declarations(['html.pet-page', 'html.pet-page body', 'html.pet-page #root']);
    expect(rules.some((d) => /overflow:\s*hidden\s*!important/.test(d))).toBe(true);
  });
});
