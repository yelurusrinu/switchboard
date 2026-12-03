#!/usr/bin/env node
import { readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const webDir = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const require = createRequire(join(webDir, 'package.json'));
const out = join(webDir, 'packages/ui/src/icons.generated.json');

function files(dir) {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return files(path);
    return /\.tsx?$/.test(name) ? [path] : [];
  });
}

function subset(set, names) {
  const icons = {};
  const aliases = {};
  for (const name of names) {
    if (set.icons[name]) icons[name] = set.icons[name];
    else if (set.aliases?.[name]) {
      aliases[name] = set.aliases[name];
      const parent = set.aliases[name].parent;
      if (set.icons[parent]) icons[parent] = set.icons[parent];
    }
  }
  const keep = { prefix: set.prefix, icons, aliases };
  for (const k of ['width', 'height', 'left', 'top']) if (set[k] !== undefined) keep[k] = set[k];
  return keep;
}

const sources = [...files(join(webDir, 'src')), ...files(join(webDir, 'packages/ui/src'))].map((f) => readFileSync(f, 'utf8')).join('\n');
const solar = JSON.parse(readFileSync(require.resolve('@iconify-json/solar/icons.json'), 'utf8'));
const fluent = JSON.parse(readFileSync(require.resolve('@iconify-json/fluent-color/icons.json'), 'utf8'));

const solarNames = new Set([...sources.matchAll(/solar:([a-z0-9-]+)/g)].map((m) => m[1]));
const literals = new Set([...sources.matchAll(/['"`]([a-z0-9-]+)['"`]/g)].map((m) => m[1]));
const fluentNames = [...literals].filter((n) => fluent.icons[n] || fluent.aliases?.[n]);

const next = JSON.stringify({ solar: subset(solar, solarNames), fluent: subset(fluent, fluentNames) });
let prev = '';
try { prev = readFileSync(out, 'utf8'); } catch {}
if (prev !== next) writeFileSync(out, next);
console.log(`ui icons: ${solarNames.size} solar, ${fluentNames.length} fluent-color`);
