import { describe, expect, it } from 'vitest';
import assistant from './Assistant.tsx?raw';
import css from '../index.css?inline';

// The pet never scrolls sideways. jsdom has no layout, so this guards the rules that make it true
// (measured in a real browser: a five-column table and a long code line fit 400 px with no overflow).
// `?inline` gives the compiled stylesheet; `?raw` on a .css file would be empty and pass vacuously.
const flat = css.replace(/\s+/g, ' ');
const rule = (selector: string) => {
  const i = flat.indexOf(selector);
  expect(i, `rule ${selector} is in the stylesheet`).toBeGreaterThan(-1);
  return flat.slice(i, flat.indexOf('}', i) + 1);
};

describe('no horizontal scroll in the pet', () => {
  it('the stylesheet was actually read', () => {
    expect(css.length).toBeGreaterThan(10_000);
  });
  it('compact markdown tables are fixed to the panel and their cells wrap anywhere', () => {
    const table = rule('.md-compact.md-prose table {');
    expect(table).toMatch(/width:\s*100%/);
    expect(table).toMatch(/table-layout:\s*fixed/);
    expect(rule('.md-compact.md-prose td {')).toMatch(/overflow-wrap:\s*anywhere/);
  });
  it('compact code wraps instead of scrolling', () => {
    const pre = rule('.md-compact.md-prose pre {');
    expect(pre).toMatch(/white-space:\s*pre-wrap/);
    expect(pre).not.toMatch(/overflow-x:\s*auto/);
  });
  it('the message list hides sideways overflow', () => {
    expect(assistant).toMatch(/overflow-y-auto overflow-x-hidden[^"]*"[^>]*data-testid="assistant-scroll"/);
  });
});
