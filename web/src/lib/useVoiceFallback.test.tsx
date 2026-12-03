import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { useVoice } from './useVoice';

afterEach(() => vi.unstubAllGlobals());

// macOS refuses its speech service to the Mac app ("service-not-allowed"):
// the assistant's voice must carry on through the speech server on this Mac.
describe('useVoice fallback', () => {
  it('switches to the local speech server when the browser recognition is refused', async () => {
    class Refusing {
      onerror: ((e: { error: string }) => void) | null = null;
      onend: (() => void) | null = null;
      onresult = null;
      lang = '';
      interimResults = false;
      continuous = false;
      start() {
        queueMicrotask(() => (this.onerror?.({ error: 'service-not-allowed' }), this.onend?.()));
      }
      stop() {}
      abort() {}
    }
    vi.stubGlobal('webkitSpeechRecognition', Refusing);
    vi.stubGlobal('SpeechRecognition', undefined);
    const transcribed: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: true, url: 'x' }), { status: 200 });
      if (url.includes('/speech/transcribe')) return new Response(JSON.stringify({ text: 'what is waiting' }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    // A microphone that "speaks" loudly for a moment, then goes quiet.
    let t0 = 0;
    class Analyser {
      fftSize = 32;
      getByteTimeDomainData(b: Uint8Array) {
        const loud = Date.now() - t0 < 300;
        b.fill(loud ? 200 : 128);
      }
    }
    vi.stubGlobal('AudioContext', class { createAnalyser() { return new Analyser(); } createMediaStreamSource() { return { connect() {} }; } close() { return Promise.resolve(); } });
    class Rec {
      static isTypeSupported = () => true;
      state = 'inactive';
      ondataavailable: ((e: { data: Blob }) => void) | null = null;
      onstop: (() => void) | null = null;
      start() { this.state = 'recording'; t0 = Date.now(); }
      stop() { this.state = 'inactive'; this.ondataavailable?.({ data: new Blob([new Uint8Array(4000)]) }); this.onstop?.(); }
    }
    vi.stubGlobal('MediaRecorder', Rec);
    vi.stubGlobal('navigator', { ...navigator, language: 'en-US', mediaDevices: { getUserMedia: async () => ({ getTracks: () => [{ stop() {} }] }) } });
    const { result } = renderHook(() => useVoice((t) => transcribed.push(t)));
    await waitFor(() => expect(result.current.supported.listen).toBe(true));
    act(() => result.current.start());
    await waitFor(() => expect(transcribed).toEqual(['what is waiting']), { timeout: 5000 });
    expect(result.current.error).toBeNull();
  });
});
