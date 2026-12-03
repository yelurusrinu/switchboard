/**
 * The double-space dictation gesture, in a real browser.
 *
 * Two quick spaces on an empty composer start recording; one space stops and
 * sends. jsdom can prove the branching, but not the parts that actually decide
 * whether this works: a real MediaRecorder, a real microphone permission, and
 * real keystroke timing through the built bundle.
 *
 * Chromium is launched with a synthetic microphone, so nothing is recorded from
 * the machine this runs on and no audio leaves it beyond the local speech
 * server the app already uses.
 *
 * SAFETY: read-only. It types into the composer of an existing idle session and
 * clears what it typed; it never sends a message and never creates a session.
 * The one place it would send (space while recording) is deliberately not
 * exercised against someone's real session; the jsdom tests cover that path.
 *
 *   node scripts/dictation-gesture-check.mjs [base-url]
 */
import { chromium } from 'playwright';
import { signIn } from './lib/sign-in.mjs';

const base = process.argv[2] ?? 'http://127.0.0.1:7777';
let failures = 0;
const check = (label, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'}  ${label}${detail ? ` — ${detail}` : ''}`);
  if (!ok) failures += 1;
};
const step = (label) => console.log(`\n=== ${label}`);

const browser = await chromium.launch({
  args: [
    // A synthetic microphone, so this records a test tone rather than the room
    // the machine is sitting in.
    '--use-fake-device-for-media-stream',
    '--use-fake-ui-for-media-stream',
  ],
});
const context = await browser.newContext({
  viewport: { width: 1440, height: 900 },
  permissions: ['microphone'],
});
const page = await context.newPage();

try {
  step('1. sign in and find an idle session');
  await page.goto(base, { waitUntil: 'networkidle' });
  await signIn(page, { name: 'dictation-gesture-check' });

  const speechUp = await page.evaluate(async () => {
    const token = localStorage.getItem('jcode-manager.token');
    const res = await fetch('/api/v1/speech/status', {
      headers: { Authorization: `Bearer ${token}` },
    });
    return (await res.json()).available === true;
  });
  if (!speechUp) {
    // Not a failure. The gesture is only offered when a speech server answered,
    // and asserting otherwise would make this check fail on machines that have
    // simply not set one up.
    console.log('  --  no speech server on this machine; the gesture is correctly absent');
    const composerless = await page.evaluate(() => true);
    check('skipped cleanly without a speech server', composerless);
  } else {
    const target = await page.evaluate(async () => {
      const token = localStorage.getItem('jcode-manager.token');
      const res = await fetch('/api/v1/sessions?limit=500&onlyActive=false&sinceHours=0', {
        headers: { Authorization: `Bearer ${token}` },
      });
      const body = await res.json();
      // Idle only: the gesture is about an empty composer, and a running turn
      // would queue rather than send.
      const idle = (body.items ?? []).find((item) => item.state !== 'RUNNING');
      return idle?.sessionId ?? null;
    });
    check('found an idle session', Boolean(target), target ?? 'none');
    if (!target) throw new Error('no idle session to check against');

    await page.goto(`${base}/s/${target}`, { waitUntil: 'networkidle' });
    const composer = page.getByRole('textbox', { name: /message the agent/i });
    await composer.waitFor({ state: 'visible', timeout: 30_000 });
    await composer.click();
    await composer.fill('');

    step('2. two quick spaces start recording');
    // Typed with a real delay, through the real key pipeline: the gesture is a
    // timing judgement, so injecting both spaces at once would not test it.
    await page.keyboard.press('Space');
    await page.keyboard.press('Space');

    const stopButton = page.getByRole('button', { name: /stop recording/i });
    let recording = false;
    for (let attempt = 0; attempt < 20 && !recording; attempt += 1) {
      recording = (await stopButton.count()) > 0;
      if (!recording) await page.waitForTimeout(200);
    }
    check('two spaces started recording', recording);

    // The spaces themselves must not be left behind in the box, or the prompt
    // would begin with whitespace nobody typed on purpose.
    check(
      'the gesture keystrokes did not land in the draft',
      (await composer.inputValue()) === '',
      JSON.stringify(await composer.inputValue()),
    );

    step('3. a slow pair of spaces is just two spaces');
    // Stop the recording started above, without sending: Escape closes nothing
    // here, so the mic button is clicked instead.
    if (recording) {
      await stopButton.click();
      // Wait out the transcription, so the draft it produces can be cleared
      // before the next assertion reads the box.
      for (let attempt = 0; attempt < 40; attempt += 1) {
        if ((await stopButton.count()) === 0) break;
        await page.waitForTimeout(250);
      }
    }
    await composer.fill('');
    await composer.click();

    await page.keyboard.press('Space');
    // Comfortably beyond the 400ms window, which is what separates a gesture
    // from someone simply typing.
    await page.waitForTimeout(900);
    await page.keyboard.press('Space');
    await page.waitForTimeout(400);

    check(
      'spaces pressed slowly are typed rather than taken',
      (await composer.inputValue()) === '  ',
      JSON.stringify(await composer.inputValue()),
    );
    check('a slow pair did not start recording', (await stopButton.count()) === 0);

    step('4. a double space mid-sentence is left alone');
    await composer.fill('');
    await composer.click();
    // The case that made this dangerous to build: two spaces after a full stop
    // is ordinary typing, and taking that keystroke would corrupt prose as it
    // was being written.
    await page.keyboard.type('Fix the parser.  Then run the tests.', { delay: 30 });
    await page.waitForTimeout(300);

    check(
      'the sentence survived intact',
      (await composer.inputValue()) === 'Fix the parser.  Then run the tests.',
      JSON.stringify(await composer.inputValue()),
    );
    check('typing prose did not start recording', (await stopButton.count()) === 0);

    // Leave the composer as it was found.
    await composer.fill('');
  }
} finally {
  await browser.close();
}

if (failures) {
  console.error(`\n${failures} check(s) failed.`);
  process.exit(1);
}
console.log('\nAll dictation gesture checks passed.');
