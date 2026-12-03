#!/usr/bin/env node
// PNG favicons from the default pet's icon (public/pets/owl.svg). Needs rsvg-convert.
import { execFileSync } from 'node:child_process';
const pub = new URL('../public/', import.meta.url).pathname;
for (const [name, size] of [['favicon-16.png', 16], ['favicon-32.png', 32], ['apple-touch-icon.png', 180]]) {
  execFileSync('rsvg-convert', ['-w', String(size), '-h', String(size), `${pub}pets/owl.svg`, '-o', `${pub}${name}`]);
}
console.log('favicons written');
