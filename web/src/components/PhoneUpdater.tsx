import { useEffect, useRef, useState } from 'react';
import { Button, UIcon } from '@equal-work/ui';
import {
  applyPhoneUpdate,
  checkForPhoneUpdate,
  phoneUpdateAvailable,
  phoneUpdateStatus,
  type PhoneUpdateStatus,
} from '../lib/phoneUpdate';

/** How often a running app asks the Mac again. */
const RECHECK_MS = 30 * 60_000;

let laterFor: string | null = null;

/**
 * New screens for the phone app, from the Mac it is paired with.
 *
 * Checks when the app opens and every half hour while it is open. A new set
 * downloads in the background, is checked against the Mac's signature, and
 * then waits: "Restart now" switches at once, and otherwise it switches the
 * next time the app starts. Shown only inside the Android app.
 */
export function PhoneUpdater() {
  const [st, setSt] = useState<PhoneUpdateStatus | null>(null);
  const [later, setLater] = useState<string | null>(laterFor);
  const polling = useRef<number | null>(null);

  useEffect(() => {
    if (!phoneUpdateAvailable()) return;
    const look = () => {
      checkForPhoneUpdate();
      setSt(phoneUpdateStatus());
    };
    look();
    const again = window.setInterval(look, RECHECK_MS);
    const visible = () => {
      if (document.visibilityState === 'visible') look();
    };
    document.addEventListener('visibilitychange', visible);
    // Progress needs a closer look while a download is running.
    polling.current = window.setInterval(() => setSt(phoneUpdateStatus()), 1_000);
    return () => {
      window.clearInterval(again);
      if (polling.current) window.clearInterval(polling.current);
      document.removeEventListener('visibilitychange', visible);
    };
  }, []);

  useEffect(() => {
    laterFor = later;
  }, [later]);

  if (!st) return null;
  const waiting = st.pending || (st.phase === 'ready' ? st.version : '');
  const downloading = st.phase === 'downloading';
  // Errors are mostly "the Mac was asleep": not worth a card. A refusal for
  // safety (bad signature, hash) is, because it means something is wrong.
  const refused = st.phase === 'error' && /not installed|not signed|signed/i.test(st.message);
  const needsApk = st.phase === 'needs-apk';

  if (!waiting && !downloading && !refused && !needsApk) return null;
  if (waiting && later === waiting) return null;
  if (needsApk && later === `apk:${st.version}`) return null;

  return (
    <div
      className="mx-[6px] mt-[calc(6px+var(--inset-top))] flex shrink-0 items-start gap-2 rounded-xl border border-brand-500/40 bg-bg-elevated/95 p-3 text-fg"
      role="status"
      data-testid="phone-updater"
    >
      <UIcon
        name={refused ? 'solar:danger-triangle-bold' : 'solar:download-square-bold-duotone'}
        size={18}
        className={refused ? 'mt-0.5 shrink-0 text-warning' : 'mt-0.5 shrink-0 text-brand-400'}
        aria-hidden
      />
      <div className="min-w-0 flex-1">
        <p className="text-[13px] font-semibold">
          {refused
            ? 'New screens were refused'
            : needsApk
              ? `Switchboard ${st.version} needs a new app`
              : downloading
                ? `Getting ${st.version}`
                : `Switchboard ${waiting} is ready`}
        </p>
        <p className="mb-2 text-[12px] leading-snug text-fg-muted">
          {refused
            ? st.message
            : needsApk
              ? 'This one is too old to run the new screens. Ask for a new APK.'
              : downloading
                ? `${Math.round(st.progress * 100)}%`
                : 'It starts the next time you open the app, or now.'}
        </p>
        {waiting && !downloading && (
          <div className="flex items-center gap-2">
            <Button size="sm" variant="primary" onClick={applyPhoneUpdate} data-testid="phone-update-apply">
              Restart now
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setLater(waiting)}>
              Later
            </Button>
          </div>
        )}
        {needsApk && (
          <Button size="sm" variant="ghost" onClick={() => setLater(`apk:${st.version}`)}>
            Dismiss
          </Button>
        )}
      </div>
    </div>
  );
}
