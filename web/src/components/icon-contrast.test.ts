import { describe, expect, it } from 'vitest';
import stateBadgeSource from './StateBadge.tsx?raw';
import indicatorSource from './StateIndicator.tsx?raw';
/**
 * The library's tokens stylesheet, as text.
 *
 * `?raw` on the `.css` path does not work: Vite treats a CSS import as a
 * stylesheet and processes it, handing back an empty string, which would make
 * every assertion below pass vacuously. `?inline` returns the compiled text, and
 * the package's own `./tokens.css` export keeps this pointed at the file the
 * theme is actually built from rather than a path guess.
 *
 * No node:fs here: this project ships no @types/node, and reaching for it to
 * read one file would put a Node dependency in a browser test suite.
 */
import tokensSource from '@equal-work/ui/tokens.css?inline';

/**
 * State icons must stay visible.
 *
 * Replacing the worded pills with icons introduced a judgement call with no
 * natural floor: how faint may the idle icon be before it stops communicating?
 * The first attempt, 40% opacity, measured 2.89:1 against this theme's
 * background and showed up in a screenshot as a barely-perceptible smudge.
 *
 * WCAG 1.4.11 requires 3:1 for a graphic that carries meaning, and these do:
 * they are the only indication of a session's state in the list. The contrast is
 * computed here rather than eyeballed, because "looks a bit faint" is exactly
 * the kind of regression that survives review.
 *
 * The token values are duplicated from @equal-work/ui's tokens.css. That is a
 * real coupling, and it is checked below rather than assumed.
 */

/** rgb(--c-fg-subtle) and rgb(--c-bg) for the dark theme, from tokens.css. */
const FG_SUBTLE: [number, number, number] = [198, 212, 230];
const BG: [number, number, number] = [22, 34, 42];

/** WCAG 1.4.11: meaningful non-text content needs 3:1 against its background. */
const MINIMUM_RATIO = 3;

function channel(value: number): number {
  const c = value / 255;
  return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
}

function luminance([r, g, b]: [number, number, number]): number {
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
}

function contrast(fg: [number, number, number], bg: [number, number, number]): number {
  const a = luminance(fg);
  const b = luminance(bg);
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
}

/** What a translucent foreground actually resolves to over an opaque backdrop. */
function flatten(
  fg: [number, number, number],
  bg: [number, number, number],
  alpha: number,
): [number, number, number] {
  return [
    fg[0] * alpha + bg[0] * (1 - alpha),
    fg[1] * alpha + bg[1] * (1 - alpha),
    fg[2] * alpha + bg[2] * (1 - alpha),
  ];
}

