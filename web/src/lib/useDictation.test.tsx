import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';

vi.mock('./server', async (orig) => ({ ...(await orig<typeof import('./server')>()), detectShell: () => (shell as string) }));
let shell: 'web' | 'android' = 'web';
import { useDictation } from './useDictation';

afterEach(() => vi.unstubAllGlobals());

const answer = (available: boolean) =>
  vi.stubGlobal('fetch', vi.fn(async (url: string) => (String(url).endsWith('/speech/status') ? new Response(JSON.stringify({ available, url: 'x' }), { status: 200 }) : new Response('{}', { status: 200 }))));

describe('useDictation on a phone', () => {
  it('on the web the button stays hidden when no speech server answers', async () => {
    shell = 'web';
    answer(false);
    const { result } = renderHook(() => useDictation(() => {}));
    await waitFor(() => expect(result.current).toBeTruthy());
    await new Promise((r) => setTimeout(r, 30));
    expect(result.current.available).toBe(false);
  });

  it('on the phone the button stays, and pressing it says the Mac is not answering', async () => {
    shell = 'android';
    answer(false);
    const getUserMedia = vi.fn();
    vi.stubGlobal('navigator', { ...navigator, mediaDevices: { getUserMedia } });
    const { result } = renderHook(() => useDictation(() => {}));
    await waitFor(() => expect(result.current.available).toBe(true));
    await act(async () => {
      await result.current.start();
    });
    expect(result.current.error).toMatch(/Your Mac is not answering/);
    // It never opened the microphone for a recording that could not be heard.
    expect(getUserMedia).not.toHaveBeenCalled();
    expect(result.current.state).toBe('idle');
  });

  it('on the phone it records as usual when the Mac answers', async () => {
    shell = 'android';
    answer(true);
    const getUserMedia = vi.fn(async () => ({ getTracks: () => [{ stop() {} }] }));
    vi.stubGlobal('navigator', { ...navigator, mediaDevices: { getUserMedia } });
    vi.stubGlobal('MediaRecorder', class { state = 'inactive'; mimeType = 'audio/webm'; start() { this.state = 'recording'; } stop() {} });
    const { result } = renderHook(() => useDictation(() => {}));
    await waitFor(() => expect(result.current.available).toBe(true));
    await act(async () => {
      await result.current.start();
    });
    expect(getUserMedia).toHaveBeenCalled();
    expect(result.current.state).toBe('recording');
    expect(result.current.error).toBeNull();
  });
});
