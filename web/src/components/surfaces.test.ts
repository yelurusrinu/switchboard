import { describe, expect, it } from 'vitest';
import appSource from '../App.tsx?raw';
import overviewSource from './Overview.tsx?raw';

/**
 * Surfaces are the library's, not hand-drawn.
 *
 * Three panels on the dashboard drew their own `rounded-2xl border bg-bg-subtle`
 * that looked almost like the card beside them and carried no shadow at all, so
 * the dashboard read as one flat sheet with lines ruled across it while "Needs
 * you" floated above it. That is exactly the kind of drift that survives review:
 * nothing looks broken, the page just looks cheap.
 *
 * Asserted on the source rather than by rendering. What matters is which class
 * was reached for, and jsdom has no layout to measure a shadow with anyway. The
 * visual result was measured separately in a real browser: every panel now
 * reports a non-`none` box-shadow, and the search field is centred on the main
 * pane to the pixel at 768px through 1440px.
 */
describe('shared surfaces', () => {
  it('uses the library card for every dashboard panel', () => {
    // The hand-rolled panel, which is what this replaced.
    expect(overviewSource).not.toContain('rounded-2xl border border-border/60 bg-bg-subtle/30');
    // Four panels: Needs you, Working, Recent, Across all agents.
    const cards = overviewSource.match(/className="card/g) ?? [];
    expect(cards.length).toBe(4);
  });

  /**
   * Search used to be a field, the one place in the header styled as an
   * outlined input rather than an icon button. It is an icon button now
   * (see the "puts search in the sidebar row" test below), sharing
   * `HeaderIcon` with the bell and the reconnect indicator, so there is no
   * longer a distinct chrome to check for.
   */

  /**
   * The sidebar is a card above `md` and full-bleed below it.
   *
   * `md:card` rather than `card`: the rounded corners and shadow of a panel that
   * touches three window edges are wasted on a phone, where the list is the whole
   * screen.
   */
  it('makes the sidebar a card only where there is room for one', () => {
    expect(appSource).toContain('md:card');
    // The hairline that used to separate the panes, replaced by the gutter.
    expect(appSource).not.toContain("'shrink-0 flex-col border-border/70 bg-bg-subtle/10 md:border-r'");
  });

  /**
   * One card, not two.
   *
   * Both panes were cards for a while. Side by side that reads as two competing
   * surfaces, and card shadow is a scarce resource: when everything floats,
   * nothing does. The sidebar is the panel; the main pane is the page it sits
   * against, so it carries no card and no fill of its own, and neither does any
   * of its chrome — the title bar, the transcript and the composer footer all
   * used to paint a tint that boxed the region in.
   */
  it('gives the card to the sidebar alone', () => {
    // The sidebar keeps it.
    expect(appSource).toContain('md:card');
    // The main pane must not. Matched on the class strings only: the first
    // version of this read the whole opening tag and tripped over the word
    // "card" in the comment explaining why there isn't one.
    const main = appSource.slice(appSource.indexOf('<main'));
    const openingTag = main.slice(0, main.indexOf('>'));
    const classes = [...openingTag.matchAll(/'([^']*)'/g)].map((m) => m[1]).join(' ');
    expect(classes).not.toContain('card');
  });

  /**
   * Search moved from a field in a main-column header to an icon button in
   * the sidebar's own actions row.
   *
   * That header existed only to hold the field and disappeared below `md`,
   * taking the only way to search with it. The icon lives beside the
   * notifications bell instead, in the row that is on screen at every width,
   * and still opens the same command palette.
   */
  it('puts search in the sidebar row rather than a main-column header', () => {
    expect(appSource).not.toContain('Search sessions, agents, files…');
    expect(appSource).not.toMatch(/<header\b/);
    const actions = appSource.slice(appSource.indexOf('brand-row-actions'));
    const beforeBell = actions.slice(0, actions.indexOf('data-notifications-trigger'));
    expect(beforeBell).toContain('Search sessions, agents and files');
    expect(beforeBell).toContain('setPaletteOpen(true)');
  });

  /**
   * The sidebar is a full-height sibling of the main column.
   *
   * This is what lets the macOS traffic lights sit inside the panel: the shell
   * measures `[data-titlebar]`, and that element now lives in the sidebar
   * rather than in a bar spanning the window.
   */
  it('makes the sidebar a full-height sibling holding the titlebar', () => {
    // Matched as a JSX attribute, not a bare string. The first version of this
    // assertion passed against the word `data-titlebar` in the surrounding
    // prose comments, which mention it twice while explaining why it moved, so
    // removing the real attribute from the element did not fail the test.
    const aside = appSource.slice(appSource.indexOf('aria-label="Sessions"'));
    const asideBody = aside.slice(0, aside.indexOf('</aside>'));
    expect(asideBody).toMatch(/<div\s+data-titlebar\b/);
    // The aside/main pair is still a row, not a column with a bar above both
    // panes again — that invariant is what this guards. The outermost shell
    // is a column now too, but only to stack the jcode-readiness banner above
    // this row when it's shown; the row itself, and everything inside it,
    // is unchanged.
    // `relative` positions the folded left pane's floating top row.
    expect(appSource).toMatch(/className="(relative )?flex min-h-0 flex-1[^"]*md:p-\[/);
  });
});
