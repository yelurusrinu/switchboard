/**
 * @vitest-environment jsdom
 *
 * Writes public/pets/<kind>.svg (the favicons, and what the Mac build renders
 * the app icon from) from the pet drawing code. Run:
 *   npx vitest run --dir scripts pet-icons
 * then `node scripts/pet-pngs.mjs` for the PNG favicons.
 */
import { it } from 'vitest';
// @ts-ignore node builtins: this file is a generator, not part of the app
import { mkdirSync, writeFileSync } from 'node:fs';
import { PET_KINDS } from '../src/components/PetSprite';
import { petIconSvg } from '../src/lib/pet';

it('writes the pet icons', () => {
  // Run from web/ (vitest's root), so a relative path is enough.
  const out = 'public/pets';
  mkdirSync(out, { recursive: true });
  for (const kind of PET_KINDS) writeFileSync(`${out}/${kind}.svg`, petIconSvg(kind));
});
