import type { SessionState } from '../lib/api';

/**
 * State indicators, drawn rather than taken from the icon set.
 *
 * The Solar duotone icons were wrong for this job on two counts. They reuse one
 * bell for both "waiting" and "needs you", so the two states that most need
 * telling apart looked identical; and duotone draws a faint backing shape behind
 * each glyph, which at 14px in a dense list reads as a smudge rather than a
 * symbol.
 *
 * These are built from primitives instead, so each state gets a shape that means
 * something on its own:
 *
 *   idle          a hollow ring          nothing is happening, but it is there
 *   running       a rotating arc         work in progress, the universal signal
 *   needs you     a filled dot + halo    something is asking, and it pulses
 *   error         a filled dot + bar     a stop, weightier than the rest
 *   completed     a tick
 *
 * Shape carries the meaning and colour only reinforces it, so the set survives
 * both colour blindness and a greyscale screenshot. Every use pairs this with a
 * text label for screen readers; see StateBadge.
 */

/** Geometry shared by every indicator, so they align on one optical baseline. */
const VIEWBOX = 16;

/**
 * Whether the user has asked for less motion.
 *
 * Two indicators animate, and a spinner in every row of a long list is exactly
 * the kind of continuous movement that triggers discomfort for people with
 * vestibular disorders. Their shapes already differ from every other state, so
 * stopping the animation costs nothing: the arc and the halo still read as
 * "running" and "needs you" standing still.
 *
 * Read at render rather than through a media-query listener, because the value
 * effectively never changes mid-session and a listener per row would not.
 */
function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) return false;
  try {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  } catch {
    return false;
  }
}

export type IndicatorKind =
  | 'idle'
  | 'running'
  | 'attention'
  | 'error'
  | 'completed'
  | 'stopping'
  | 'disconnected'
  | 'unknown';

/** Which drawing each session state uses. */
export const KIND_FOR_STATE: Record<SessionState, IndicatorKind> = {
  IDLE: 'idle',
  RUNNING: 'running',
  WAITING: 'attention',
  ERROR: 'error',
  COMPLETED: 'completed',
  STOPPING: 'stopping',
  DISCONNECTED: 'disconnected',
  RECONNECTING: 'running',
  UNKNOWN: 'unknown',
};

/**
 * Colour per indicator.
 *
 * Idle is muted but not faint: an earlier attempt at 40% opacity measured 2.89:1
 * against the background, under the 3:1 that WCAG 1.4.11 asks of a meaningful
 * graphic. See icon-contrast.test.ts, which computes this rather than trusting it.
 */
const colors: Record<IndicatorKind, string> = {
  idle: 'text-fg-subtle/60',
  running: 'text-brand-400',
  attention: 'text-warning',
  error: 'text-danger',
  completed: 'text-success',
  stopping: 'text-warning',
  disconnected: 'text-danger',
  unknown: 'text-fg-subtle',
};

