import { useEffect, useRef, useState } from 'react';

/**
 * The assistant's owl, animated the way derDere/site-pet animates its pets:
 * a small state machine stepping 8 frames per animation every 150 ms, that
 * idles (three variants), eats a berry, reads, meditates, plays with a ball,
 * stretches, naps, and reacts when you pat it. It does all of it in place. The behaviour and cadence follow site-pet; the code
 * and the artwork are this app's own (site-pet is GPL-3.0, and copying its
 * script or sprite sheet into a closed-source app would change this app's
 * licence), and the character is the owl rather than the soot sprite.
 *
 * Kept out of the way of work, by rule:
 * - It never leaves its corner, so it is always where you expect to click.
 * - It stops (holds its frame) while you type, while the window is in the
 *   background, and when the OS asks for reduced motion.
 * - One small element repaints ~7 times a second at most; nothing else.
 */

export type PetAnim =
  | 'idle1'
  | 'idle2'
  | 'idle3'
  | 'left'
  | 'right'
  | 'pet'
  | 'sleep'
  | 'think'
  | 'eat'
  | 'meditate'
  | 'play'
  | 'read'
  | 'stretch'
  // News (lib/petNews.ts): a hop with a "!" when something arrives, then it
  // holds the message out while its card is open.
  | 'alert'
  | 'deliver';

/**
 * What the pet does on its own, and for how many 8-frame cycles. It stays in
 * its corner: a launcher that moves is a button you have to chase.
 */
const ACTIVITIES: { anim: PetAnim; cycles: [number, number]; weight: number }[] = [
  { anim: 'idle1', cycles: [2, 4], weight: 5 },
  { anim: 'idle2', cycles: [1, 2], weight: 3 },
  { anim: 'idle3', cycles: [1, 2], weight: 3 },
  { anim: 'eat', cycles: [3, 5], weight: 2 },
  { anim: 'meditate', cycles: [5, 8], weight: 2 },
  { anim: 'play', cycles: [3, 6], weight: 2 },
  { anim: 'read', cycles: [5, 8], weight: 2 },
  { anim: 'stretch', cycles: [1, 2], weight: 1 },
  { anim: 'sleep', cycles: [8, 14], weight: 2 },
];

const FRAMES = 8;
const TICK_MS = 150;

function rand(n: number) {
  return Math.floor(Math.random() * n);
}

export function motionAllowed() {
  if (typeof window === 'undefined') return false;
  if (document.hidden) return false;
  if (document.documentElement.classList.contains('app-inactive')) return false;
  try {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return false;
  } catch {
    /* no matchMedia: allow */
  }
  return true;
}

function pickActivity(prev: PetAnim): { anim: PetAnim; cycles: number } {
  const options = ACTIVITIES.filter((a) => a.anim !== prev);
  let roll = Math.random() * options.reduce((n, a) => n + a.weight, 0);
  for (const a of options) {
    roll -= a.weight;
    if (roll <= 0) return { anim: a.anim, cycles: a.cycles[0] + rand(a.cycles[1] - a.cycles[0] + 1) };
  }
  return { anim: 'idle1', cycles: 2 };
}

/**
 * The pet's state machine, site-pet style: 8 frames per animation on a
 * 150 ms beat, choosing its next activity when one ends. It never moves from
 * its spot. `thinking` overrides everything (the assistant is working);
 * `home` (the panel is open) keeps it to calm idles, attentive to you.
 */
