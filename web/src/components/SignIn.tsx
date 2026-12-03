import { useEffect, useState } from 'react';
import { Button, EmptyState, Spinner } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { api, tokenStore } from '../lib/api';
import { retryDelayWhileServerStarts, retryWhileServerStarts } from '../lib/serverWait';
import { needsExternalOpen } from '../lib/openExternal';
import loginBackdrop from '../assets/login-bg.webp';

/**
 * The photograph the Equal Work platform signs in against, so the two products
 * read as one family. Imported rather than written into the stylesheet so Vite
 * fingerprints it and the path survives the build.
 */
const backdropStyle = { backgroundImage: `url(${loginBackdrop})` };

/**
 * Sign in with Google. The button is an anchor: the provider answers with its
 * own page on its own origin, so this has to be a full-page navigation.
 */

// What the story panel says about the product, kept as data rather than
// inline JSX so the three lines read as a considered list rather than markup.
// Wording follows the project README rather than restating it verbatim.
const storyPoints = [
  'See what every agent is doing, across every session, at once.',
  'Open one, send a prompt, watch it stream — no terminal per session.',
  'jcode, Claude Code and Codex, side by side in one place.',
];

function GoogleMark() {
  return (
    <svg width="18" height="18" viewBox="0 0 48 48" aria-hidden="true" focusable="false">
      <path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z" />
      <path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z" />
      <path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z" />
      <path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z" />
    </svg>
  );
}

/**
 * Read the token the callback left in the URL fragment, and take it out of the
 * address bar.
 *
 * A fragment rather than a query parameter because it is never sent to a
 * server, never written to an access log and never carried in a Referer
 * header. It is still in the address bar and in history until it is cleared,
 * which is what `replaceState` below is for: the token is single-use for
 * signing in but long-lived for calling the API, so leaving it in a URL that
 * gets bookmarked or shared would hand over a session.
 */
export function consumeSSOToken(): string | null {
  const hash = window.location.hash;
  if (!hash.startsWith('#sso_token=')) return null;

  const token = decodeURIComponent(hash.slice('#sso_token='.length));
  window.history.replaceState(null, '', window.location.pathname + window.location.search);
  return token || null;
}

/** Read and clear an error the callback reported. */
function consumeSSOError(): string | null {
  const params = new URLSearchParams(window.location.search);
  const message = params.get('sso_error');
  if (!message) return null;

  params.delete('sso_error');
  const query = params.toString();
  window.history.replaceState(
    null,
    '',
    window.location.pathname + (query ? `?${query}` : '') + window.location.hash,
  );
  return message;
}