function Drawing({ kind, still }: { kind: IndicatorKind; still: boolean }) {
  switch (kind) {
    case 'running':
      // A three-quarter arc that spins. Motion is what separates "working" from
      // every static state at a glance, without needing colour at all.
      //
      // Spun with a CSS transform on the <svg>, not SMIL <animateTransform>.
      // SMIL changes the path's transform attribute every frame, which the
      // browser treats as a style and layout change: the page's whole layer
      // was repainted 60+ times a second while any session ran, even idle,
      // and every keystroke competed with that for the main thread. A CSS
      // rotation on its own layer runs on the compositor and repaints nothing.
      return (
        <g>
          <circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" strokeWidth="2" opacity="0.25" />
          <path
            d="M8 2.5 A5.5 5.5 0 0 1 13.5 8"
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
          />
        </g>
      );

    case 'attention':
      // A solid dot inside an expanding halo: the only indicator that moves
      // outward, which is what makes it findable while scrolling past dozens.
      // The halo is a separate <svg> scaled and faded by CSS, for the same
      // reason as the spinner: animating `r` and `opacity` attributes with
      // SMIL repainted the page every frame.
      return (
        <g>
          <circle cx="8" cy="8" r="3" fill="currentColor" />
          {still && (
            <circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" strokeWidth="1.5" opacity={0.5} />
          )}
        </g>
      );

    case 'error':
      // Filled, with an exclamation cut out of it. Weightier than the others on
      // purpose: this is the one state that should catch the eye unprompted.
      return (
        <g>
          <circle cx="8" cy="8" r="6.5" fill="currentColor" />
          <rect x="7.15" y="4" width="1.7" height="4.6" rx="0.85" className="fill-bg" />
          <circle cx="8" cy="11.3" r="1" className="fill-bg" />
        </g>
      );

    case 'completed':
      return (
        <g>
          <circle cx="8" cy="8" r="6.5" fill="currentColor" />
          <path
            d="M5 8.2 L7.1 10.3 L11 6.2"
            fill="none"
            className="stroke-bg"
            strokeWidth="1.8"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </g>
      );

    case 'stopping':
      // Two bars: a pause, distinct from both the resting ring and the spinner.
      return (
        <g>
          <circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" strokeWidth="1.6" />
          <rect x="5.6" y="5.2" width="1.7" height="5.6" rx="0.85" fill="currentColor" />
          <rect x="8.7" y="5.2" width="1.7" height="5.6" rx="0.85" fill="currentColor" />
        </g>
      );

    case 'disconnected':
      // A broken ring: the shape says "the link is not there" without a word.
      return (
        <g>
          <path
            d="M11.9 4.1 A5.5 5.5 0 0 1 11.9 11.9 M4.1 11.9 A5.5 5.5 0 0 1 4.1 4.1"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinecap="round"
          />
        </g>
      );

    case 'unknown':
      return (
        <g>
          <circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" strokeWidth="1.6" strokeDasharray="2 2" />
        </g>
      );

    case 'idle':
    default:
      // A plain hollow ring. Deliberately the quietest shape in the set, because
      // nearly every row is idle and the eye is looking for the exceptions.
      return <circle cx="8" cy="8" r="4.5" fill="none" stroke="currentColor" strokeWidth="2" />;
  }
}

/**
 * One state indicator.
 *
 * `aria-hidden` because the caller always renders the state's word alongside it;
 * announcing both would read the state twice.
 */
export function StateIndicator({
  kind,
  size = 14,
  className,
  inheritColor = false,
}: {
  kind: IndicatorKind;
  size?: number;
  className?: string;
  /**
   * Take the surrounding text colour instead of the state's own.
   *
   * Set inside a tinted chip, which already carries the state's colour: the
   * default tones are chosen against a dark row background and look washed out
   * on a tinted pill. Passing a colour class alongside the default one would
   * leave two competing text colours on the same element, and which wins would
   * depend on stylesheet order.
   */
  inheritColor?: boolean;
}) {
  const still = prefersReducedMotion();
  const colorClass = inheritColor ? '' : colors[kind];
  const svg = (
    <svg
      width={size}
      height={size}
      viewBox={`0 0 ${VIEWBOX} ${VIEWBOX}`}
      aria-hidden
      focusable="false"
      className={[
        colorClass,
        'shrink-0',
        kind === 'running' && !still ? 'state-spin' : '',
        kind === 'attention' && !still ? '' : className,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <Drawing kind={kind} still={still} />
    </svg>
  );
  if (kind !== 'attention' || still) return svg;
  // The halo sits over the dot as its own element, so CSS can scale and fade
  // it on the compositor.
  return (
    <span
      aria-hidden
      className={['relative inline-grid shrink-0 place-items-center', colorClass, className]
        .filter(Boolean)
        .join(' ')}
      style={{ width: size, height: size }}
    >
      {svg}
      <svg
        width={size}
        height={size}
        viewBox={`0 0 ${VIEWBOX} ${VIEWBOX}`}
        aria-hidden
        focusable="false"
        className="state-halo absolute inset-0"
      >
        <circle cx="8" cy="8" r="3.5" fill="none" stroke="currentColor" strokeWidth="1.5" />
      </svg>
    </span>
  );
}
