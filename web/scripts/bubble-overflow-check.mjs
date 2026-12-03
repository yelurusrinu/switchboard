/**
 * A long path must stay inside its bubble, measured in a real browser.
 *
 * A prompt that mentioned
 * `@ripplehire-handler/src/main/java/com/equal/ihub/handler/ripplehire/service/data_push/candidate/callback_executor/onboarding/RHOnboardingKitApprovedCallbackExecutor.java`
 * ran clean out through the right edge of the tinted user bubble: the string has
 * no spaces, so the default `overflow-wrap: normal` refused to break inside it,
 * and the bubble is a flex item whose automatic minimum size is its content
 * width, so it stretched past its 85% cap rather than wrapping.
 *
 * jsdom cannot catch this. It does no layout, so the text has no width there and
 * every geometric assertion passes vacuously. Only a real engine can say whether
 * the glyphs are inside the box, which is why this is measured here and the
 * component test only pins the CSS rule that fixes it.
 *
 * SAFETY: creates a session of its own in a temporary directory, sends one
 * prompt that is never meant to be answered usefully, then interrupts and
 * archives it. No existing session is touched.
 *
 *   node scripts/bubble-overflow-check.mjs [base-url]
 */
import { chromium } from 'playwright';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { signIn } from './lib/sign-in.mjs';

const base = process.argv[2] ?? 'http://127.0.0.1:7777';
let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

// The path from the screenshot, which is a real one from this user's work, kept
// verbatim: a shorter invented path might happen to fit and prove nothing.
const LONG_PATH =
  '@ripplehire-handler/src/main/java/com/equal/ihub/handler/ripplehire/service/data_push/candidate/callback_executor/onboarding/RHOnboardingKitApprovedCallbackExecutor.java';
const PROMPT = `along with current bgv status -> I also want to push: Name, Remark, BGVTime - check ${LONG_PATH}`;

const workingDir = mkdtempSync(path.join(tmpdir(), 'jcm-bubble-'));
const browser = await chromium.launch();
// Narrow-ish on purpose. The bubble is capped at 85% of a capped column, so the
// less room the path has, the more breaking it has to do.
const page = await browser.newPage({ viewport: { width: 1100, height: 900 } });
let created = '';

try {
  step('1. sign in and create a session of this check’s own');
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'bubble-overflow-check' });

  created = await page.evaluate(
    async ({ dir, prompt }) => {
      const token = localStorage.getItem('jcode-manager.token');
      const res = await fetch('/api/v1/sessions', {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ workingDir: dir, prompt }),
      });
      const body = await res.json();
      return body.sessionId ?? '';
    },
    { dir: workingDir, prompt: PROMPT },
  );
  check('created a session to render the prompt in', Boolean(created), created);
  if (!created) throw new Error('could not create a session');

  await page.goto(`${base}/s/${created}`, { waitUntil: 'networkidle' });

  step('2. the prompt is on screen');
  // The bubble is the transcript's own rendering of the prompt, found by the
  // path text rather than a test id so this measures what a reader sees.
  const bubble = page
    .locator('div')
    .filter({ hasText: 'RHOnboardingKitApprovedCallbackExecutor.java' })
    .last();
  let visible = false;
  for (let attempt = 0; attempt < 60 && !visible; attempt += 1) {
    visible = await bubble.isVisible().catch(() => false);
    if (!visible) await page.waitForTimeout(500);
  }
  check('the prompt is rendered in the transcript', visible);
  if (!visible) throw new Error('prompt never appeared');

  step('3. the bubble stays within the width it is allowed');
  const geometry = await bubble.evaluate((node) => {
    // The bubble's parent carries the max-w-[85%] cap, so that is the width the
    // bubble is actually allowed to occupy.
    const allowed = node.parentElement.getBoundingClientRect();
    const rect = node.getBoundingClientRect();
    const text = node.querySelector('.md-transcript') ?? node;
    const textRect = text.getBoundingClientRect();
    return {
      allowedWidth: Math.round(allowed.width),
      bubbleWidth: Math.round(rect.width),
      bubbleLeft: Math.round(rect.left),
      textWidth: Math.round(textRect.width),
      lines: Math.round(textRect.height),
      viewport: window.innerWidth,
    };
  });

  /**
   * Width, not the right edge.
   *
   * The first version of this check measured only where the text ended and
   * passed against the unfixed build, because the row is `justify-end`: the
   * bubble's right edge is pinned no matter how wide it grows, and an
   * over-wide bubble escapes to the *left* instead. Measured properly, the
   * unfixed build produced a 1036px bubble inside a 384px allowance.
   */
  check(
    'the bubble is no wider than its 85% allowance',
    geometry.bubbleWidth <= geometry.allowedWidth + 1,
    `bubble ${geometry.bubbleWidth}px in a ${geometry.allowedWidth}px allowance`,
  );
  check(
    'the bubble has not escaped the left of the window',
    geometry.bubbleLeft >= 0,
    `bubble starts at ${geometry.bubbleLeft}`,
  );
  check(
    'the text is no wider than the window',
    geometry.textWidth <= geometry.viewport,
    `text ${geometry.textWidth}px in a ${geometry.viewport}px window`,
  );
  // Wrapping is the mechanism: a single-line bubble here would mean the path is
  // still being kept intact and the earlier checks passed for some other reason.
  check(
    'the path wrapped onto more than one line',
    geometry.lines > 30,
    `${geometry.lines}px tall`,
  );
} finally {
  if (created) {
    await page
      .evaluate(async (id) => {
        const token = localStorage.getItem('jcode-manager.token');
        const headers = { Authorization: `Bearer ${token}` };
        await fetch(`/api/v1/sessions/${id}/interrupt`, { method: 'POST', headers });
        await fetch(`/api/v1/sessions/${id}/archive`, { method: 'POST', headers });
      }, created)
      .catch(() => {});
    console.log(`\n  (interrupted and archived ${created})`);
  }
  await browser.close();
}

if (failures) {
  console.error(`\n${failures} check(s) failed.`);
  process.exit(1);
}
console.log('\nAll bubble overflow checks passed.');
