import { useSyncExternalStore } from 'react';
import { flushSync } from 'react-dom';
import { createRoot } from 'react-dom/client';
import { PET_KINDS, PetFrame, SPECIES, type PetKind } from '../components/PetSprite';

/**
 * Which pet you chose: the assistant, the running-session strip, the favicon
 * and (in the Mac app) the Dock icon all follow it. Kept on this machine, like
 * the theme.
 */
const KEY = 'jcode-manager.pet';
const listeners = new Set<() => void>();

export function readPet(): PetKind {
  try {
    const v = window.localStorage.getItem(KEY) as PetKind | null;
    if (v && PET_KINDS.includes(v)) return v;
  } catch {
    /* storage off: the default */
  }
  return 'owl';
}

export function setPet(kind: PetKind) {
  try {
    window.localStorage.setItem(KEY, kind);
  } catch {
    /* not kept, still applied */
  }
  applyPetIcon(kind);
  listeners.forEach((l) => l());
}

export function usePet(): PetKind {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      const onStorage = (e: StorageEvent) => e.key === KEY && l();
      window.addEventListener('storage', onStorage);
      return () => {
        listeners.delete(l);
        window.removeEventListener('storage', onStorage);
      };
    },
    readPet,
    () => 'owl' as PetKind,
  );
}

// The pet's SVG as text, drawn by React into a detached node (the same
// component as on screen). Cached: it is the resting pose, it does not change.
const markup = new Map<PetKind, string>();
function petMarkup(kind: PetKind): string {
  const hit = markup.get(kind);
  if (hit) return hit;
  const host = document.createElement('div');
  const root = createRoot(host);
  flushSync(() => root.render(<PetFrame kind={kind} anim="idle1" frame={0} size={64} id={`icon-${kind}`} />));
  const html = host.innerHTML;
  root.unmount();
  markup.set(kind, html);
  return html;
}

/**
 * The app icon for a pet: the pet on a rounded square in its own colours,
 * with a soft floor shadow. The same drawing is the favicon, the Dock icon
 * and (for the owl) the icon the Mac build ships with.
 */
export function petIconSvg(kind: PetKind, { rounded = true }: { rounded?: boolean } = {}): string {
  const sp = SPECIES[kind];
  const pet = petMarkup(kind)
    .replace(/^<svg[^>]*>/, '')
    .replace(/<\/svg>$/, '');
  // Lighter than a dark Dock or menu bar, so the tile itself reads, not just the pet.
  const bgTop = '#34495e';
  const bgBottom = '#1a2735';
  const glow = kind === 'panda' || kind === 'bunny' ? '#94a3b8' : sp.bottom;
  const shape = rounded
    ? '<rect width="1024" height="1024" rx="230" fill="url(#bg)"/><rect x="6" y="6" width="1012" height="1012" rx="224" fill="none" stroke="#ffffff" stroke-opacity="0.14" stroke-width="12"/>'
    : '<rect width="1024" height="1024" fill="url(#bg)"/>';
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">` +
    `<defs><linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${bgTop}"/><stop offset="1" stop-color="${bgBottom}"/></linearGradient>` +
    `<radialGradient id="glow" cx="0.5" cy="0.45" r="0.5"><stop offset="0" stop-color="${glow}" stop-opacity="0.5"/><stop offset="1" stop-color="${glow}" stop-opacity="0"/></radialGradient></defs>` +
    shape +
    `<circle cx="512" cy="480" r="440" fill="url(#glow)"/>` +
    `<ellipse cx="512" cy="920" rx="280" ry="34" fill="#000" opacity="0.35"/>` +
    `<g transform="translate(48 70) scale(14.5)">${pet}</g>` +
    `</svg>`
  );
}

/** Point the favicon at the chosen pet, and tell the Mac app to use it in the Dock. */
export function applyPetIcon(kind: PetKind = readPet()) {
  if (typeof document === 'undefined') return;
  const svg = petIconSvg(kind);
  const href = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"][data-pet]');
  if (!link) {
    link = document.createElement('link');
    link.rel = 'icon';
    link.type = 'image/svg+xml';
    link.dataset.pet = '';
    document.head.appendChild(link);
  }
  link.href = href;
  // The Mac shell draws the Dock icon; it takes a PNG, rendered here so the
  // native side needs no SVG code.
  const bridge = (window as unknown as { webkit?: { messageHandlers?: { appIcon?: { postMessage: (m: unknown) => void } } } }).webkit?.messageHandlers?.appIcon;
  if (!bridge) return;
  const img = new Image();
  img.onload = () => {
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 512;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    // Inset like stock macOS icons measure in practice (Chrome's tile is ~87% of the canvas).
    ctx.drawImage(img, 34, 34, 444, 444);
    bridge.postMessage({ kind, png: canvas.toDataURL('image/png') });
  };
  img.src = href;
}
