/**
 * Sign a checking browser in.
 *
 * Twenty-two scripts used to have their own copy of "fill the name box, click
 * create administrator". When sign-in became an email and a password, every one
 * of them broke in the same way, which is the argument for having this in one
 * place. It has now changed a second time, and this file absorbed it alone.
 *
 * Sign-in is Google through Cognito, which a headless check cannot drive: it
 * would mean automating a real Google login, with a real password and a real
 * second factor, against the company's production directory. That is not a
 * thing to put in a test script.
 *
 * So the checks skip the screen the way the desktop app does — they mint a
 * token directly against the Manager they are checking, and put it where the
 * app looks for one. The browser then starts at the dashboard.
 *
 * What this costs, stated plainly: these checks no longer exercise the sign-in
 * screen. Its behaviour is covered by unit tests in `src/App.test.tsx` and by
 * the Go tests in `backend/internal/api/sso_test.go`, which drive the whole
 * callback flow against a fake provider. What they cannot cover is the real
 * redirect to Cognito, which needs a person and a browser.
 */

/** The dashboard, by any of the shapes it can take. */
const DASHBOARD = '[data-project-bucket], [role="listitem"], main';

/**
 * Where the app keeps its bearer token. One name, so a rename cannot leave the
 * checks quietly signing in to nothing.
 */
const TOKEN_KEY = 'jcode-manager.token';

/**
 * Get a token for the Manager under test.
 *
 * `JCM_TOKEN` is used when set, which is how these run against a deployment
 * that has real accounts. Otherwise the bootstrap endpoint is claimed, which
 * works exactly once per database and is the normal path for a check running
 * against a fresh local server.
 */
export async function tokenFor(base, { name = 'browser-check' } = {}) {
  if (process.env.JCM_TOKEN) return process.env.JCM_TOKEN;

  const response = await fetch(`${base}/api/v1/bootstrap`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  });
  if (!response.ok) {
    const detail = await response.text().catch(() => '');
    throw new Error(
      `Could not claim this Manager (${response.status}). It already has an account, ` +
        `so pass a token instead:\n` +
        `  cd backend && go run ./cmd/token -rotate NAME\n` +
        `  JCM_TOKEN=... node scripts/<check>.mjs\n${detail}`,
    );
  }
  const body = await response.json();
  return body.token;
}

/**
 * Put the browser past the sign-in screen.
 *
 * The token is written before the first navigation, because the app reads it
 * during its first render: setting it afterwards would leave the sign-in screen
 * up until something forced a reload.
 */
export async function signIn(page, { base, name = 'browser-check' } = {}) {
  const origin = base ?? new URL(page.url()).origin;
  const token = await tokenFor(origin, { name });

  await page.addInitScript(
    ([key, value]) => window.localStorage.setItem(key, value),
    [TOKEN_KEY, token],
  );
  // A reload so the init script runs against a page that is already on the
  // right origin: localStorage is per-origin, and writing it on about:blank
  // would put the token somewhere the app never looks.
  await page.goto(origin, { waitUntil: 'domcontentloaded' });

  await page.waitForSelector(DASHBOARD, { timeout: 30000 });
  return token;
}
