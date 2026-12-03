import { useEffect, useState } from 'react';
import { Button, Input, Spinner, UIcon } from '@equal-work/ui';
import { api, tokenStore } from '../lib/api';
import { canScan, parsePairLink, scanQr } from '../lib/scanPair';
import {
  DESKTOP_DEFAULT,
  detectShell,
  normalizeServerUrl,
  probeServer,
  setServerUrl,
  storedServerUrl,
} from '../lib/server';

/**
 * Tell the app where the Manager is.
 *
 * Only the packaged apps ever see this. A browser is already talking to the
 * Manager that served it, so asking would be asking a question whose answer is
 * on screen.
 *
 * It sits before the sign-in screen because it answers a strictly earlier
 * question. Without it, an unreachable Manager surfaces as a failed sign-in, and
 * the natural response is to doubt the password rather than the address, which
 * is the wrong thing to spend attention on.
 *
 * The address is checked before it is stored. `/api/v1/health` is the only
 * unauthenticated endpoint, which makes it the one thing that can tell "nothing
 * is there" apart from "you are not signed in", and a router or a printer that
 * answers 200 with some HTML is rejected rather than accepted as a Manager.
 */

export function Connect({ onConnected }: { onConnected: () => void }) {
  const shell = detectShell();
  const [value, setValue] = useState(
    () => storedServerUrl() ?? (shell === 'desktop' ? DESKTOP_DEFAULT : ''),
  );
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // On the phone: scan the QR code the Mac shows (Preferences → Phone). It
  // holds the Mac's address and a one-time pairing code, so one scan
  // connects, pairs and signs in.
  const scan = async () => {
    setError(null);
    let text: string | null;
    try {
      text = await scanQr();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not open the camera.');
      return;
    }
    if (!text) return;
    const link = parsePairLink(text);
    if (!link) {
      setError('That is not a Switchboard pairing code. On your Mac: Switchboard → Preferences → Phone → Pair a phone.');
      return;
    }
    setValue(link.server);
    setChecking(true);
    const result = await probeServer(link.server);
    if (!result.ok) {
      setChecking(false);
      setError(`${result.error} The phone and the Mac need to be on the same Wi-Fi (or Tailscale).`);
      return;
    }
    setServerUrl(link.server);
    try {
      const name = /android/i.test(navigator.userAgent) ? 'Android phone' : 'Phone';
      const r = await api.devicePair(link.code, name);
      tokenStore.set(r.token);
    } catch (e) {
      setChecking(false);
      setError(e instanceof Error ? `${e.message} Show a new code on the Mac and scan again.` : 'Could not pair.');
      return;
    }
    setChecking(false);
    onConnected();
  };

  /**
   * The desktop app tries its own Manager before showing anything.
   *
   * It starts the server beside itself, so in the ordinary case the address is
   * known and a form asking for it would be a question the app could have
   * answered. The form still exists for when that fails, or when someone points
   * the desktop app at another machine.
   */
  useEffect(() => {
    if (shell !== 'desktop' || storedServerUrl()) return;
    let cancelled = false;
    setChecking(true);
    void (async () => {
      // The sidecar may still be binding its port when the window appears, so a
      // single immediate probe would fail on a cold start and drop a working
      // install onto an error screen. Retry briefly before giving up.
      for (let attempt = 0; attempt < 10 && !cancelled; attempt += 1) {
        const result = await probeServer(DESKTOP_DEFAULT, 1500);
        if (cancelled) return;
        if (result.ok) {
          setServerUrl(DESKTOP_DEFAULT);
          onConnected();
          return;
        }
        await new Promise((resolve) => setTimeout(resolve, 500));
      }
      if (!cancelled) {
        setChecking(false);
        setError('The Manager did not start. Enter the address of one that is running.');
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [shell, onConnected]);

  const submit = async () => {
    const base = normalizeServerUrl(value);
    if (!base) {
      setError('That is not an address. Try something like 192.168.1.20:7777.');
      return;
    }
    setChecking(true);
    setError(null);
    const result = await probeServer(base);
    setChecking(false);
    if (!result.ok) {
      setError(result.error);
      return;
    }
    setServerUrl(base);
    onConnected();
  };

  if (checking && shell === 'desktop' && !error) {
    return (
      <div className="page-hero flex h-screen items-center justify-center bg-bg">
        <Spinner size="md" label="Starting the Manager" />
      </div>
    );
  }

  return (
    <div className="page-hero flex min-h-screen items-center justify-center bg-bg p-6">
      <form
        className="card w-full max-w-sm space-y-4 p-6"
        onSubmit={(event) => {
          event.preventDefault();
          if (!checking) void submit();
        }}
      >
        <div>
          <h1 className="text-lg font-semibold text-fg">Connect to a Manager</h1>
          <p className="mt-1 text-sm text-fg-muted">
            {/* Said plainly, because the alternative is someone waiting for an
                app that was never going to find a server on the phone. jcode
                runs on a computer, so this app is a window onto one. */}
            jcode runs on your computer, so this app connects to the Manager
            there. Both devices need to be on the same network.
          </p>
        </div>

        {canScan() && (
          <>
            <Button type="button" className="w-full" onClick={() => void scan()} disabled={checking} data-testid="scan-qr">
              <UIcon name="solar:qr-code-linear" size={18} aria-hidden />
              {checking ? 'Connecting…' : 'Scan QR code'}
            </Button>
            <p className="text-center text-xs text-fg-subtle">
              On your Mac: Switchboard → Preferences → Phone → Pair a phone. Or enter the address below.
            </p>
          </>
        )}

        <label className="block space-y-1">
          <span className="text-xs text-fg-muted">Manager address</span>
          <Input
            value={value}
            onChange={(event) => setValue(event.target.value)}
            placeholder="192.168.1.20:7777"
            aria-label="Manager address"
            // A phone keyboard defaults to autocapitalising and autocorrecting,
            // which turns a hostname into a proper noun and a wrong address.
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            inputMode="url"
            autoFocus={!canScan()}
          />
        </label>

        {error && (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        )}

        <Button type="submit" className="w-full" disabled={checking || !value.trim()}>
          {checking ? 'Checking…' : 'Connect'}
        </Button>

        <p className="text-xs text-fg-subtle">
          {/* The address is not discoverable from the phone, and the Manager
              binds to loopback by default, so it is not merely unknown, it is
              unreachable until it is told to listen wider. Naming the flag is
              the difference between a solvable problem and a dead end. */}
          Start the Manager with <code>-addr 0.0.0.0:7777</code> so it accepts
          connections from your network, then use your computer's IP address.
        </p>
      </form>
    </div>
  );
}