export function SignIn({ onReady }: { onReady: () => void }) {
  const status = useQuery({
    queryKey: ['bootstrap'],
    queryFn: api.bootstrapStatus,
    // Never served from cache. Signing out returns to this screen, and a stale
    // answer here decides what the screen offers.
    gcTime: 0,
    staleTime: 0,
    refetchOnMount: 'always',
    // Only the Windows app, while its own server starts (see serverWait.ts). Anywhere else the app-wide defaults stand.
    ...(needsExternalOpen() ? { retry: retryWhileServerStarts, retryDelay: retryDelayWhileServerStarts } : {}),
  });

  // Read once, on mount. Reading during render would clear the URL as a side
  // effect of rendering, which React may do more than once.
  const [error] = useState(consumeSSOError);
  const [signingIn, setSigningIn] = useState(false);

  useEffect(() => {
    const reset = (e: PageTransitionEvent) => e.persisted && setSigningIn(false);
    window.addEventListener('pageshow', reset);
    return () => window.removeEventListener('pageshow', reset);
  }, []);

  /**
   * A token in the fragment means we have just come back from the provider.
   *
   * Handled here rather than in App because this screen is what is mounted
   * when the callback lands: there is no session yet, so nothing else is on
   * screen to notice it.
   */
  useEffect(() => {
    const token = consumeSSOToken();
    if (token) {
      tokenStore.set(token);
      onReady();
    }
  }, [onReady]);

  if (status.isLoading) {
    return (
      <div className="flex h-screen items-center justify-center bg-bg">
        <Spinner size="md" label="Checking the Manager" />
      </div>
    );
  }

  if (status.isError) {
    return (
      /* The signed-out screens share one backdrop: the platform's sign-in
         photograph under a wash of the page colour. Used here and on the card
         below, and nowhere inside the app, where a photograph behind a
         transcript would fight the content for attention. */
      <div
        className="signin-backdrop relative flex h-screen items-center justify-center bg-bg p-6"
        style={backdropStyle}
      >
        <div className="relative">
          <EmptyState
            title="The Manager backend is not reachable"
            description="Start the Switchboard server, then reload this page."
            action={<Button onClick={() => status.refetch()}>Retry</Button>}
          />
        </div>
      </div>
    );
  }

  /**
   * Whether this Manager has an identity provider at all.
   *
   * Asked rather than assumed. A Manager without one is a local dev server or
   * a desktop app, and offering a button that redirects into an empty domain
   * would be a worse failure than saying plainly that there is nothing to sign
   * in with.
   */
  const ssoConfigured = status.data?.sso ?? false;

  return (
    /* The platform's sign-in photograph, so the Manager and the platform look
       like one product. The overlay in `.signin-backdrop::before` is the same
       diagonal wash the platform uses, which is what gives the translucent card
       something to sit on instead of open sky. */
    <div
      className="signin-backdrop relative flex h-screen items-center justify-center bg-bg p-6"
      style={backdropStyle}
    >
      {/* The two regions of the screen, laid out side by side over the one
          backdrop from `md` up. `relative` is not load-bearing here the way it
          is on `.signin-backdrop` — this div paints nothing of its own — but it
          keeps both regions above the overlay in the same stacking context. */}
      <div className="relative flex w-full max-w-4xl flex-col items-center gap-8 md:flex-row md:items-center md:justify-between md:gap-16">
        {/* Story panel: no card, sitting directly on the photograph the way the
            heading alone used to. It exists to answer the question the bare
            card never did — what this is signing you into, and why it exists
            as its own thing rather than a tab in something else. */}
        <div className="max-w-md text-center md:text-left">
          {/* The "Built for jcode" chip used to sit here. It was a label above
              the product name saying something the sentence below it already
              said, and it dated the screen: three runtimes are supported now,
              so naming one of them as the badge was both redundant and
              slightly wrong: the same staleness ran through the strapline and
              the bullets, which all named jcode as the runtime, so those were
              corrected with it. The heading is the first thing read now. */}
          <h1 className="text-2xl font-semibold tracking-tight text-fg md:text-3xl">
            Switchboard
          </h1>
          <p className="mt-2 text-sm text-fg-muted md:text-base">
            Speak to your whole organisation.
          </p>

          {/* The three-bullet version, shown from `md` up where there is room
              for it beside the card without pushing the button below the fold. */}
          <ul className="mt-5 hidden space-y-2.5 text-sm text-fg-muted md:block">
            {storyPoints.map((point) => (
              <li key={point} className="flex gap-2">
                <span className="mt-1.5 h-1 w-1 shrink-0 rounded-full bg-brand-400" />
                <span>{point}</span>
              </li>
            ))}
          </ul>

          {/* The one-line version, shown below `md` instead of the bullets so
              the card is still the first thing reached on a small screen. */}
          <p className="mt-3 text-xs text-fg-muted md:hidden">
            See every agent session, open one, and watch it stream — no terminal
            per session.
          </p>
        </div>

        {/* The library card, not a hand-rolled border. This is the canonical
            case for it: a discrete panel alone on an otherwise empty page,
            where the token shadow is what makes it sit on the surface rather
            than be cut out of it. `relative` lifts it above the overlay. */}
        <div className="card relative w-full max-w-sm space-y-4 p-6">
          <div className="space-y-1">
            {/* The full wordmark already sits in the story panel above (or, on
                a small screen, the strap line right above this card), so the
                card itself only needs the small label that ties the two
                together for whoever scrolled straight past it. */}
            <p className="text-xs font-medium uppercase tracking-wide text-fg-muted">
              Switchboard — speak to your whole organisation
            </p>
            <h2 className="text-lg font-semibold text-fg">Sign in to continue</h2>
          </div>

          {ssoConfigured ? (
            <>
              <a
                href={api.ssoStartUrl()}
                aria-disabled={signingIn || undefined}
                onClick={(e) => {
                  if (signingIn) e.preventDefault();
                  else setSigningIn(true);
                }}
                className={`flex w-full items-center justify-center gap-3 rounded-md border border-fg-muted/60 bg-bg px-4 py-2.5 text-sm font-medium text-fg transition-colors hover:bg-bg-subtle focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-brand-500 ${
                  signingIn ? 'pointer-events-none opacity-70' : ''
                }`}
              >
                {signingIn ? <Spinner size="sm" label="Redirecting to Google" /> : <GoogleMark />}
                {signingIn ? 'Redirecting…' : 'Sign in with Google'}
              </a>

              <p className="text-xs text-fg-muted">
                Only approved Google accounts can sign in. There is no separate
                password for Switchboard.
              </p>
            </>
          ) : (
            <p className="text-xs text-fg-muted" data-testid="signin-not-configured">
              Sign-in is not configured on this server. Set the Google sign-in
              environment variables, or run Switchboard on localhost. See
              docs/DEPLOYMENT.md.
            </p>
          )}

          {error && (
            <p className="rounded-md border border-danger/40 px-3 py-2 text-sm text-danger" role="alert">
              {error}
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
