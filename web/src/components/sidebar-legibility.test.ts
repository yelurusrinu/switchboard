import { describe, expect, it } from 'vitest';
import appSource from '../App.tsx?raw';
import groupTreeSource from './GroupTree.tsx?raw';
import sessionDetailSource from './SessionDetail.tsx?raw';
import sessionListHeaderSource from './SessionListHeader.tsx?raw';
import sessionListSource from './SessionList.tsx?raw';
import sessionPanelSource from './SessionPanel.tsx?raw';
import sidebarFiltersSource from './SidebarFilters.tsx?raw';
import stateBadgeSource from './StateBadge.tsx?raw';
import statusTabsSource from './StatusTabs.tsx?raw';
import treeIconSource from './TreeIcon.tsx?raw';

/**
 * Text below 12px is not readable enough to ship, anywhere in the app.
 *
 * The left pane had status pills, chevrons, and counts at 10px, which the user
 * reported as too small to read. This keeps them from creeping back.
 *
 * The source text is inspected rather than the computed style, because jsdom does
 * not apply Tailwind: the class name is both the only available fact and the thing
 * a future edit would change. Sources arrive through Vite's `?raw` import so the
 * test needs no filesystem access and no @types/node.
 */
const MINIMUM_PX = 12;

const FILES: Array<[string, string]> = [
  ['App.tsx', appSource],
  ['SessionList.tsx', sessionListSource],
  ['GroupTree.tsx', groupTreeSource],
  ['SidebarFilters.tsx', sidebarFiltersSource],
  ['StateBadge.tsx', stateBadgeSource],
  ['StatusTabs.tsx', statusTabsSource],
  // Added when the create actions left this file: it was never in the
  // font-size list, so the row that carries the counts had no floor enforced
  // on it at all.
  ['SessionListHeader.tsx', sessionListHeaderSource],
  // Added after a restyle put 10px and 11px text into the composer: the floor is
  // about legibility, which does not stop at the sidebar's edge.
  ['SessionDetail.tsx', sessionDetailSource],
  // The side panel is dense by nature, which is exactly the pressure that
  // produced 10px labels here on the first draft.
  ['SessionPanel.tsx', sessionPanelSource],
];

