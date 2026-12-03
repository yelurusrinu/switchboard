import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PhoneUpdater } from './PhoneUpdater';
import { resetShellCache } from '../lib/server';
import { vouchWhenRunning } from '../lib/phoneUpdate';

/**
 * The phone app's "new screens are ready" card.
 *
 * The native side does the real work (signatures, hashes, the swap), and is
 * checked on a device. What belongs here is the page's behaviour around it:
 * stay silent unless there is something to say, never ask to switch to
 * something that is not verified yet, and vouch for the running screens only
 * after they have actually run for a while.
 */

type Status = Partial<{
  phase: string;
  version: string;
  pending: string;
  active: string;
  message: string;
  progress: number;
}>;

function fakeNative(status: Status) {
  const native = {
    status: vi.fn(() => JSON.stringify({ phase: 'idle', version: '', pending: '', active: '', message: '', progress: 0, ...status })),
    check: vi.fn(),
    confirm: vi.fn(),
    apply: vi.fn(),
  };
  (window as unknown as { DispatchNative: unknown }).DispatchNative = native;
  (window as unknown as { __TAURI_INTERNALS__: unknown }).__TAURI_INTERNALS__ = {};
  Object.defineProperty(navigator, 'userAgent', { value: 'Mozilla/5.0 (Linux; Android 14)', configurable: true });
  window.localStorage.setItem('jcode-manager.server', 'http://192.168.1.20:7777');
  resetShellCache();
  return native;
}

beforeEach(() => {
  vi.useFakeTimers();
  window.localStorage.clear();
});

afterEach(() => {
  vi.useRealTimers();
  delete (window as unknown as { DispatchNative?: unknown }).DispatchNative;
  delete (window as unknown as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__;
  resetShellCache();
});

describe('new screens for the phone app', () => {
  it('shows nothing, and asks nothing, outside the Android app', () => {
    resetShellCache();
    render(<PhoneUpdater />);
    expect(screen.queryByTestId('phone-updater')).toBeNull();
  });

  it('asks the shell to look at the paired Mac when the app opens, and says nothing when there is nothing new', () => {
    const native = fakeNative({ phase: 'current' });
    render(<PhoneUpdater />);
    expect(native.check).toHaveBeenCalledTimes(1);
    expect(native.check.mock.calls[0][0]).toBe('http://192.168.1.20:7777');
    expect(screen.queryByTestId('phone-updater')).toBeNull();
  });

  it('shows progress while it downloads, with no button to switch to something unverified', () => {
    fakeNative({ phase: 'downloading', version: '0.1.164', progress: 0.4 });
    render(<PhoneUpdater />);
    expect(screen.getByTestId('phone-updater').textContent).toContain('Getting 0.1.164');
    expect(screen.getByTestId('phone-updater').textContent).toContain('40%');
    expect(screen.queryByTestId('phone-update-apply')).toBeNull();
  });

  it('offers Restart now once a verified bundle is waiting, and Restart now asks the shell to switch', async () => {
    const native = fakeNative({ phase: 'ready', version: '0.1.164', pending: '0.1.164' });
    vi.useRealTimers();
    render(<PhoneUpdater />);
    expect(screen.getByTestId('phone-updater').textContent).toContain('0.1.164 is ready');
    await userEvent.click(screen.getByTestId('phone-update-apply'));
    expect(native.apply).toHaveBeenCalledTimes(1);
  });

  it('Later hides the card for that version', async () => {
    fakeNative({ phase: 'ready', version: '0.1.165', pending: '0.1.165' });
    vi.useRealTimers();
    render(<PhoneUpdater />);
    await userEvent.click(screen.getByRole('button', { name: 'Later' }));
    expect(screen.queryByTestId('phone-updater')).toBeNull();
  });

  it('vouches for the running screens only after they have run for a few seconds', () => {
    const native = fakeNative({ phase: 'current', active: '0.1.164' });
    vouchWhenRunning();
    act(() => {
      vi.advanceTimersByTime(3_000);
    });
    expect(native.confirm).not.toHaveBeenCalled();
    act(() => {
      vi.advanceTimersByTime(4_000);
    });
    expect(native.confirm).toHaveBeenCalledTimes(1);
  });

  it('a page that is torn down before then never vouches, and nothing happens outside the app', () => {
    const native = fakeNative({ phase: 'current', active: '0.1.164' });
    vouchWhenRunning()();
    act(() => {
      vi.advanceTimersByTime(60_000);
    });
    expect(native.confirm).not.toHaveBeenCalled();
    delete (window as unknown as { DispatchNative?: unknown }).DispatchNative;
    resetShellCache();
    expect(() => vouchWhenRunning()()).not.toThrow();
  });

  it('says so when new screens were refused for safety, but stays quiet about a sleeping Mac', () => {
    fakeNative({ phase: 'error', message: 'The new screens are not signed by your Mac\'s release key: not installed' });
    const { unmount } = render(<PhoneUpdater />);
    expect(screen.getByTestId('phone-updater').textContent).toContain('refused');
    unmount();
    fakeNative({ phase: 'error', message: 'Failed to connect to /192.168.1.20:7777' });
    render(<PhoneUpdater />);
    expect(screen.queryByTestId('phone-updater')).toBeNull();
  });

  it('tells the user when the new screens need a newer app, instead of failing quietly', () => {
    fakeNative({ phase: 'needs-apk', version: '0.2.0' });
    render(<PhoneUpdater />);
    expect(screen.getByTestId('phone-updater').textContent).toContain('needs a new app');
    expect(screen.queryByTestId('phone-update-apply')).toBeNull();
  });
});
