import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { useVoice } from './useVoice';
import { resetShellCache } from './server';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  resetShellCache();
});

// The phone's own web view often has no voices. On the phone app the Mac reads
// the reply and the phone plays the audio, then goes back to listening.
function setup(speak: boolean, speakStatus = 200) {
  vi.stubEnv('VITE_SHELL', 'android');
  resetShellCache();
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    calls.push(String(url));
    if (String(url).includes('/speech/status')) return new Response(JSON.stringify({ available: true, url: 'x', speak }), { status: 200 });
    if (String(url).includes('/speech/speak')) return speakStatus === 200 ? new Response(new Blob(['aud'], { type: 'audio/mp4' }), { status: 200 }) : new Response('{}', { status: speakStatus });
    return new Response('{}', { status: 200 });
  }));
  const plays: string[] = [];
  const made: FakeAudio[] = [];
  class FakeAudio {
    src: string;
    onended: (() => void) | null = null;
    onerror: (() => void) | null = null;
    constructor(src = '') {
      this.src = src;
      made.push(this);
    }
    play() {
      plays.push(this.src.startsWith('data:') ? 'unlock' : 'reply');
      return Promise.resolve();
    }
    pause() {}
  }
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:reply', revokeObjectURL: () => {} }));
  vi.stubGlobal('navigator', { ...navigator, language: 'en-US', mediaDevices: { getUserMedia: () => new Promise(() => {}) } });
  return { calls, plays, made };
}

describe('the Mac reads replies aloud on the phone app', () => {
  it('asks the Mac for the audio, plays it, and listens again when it ends', async () => {
    const { calls, plays, made } = setup(true);
    const { result } = renderHook(() => useVoice(() => {}));
    await waitFor(() => expect(result.current.supported.speak).toBe(true));
    act(() => result.current.start());
    expect(plays).toEqual(['unlock']); // made inside the tap
    act(() => result.current.say('Two things are waiting. **Reply** to Sid first.'));
    await waitFor(() => expect(plays).toEqual(['unlock', 'reply']));
    expect(calls.some((u) => u.includes('/speech/speak'))).toBe(true);
    expect(result.current.phase).toBe('speaking');
    act(() => made[0].onended?.());
    await waitFor(() => expect(result.current.phase).toBe('listening'));
  });

  it('carries on listening when the Mac cannot make the speech', async () => {
    setup(true, 500);
    const { result } = renderHook(() => useVoice(() => {}));
    await waitFor(() => expect(result.current.supported.speak).toBe(true));
    act(() => result.current.start());
    act(() => result.current.say('Hello there'));
    await waitFor(() => expect(result.current.phase).toBe('listening'));
  });

  it('stays out of it when the Mac says it cannot speak', async () => {
    const { calls } = setup(false);
    const { result } = renderHook(() => useVoice(() => {}));
    await waitFor(() => expect(calls.some((u) => u.includes('/speech/status'))).toBe(true));
    act(() => result.current.start());
    act(() => result.current.say('Hello there'));
    expect(calls.some((u) => u.includes('/speech/speak'))).toBe(false);
  });
});
