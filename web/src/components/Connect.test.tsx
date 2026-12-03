import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Connect } from './Connect';
import { clearServerUrl, resetShellCache, storedServerUrl } from '../lib/server';

/**
 * The screen that decides which machine the app talks to.
 *
 * The failure it exists to prevent is not cosmetic: without it, an unreachable
 * Manager surfaces as a failed sign-in, and someone spends their attention on
 * the password instead of the network.
 */

function enterShell(kind: 'desktop' | 'android'): void {
  (window as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__ = {};
  Object.defineProperty(navigator, 'userAgent', {
    configurable: true,
    value:
      kind === 'android'
        ? 'Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36'
        : 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36',
  });
  resetShellCache();
}

/** A Manager that answers the health probe. */
function healthyServer() {
  return vi.fn().mockResolvedValue({
    ok: true,
    json: async () => ({ status: 'ok', version: '0.1.0-dev' }),
  });
}

beforeEach(() => {
  enterShell('android');
});

afterEach(() => {
  delete (window as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__;
  resetShellCache();
  clearServerUrl();
  vi.unstubAllGlobals();
});

describe('Connect', () => {
  it('explains why a phone needs an address at all', async () => {
    render(<Connect onConnected={() => {}} />);
    // Stated rather than implied: the alternative is someone waiting for an app
    // to find a server that was never going to be on the phone.
    expect(screen.getByText(/jcode runs on your computer/i)).toBeTruthy();
    expect(screen.getByLabelText('Manager address')).toBeTruthy();
  });

  it('names the flag that makes the Manager reachable', () => {
    // The Manager binds to loopback by default, so the address is not merely
    // unknown from the phone, it is unreachable until the server is told to
    // listen wider. Without this line the screen is a dead end.
    render(<Connect onConnected={() => {}} />);
    expect(screen.getByText(/0\.0\.0\.0:7777/)).toBeTruthy();
  });

  it('stores the address and continues once a Manager answers', async () => {
    const fetchMock = healthyServer();
    vi.stubGlobal('fetch', fetchMock);
    const onConnected = vi.fn();

    render(<Connect onConnected={onConnected} />);
    await userEvent.type(screen.getByLabelText('Manager address'), '192.168.1.20:7777');
    await userEvent.click(screen.getByRole('button', { name: /connect/i }));

    await waitFor(() => expect(onConnected).toHaveBeenCalled());
    // Normalized on the way in: a scheme was never typed.
    expect(storedServerUrl()).toBe('http://192.168.1.20:7777');
  });

  it('does not store an address that nothing answers', async () => {
    // Storing first and discovering later would strand the app on a bad value
    // with no screen left that could change it.
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));
    const onConnected = vi.fn();

    render(<Connect onConnected={onConnected} />);
    await userEvent.type(screen.getByLabelText('Manager address'), '192.168.1.99:7777');
    await userEvent.click(screen.getByRole('button', { name: /connect/i }));

    await waitFor(() => expect(screen.getByRole('alert')).toBeTruthy());
    expect(storedServerUrl()).toBeNull();
    expect(onConnected).not.toHaveBeenCalled();
  });

  it('rejects something that answers but is not a Manager', async () => {
    // A home router will happily return 200 and some HTML.
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, json: async () => ({ hello: 'world' }) }),
    );
    const onConnected = vi.fn();

    render(<Connect onConnected={onConnected} />);
    await userEvent.type(screen.getByLabelText('Manager address'), '192.168.1.1');
    await userEvent.click(screen.getByRole('button', { name: /connect/i }));

    await waitFor(() =>
      expect(screen.getByRole('alert').textContent).toMatch(/not Switchboard/i),
    );
    expect(onConnected).not.toHaveBeenCalled();
  });

  it('rejects an unparseable address without asking the network', async () => {
    const fetchMock = healthyServer();
    vi.stubGlobal('fetch', fetchMock);

    render(<Connect onConnected={() => {}} />);
    await userEvent.type(screen.getByLabelText('Manager address'), 'ftp://nope');
    await userEvent.click(screen.getByRole('button', { name: /connect/i }));

    await waitFor(() => expect(screen.getByRole('alert')).toBeTruthy());
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('cannot be submitted empty', () => {
    render(<Connect onConnected={() => {}} />);
    const button = screen.getByRole('button', { name: /connect/i }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
  });

  it('does not fight the phone keyboard', () => {
    // Autocapitalise turns a hostname into a proper noun, and autocorrect turns
    // it into a different word. Both produce an address that cannot resolve and
    // an error that says nothing about why.
    const input = render(<Connect onConnected={() => {}} />).container.querySelector('input')!;
    expect(input.getAttribute('autocapitalize')).toBe('none');
    expect(input.getAttribute('autocorrect')).toBe('off');
    expect(input.getAttribute('inputmode')).toBe('url');
  });

  it('offers the stored address again rather than an empty box', async () => {
    // Re-entering an IP on a phone keyboard to correct one digit is the kind of
    // friction that makes a tool feel hostile.
    vi.stubGlobal('fetch', healthyServer());
    const { unmount } = render(<Connect onConnected={() => {}} />);
    await userEvent.type(screen.getByLabelText('Manager address'), '192.168.1.20:7777');
    await userEvent.click(screen.getByRole('button', { name: /connect/i }));
    await waitFor(() => expect(storedServerUrl()).toBeTruthy());
    unmount();

    render(<Connect onConnected={() => {}} />);
    expect((screen.getByLabelText('Manager address') as HTMLInputElement).value).toBe(
      'http://192.168.1.20:7777',
    );
  });
});

describe('Connect on the desktop', () => {
  it('finds its own Manager without asking', async () => {
    // The desktop app starts the server beside itself, so the address is known.
    // A form here would be a question the app could have answered.
    enterShell('desktop');
    vi.stubGlobal('fetch', healthyServer());
    const onConnected = vi.fn();

    render(<Connect onConnected={onConnected} />);
    await waitFor(() => expect(onConnected).toHaveBeenCalled());
    expect(storedServerUrl()).toBe('http://127.0.0.1:7777');
  });

  it('waits for a sidecar that is still binding its port', async () => {
    // The window appears before the server finishes starting, so one immediate
    // probe would drop a perfectly good install onto an error screen.
    enterShell('desktop');
    let calls = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        calls += 1;
        if (calls < 3) throw new TypeError('Failed to fetch');
        return { ok: true, json: async () => ({ status: 'ok', version: '1' }) };
      }),
    );
    const onConnected = vi.fn();

    render(<Connect onConnected={onConnected} />);
    await waitFor(() => expect(onConnected).toHaveBeenCalled(), { timeout: 5000 });
    expect(calls).toBeGreaterThan(1);
  });

  it('falls back to the form when no Manager ever appears', async () => {
    enterShell('desktop');
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));

    render(<Connect onConnected={() => {}} />);
    // Retries are bounded, so this resolves rather than spinning forever.
    await waitFor(() => expect(screen.getByRole('alert')).toBeTruthy(), { timeout: 30000 });
    expect(screen.getByLabelText('Manager address')).toBeTruthy();
  }, 40000);
});
