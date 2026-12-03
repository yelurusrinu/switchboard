import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { useVoice } from './useVoice';

afterEach(() => vi.unstubAllGlobals());

/** A mic and recorder that "record" whatever, and Whisper that hears a sentence. */
function stubLocalServer(heard: string) {
  class Rec {
    state = 'inactive';
    ondataavailable: ((e: { data: Blob }) => void) | null = null;
    onstop: (() => void) | null = null;
    static isTypeSupported() {
      return true;
    }
    start() {
      this.state = 'recording';
    }
    stop() {
      this.state = 'inactive';
      this.ondataavailable?.({ data: new Blob([new Uint8Array(4000)]) });
      this.onstop?.();
    }
  }
  vi.stubGlobal('MediaRecorder', Rec);
  vi.stubGlobal('navigator', { ...navigator, language: 'en-US', mediaDevices: { getUserMedia: async () => ({ getTracks: () => [{ stop() {} }] }) } });
  vi.stubGlobal('AudioContext', class {
    createAnalyser() {
      return { fftSize: 32, getByteTimeDomainData: (b: Uint8Array) => b.fill(128) };
    }
    createMediaStreamSource() {
      return { connect() {} };
    }
    close() {}
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: true }), { status: 200 });
    if (url.includes('/speech/transcribe')) return new Response(JSON.stringify({ text: heard }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
}

describe('Talk with the speech server on this Mac', () => {
  it('End hands what was said to the box (even when the level meter heard nothing loud)', async () => {
    stubLocalServer('what is waiting from HDFC');
    const sent: string[] = [];
    const boxed: string[] = [];
    const { result } = renderHook(() => useVoice((t) => sent.push(t)));
    await waitFor(() => expect(result.current.supported.listen).toBe(true));
    act(() => result.current.onEnded((t) => boxed.push(t)));
    act(() => result.current.start());
    await waitFor(() => expect(result.current.phase).toBe('listening'));
    act(() => void result.current.stop());
    await waitFor(() => expect(boxed).toEqual(['what is waiting from HDFC']));
    expect(sent).toEqual([]);
  });
});
