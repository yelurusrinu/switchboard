import { detectShell } from './server';

/*
 * Scanning the Mac's pairing QR code with the phone's camera (the Android
 * app). The code holds "http://<mac>:<port>/#pair=<code>": the Manager's
 * address and a one-time pairing code, so one scan connects and pairs.
 */

export type PairLink = { server: string; code: string };

/** Read "http://host:port/#pair=CODE" (or a bare code) from a scan. */
export function parsePairLink(text: string): PairLink | null {
  const raw = text.trim();
  if (!raw) return null;
  try {
    const u = new URL(raw);
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return null;
    const code = new URLSearchParams(u.hash.slice(1)).get('pair') ?? '';
    if (!code) return null;
    // Keep a relay's /r/<id> path: the Mac is reached through it. A plain
    // address has no path, and trailing slashes are not part of it.
    const path = u.pathname.replace(/\/+$/, '');
    return { server: `${u.protocol}//${u.host}${/^\/r\/[0-9a-f]{32}$/.test(path) ? path : ''}`, code };
  } catch {
    return null;
  }
}

/** True where the in-app camera scanner exists (the phone app). */
export function canScan(): boolean {
  return detectShell() === 'android';
}

/**
 * Open the camera and return what the QR code says, or null when cancelled.
 * Asks for camera permission the first time.
 */
export async function scanQr(): Promise<string | null> {
  const s = await import('@tauri-apps/plugin-barcode-scanner');
  let perm = await s.checkPermissions();
  if (perm !== 'granted') perm = await s.requestPermissions();
  if (perm !== 'granted') throw new Error('Camera access is needed to scan. Allow it in the phone’s settings, or type the address and code.');
  try {
    const r = await s.scan({ formats: [s.Format.QRCode], windowed: false });
    return r?.content ?? null;
  } catch (e) {
    const msg = e instanceof Error ? e.message : String(e);
    if (/cancel/i.test(msg)) return null;
    throw e;
  }
}
