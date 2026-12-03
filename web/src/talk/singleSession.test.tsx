import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { tokenStore } from '../lib/api';
import { PACK_INFO, TalkPage } from './TalkPage';

let n = 0;

class FakeSocket {
  static CONNECTING = 0; static OPEN = 1; static CLOSING = 2; static CLOSED = 3;
  static all: FakeSocket[] = [];
  readyState = 0; binaryType = ''; onmessage: ((e: unknown) => void) | null = null; onclose: (() => void) | null = null; onopen: (() => void) | null = null;
  constructor() { FakeSocket.all.push(this); }
  send() {}
  close() { this.readyState = 3; }
}
class FakeCtx {
  state = 'running'; destination = {}; sampleRate = 24000;
  resume() {} close() {}
  audioWorklet = { addModule: async () => {} };
  createMediaStreamSource() { return { connect() {} }; }
}

function setup() {
  tokenStore.set(`test-token-${++n}`);
  FakeSocket.all = [];
  const track = { stop: vi.fn() };
  vi.stubGlobal('WebSocket', FakeSocket);
  vi.stubGlobal('AudioContext', FakeCtx);
  vi.stubGlobal('AudioWorkletNode', class { port = {}; connect() {} });
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} }));
  Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: { getUserMedia: async () => ({ getTracks: () => [track] }) } });
  Element.prototype.scrollTo = () => {};
  const briefing = { briefing: { degraded: [], lowStock: [], open: [], pending: [] } };
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const u = String(url);
    const body = u.includes('/voice/config') ? { hasKey: true, pack: 'factory', approvals: [] } : u.includes('/voice/briefing') ? briefing : {};
    return new Response(JSON.stringify(body), { status: 200 });
  }));
  const view = render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <TalkPage />
    </QueryClientProvider>,
  );
  return { track, view };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('Live session ownership', () => {
  it('opens no socket on mount', async () => {
    setup();
    await screen.findByText(PACK_INFO.factory.examples[0], { exact: false });
    expect(FakeSocket.all.length).toBe(0);
  });

  it('asking twice while connecting opens a single socket', async () => {
    setup();
    const first = await screen.findByText(PACK_INFO.factory.examples[0], { exact: false });
    fireEvent.click(first);
    fireEvent.click(first);
    await waitFor(() => expect(FakeSocket.all.length).toBeGreaterThan(0));
    expect(FakeSocket.all.length).toBe(1);
  });

  it('Stop closes the socket and releases the mic tracks', async () => {
    const { track } = setup();
    fireEvent.click(await screen.findByText(PACK_INFO.factory.examples[0], { exact: false }));
    await waitFor(() => expect(FakeSocket.all.length).toBe(1));
    await act(async () => {
      FakeSocket.all[0].readyState = 1;
      FakeSocket.all[0].onopen?.();
      FakeSocket.all[0].onmessage?.({ data: JSON.stringify({ type: 'status', state: 'ready' }) });
    });
    await waitFor(() => expect(screen.getAllByLabelText('Stop talking').length).toBeGreaterThan(0));
    fireEvent.click(screen.getAllByLabelText('Stop talking')[0]);
    expect(FakeSocket.all[0].readyState).toBe(3);
    await waitFor(() => expect(track.stop).toHaveBeenCalled());
  });

  it('hiding the tab stops the session', async () => {
    const { track } = setup();
    fireEvent.click(await screen.findByText(PACK_INFO.factory.examples[0], { exact: false }));
    await waitFor(() => expect(FakeSocket.all.length).toBe(1));
    await act(async () => FakeSocket.all[0].onopen?.());
    await waitFor(() => expect(navigator.mediaDevices.getUserMedia).toBeDefined());
    Object.defineProperty(document, 'hidden', { configurable: true, value: true });
    act(() => void document.dispatchEvent(new Event('visibilitychange')));
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
    expect(FakeSocket.all[0].readyState).toBe(3);
    await waitFor(() => expect(track.stop).toHaveBeenCalled());
  });

  it('unmounting stops the session', async () => {
    const { view } = setup();
    fireEvent.click(await screen.findByText(PACK_INFO.factory.examples[0], { exact: false }));
    await waitFor(() => expect(FakeSocket.all.length).toBe(1));
    view.unmount();
    expect(FakeSocket.all[0].readyState).toBe(3);
  });
});

describe('transcript survives', () => {
  it('a remount keeps what was said', async () => {
    const { view } = setup();
    fireEvent.click(await screen.findByText(PACK_INFO.factory.examples[0], { exact: false }));
    await waitFor(() => expect(FakeSocket.all.length).toBe(1));
    await act(async () => {
      FakeSocket.all[0].readyState = 1;
      FakeSocket.all[0].onmessage?.({ data: JSON.stringify({ type: 'agent', text: 'Stop pump P-3 now.' }) });
    });
    expect(await screen.findByText('Stop pump P-3 now.')).toBeTruthy();
    view.unmount();
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <TalkPage />
      </QueryClientProvider>,
    );
    expect(await screen.findByText('Stop pump P-3 now.')).toBeTruthy();
  });
});
