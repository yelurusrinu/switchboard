import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { useCallAudio } from './useCallAudio';
import type { MeetingLine } from './api';

afterEach(() => vi.unstubAllGlobals());

describe('useCallAudio', () => {
  it('is unavailable outside the Mac app and asks nothing of a shell', () => {
    const { result } = renderHook(() => useCallAudio(true, () => undefined, { startedAt: Date.now() }));
    expect(result.current.available).toBe(false);
    expect(result.current.state).toBe('unavailable');
  });

  it('starts the tap while active, turns call pieces into "Them" lines, drops noise, stops after', async () => {
    const posted: unknown[] = [];
    vi.stubGlobal('webkit', { messageHandlers: { callAudio: { postMessage: (m: unknown) => posted.push(m) } } });
    const replies = ['The renewal is due on the 30th.', '[Music]'];
    const sent: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init: RequestInit) => {
      const f = (init.body as FormData).get('audio') as File;
      sent.push(`${f.name}:${f.type}`);
      return new Response(JSON.stringify({ text: replies.shift() }), { status: 200 });
    }));
    const lines: MeetingLine[] = [];
    const { result, rerender, unmount } = renderHook(({ on }) => useCallAudio(on, (l) => lines.push(l), { startedAt: Date.now() - 30_000 }), { initialProps: { on: true } });
    expect(posted).toEqual([{ on: true }]);
    const w = window as unknown as { __callAudio: (m: object) => void };
    act(() => w.__callAudio({ status: 'on' }));
    expect(result.current.state).toBe('on');
    act(() => w.__callAudio({ wav: btoa('RIFFxxxxWAVE'), at: 2 }));
    act(() => w.__callAudio({ wav: btoa('RIFFxxxxWAVE'), at: 14 }));
    await waitFor(() => expect(sent).toHaveLength(2));
    await waitFor(() => expect(lines).toHaveLength(1));
    expect(sent[0]).toBe('call.wav:audio/wav');
    expect(lines[0].who).toBe('Them');
    expect(lines[0].text).toBe('The renewal is due on the 30th.');
    expect(lines[0].at).toBeGreaterThanOrEqual(31);
    act(() => w.__callAudio({ status: 'quiet' }));
    expect(result.current.state).toBe('quiet');
    rerender({ on: false });
    expect(posted).toEqual([{ on: true }, { on: false }]);
    unmount();
  });
});
