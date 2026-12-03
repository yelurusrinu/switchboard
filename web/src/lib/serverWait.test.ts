import { afterEach, describe, expect, it } from 'vitest';
import { retryDelayWhileServerStarts, retryWhileServerStarts, SERVER_WAIT_RETRIES } from './serverWait';

const realUA = navigator.userAgent;
function asWindowsApp(on: boolean) {
  (window as unknown as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__ = on ? { invoke: () => Promise.resolve() } : undefined;
  Object.defineProperty(navigator, 'userAgent', { value: on ? 'Mozilla/5.0 (Windows NT 10.0; Win64; x64)' : realUA, configurable: true });
}

describe('waiting for the server the Windows app starts', () => {
  afterEach(() => asWindowsApp(false));

  it('keeps trying in the Windows app, for about twenty seconds', () => {
    asWindowsApp(true);
    expect(retryWhileServerStarts(0, 0)).toBe(true);
    expect(retryWhileServerStarts(SERVER_WAIT_RETRIES - 1, 0)).toBe(true);
    expect(retryWhileServerStarts(SERVER_WAIT_RETRIES, 0)).toBe(false);
    expect(retryDelayWhileServerStarts(3)).toBe(500);
  });

  it('changes nothing elsewhere', () => {
    asWindowsApp(false);
    expect(retryWhileServerStarts(0, 0)).toBe(false);
    expect(retryWhileServerStarts(0, 1)).toBe(true);
    expect(retryWhileServerStarts(1, 1)).toBe(false);
    expect(retryDelayWhileServerStarts(0)).toBe(1000);
  });
});