describe('state icon contrast', () => {
  // The two constants above are copied from the library's stylesheet, and a copy
  // that silently drifts would make every ratio here fiction. The dark theme is
  // the second block, since tokens.css defines light first and overrides it.
  it('measures against the theme values the app actually uses', () => {
    const read = (name: string): [number, number, number] => {
      const all = [...tokensSource.matchAll(new RegExp(`--c-${name}:\\s*([\\d\\s]+);`, 'g'))];
      expect(all.length, `${name} should be defined in tokens.css`).toBeGreaterThan(0);
      const last = all[all.length - 1][1].trim().split(/\s+/).map(Number);
      return [last[0], last[1], last[2]];
    };
    expect(read('fg-subtle')).toEqual(FG_SUBTLE);
    expect(read('bg')).toEqual(BG);
  });

  it('computes known contrast ratios correctly', () => {
    // Sanity-check the maths before trusting its verdict on anything else.
    expect(contrast([255, 255, 255], [0, 0, 0])).toBeCloseTo(21, 1);
    expect(contrast([0, 0, 0], [0, 0, 0])).toBeCloseTo(1, 5);
  });

  it('keeps the idle icon above the non-text contrast floor', () => {
    // Whatever opacity the source declares is the one that gets measured, so
    // lowering it in a later edit fails here rather than shipping.
    const match = indicatorSource.match(/idle:\s*'text-fg-subtle(?:\/(\d+))?'/);
    expect(match, 'idle should map to an fg-subtle tone').toBeTruthy();

    const opacity = match?.[1] ? Number(match[1]) / 100 : 1;
    const ratio = contrast(flatten(FG_SUBTLE, BG, opacity), BG);

    expect(
      ratio,
      `idle icon at ${opacity * 100}% opacity is ${ratio.toFixed(2)}:1, below ${MINIMUM_RATIO}:1`,
    ).toBeGreaterThanOrEqual(MINIMUM_RATIO);
  });

  it('keeps idle visibly quieter than the states that want attention', () => {
    // The point of dimming it is that a running or failing agent stands out. If
    // idle crept back to full strength the icons would be a uniform wall again,
    // which is the problem the whole change exists to solve.
    const match = indicatorSource.match(/idle:\s*'text-fg-subtle(?:\/(\d+))?'/);
    const opacity = match?.[1] ? Number(match[1]) / 100 : 1;
    expect(opacity, 'idle should stay dimmer than the exceptional states').toBeLessThan(0.8);
  });

  it('gives every state a drawing and a colour, so none can render blank', () => {
    const states = [
      'RUNNING',
      'WAITING',
      'ERROR',
      'COMPLETED',
      'IDLE',
      'STOPPING',
      'DISCONNECTED',
      'RECONNECTING',
      'UNKNOWN',
    ];
    // Every state must map to a drawing, or the indicator renders an empty svg:
    // invisible, and silent about it.
    for (const state of states) {
      expect(indicatorSource, `${state} needs a drawing`).toMatch(
        new RegExp(`${state}:\\s*'[a-z]+'`),
      );
    }

    const kinds = ['idle', 'running', 'attention', 'error', 'completed', 'stopping', 'disconnected', 'unknown'];
    for (const kind of kinds) {
      expect(indicatorSource, `${kind} needs a colour`).toMatch(
        new RegExp(`${kind}:\\s*'text-[a-z0-9-]+(/\\d+)?'`),
      );
      // ...and a branch that draws it.
      expect(indicatorSource, `${kind} needs a case in Drawing`).toMatch(
        new RegExp(`case '${kind}'|${kind}:\\n?\\s*default`),
      );
    }
  });

  // Shape has to distinguish the states, not colour: a greyscale screenshot and a
  // colour-blind user both see only the geometry. Reusing one glyph for two
  // states is what this replaced, so it must not come back.
  it('draws idle, running and needs-you as genuinely different shapes', () => {
    const body = (kind: string) => {
      const start = indicatorSource.indexOf(`case '${kind}':`);
      expect(start, `${kind} should have its own branch`).toBeGreaterThan(-1);
      return indicatorSource.slice(start, start + 900);
    };

    /*
     * Running is the only one that spins, and it spins via CSS.
     *
     * This used to assert SMIL `type="rotate"` inside the running branch. The
     * spinner moved to a CSS class on the <svg> because SMIL rewrote the
     * path's transform attribute every frame, repainting the whole layer 60
     * times a second while any session ran; that was a measurable share of the
     * blocking time on every keystroke. The rule being protected is "running
     * is distinguished by motion", not the mechanism, so the assertion follows
     * the mechanism rather than pinning the one that was replaced.
     */
    expect(indicatorSource).toContain("kind === 'running' && !still ? 'state-spin'");
    expect(body('running')).toContain('<path');
    /*
     * Needs-you is the only one that expands outward.
     *
     * Also formerly SMIL, and moved to CSS for the same reason. The halo is
     * now a second <svg> layered over the dot so it can be scaled and faded on
     * the compositor, which is why the assertion looks at the wrapper rather
     * than at the `attention` branch: the branch draws the dot, and the motion
     * that distinguishes this state lives outside it.
     */
    expect(indicatorSource).toContain('state-halo');
    expect(body('attention')).toContain('r="3"');
    // Idle draws no animation at all: it is the resting state.
    const idleStart = indicatorSource.indexOf("case 'idle':");
    expect(indicatorSource.slice(idleStart)).not.toContain('animateTransform');
  });

  // A spinner on every row is exactly the continuous motion that reduced-motion
  // exists to suppress.
  it('stops animating when the user asks for less motion', () => {
    expect(indicatorSource).toContain('prefers-reduced-motion: reduce');
    /*
     * The flag has to gate both animated drawings.
     *
     * Checked as three separate uses of `still` rather than by counting a
     * `{!still && (` idiom that no longer appears: the spin is now suppressed
     * on the wrapper's class list and the halo where it is drawn, so the
     * literal spelling differs between them while the rule is the same.
     */
    expect(indicatorSource).toContain("kind === 'running' && !still");
    expect(indicatorSource).toContain("kind === 'attention' && !still");
    // ...and the attention halo, which is a separate element from the badge.
    expect(indicatorSource).toContain("if (kind !== 'attention' || still) return svg;");
  });

  it('never lets a shape be the only carrier of meaning', () => {
    // Shape and colour both fail for someone using a screen reader, so each
    // indicator carries its word twice: a title for hover, sr-only for AT.
    const indicators = stateBadgeSource.split('export function').filter((chunk) =>
      /^\s*(StateIcon|AttentionIcon)\b/.test(chunk),
    );
    expect(indicators).toHaveLength(2);
    for (const indicator of indicators) {
      expect(indicator).toContain('title=');
      expect(indicator).toContain('sr-only');
    }
    // And the svg itself is hidden, so the state is not announced twice.
    expect(indicatorSource).toContain('aria-hidden');
  });
});
