/**
 * @vitest-environment jsdom
 */
import { describe, expect, it } from 'vitest';
import { PET_KINDS, SPECIES } from '../components/PetSprite';
import { petIconSvg, readPet, setPet } from './pet';

// The committed icons (public/pets/*.svg: the favicon, and what the Mac build
// renders the app icon from) are drawn by the same code as the pet on screen.
// They fail here when they drift; regenerate with `node scripts/pet-icons.mjs`.
const committed = import.meta.glob('../../public/pets/*.svg', { query: '?raw', import: 'default', eager: true }) as Record<string, string>;

describe('pet icons', () => {
  it('are committed and match the pets', () => {
    for (const kind of PET_KINDS) {
      const svg = petIconSvg(kind);
      expect(svg).toMatch(/^<svg xmlns=/);
      expect(svg).not.toContain('NaN');
      expect(committed[`../../public/pets/${kind}.svg`], `${kind}.svg is stale: run node scripts/pet-icons.mjs`).toBe(svg);
    }
  });

  it('remembers the choice and points the favicon at it', () => {
    setPet('fox');
    expect(readPet()).toBe('fox');
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"][data-pet]');
    expect(decodeURIComponent(link?.href ?? '')).toContain(SPECIES.fox.top);
    window.localStorage.setItem('jcode-manager.pet', 'dragon');
    expect(readPet()).toBe('owl');
  });
});
