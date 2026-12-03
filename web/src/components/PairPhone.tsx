import { Button, Spinner, UIcon } from '@equal-work/ui';
import { useEffect, useState } from 'react';
import { api, tokenStore } from '../lib/api';
import { canScan, parsePairLink, scanQr } from '../lib/scanPair';

/**
 * On a phone: pair with the Mac. Scanning the QR in Preferences → Phone opens
 * this page with a one-time code in the link (#pair=…), so pairing is one tap.
 * The code can also be typed. The token it returns is this phone's alone; the
 * Mac can unpair it at any time.
 */
export function PairPhone({ onPaired }: { onPaired: () => void }) {
  const fromLink = typeof window !== 'undefined' ? new URLSearchParams(window.location.hash.slice(1)).get('pair') ?? '' : '';
  const [code, setCode] = useState(fromLink);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const pair = async (c: string) => {
    setBusy(true);
    setError('');
    try {
      const name = /iphone|ipad/i.test(navigator.userAgent) ? 'iPhone' : /android/i.test(navigator.userAgent) ? 'Android phone' : 'Phone';
      const r = await api.devicePair(c.trim(), name);
      tokenStore.set(r.token);
      // The code is spent: keep it out of the address bar and history.
      window.history.replaceState(null, '', window.location.pathname);
      onPaired();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not pair');
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => {
    if (fromLink) void pair(fromLink);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return (
    <div className="flex min-h-screen items-center justify-center p-6 pb-[var(--inset-bottom)] pt-[var(--inset-top)]">
      <div className="w-full max-w-sm space-y-5 text-center" data-testid="pair-phone">
        <img src="/icon-192.png" alt="" className="mx-auto h-16 w-16 rounded-2xl shadow" />
        <div>
          <h1 className="text-xl font-semibold text-fg">Pair this phone</h1>
          <p className="mt-1.5 text-[14px] leading-relaxed text-fg-muted">
            On your Mac, open Switchboard → Preferences → Phone, and scan the code {canScan() ? 'with the button below' : "with this phone's camera"}.
          </p>
        </div>
        {busy ? (
          <Spinner size="md" label="Pairing" />
        ) : (
          <form
            className="space-y-3"
            onSubmit={(e) => {
              e.preventDefault();
              if (code.trim()) void pair(code);
            }}
          >
            {canScan() && (
              <Button
                type="button"
                variant="primary"
                className="w-full"
                data-testid="pair-scan"
                onClick={async () => {
                  setError('');
                  try {
                    const text = await scanQr();
                    if (!text) return;
                    // The QR holds the link; a typed or pasted code works too.
                    const c = parsePairLink(text)?.code ?? text.trim();
                    setCode(c);
                    void pair(c);
                  } catch (e) {
                    setError(e instanceof Error ? e.message : 'Could not open the camera.');
                  }
                }}
              >
                <UIcon name="solar:qr-code-linear" size={18} aria-hidden />
                Scan QR code
              </Button>
            )}
            <input
              value={code}
              onChange={(e) => setCode(e.target.value)}
              placeholder="Or type the code shown on the Mac"
              aria-label="Pairing code"
              autoCapitalize="off"
              autoCorrect="off"
              className="w-full rounded-xl border border-border/70 bg-bg px-4 py-3 text-center font-mono text-[15px] text-fg placeholder:font-sans placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
            />
            <Button type="submit" variant="primary" className="w-full" disabled={!code.trim()}>
              Pair
            </Button>
          </form>
        )}
        {error && (
          <p className="flex items-center justify-center gap-1.5 text-[13px] text-danger" role="alert">
            <UIcon name="solar:danger-triangle-linear" size={15} aria-hidden />
            {error}
          </p>
        )}
        <p className="text-[12px] text-fg-subtle">The phone and the Mac need to be on the same Wi-Fi (or Tailscale).</p>
      </div>
    </div>
  );
}
