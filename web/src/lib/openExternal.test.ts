import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installExternalOpen, needsExternalOpen, openExternal } from './openExternal';

const WIN_UA = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Edg/120';
const MAC_UA = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15';

function setUa(ua: string) {
  Object.defineProperty(window.navigator, 'userAgent', { value: ua, configurable: true });
}

describe('openExternal', () => {
  const invoke = vi.fn().mockResolvedValue(undefined);
  const realOpen = window.open;

  beforeEach(() => {
    invoke.mockClear();
    window.open = vi.fn(() => null) as unknown as typeof window.open;
  });
  afterEach(() => {
    delete (window as unknown as Record<string, unknown>).__TAURI_INTERNALS__;
    window.open = realOpen;
  });

  it('does nothing in a plain browser, so the web and the Mac app are unchanged', () => {
    setUa(WIN_UA);
    expect(needsExternalOpen()).toBe(false);
    installExternalOpen();
    window.open('https://example.com', '_blank');
    expect(invoke).not.toHaveBeenCalled();
  });

  it('does nothing in a Tauri window that is not on Windows', () => {
    (window as unknown as Record<string, unknown>).__TAURI_INTERNALS__ = { invoke };
    setUa(MAC_UA);
    expect(needsExternalOpen()).toBe(false);
  });

  it('sends window.open web links to the shell inside the Windows app', () => {
    (window as unknown as Record<string, unknown>).__TAURI_INTERNALS__ = { invoke };
    setUa(WIN_UA);
    installExternalOpen();
    const result = window.open('https://accounts.google.com/o/oauth2/auth?x=1', '_blank', 'noopener');
    expect(result).toBeNull();
    expect(invoke).toHaveBeenCalledWith('open_external', { url: 'https://accounts.google.com/o/oauth2/auth?x=1' });
  });

  it('leaves non-web addresses alone', async () => {
    (window as unknown as Record<string, unknown>).__TAURI_INTERNALS__ = { invoke };
    setUa(WIN_UA);
    expect(await openExternal('file:///C:/Windows/system32/calc.exe')).toBe(false);
    expect(await openExternal('javascript:alert(1)')).toBe(false);
    expect(invoke).not.toHaveBeenCalled();
  });

  it('opens target=_blank links through the shell', () => {
    (window as unknown as Record<string, unknown>).__TAURI_INTERNALS__ = { invoke };
    setUa(WIN_UA);
    installExternalOpen();
    const a = document.createElement('a');
    a.href = 'https://example.com/page';
    a.target = '_blank';
    document.body.appendChild(a);
    a.click();
    expect(invoke).toHaveBeenCalledWith('open_external', { url: 'https://example.com/page' });
    a.remove();
  });
});
