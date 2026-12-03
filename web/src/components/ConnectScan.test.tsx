/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Connect } from './Connect';
import { clearServerUrl, resetShellCache, storedServerUrl } from '../lib/server';
import { parsePairLink } from '../lib/scanPair';
import { tokenStore } from '../lib/api';

// The phone app pairs by scanning the QR code the Mac shows: one scan gives
// the Mac's address and a one-time code, so it connects, pairs and signs in.

const scanned = { content: 'http://192.168.1.20:7788/#pair=abc123def' };
const plugin = {
  Format: { QRCode: 'QR_CODE' },
  checkPermissions: vi.fn(async () => 'granted'),
  requestPermissions: vi.fn(async () => 'granted'),
  scan: vi.fn(async () => scanned),
};
vi.mock('@tauri-apps/plugin-barcode-scanner', () => plugin);

function enterShell(kind: 'desktop' | 'android'): void {
  (window as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__ = {};
  Object.defineProperty(navigator, 'userAgent', {
    configurable: true,
    value: kind === 'android' ? 'Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36' : 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)',
  });
  resetShellCache();
}

beforeEach(() => enterShell('android'));
afterEach(() => {
  delete (window as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__;
  resetShellCache();
  clearServerUrl();
  tokenStore.clear();
  vi.unstubAllGlobals();
  plugin.scan.mockImplementation(async () => scanned);
  plugin.checkPermissions.mockImplementation(async () => 'granted');
});

describe('parsePairLink', () => {
  it('reads the address and code from the Mac’s QR link', () => {
    expect(parsePairLink('http://192.168.1.20:7788/#pair=abc')).toEqual({ server: 'http://192.168.1.20:7788', code: 'abc' });
    expect(parsePairLink('https://mac.tail1.ts.net/#pair=x9')).toEqual({ server: 'https://mac.tail1.ts.net', code: 'x9' });
    expect(parsePairLink('http://192.168.1.20:7788/')).toBeNull();
    expect(parsePairLink('hello')).toBeNull();
    expect(parsePairLink('')).toBeNull();
  });
});

describe('Connect: scan to pair', () => {
  it('scans, connects to the Mac, pairs and signs in, in one step', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url: String(url), body: init?.body as string | undefined });
      if (String(url).endsWith('/api/v1/health')) return new Response(JSON.stringify({ status: 'ok', version: '0.1.118' }), { status: 200 });
      if (String(url).endsWith('/devices/pair')) return new Response(JSON.stringify({ token: 'phone-token' }), { status: 200 });
      return new Response('{}', { status: 404 });
    }));
    const onConnected = vi.fn();
    render(<Connect onConnected={onConnected} />);
    fireEvent.click(screen.getByTestId('scan-qr'));
    await waitFor(() => expect(onConnected).toHaveBeenCalled());
    expect(storedServerUrl()).toBe('http://192.168.1.20:7788');
    expect(tokenStore.get()).toBe('phone-token');
    const pair = calls.find((c) => c.url.endsWith('/devices/pair'));
    expect(pair?.url).toBe('http://192.168.1.20:7788/api/v1/devices/pair');
    expect(JSON.parse(pair!.body!)).toMatchObject({ code: 'abc123def', name: 'Android phone' });
  });

  it('says so when the code is not a Switchboard pairing code', async () => {
    plugin.scan.mockImplementation(async () => ({ content: 'https://example.com/menu' }));
    render(<Connect onConnected={() => {}} />);
    fireEvent.click(screen.getByTestId('scan-qr'));
    expect((await screen.findByRole('alert')).textContent).toContain('not a Switchboard pairing code');
  });

  it('asks for the camera, and explains when it is refused', async () => {
    plugin.checkPermissions.mockImplementation(async () => 'prompt');
    plugin.requestPermissions.mockImplementation(async () => 'denied');
    render(<Connect onConnected={() => {}} />);
    fireEvent.click(screen.getByTestId('scan-qr'));
    expect((await screen.findByRole('alert')).textContent).toContain('Camera access is needed');
  });

  it('is only on the phone: the desktop app has no scanner', () => {
    enterShell('desktop');
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 500 })));
    render(<Connect onConnected={() => {}} />);
    expect(screen.queryByTestId('scan-qr')).toBeNull();
  });
});
