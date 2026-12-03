import { useEffect, useState } from 'react';
import { Button, EmptyState, Spinner, UIcon } from '@equal-work/ui';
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
 * Sign in with Google.
 *
 * This screen used to hold an email and password form with a "create account"
 * tab beside it. That is gone. The Manager no longer keeps credentials of its
 * own: identity comes from the company's Cognito pool through Google, and who
 * may enter is decided by the email domain on a verified token rather than by
 * whoever reaches the port first.
 *
 * What that removes is worth naming, because it is most of the reason:
 *
 *   a second password to choose, store and rotate
 *   a "sign-ups are open" setting that was one wrong click from a public
 *   instance anyone could enrol themselves into
 *   a first-account race, where the first person to load the page on a fresh
 *   deployment became its administrator
 *   password resets, lockout counters and their support burden
 *
 * The button is a link, not a fetch. The provider answers with its own HTML
 * page on its own origin and sets its own cookies, neither of which is
 * possible from XHR, so this is a full-page navigation out and back.
 *
 * The backdrop and the story panel are unchanged: the question "what am I
 * signing into" is the same question regardless of how the answer is proved.
 */

// What the story panel says about the product, kept as data rather than
// inline JSX so the three lines read as a considered list rather than markup.
// Wording follows the project README rather than restating it verbatim.
const storyPoints = [
  'See what every agent is doing, across every session, at once.',
  'Open one, send a prompt, watch it stream — no terminal per session.',
  'jcode, Claude Code and Codex, side by side in one place.',
];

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
            A web control center for the coding agent sessions running on your
            machine.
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
            <p className="text-[11px] font-medium uppercase tracking-wide text-fg-subtle">
              Switchboard
            </p>
            <h2 className="text-lg font-semibold text-fg">Sign in to continue</h2>
          </div>

          {ssoConfigured ? (
            <>
              {/*
                An anchor, not a button with an onClick.

                The provider serves its own HTML page on its own origin and
                sets its own cookies, so this has to be a real navigation. As
                an anchor it also behaves like one: middle-click, right-click,
                and the status bar all work, and it survives JavaScript failing
                to load, which a button does not.

                `setSigningIn` only changes the label. The page is leaving.
              */}
              <a
                href={api.ssoStartUrl()}
                onClick={() => setSigningIn(true)}
                className="btn-elevated-primary flex w-full items-center justify-center gap-2 rounded-md bg-brand-500 px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-brand-600 active:bg-brand-700"
              >
                <UIcon name="solar:login-3-bold-duotone" size={18} aria-hidden />
                {signingIn ? 'Redirecting…' : 'Continue with Google'}
              </a>

              {/*
                Say who may sign in, before the attempt rather than after.

                Someone with a personal Google account will otherwise complete
                the whole round trip, be refused, and have no way to tell
                whether they used the wrong account or the tool is broken.
              */}
              <p className="text-xs text-fg-muted">
                Use your Equal account. Sign-in is handled by the company
                directory, so there is no separate password for this tool.
              </p>
            </>
          ) : (
            // No provider configured. Better to say so than to offer a button
            // that redirects into nothing.
            <p className="text-xs text-fg-muted">
              This Manager has no sign-in provider configured. Run it on
              localhost for local use, or set the identity provider environment
              variables to serve it on a network. See docs/DEPLOYMENT.md.
            </p>
          )}

          {error && (
            <p className="text-xs text-danger" role="alert">
              {error}
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
