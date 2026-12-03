/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';

// Double space in the pet, as in a session's box: two quick spaces on an EMPTY box start listening, one space
// while listening stops it and the words go into the box. Never mid-sentence (two spaces after a full stop are
// ordinary typing), and not in the in-window panel, where the mic is two-way talk.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.useRealTimers(); });

/** The pet's native bridge: "listen" waits until "listen-stop", then answers with what was heard. */
function stubPet(said = 'what is waiting for me') {
  const ops: string[] = [];
  let finish: ((v: string) => void) | null = null;
  vi.stubGlobal('webkit', {
    messageHandlers: {
      petAsk: {
        postMessage: (m: { op: string }) => {
          ops.push(m.op);
          if (m.op === 'listen') return new Promise<string>((res) => { finish = res; });
          if (m.op === 'listen-stop') { finish?.(said); return Promise.resolve(''); }
          return Promise.resolve('');
        },
      },
      pet: { postMessage: () => undefined },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(String(url).includes('/speech/status') ? JSON.stringify({ available: false }) : '{}', { status: 200 })));
  return ops;
}

function mountPet() {
  render(<QueryClientProvider client={new QueryClient()}><Assistant embedded /></QueryClientProvider>);
  return screen.findByLabelText('Ask the assistant') as Promise<HTMLTextAreaElement>;
}
const space = (box: HTMLTextAreaElement) => fireEvent.keyDown(box, { key: ' ' });
// A real keystroke also types the space into the box; the first one of the gesture goes in as ordinary typing.
// Like a browser: the keydown comes first, and the space is typed unless that keydown was cancelled.
const typeSpace = (box: HTMLTextAreaElement) => {
  const typed = fireEvent.keyDown(box, { key: ' ' });
  if (typed) fireEvent.change(box, { target: { value: box.value + ' ' } });
};

describe('double space in the pet', () => {
  beforeEach(() => vi.spyOn(Date, 'now'));

  it('two quick spaces on an empty box start listening, and the first space is taken back out of the box', async () => {
    const ops = stubPet();
    const box = await mountPet();
    typeSpace(box);
    expect(ops).not.toContain('listen');
    typeSpace(box);
    await waitFor(() => expect(ops).toContain('listen'));
    expect(box.value).toBe('');
    await waitFor(() => expect(screen.getByTestId('voice-strip')).toBeTruthy());
  });

  it('one space while listening stops it, and what was heard lands in the box to read and send', async () => {
    const ops = stubPet('what is waiting for me');
    const box = await mountPet();
    typeSpace(box); typeSpace(box);
    await waitFor(() => expect(screen.getByTestId('voice-strip')).toBeTruthy());
    act(() => { space(box); });
    await waitFor(() => expect(ops).toContain('listen-stop'));
    await waitFor(() => expect(box.value).toBe('what is waiting for me'));
    // Not sent: it is for the person to read first.
    expect(ops.filter((o) => o === 'listen')).toHaveLength(1);
  });

  it('two spaces after something typed (a full stop, then two spaces) stay ordinary typing', async () => {
    const ops = stubPet();
    const box = await mountPet();
    fireEvent.change(box, { target: { value: 'Done.' } });
    typeSpace(box); typeSpace(box);
    expect(ops).not.toContain('listen');
    expect(box.value).toBe('Done.  ');
  });

  it('two spaces more than 400 ms apart are two single spaces', async () => {
    const ops = stubPet();
    const box = await mountPet();
    const real = Date.now();
    const now = vi.spyOn(Date, 'now');
    now.mockReturnValue(real);
    typeSpace(box);
    now.mockReturnValue(real + 900);
    typeSpace(box);
    expect(ops).not.toContain('listen');
  });

  it('a single space on an empty box still types a space', async () => {
    stubPet();
    const box = await mountPet();
    typeSpace(box);
    expect(box.value).toBe(' ');
  });

  it('Shift or a modifier with space is not the gesture', async () => {
    const ops = stubPet();
    const box = await mountPet();
    fireEvent.keyDown(box, { key: ' ', shiftKey: true }); fireEvent.keyDown(box, { key: ' ', shiftKey: true });
    fireEvent.keyDown(box, { key: ' ', metaKey: true }); fireEvent.keyDown(box, { key: ' ', metaKey: true });
    expect(ops).not.toContain('listen');
  });

  it('in the in-window assistant (not the pet) double space does nothing special: its mic is two-way talk', async () => {
    const ops = stubPet();
    render(<QueryClientProvider client={new QueryClient()}><Assistant /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    const box = (await screen.findByLabelText('Ask the assistant')) as HTMLTextAreaElement;
    typeSpace(box); typeSpace(box);
    expect(ops).not.toContain('listen');
  });
});