export function usePetBehaviour({ thinking, home, news }: { thinking: boolean; home: boolean; news?: 'alert' | 'deliver' | null }) {
  const [state, setState] = useState<{ anim: PetAnim; frame: number }>({ anim: 'idle1', frame: 0 });
  const cyclesLeft = useRef(2);
  const lastKey = useRef(0);
  const petPending = useRef(false);

  useEffect(() => {
    const onKey = () => (lastKey.current = performance.now());
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, []);

  useEffect(() => {
    const timer = window.setInterval(() => {
      // Hold still while typing: no repaints near the text you are entering.
      if (!motionAllowed() || performance.now() - lastKey.current < 1500) return;
      setState((s) => {
        if (thinking) return { anim: 'think', frame: (s.frame + 1) % FRAMES };
        // News outranks its own activities (and a nap): it hops, then holds
        // the message out until the card is answered or goes away.
        if (news) return { anim: news, frame: s.anim === news ? (s.frame + 1) % FRAMES : 0 };
        const frame = s.frame + 1;
        if (frame < FRAMES) return { anim: s.anim, frame };
        if (petPending.current) {
          petPending.current = false;
          cyclesLeft.current = 1;
          return { anim: 'pet', frame: 0 };
        }
        cyclesLeft.current -= 1;
        if (home && !['idle1', 'idle2', 'idle3'].includes(s.anim)) {
          cyclesLeft.current = 2;
          return { anim: 'idle1', frame: 0 };
        }
        if (cyclesLeft.current > 0) return { anim: s.anim, frame: 0 };
        const next = home ? { anim: (['idle1', 'idle2', 'idle3'] as PetAnim[])[rand(3)], cycles: 2 } : pickActivity(s.anim);
        cyclesLeft.current = next.cycles;
        return { anim: next.anim, frame: 0 };
      });
    }, TICK_MS);
    return () => window.clearInterval(timer);
  }, [thinking, home, news]);

  return {
    ...state,
    /** A pat: plays the happy animation next (site-pet's PET), waking it if asleep. */
    pat: () => {
      petPending.current = true;
      cyclesLeft.current = 1;
      setState({ anim: 'pet', frame: 0 });
    },
  };
}

export type PetKind = 'owl' | 'cat' | 'fox' | 'panda' | 'penguin' | 'bunny' | 'shiba';

interface Species {
  name: string;
  blurb: string;
  top: string;
  bottom: string;
  limb: string;
  belly: string;
  ear: string;
  earInner?: string;
  /** White eye disc radius (0: bead eyes), and the pupil's. */
  disc: number;
  pupil: number;
  ink: string;
  /** Closed-eye line colour (white on a panda's patches). */
  lid: string;
  bird: boolean;
  nose: string;
}

/** The pets you can choose, each drawn in the same 64-unit frame and sharing every animation. */
export const SPECIES: Record<PetKind, Species> = {
  owl: { name: 'Owl', blurb: 'Wise, watches the details', top: '#5eead4', bottom: '#0f9f8f', limb: '#0d8b7d', belly: '#ecfdf9', ear: '#0f9f8f', disc: 7.5, pupil: 3.4, ink: '#12324a', lid: '#12324a', bird: true, nose: '#f5b544' },
  cat: { name: 'Cat', blurb: 'Calm, quietly on top of it', top: '#cbd5e1', bottom: '#8492a8', limb: '#76849b', belly: '#f8fafc', ear: '#8492a8', earInner: '#fbcfe8', disc: 0, pupil: 2.9, ink: '#1e293b', lid: '#1e293b', bird: false, nose: '#f472b6' },
  fox: { name: 'Fox', blurb: 'Quick, finds the shortcut', top: '#fdba74', bottom: '#ea580c', limb: '#c2410c', belly: '#fff7ed', ear: '#ea580c', earInner: '#fff7ed', disc: 0, pupil: 2.9, ink: '#1c1917', lid: '#1c1917', bird: false, nose: '#1c1917' },
  panda: { name: 'Panda', blurb: 'Unhurried, never drops a thing', top: '#ffffff', bottom: '#e2e8f0', limb: '#1f2937', belly: '#ffffff', ear: '#1f2937', disc: 3.3, pupil: 2.2, ink: '#111827', lid: '#ffffff', bird: false, nose: '#1f2937' },
  penguin: { name: 'Penguin', blurb: 'Steady, dressed for meetings', top: '#475569', bottom: '#1e293b', limb: '#1e293b', belly: '#f8fafc', ear: '#1e293b', disc: 0, pupil: 2.7, ink: '#0f172a', lid: '#0f172a', bird: true, nose: '#f59e0b' },
  bunny: { name: 'Bunny', blurb: 'Gentle, keeps things moving', top: '#f5f3ff', bottom: '#d4c8fb', limb: '#b9a8f5', belly: '#ffffff', ear: '#d4c8fb', earInner: '#fbcfe8', disc: 0, pupil: 2.9, ink: '#312e81', lid: '#312e81', bird: false, nose: '#f472b6' },
  shiba: { name: 'Shiba', blurb: 'Loyal, always glad you are back', top: '#fcc98a', bottom: '#d97706', limb: '#b45309', belly: '#fffbeb', ear: '#d97706', earInner: '#fffbeb', disc: 0, pupil: 2.9, ink: '#1c1917', lid: '#1c1917', bird: false, nose: '#1c1917' },
};
export const PET_KINDS = Object.keys(SPECIES) as PetKind[];

/** Ears (and the owl's tufts), behind the head. */
function Ears({ kind, sp }: { kind: PetKind; sp: Species }) {
  switch (kind) {
    case 'owl':
      return (
        <>
          <path d="M17 18 L21 8 L27 16 Z" fill={sp.ear} />
          <path d="M47 18 L43 8 L37 16 Z" fill={sp.ear} />
        </>
      );
    case 'cat':
    case 'shiba':
      return (
        <>
          <path d="M14.5 23 L17 6 L29 14 Z" fill={sp.ear} strokeLinejoin="round" stroke={sp.ear} strokeWidth="2" />
          <path d="M49.5 23 L47 6 L35 14 Z" fill={sp.ear} strokeLinejoin="round" stroke={sp.ear} strokeWidth="2" />
          <path d="M18.5 17 L19 10.5 L25 14.5 Z" fill={sp.earInner} />
          <path d="M45.5 17 L45 10.5 L39 14.5 Z" fill={sp.earInner} />
        </>
      );
    case 'fox':
      return (
        <>
          <path d="M13 25 L14 2 L30 13 Z" fill={sp.ear} strokeLinejoin="round" stroke={sp.ear} strokeWidth="2" />
          <path d="M51 25 L50 2 L34 13 Z" fill={sp.ear} strokeLinejoin="round" stroke={sp.ear} strokeWidth="2" />
          <path d="M17 18 L16.5 7.5 L25 13.5 Z" fill={sp.earInner} />
          <path d="M47 18 L47.5 7.5 L39 13.5 Z" fill={sp.earInner} />
          <path d="M14 2 L13.6 8 L18 5.2 Z" fill="#431407" />
          <path d="M50 2 L50.4 8 L46 5.2 Z" fill="#431407" />
        </>
      );
    case 'panda':
      return (
        <>
          <circle cx="17" cy="15" r="6.5" fill={sp.ear} />
          <circle cx="47" cy="15" r="6.5" fill={sp.ear} />
        </>
      );
    case 'bunny':
      return (
        <>
          <ellipse cx="24" cy="9" rx="4.6" ry="10" transform="rotate(-12 24 9)" fill={sp.ear} />
          <ellipse cx="40" cy="9" rx="4.6" ry="10" transform="rotate(12 40 9)" fill={sp.ear} />
          <ellipse cx="24" cy="10" rx="2.2" ry="7" transform="rotate(-12 24 10)" fill={sp.earInner} />
          <ellipse cx="40" cy="10" rx="2.2" ry="7" transform="rotate(12 40 10)" fill={sp.earInner} />
        </>
      );
  }
  return null;
}

function Tail({ kind, sp }: { kind: PetKind; sp: Species }) {
  switch (kind) {
    case 'cat':
      return <path d="M47 51 C57 51 60 43 57 36 C56 34 54 35 55 37 C57 43 54 47 46 47 Z" fill={sp.limb} />;
    case 'fox':
      return (
        <g>
          <path d="M45 52 C58 54 62 44 59 34 C54 37 52 43 45 46 Z" fill={sp.bottom} />
          <path d="M59 34 C57.5 36 56.5 38 56 40.5 C58.5 39.5 60 37 59 34 Z" fill="#fff7ed" />
        </g>
      );
    case 'shiba':
      return (
        <g>
          <circle cx="51" cy="44" r="5.6" fill={sp.bottom} />
          <circle cx="51" cy="44" r="2.6" fill={sp.belly} />
        </g>
      );
    case 'bunny':
      return <circle cx="50" cy="52" r="4.2" fill="#ffffff" />;
  }
  return null;
}

/**
 * One frame of a pet. Drawn in SVG rather than a sprite sheet, so it is sharp
 * at any size (it is also the favicon and the app icon); every pet shares the
 * same body, poses and props, and differs in ears, face, colours and tail.
 */
export function PetFrame({ kind = 'owl', anim, frame, size = 40, id }: { kind?: PetKind; anim: PetAnim; frame: number; size?: number; id: string }) {
  const sp = SPECIES[kind] ?? SPECIES.owl;
  const f = frame % FRAMES;
  const step = f % 2; // alternating beat for walking
  const breathe = anim === 'idle1' || anim === 'sleep' || anim === 'meditate' || anim === 'read' ? [0, 0.4, 0.8, 1, 1, 0.8, 0.4, 0][f] : 0;
  // The ball's height while playing, for the eyes to follow and the hop.
  const ballY = [54, 44, 37, 34, 34, 37, 44, 54][f];
  const bob =
    anim === 'left' || anim === 'right'
      ? step ? -1.6 : 0
      : anim === 'pet'
        ? [0, -1, -2, -1, 0, -1, -2, -1][f]
        : anim === 'meditate'
          ? [0, -0.6, -1.4, -2, -2, -1.4, -0.6, 0][f]
          : anim === 'play'
            ? (f === 0 || f === 7 ? -1.5 : 0)
            : anim === 'eat'
              ? (f % 2 ? 0.8 : 0)
              : anim === 'stretch'
                ? [0, -1, -2.4, -3, -3, -2.4, -1, 0][f]
                : anim === 'alert'
                  ? [0, -4, -7, -4, 0, -3, -5, -3][f]
                  : anim === 'deliver'
                    ? [0, -0.6, -1, -0.6, 0, -0.6, -1, -0.6][f]
                    : 0;
  const tilt =
    anim === 'think' ? [-5, -3, 0, 3, 5, 3, 0, -3][f] : anim === 'deliver' ? -4 : anim === 'idle3' ? [0, 0, -4, -4, 0, 0, 4, 4][f] : anim === 'read' ? -3 : anim === 'sleep' ? 6 : 0;
  const lookK = sp.disc ? 1 : 0.6;
  const lookX =
    lookK *
    (anim === 'idle3' ? [0, 0, -1.6, -1.6, 0, 0, 1.6, 1.6][f] : anim === 'left' ? -1.2 : anim === 'right' ? 1.2 : anim === 'think' ? 1.2 : anim === 'read' ? [-1, -0.4, 0.3, 1, -1, -0.4, 0.3, 1][f] : anim === 'play' ? 1.8 : 0);
  const lookY = lookK * (anim === 'alert' ? -1.2 : anim === 'think' ? -1.8 : anim === 'read' || anim === 'eat' ? 1.6 : anim === 'play' ? (ballY < 40 ? -1.4 : 0.8) : 0);
  const blink = anim === 'idle2' ? f === 3 || f === 4 : false;
  const closed = anim === 'sleep' || anim === 'pet' || anim === 'meditate' || (anim === 'stretch' && f >= 2 && f <= 5) || blink;
  const flip = anim === 'left';
  const grad = `pet${id}`;
  const eye = (cx: number) => (
    <>
      {sp.disc > 0 && <circle cx={cx} cy="27" r={sp.disc} fill="#ffffff" />}
    </>
  );

  return (
    <svg width={size} height={size} viewBox="0 0 64 64" aria-hidden className="pet-sprite" data-anim={anim} data-kind={kind}>
      <defs>
        <linearGradient id={grad} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={sp.top} />
          <stop offset="1" stopColor={sp.bottom} />
        </linearGradient>
      </defs>
      <g transform={`translate(0 ${bob}) rotate(${tilt} 32 50) ${flip ? 'translate(64 0) scale(-1 1)' : ''}`}>
        <g transform={`translate(32 56) scale(${1 + breathe * 0.012} ${1 - breathe * 0.012}) translate(-32 -56)`}>
          <Tail kind={kind} sp={sp} />
          <Ears kind={kind} sp={sp} />
          <path d="M32 12c12 0 20 9 20 21v6c0 11-9 17-20 17s-20-6-20-17v-6c0-12 8-21 20-21z" fill={`url(#${grad})`} />
          {kind === 'panda' && <path d="M32 12c12 0 20 9 20 21v6c0 11-9 17-20 17s-20-6-20-17v-6c0-12 8-21 20-21z" fill="none" stroke="#cbd5e1" strokeWidth="0.8" />}
          {kind === 'penguin' ? (
            <>
              <path d="M32 20c-4-4-15-3-15 8 0 5 3 8 6 10-3 2-5 5-5 8 0 5 6 8 14 8s14-3 14-8c0-3-2-6-5-8 3-2 6-5 6-10 0-11-11-12-15-8z" fill={sp.belly} />
            </>
          ) : (
            <path d="M32 34c7 0 11 5 11 10s-5 8-11 8-11-3-11-8 4-10 11-10z" fill={sp.belly} opacity="0.92" />
          )}
          {kind === 'owl' && <path d="M27 42q2.5 1.8 5 0 2.5 1.8 5 0" fill="none" stroke="#99e6da" strokeWidth="1.2" strokeLinecap="round" />}
          {(kind === 'fox' || kind === 'shiba') && (
            // a pale muzzle
            <path d="M20 31c3 6 8 8 12 8s9-2 12-8c-3 1-7 1-12 1s-9 0-12-1z" fill={sp.belly} />
          )}
          {(() => {
            // Arms: a flap when happy or hitting the ball, raised in a
            // stretch, folded in front for meditating and for holding food.
            const up = (anim === 'pet' && step) || (anim === 'play' && (f === 0 || f === 7)) || (anim === 'stretch' && f >= 2 && f <= 5) || (anim === 'alert' && f >= 1 && f <= 3);
            const inFront = anim === 'meditate' || anim === 'eat' || anim === 'read' || anim === 'deliver';
            const left = up ? 'M13 30c-6 0-9-6-7-12 4 2 7 7 8 11z' : inFront ? 'M14 36c2 5 7 9 13 10-3-4-7-9-10-12z' : 'M13 34c-3 4-3 10 1 13 2-4 3-9 3-13z';
            const right = up ? 'M51 30c6 0 9-6 7-12-4 2-7 7-8 11z' : inFront ? 'M50 36c-2 5-7 9-13 10 3-4 7-9 10-12z' : 'M51 34c3 4 3 10-1 13-2-4-3-9-3-13z';
            return (
              <>
                <path d={left} fill={sp.limb} />
                <path d={right} fill={sp.limb} />
              </>
            );
          })()}
          {kind === 'panda' && (
            <g fill="#1f2937">
              <ellipse cx="24" cy="28" rx="5" ry="6.2" transform="rotate(25 24 28)" />
              <ellipse cx="40" cy="28" rx="5" ry="6.2" transform="rotate(-25 40 28)" />
            </g>
          )}
          {eye(24.5)}
          {eye(39.5)}
          {closed ? (
            anim === 'pet' ? (
              // happy: ^ ^
              <g fill="none" stroke={sp.lid} strokeWidth="2" strokeLinecap="round">
                <path d="M21 28.5q3.5-4 7 0" />
                <path d="M36 28.5q3.5-4 7 0" />
              </g>
            ) : anim === 'meditate' || anim === 'sleep' ? (
              <g fill="none" stroke={sp.lid} strokeWidth="1.8" strokeLinecap="round">
                <path d="M21 26.5q3.5 3.2 7 0" />
                <path d="M36 26.5q3.5 3.2 7 0" />
              </g>
            ) : (
              <g stroke={sp.lid} strokeWidth="1.8" strokeLinecap="round">
                <path d="M21 27.5h7" />
                <path d="M36 27.5h7" />
              </g>
            )
          ) : (
            <g transform={`translate(${lookX} ${lookY})`}>
              <circle cx="24.5" cy="27.5" r={sp.pupil} fill={sp.ink} />
              <circle cx="39.5" cy="27.5" r={sp.pupil} fill={sp.ink} />
              <circle cx={24.5 + sp.pupil * 0.38} cy={27.5 - sp.pupil * 0.38} r={sp.pupil * 0.33} fill="#ffffff" />
              <circle cx={39.5 + sp.pupil * 0.38} cy={27.5 - sp.pupil * 0.38} r={sp.pupil * 0.33} fill="#ffffff" />
            </g>
          )}
          {(anim === 'pet' || !sp.bird) && (
            <g fill="#f9a8d4" opacity={anim === 'pet' ? 0.75 : 0.35}>
              <ellipse cx="18.5" cy="34" rx="3" ry="1.6" />
              <ellipse cx="45.5" cy="34" rx="3" ry="1.6" />
            </g>
          )}
          {sp.bird ? (
            anim === 'eat' && f % 2 === 0 ? (
              <g fill={sp.nose}>
                <path d="M30 31.5 L34 31.5 L32 33.5 Z" />
                <path d="M30.6 35 L33.4 35 L32 37.4 Z" />
              </g>
            ) : (
              <path d="M30 32 L34 32 L32 36 Z" fill={sp.nose} />
            )
          ) : (
            <g>
              <path d="M30.2 31.6 h3.6 q-0.2 1.6 -1.8 2.2 q-1.6 -0.6 -1.8 -2.2z" fill={sp.nose} />
              {anim === 'eat' && f % 2 === 0 ? (
                <ellipse cx="32" cy="35.6" rx="1.6" ry="1.3" fill="#7f1d1d" />
              ) : (
                <path d="M32 33.8 q-1.2 1.8 -3 0.9 M32 33.8 q1.2 1.8 3 0.9" fill="none" stroke={sp.ink} strokeWidth="0.9" strokeLinecap="round" />
              )}
              {kind === 'cat' && (
                <g stroke="#64748b" strokeWidth="0.7" strokeLinecap="round" opacity="0.8">
                  <path d="M22 32.5l-6-1M22 34.2l-6 0.8M42 32.5l6-1M42 34.2l6 0.8" />
                </g>
              )}
            </g>
          )}
          {/* feet */}
          {anim === 'meditate' ? null : sp.bird ? (
            <g stroke={sp.nose} strokeWidth="1.6" strokeLinecap="round">
              {anim === 'left' || anim === 'right' ? (
                step ? <path d="M25 55v3M28 55v2M36 55v2M39 55v1" /> : <path d="M25 55v1M28 55v2M36 55v2M39 55v3" />
              ) : (
                <path d="M26 56v2M29 56v2M35 56v2M38 56v2" />
              )}
            </g>
          ) : (
            <g fill={sp.limb}>
              <ellipse cx="26" cy={56.6 - (anim === 'left' || anim === 'right' ? step : 0)} rx="4" ry="2" />
              <ellipse cx="38" cy={56.6 - (anim === 'left' || anim === 'right' ? 1 - step : 0)} rx="4" ry="2" />
            </g>
          )}
        </g>
      </g>
      {/* extras outside the body's transform */}
      {anim === 'sleep' && (
        <g fill="#94a3b8" fontFamily="ui-sans-serif,system-ui" fontWeight="700">
          <text x={50 + (f % 4)} y={16 - f * 1.2} fontSize={6 + (f % 4)} opacity={1 - f / 10}>
            z
          </text>
          {f > 3 && (
            <text x="56" y={12 - (f - 4) * 1.4} fontSize="5" opacity="0.7">
              z
            </text>
          )}
        </g>
      )}
      {anim === 'pet' && (
        <path
          transform={`translate(${48 + (f % 3)} ${14 - f * 1.5}) scale(${0.6 + f * 0.04})`}
          d="M0 3C0-1 5-1 5 3c0-4 5-4 5 0 0 3-5 6-5 6S0 6 0 3z"
          fill="#f43f5e"
          opacity={1 - f / 10}
        />
      )}
      {anim === 'eat' && (
        <g>
          {/* a berry, shrinking bite by bite; crumbs on the chomp */}
          <circle cx="32" cy="41" r={[3.4, 3.4, 3, 3, 2.6, 2.6, 2.2, 2.2][f]} fill="#e11d48" />
          <path d="M32 37.6c0.6-1.2 1.6-1.6 2.6-1.4" stroke="#16a34a" strokeWidth="1" fill="none" strokeLinecap="round" />
          {f % 2 === 1 && (
            <g fill="#fda4af">
              <circle cx={26 - f * 0.3} cy={44 + f * 0.4} r="0.7" />
              <circle cx={38 + f * 0.3} cy={45 + f * 0.3} r="0.6" />
            </g>
          )}
        </g>
      )}
      {anim === 'meditate' && (
        <g>
          {/* a calm halo, breathing */}
          <ellipse cx="32" cy="60" rx={14 + [0, 1, 2, 3, 3, 2, 1, 0][f]} ry="2.4" fill="#5eead4" opacity={0.18 + [0, 0.05, 0.1, 0.15, 0.15, 0.1, 0.05, 0][f]} />
          {[0, 1, 2].map((i) => (
            <circle key={i} cx={[10, 54, 32][i]} cy={[20, 20, 4][i] - ((f + i * 3) % 8) * 0.6} r="1" fill="#a7f3d0" opacity={((f + i * 3) % 8) < 5 ? 0.8 : 0.2} />
          ))}
        </g>
      )}
      {anim === 'play' && (
        <g>
          {/* a ball, bounced beside it by the wing */}
          <ellipse cx="57" cy="61" rx={ballY > 50 ? 3.4 : 2.2} ry="0.9" fill="#000" opacity="0.2" />
          <circle cx="57" cy={ballY + 2} r="3.4" fill="#f5b544" />
          <path d={`M53.6 ${ballY + 2}h6.8`} stroke="#c2410c" strokeWidth="0.8" />
        </g>
      )}
      {anim === 'read' && (
        <g>
          {/* a small open book, a page turning at the end of each cycle */}
          <path d="M20 40 L32 42 L44 40 L44 50 L32 52 L20 50 Z" fill="#1e3a5f" />
          <path d="M21.5 40.8 L32 42.6 L32 51 L21.5 49.2 Z" fill="#f8fafc" />
          <path d="M42.5 40.8 L32 42.6 L32 51 L42.5 49.2 Z" fill="#e2e8f0" />
          <g stroke="#94a3b8" strokeWidth="0.6">
            <path d="M24 44l6 1M24 46l6 1M34 45l6-1M34 47l6-1" />
          </g>
          {f >= 6 && <path d={f === 6 ? 'M32 42.6 L38 40.2 L38 49 L32 51 Z' : 'M32 42.6 L27 40.4 L27 49.4 L32 51 Z'} fill="#ffffff" stroke="#cbd5e1" strokeWidth="0.4" />}
        </g>
      )}
      {anim === 'alert' && (
        <g>
          {/* a "!" popping above its head, and a little shadow squash on landing */}
          <g transform={`translate(52 ${[14, 9, 6, 7, 8, 7, 6, 7][f]}) scale(${[0.6, 1.1, 1, 1, 1, 1, 1, 1][f]})`}>
            <circle r="5.2" fill="#f59e0b" />
            <rect x="-0.9" y="-3.3" width="1.8" height="4" rx="0.9" fill="#fff" />
            <circle cy="2.4" r="1" fill="#fff" />
          </g>
          <ellipse cx="32" cy="61.5" rx={[12, 9, 7, 9, 12, 10, 8, 10][f]} ry="1.4" fill="#000" opacity="0.16" />
        </g>
      )}
      {anim === 'deliver' && (
        <g transform={`translate(0 ${[0, -0.4, -0.8, -0.4, 0, -0.4, -0.8, -0.4][f]})`}>
          {/* a letter held out in front, its seal blinking */}
          <rect x="21" y="38" width="22" height="14" rx="2" fill="#ffffff" stroke="#94a3b8" strokeWidth="0.8" />
          <path d="M21.6 38.8 L32 46 L42.4 38.8" fill="none" stroke="#94a3b8" strokeWidth="0.9" />
          <circle cx="32" cy="46" r="2.1" fill={f % 4 < 2 ? '#14b8a6' : '#2dd4bf'} />
        </g>
      )}
      {anim === 'think' && (
        <g fill={sp.top === '#ffffff' ? '#64748b' : sp.bottom}>
          {[0, 1, 2].map((i) => (
            <circle key={i} cx={46 + i * 5} cy={10} r={1.6} opacity={(f + i) % 3 === 0 ? 1 : 0.3} />
          ))}
        </g>
      )}
    </svg>
  );
}


/** Kept for callers of the first version. */
export const OwlFrame = (props: { anim: PetAnim; frame: number; size?: number; id: string }) => <PetFrame kind="owl" {...props} />;

/**
 * The owl running while a session works: in the context row's middle, where
 * the robot strip was. It runs across the space it is given and turns at the
 * ends, stepping on the same 150 ms beat as the assistant's pet so the two
 * read as one character.
 *
 * Same manners as the pet: it holds still while you type (the composer is
 * right below it), in the background, and under reduced motion; one small
 * element repaints at most ~7 times a second.
 */
export function RunningPet({ size = 24, kind = 'owl' }: { size?: number; kind?: PetKind }) {
  const lane = useRef<HTMLSpanElement>(null);
  const [state, setState] = useState<{ x: number; dir: 1 | -1; frame: number }>({ x: 0, dir: 1, frame: 0 });
  const lastKey = useRef(0);
  const id = useRef(Math.random().toString(36).slice(2, 8)).current;

  useEffect(() => {
    const onKey = () => (lastKey.current = performance.now());
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, []);

  useEffect(() => {
    const timer = window.setInterval(() => {
      if (!motionAllowed() || performance.now() - lastKey.current < 1500) return;
      const width = lane.current?.clientWidth ?? 0;
      const max = Math.max(0, width - size);
      setState((s) => {
        let { x, dir } = s;
        x += dir * Math.max(4, size / 4);
        if (x >= max) {
          x = max;
          dir = -1;
        } else if (x <= 0) {
          x = 0;
          dir = 1;
        }
        return { x, dir, frame: (s.frame + 1) % FRAMES };
      });
    }, TICK_MS);
    return () => window.clearInterval(timer);
  }, [size]);

  return (
    <span ref={lane} className="relative block h-full w-full overflow-hidden" data-testid="running-pet" data-dir={state.dir}>
      <span
        className="absolute bottom-0 left-0"
        style={{ transform: `translateX(${state.x}px)`, transition: `transform ${TICK_MS}ms linear` }}
      >
        <PetFrame kind={kind} anim={state.dir < 0 ? 'left' : 'right'} frame={state.frame} size={size} id={id} />
      </span>
    </span>
  );
}
