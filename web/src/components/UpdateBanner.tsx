import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { Button, InlineBanner, UIcon } from '@equal-work/ui';
import { api } from '../lib/api';

/**
 * Tells the user when the app they are running is behind.
 *
 * Only the two states worth interrupting for reach here. "Unsupported" is
 * handled by the native shell before a window exists, because an app that must
 * not run should not first render a transcript; and "current" has nothing to
 * say, which is the state almost everyone is in almost always.
 *
 * The difference between the two shown here is what the user is expected to do:
 *
 *   outdated    a newer build exists. Informational, dismissed permanently for
 *               that version, because nagging about an optional update is how
 *               people learn to ignore banners.
 *   deprecated  still works, but the server no longer fully supports it. Also
 *               dismissible, since taking the app away over it would be worse
 *               than the risk, but it says so in warning colour and it comes
 *               back on the next launch.
 */
const DISMISSED_KEY = 'jcode-manager.dismissed-update';

/** The running build, injected by Vite from package.json at build time. */
const APP_VERSION = import.meta.env.VITE_APP_VERSION ?? '';

export function UpdateBanner() {
  const [dismissed, setDismissed] = useState<string | null>(() => {
    try {
      return window.localStorage.getItem(DISMISSED_KEY);
    } catch {
      return null;
    }
  });

  const check = useQuery({
    queryKey: ['app-version', APP_VERSION],
    queryFn: () => api.appVersion(APP_VERSION),
    // A version does not change while the app is open, and this must never be
    // a reason for traffic: one ask per launch.
    staleTime: Infinity,
    // A Manager too old to know the endpoint answers 404, which is a perfectly
    // good "nothing to report" and not worth retrying.
    retry: false,
  });

  const status = check.data?.status;
  const latest = check.data?.latest ?? '';

  // Dismissal is per version, so the next release is announced even though the
  // previous one was waved away.
  useEffect(() => {
    if (status === 'current' && dismissed) {
      try {
        window.localStorage.removeItem(DISMISSED_KEY);
      } catch {
        /* storage refused; the banner simply reappears */
      }
      setDismissed(null);
    }
  }, [status, dismissed]);

  if (status !== 'outdated' && status !== 'deprecated') return null;
  if (dismissed && dismissed === latest) return null;

  const dismiss = () => {
    try {
      window.localStorage.setItem(DISMISSED_KEY, latest);
    } catch {
      /* private browsing: the dismissal lasts for this session only */
    }
    setDismissed(latest);
  };

  return (
    <InlineBanner
      className="mx-[6px] mt-[6px] shrink-0"
      /* InlineBanner has no tone of its own, so the difference between "a new
         build exists" and "this one is no longer supported" is carried by the
         icon. A warning triangle and an information circle are distinguishable
         at a glance in a way two identical strips are not. */
      icon={
        <UIcon
          name={
            status === 'deprecated' ? 'solar:danger-triangle-bold' : 'solar:info-circle-bold'
          }
          size={15}
          className={status === 'deprecated' ? 'text-warning' : 'text-fg-muted'}
          aria-hidden
        />
      }
      message={
        check.data?.message ??
        (status === 'deprecated'
          ? 'This version of Switchboard is no longer fully supported.'
          : `Switchboard ${latest} is available.`)
      }
      action={
        <span className="flex items-center gap-1">
          {check.data?.downloadUrl && (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => window.open(check.data?.downloadUrl, '_blank', 'noopener')}
            >
              Get it
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={dismiss}>
            Dismiss
          </Button>
        </span>
      }
    />
  );
}
