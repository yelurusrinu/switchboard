import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';

afterEach(() => vi.unstubAllGlobals());

/** Browser speech that says what it is told, partly (interim) or fully. */
class FakeRecognition {
  static last: FakeRecognition | null = null;
  lang = '';
  interimResults = false;
  continuous = false;
  onresult: ((e: unknown) => void) | null = null;
  onerror: ((e: unknown) => void) | null = null;
  onend: (() => void) | null = null;
  start() {
    FakeRecognition.last = this;
  }
  stop() {}
  abort() {}
  hear(text: string) {
    const res = Object.assign([{ transcript: text }], { isFinal: false });
    this.onresult?.({ resultIndex: 0, results: [res] });
  }
}

let listenDone: (() => void) | null = null;

function stub(opts: { focus: () => string; meetings?: () => unknown; meeting?: unknown; asked?: unknown[] }) {
  const posted: { action: string }[] = [];
  vi.stubGlobal('webkitSpeechRecognition', FakeRecognition);
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: (m: { action: string }) => posted.push(m) },
      petAsk: {
        postMessage: async (m: { op: string }) => {
          if (m.op === 'snapshot') return JSON.stringify({ page: 'Inbox', focus: opts.focus(), context: {}, suggestions: [], actions: [] });
          // The main window listens for the pet; End (listen-stop) ends it
          // and the words come back.
          if (m.op === 'listen') return new Promise((resolve) => (listenDone = () => resolve('what did Mamta ask for')));
          if (m.op === 'listen-stop') listenDone?.();
          return 'ok';
        },
      },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
    if (url.endsWith('/meetings')) return new Response(JSON.stringify(opts.meetings?.() ?? { items: [], templates: [] }), { status: 200 });
    if (url.includes('/meetings/')) return new Response(JSON.stringify(opts.meeting), { status: 200 });
    if (url.endsWith('/assistant')) return (opts.asked?.push(JSON.parse(String(init?.body))), new Response(JSON.stringify({ reply: 'Ravi will send it by Friday.', actions: [] }), { status: 200 }));
    return new Response('{}', { status: 200 });
  }));
  return posted;
}
const tap = (el: HTMLElement) => {
  fireEvent(el, new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
  fireEvent(el, new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
};
const renderPet = () => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><FloatingPet /></QueryClientProvider>);

describe('the pet chat', () => {
  it('has no quick-action row; the box follows what you look at; Talk → End puts the words in the box', async () => {
    let focus = 'Mamta: Report Status';
    stub({ focus: () => focus });
    renderPet();
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    expect(screen.queryByTestId('pet-quick')).toBeNull();
    const box = await screen.findByLabelText('Ask the assistant');
    await waitFor(() => expect(box.getAttribute('placeholder')).toContain('Mamta: Report Status'));
    // You open another email in the main window: both follow.
    focus = 'Priya: KT renewal';
    await waitFor(() => expect(box.getAttribute('placeholder')).toContain('Priya: KT renewal'), { timeout: 3000 });
    expect(screen.getByTestId('assistant-looking-at').textContent).toContain('Priya: KT renewal');
    // Talk, say something, End: it is in the box, not lost and not sent.
    fireEvent.click(screen.getByRole('button', { name: 'Speak (into the box)' }));
    await waitFor(() => expect(listenDone).toBeTruthy());
    fireEvent.click(screen.getByTestId('voice-stop'));
    await waitFor(() => expect((box as HTMLTextAreaElement).value).toBe('what did Mamta ask for'));
  });

  it('records from the chat: Record → the Recording tab shows the live transcript, and you can ask about it', async () => {
    const asked: { context: { recording: string } }[] = [];
    const meeting = { id: 'm1', itemId: 'meeting-m1', title: 'Recording', kind: 'meeting', template: 'auto', attendees: [], state: 'live', startedAt: new Date().toISOString(), seconds: 20, notes: '', transcript: [{ who: 'Them 1', text: 'Hi, this is Priya from HDFC.', at: 1 }, { who: 'Me', text: 'Ravi will send the copy by Friday.', at: 9 }], updatedAt: '' };
    const posted = stub({ focus: () => 'x', meetings: () => ({ items: [meeting], templates: [] }), meeting, asked: asked as unknown[] });
    renderPet();
    tap(screen.getByTestId('pet-button'));
    await screen.findByTestId('pet-chat');
    expect(screen.getByTestId('pet-tab-chat').getAttribute('aria-selected')).toBe('true');
    fireEvent.click(screen.getByTestId('pet-record'));
    expect(posted).toContainEqual({ action: 'record' });
    expect(screen.getByTestId('pet-tab-recording').getAttribute('aria-selected')).toBe('true');
    // The shell says recording started; the tab finds it and shows the lines.
    const w = window as unknown as { __petState: (s: Record<string, unknown>) => void };
    act(() => w.__petState({ recording: true }));
    const tr = await screen.findByTestId('recording-transcript');
    await waitFor(() => expect(tr.textContent).toContain('Priya from HDFC'));
    expect(tr.textContent).toContain('Them 1:');
    fireEvent.change(screen.getByTestId('recording-ask'), { target: { value: 'who sends what?' } });
    fireEvent.keyDown(screen.getByTestId('recording-ask'), { key: 'Enter' });
    expect(await screen.findByText('Ravi will send it by Friday.')).toBeTruthy();
    expect(asked[0].context.recording).toContain('Me: Ravi will send the copy by Friday.');
    // Stop asks the main window to stop and write it up.
    fireEvent.click(screen.getByTestId('pet-record'));
    expect(posted).toContainEqual({ action: 'record-stop' });
    // Back to the chat tab: the conversation is still there.
    fireEvent.click(screen.getByTestId('pet-tab-chat'));
    expect(screen.queryByTestId('recording-tab')).toBeNull();
  });
});
