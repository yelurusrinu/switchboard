import { describe, expect, it } from 'vitest';
import signInSource from './SignIn.tsx?raw';
import appCss from '../index.css?raw';

/**
 * The sign-in screen shares the Equal Work platform's backdrop.
 *
 * This is a cross-repo agreement with nothing to enforce it: the platform's
 * `Login.tsx` renders `/login-bg.png` and this screen renders a re-encoded copy
 * of the same photograph. Nothing in either build fails if one of them changes,
 * so the intent is pinned here in the repo that would silently drift.
 *
 * Asserted on the source rather than by rendering, because what matters is the
 * decision, and jsdom has no layout to measure a background image with anyway.
 * The visual result was checked separately in a real browser: the composited
 * pixels behind the card give 9.14:1 for body text in light and 9.86:1 in dark,
 * against a 4.5:1 requirement.
 */
describe('sign-in backdrop', () => {
  it('uses the platform photograph, not the library gradient', () => {
    expect(signInSource).toContain("from '../assets/login-bg.webp'");
    // `.page-hero` is the library's teal gradient. It was here first and looked
    // fine alone, but matched nothing else the user signs in to.
    expect(signInSource).not.toContain('page-hero');
  });

  /**
   * Both signed-out states, not just the form.
   *
   * The "backend not reachable" screen is the first thing anyone sees when the
   * server is down, and it is the one most easily forgotten: it renders long
   * before the form does and shares none of its markup.
   */
  it('covers the unreachable-backend screen too', () => {
    // Counted as class usages, not bare mentions: the word also appears in the
    // prose above the form, and matching that would let a real usage be deleted
    // while the count stayed green.
    const uses = signInSource.match(/className="signin-backdrop/g) ?? [];
    expect(uses.length).toBe(2);
  });

  /**
   * The card is translucent over a photograph, so the overlay is what makes the
   * text legible rather than a nicety. Removing it would leave white-on-sky.
   */
  it('lays a wash of the page colour over the photograph', () => {
    expect(appCss).toContain('.signin-backdrop::before');
    expect(appCss).toMatch(/linear-gradient\(\s*to bottom right,\s*rgb\(var\(--c-bg\)/);
  });

  /**
   * The overlay is absolutely positioned, so its container must establish a
   * containing block. Without `relative` it would size to the viewport, which
   * is the same class of bug that put a scrollbar on the whole app.
   */
  it('positions the backdrop so the overlay is contained', () => {
    for (const match of signInSource.matchAll(/className="signin-backdrop([^"]*)"/g)) {
      expect(match[1]).toContain('relative');
    }
  });
});
