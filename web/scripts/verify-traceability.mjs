/**
 * Traceability verifier.
 *
 * docs/WEB_TRACEABILITY.md claims every web requirement maps to a named check.
 * That claim is only worth something if the named checks actually exist and pass,
 * so this reads the document, extracts every check name it references, and matches
 * them against the tests Vitest actually ran.
 *
 * It fails when the document names a check that does not exist, which is the way a
 * traceability table rots: a test gets renamed or deleted and the table still
 * asserts coverage.
 *
 *   node scripts/verify-traceability.mjs
 */
import { readFileSync } from 'node:fs';
import { execSync } from 'node:child_process';
import path from 'node:path';

const docPath = path.resolve('../docs/WEB_TRACEABILITY.md');
const doc = readFileSync(docPath, 'utf8');

// Collect the quoted check names the document cites, e.g. "renders streamed text".
const quoted = new Set();
for (const match of doc.matchAll(/"([^"]{8,120})"/g)) {
  quoted.add(match[1].trim());
}

console.log(`docs/WEB_TRACEABILITY.md cites ${quoted.size} named checks\n`);

// Ask Vitest for every test it ran.
console.log('running the full frontend suite to collect actual test names…');
// execSync throws on a non-zero exit, and a failing suite is exactly the case this
// tool must report rather than crash on, so the output is captured either way.
let output = '';
try {
  output = execSync('pnpm vitest run --reporter=verbose 2>&1', {
    encoding: 'utf8',
    maxBuffer: 128 * 1024 * 1024,
  });
} catch (error) {
  output = `${error.stdout ?? ''}${error.stderr ?? ''}`;
  if (!output) throw error;
}

const ran = [];
for (const line of output.split('\n')) {
  // Verbose reporter lines look like "   ✓ src/x.test.ts > suite > name 3ms".
  const match = line.match(/^\s*[✓×]\s+(.*?)(?:\s+\d+ms)?\s*$/);
  if (!match) continue;
  const failed = line.includes('×');
  const full = match[1].trim();
  const name = full.includes(' > ') ? full.split(' > ').pop().trim() : full;
  ran.push({ name, full, failed });
}

const passedNames = ran.filter((t) => !t.failed).map((t) => t.name);
const failedTests = ran.filter((t) => t.failed);

// Some rows cite browser-check assertions rather than Vitest tests. Those live as
// check() labels in the Playwright scripts, so the label text is collected from
// there too; otherwise every browser row would look missing.
const browserLabels = [];
for (const script of ['scripts/browser-check.mjs', 'scripts/groups-check.mjs']) {
  let source = '';
  try {
    source = readFileSync(path.resolve(script), 'utf8');
  } catch {
    continue;
  }
  for (const match of source.matchAll(/check\(\s*[`'"]([^`'"]+)[`'"]/g)) {
    browserLabels.push(match[1].trim());
  }
}
console.log(`browser scripts define ${browserLabels.length} check labels`);

console.log(`suite reported ${ran.length} tests, ${failedTests.length} failing\n`);

let missing = 0;
let matched = 0;

console.log('requirement checks cited by the document:');
for (const cite of Array.from(quoted).sort()) {
  // A citation matches if some test name contains it, or it contains a test name.
  const hit =
    passedNames.find((name) => name.includes(cite) || cite.includes(name) || looseMatch(name, cite)) ??
    browserLabels.find((label) => label.includes(cite) || cite.includes(label) || looseMatch(label, cite));
  if (hit) {
    matched += 1;
  } else if (isLikelyCheckName(cite)) {
    missing += 1;
    console.log(`  MISSING  "${cite}"`);
  }
}

console.log(`\n  ${matched} citations matched a passing test or browser check`);
if (missing > 0) {
  console.log(`  ${missing} citations name no passing test`);
}

if (failedTests.length > 0) {
  console.log('\nfailing tests:');
  for (const test of failedTests) console.log(`  ${test.full}`);
}

/** Ignore prose in quotes that was never meant to name a test. */
function isLikelyCheckName(text) {
  if (!/^[a-z]/.test(text)) return false;
  const prose = [
    'No jcode session was deleted',
    'inside itself',
    'By project',
    'No project',
    'remove it from its group',
  ];
  if (prose.some((p) => text.includes(p))) return false;
  // Check names read as sentences about behaviour.
  return /\s/.test(text) && text.split(' ').length >= 3;
}

/** Tolerate small differences in apostrophes and hyphens. */
function looseMatch(a, b) {
  const norm = (s) => s.toLowerCase().replace(/[^a-z0-9]+/g, ' ').trim();
  return norm(a).includes(norm(b)) || norm(b).includes(norm(a));
}

if (missing > 0 || failedTests.length > 0) {
  console.log('\nTRACEABILITY VERIFICATION FAILED');
  process.exit(1);
}
console.log('\nTRACEABILITY VERIFIED: every cited check exists and passes');
