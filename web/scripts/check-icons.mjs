#!/usr/bin/env node
/**
 * Every `solar:` icon the app names exists in the Solar set.
 *
 * Iconify renders an unknown name as nothing at all, silently: the tab close
 * button was `solar:close-small-linear`, which Solar does not have, so the
 * button was there and clickable but invisible. Runs before build and test.
 */
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const webDir = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const require = createRequire(join(webDir, 'package.json'));
const solar = JSON.parse(readFileSync(require.resolve('@iconify-json/solar/icons.json'), 'utf8'));
const known = new Set([...Object.keys(solar.icons), ...Object.keys(solar.aliases ?? {})]);

function files(dir) {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return files(path);
    return /\.tsx?$/.test(name) && !/\.test\./.test(name) ? [path] : [];
  });
}

const missing = [];
for (const file of files(join(webDir, 'src'))) {
  for (const match of readFileSync(file, 'utf8').matchAll(/solar:([a-z0-9-]+)/g)) {
    if (!known.has(match[1])) missing.push(`  solar:${match[1]}  in ${file.slice(webDir.length + 1)}`);
  }
}
if (missing.length) {
  console.error(`Icons that do not exist in Solar (they would render as nothing):\n${missing.join('\n')}`);
  process.exit(1);
}