describe('legibility floor', () => {
  it.each(FILES)('%s uses no font size below the floor', (name, source) => {
    const offenders: string[] = [];
    for (const match of source.matchAll(/text-\[(\d+(?:\.\d+)?)px\]/g)) {
      if (Number(match[1]) < MINIMUM_PX) offenders.push(match[0]);
    }
    expect(offenders, `sizes below ${MINIMUM_PX}px in ${name}`).toEqual([]);
  });

  // StatusPill's size="sm" is hardcoded to 10px inside @equal-work/ui, so every use
  // has to pass a className that overrides it. Forgetting is invisible in review,
  // and this caught two real misses when it was written.
  it('every small StatusPill overrides the upstream 10px', () => {
    const offenders: string[] = [];
    for (const [name, source] of FILES) {
      for (const match of source.matchAll(/<StatusPill[^>]*>/gs)) {
        const tag = match[0];
        if (!tag.includes('size="sm"')) continue;
        if (!/className="[^"]*text-\[\d+px\]/.test(tag)) {
          offenders.push(`${name}: ${tag.replace(/\s+/g, ' ').slice(0, 80)}`);
        }
      }
    }
    expect(offenders, 'small pills without a size override').toEqual([]);
  });

  // The collapse/expand chevrons and the +/x group controls were bare glyphs in a
  // button with no padding: measured at 8x18 in a real browser, roughly a tenth of
  // the 24x24 that pointer guidance recommends. Each must declare a box.
  it('every tree glyph control declares a hit area', () => {
    const controls = [
      'Expand ${group.name}',
      'New session in ${group.name}',
      'Delete ${group.name}',
      // The GROUPS header pair, which used to be written to their own recipe
      // and came out 24px where these are 28px. They share the constants now,
      // so this checks the sharing actually reaches them.
      'aria-label="New group"',
      'aria-label="New session"',
    ];
    // The header pair are icon-and-word buttons ("+ group", "+ session"), so
    // their width follows the word; a fixed height and padding is their hit
    // area. Row controls stay square glyph buttons.
    const textButtons = new Set(['aria-label="New group"', 'aria-label="New session"']);

    /*
     * The class can arrive through a constant, so follow it.
     *
     * These buttons used to spell their classes out inline and this test read
     * them off the tag directly. They now share ACTION_BUTTON_BASE, which is
     * the fix for the header and row controls having drifted apart. A literal
     * scan would call that a regression, when it is the opposite, so an
     * identifier in `className={...}` is resolved to its definition before
     * being measured.
     */
    const resolve = (tag: string): string => {
      const ref = /className=\{([A-Z_][A-Z0-9_]*)\}/.exec(tag);
      if (!ref) return tag;
      const def = new RegExp(`const ${ref[1]} =([\\s\\S]*?);\\n`).exec(groupTreeSource);
      if (!def) return tag;
      // The constants are composed, so pull in whatever they are built from.
      const base = /\$\{([A-Z_][A-Z0-9_]*)\}/.exec(def[1]);
      if (!base) return def[1];
      const baseDef = new RegExp(`const ${base[1]} =([\\s\\S]*?);\\n`).exec(groupTreeSource);
      return def[1] + (baseDef?.[1] ?? '');
    };

    const offenders: string[] = [];
    for (const control of controls) {
      // Find the button that carries this aria-label and check its classes.
      const index = groupTreeSource.indexOf(control);
      if (index === -1) {
        offenders.push(`${control}: control not found`);
        continue;
      }
      // The className appears before aria-label in each of these buttons,
      // except the header pair where aria-label comes first, so the whole
      // button tag is taken rather than only the part before the label.
      const start = groupTreeSource.lastIndexOf('<button', index);
      const end = groupTreeSource.indexOf('>', groupTreeSource.indexOf('className', start));
      const tag = resolve(groupTreeSource.slice(start, end === -1 ? index : end));
      if (textButtons.has(control)) {
        if (!/\bh-\d+\b/.test(tag) || !/\bpx-[\d.]+\b/.test(tag)) {
          offenders.push(`${control}: no explicit height and padding`);
        }
      } else if (!/\bh-\d+\b/.test(tag) || !/\bw-\d+\b/.test(tag)) {
        offenders.push(`${control}: no explicit h-/w- box`);
      }
    }

    expect(offenders, 'glyph controls without a hit area').toEqual([]);
  });

  // Text glyphs were the real problem: they cannot be sized reliably, they sit
  // off-centre, and two different characters at one font size carry different
  // optical weight, which is what made the + and x look uneven. Vector icons are
  // required in the controls, so "just raise the font size" cannot bring them back.
  it('tree controls use icons, not text glyphs', () => {
    const bannedGlyphs = ['\u25b6', '\u25bc', '\u25b8', '\u25be', '\u2715', '\u2716', '\u00d7', '&#43;', '&#10005;'];

    const offenders: string[] = [];
    for (const glyph of bannedGlyphs) {
      if (groupTreeSource.includes(glyph)) offenders.push(`GroupTree.tsx contains ${glyph}`);
      if (sessionListSource.includes(glyph)) offenders.push(`SessionList.tsx contains ${glyph}`);
    }

    expect(offenders, 'text glyphs used where an icon belongs').toEqual([]);

    // And the controls really do render an icon component.
    //
    // New session lives in the sidebar's own header; New group came back to
    // this file, into the Groups row it acts on. Only the per-row remove is
    // asserted here as an icon, because on a group row there is no space for
    // a word.
    for (const marker of ['TreeIcon name="remove"']) {
      expect(groupTreeSource, `GroupTree.tsx should use ${marker}`).toContain(marker);
    }

    /*
     * Both create controls are icons, and each carries its own name.
     *
     * They were words for a while, in the sidebar header, on the reasoning
     * that a plain word is the most legible control there is. That is still
     * true in the abstract, and it lost to something more concrete: the header
     * row had to hold the status filter as well, and two phrases plus three
     * tabs plus the counts do not fit 320px. The words moved into tooltips and
     * accessible names, which is where the legibility rule actually has teeth.
     *
     * So what is asserted here is no longer "these are words" but "these are
     * named": an icon-only control with no accessible name is invisible to a
     * screen reader and nameless to a keyboard, which is the failure this file
     * exists to prevent. The tooltips fire on focus as well as hover, so the
     * name is reachable without a mouse.
     *
     * The two icons must also be tellable apart. They are both "add
     * something", so the distinction is carried by the folder rather than by
     * the plus: a folder-with-plus against the plain add-circle that every
     * group row already uses for "New session in this group". The session
     * button deliberately shares that glyph instead of inventing a second one,
     * so the same act looks the same wherever it is offered, which is why this
     * asserts the shared TreeIcon rather than a Solar name of its own.
     */
    for (const marker of ['aria-label="New group"', 'aria-label="New session"']) {
      expect(groupTreeSource, `GroupTree.tsx should name ${marker}`).toContain(marker);
    }
    expect(
      groupTreeSource.includes('solar:add-folder-linear'),
      'New group should be a folder, which is what distinguishes it',
    ).toBe(true);
    // Icon and word now ("+ group", "+ session"), at the owner's request:
    // the words make the pair readable without hovering.
    expect(groupTreeSource).toMatch(/aria-hidden \/>\s*group\s*</);
    expect(groupTreeSource).toMatch(/aria-hidden \/>\s*session\s*</);
    expect(
      groupTreeSource.includes('TreeIcon name="newSession"'),
      'the header New session should reuse the per-group newSession glyph',
    ).toBe(true);

    /*
     * The status tabs are icon-only too, and answer to the same rule.
     *
     * Each tab is named in StatusTabs via both `aria-label` and a tooltip, so
     * the three cuts of the list are identifiable without reading the glyphs.
     */
    expect(statusTabsSource, 'StatusTabs.tsx should name every tab').toContain('aria-label={tab.label}');

    /*
     * Colour classes have to name a shade that exists.
     *
     * The selected tab was written `text-brand` first. That compiles, passes
     * every test in this suite, and produces no colour at all, because the
     * theme has no bare `brand` text token: the scale is brand-300 through
     * brand-600. A wrong class name is indistinguishable from a right one
     * until someone looks at it, which is the exact failure a source-level
     * test can catch and a jsdom render cannot, since jsdom applies no
     * Tailwind.
     */
    const bareBrand = /\b(?:text|bg|border|ring)-brand(?![-\w])/.exec(statusTabsSource);
    expect(bareBrand?.[0], 'brand utilities need a shade, e.g. text-brand-500').toBeUndefined();

    expect(groupTreeSource, 'GroupTree.tsx should name New group').toContain('aria-label="New group"');

    for (const marker of ['TreeIcon name="rename"', 'TreeIcon name="archive"']) {
      expect(sessionListSource, `SessionList.tsx should use ${marker}`).toContain(marker);
    }
  });

  // Every icon name must exist in the offline Solar subset bundled inside
  // @equal-work/ui. Iconify renders an empty <svg> for an unknown name rather than
  // throwing, so a typo would ship as an invisible control.
  it('every icon name is a full Iconify slug', () => {
    const slugs = [...treeIconSource.matchAll(/'(solar:[a-z0-9-]+)'/g)].map((m) => m[1]);
    expect(slugs.length).toBeGreaterThan(0);
    for (const slug of slugs) {
      // A bare keyword would silently get a default suffix; require the explicit
      // slug so the name matches what the subset actually contains.
      expect(slug, `${slug} should name a bold-duotone icon`).toMatch(/^solar:[a-z0-9-]+-bold-duotone$/);
    }
  });

  // The project bucket chevron is a span inside a wide button, so it needs a box of
  // its own to stay aligned with the group chevron next to it.
  it('the project bucket chevron declares a box', () => {
    const index = groupTreeSource.indexOf('data-project-bucket={project}');
    expect(index).toBeGreaterThan(-1);
    const following = groupTreeSource.slice(index, index + 400);
    expect(following).toMatch(/h-\d+ w-\d+/);
  });
});
