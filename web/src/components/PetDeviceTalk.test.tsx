/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { DEVICE_SPOKEN_MAX, handleSpeech, spokenAnswer } from './usePetDevice';

// What you say to the desk pet: the board's recording reaches the pet's page, is turned into words, is asked
// of the pet's own session like any other question, and the answer goes back to the board as a card.
// Nothing said this way can approve or send anything.

const sent: Record<string, unknown>[] = [];
const spoken: string[] = [];
let speakWorks = true;
const spokenText: string[] = [];
const toolCalls: string[] = [];
const asked: { question: string; spoken?: boolean; screen?: unknown }[] = [];
let transcript = 'what is on my plate today';
let reply = 'Three things: reply to Priya, the batch, a call at four.';
let actions: unknown[] = [];

beforeEach(() => {
  window.localStorage.clear();
  sent.length = 0;
  spoken.length = 0;
  spokenText.length = 0;
  speakWorks = true;
  toolCalls.length = 0;
  asked.length = 0;
  transcript = 'what is on my plate today';
  reply = 'Three things: reply to Priya, the batch, a call at four.';
  actions = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: () => undefined },
      petDevice: { postMessage: (m: { action: string; event?: Record<string, unknown>; audio?: string }) => { if (m.action === 'send' && m.event) sent.push(m.event); if (m.action === 'speak' && m.audio) spoken.push(m.audio); } },
      petAsk: { postMessage: async (m: { op: string; type?: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Inbox', context: {}, suggestions: [], actions: [] }) : m.op === 'screen-status' ? { allowed: false } : m.op === 'run' ? (toolCalls.push(`run:${m.type}`), 'ran') : 'ok') },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.includes('/speech/status')) return ok({ available: false });
    if (url.includes('/speech/transcribe')) return ok({ text: transcript });
    if (url.includes('/speech/speak')) {
      if (!speakWorks) return new Response('{}', { status: 501 });
      spokenText.push(JSON.parse(String(init!.body)).text);
      return new Response(new Uint8Array([1, 2, 3, 4, 5]), { status: 200, headers: { 'Content-Type': 'audio/mp4' } });
    }
    if (url.includes('/tools/')) return (toolCalls.push(`tool:${url.split('/tools/')[1]}`), ok({ ok: true, result: 'sent' }));
    if (url.endsWith('/assistant/history')) return ok((init?.method ?? 'GET') === 'GET' ? { messages: [] } : { saved: true });
    if (url.endsWith('/assistant')) {
      const body = JSON.parse(String(init!.body));
      asked.push({ question: body.question, spoken: body.spoken, screen: body.screen });
      return ok({ reply, actions, tookMs: 5 });
    }
    return ok({});
  }));
});
afterEach(() => (cleanup(), vi.unstubAllGlobals()));

const renderPet = () => render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
const wav = btoa(String.fromCharCode(...new Uint8Array(64)));
const events = () => sent.map((e) => `${e.e}${e.s ? `:${e.s}` : ''}`);
const waitForEvent = (name: string) => waitFor(() => expect(events()).toContain(name), { timeout: 3000 });

describe('talking to the desk pet', () => {
  it('turns the recording into words, asks the pet, and sends the answer back as a card', async () => {
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => void handleSpeech(wav));
    await waitForEvent('reply');
    const order = events().filter((e) => e.startsWith('talk') || e === 'reply');
    expect(order).toEqual(['talk:heard', 'talk:thinking', 'talk:reply', 'reply']);
    const heard = sent.find((e) => e.s === 'heard');
    expect(heard).toMatchObject({ t: 'what is on my plate today' });
    const card = sent.find((e) => e.e === 'reply');
    expect(card).toMatchObject({ q: 'what is on my plate today' });
    expect(String(card!.text)).toContain('Three things');
    expect(asked).toHaveLength(1);
    expect(asked[0]).toMatchObject({ question: 'what is on my plate today', spoken: true });
  });

  it('never looks at the screen for a question from the board', async () => {
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => void handleSpeech(wav));
    await waitForEvent('reply');
    expect(asked[0]!.screen).toBeUndefined();
  });

  it('silence or noise says "empty" and asks nothing', async () => {
    transcript = '[BLANK_AUDIO]';
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => void handleSpeech(wav));
    await waitForEvent('talk:empty');
    expect(asked).toHaveLength(0);
    expect(events()).not.toContain('reply');
  });

  it('a transcription that fails says "error" and asks nothing', async () => {
    (globalThis.fetch as unknown as ReturnType<typeof vi.fn>).mockImplementation(async (url: string) =>
      url.includes('/speech/transcribe') ? new Response(JSON.stringify({ error: { code: 'X', message: 'no speech server' } }), { status: 503 }) : new Response('{}', { status: 200 }));
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => void handleSpeech(wav));
    await waitForEvent('talk:error');
    expect(asked).toHaveLength(0);
  });

  it('a spoken "yes" is only a question: it never approves what is waiting', async () => {
    // First the assistant proposes sending something (waits for a yes on the Mac).
    actions = [{ type: 'tool.slack_message', params: { to: 'priya@example.com', text: 'Done.' }, label: 'Send a Slack message to Priya' }];
    reply = 'I can reply to Priya.';
    transcript = 'reply to Priya saying done';
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => void handleSpeech(wav));
    await waitForEvent('reply');
    // Then you say "yes send it" to the board.
    sent.length = 0;
    actions = [];
    reply = 'Please approve it on your Mac.';
    transcript = 'yes send it';
    await act(async () => void handleSpeech(wav));
    await waitForEvent('reply');
    // It went to the assistant as a plain question (a second request), not as the go-ahead that sends the draft.
    expect(asked.map((a) => a.question)).toEqual(['reply to Priya saying done', 'yes send it']);
    // And nothing was run: no tool endpoint was called and no page action was run, by either sentence.
    await new Promise((r) => setTimeout(r, 100));
    expect(toolCalls).toEqual([]);
  });

  it('a transcription that never returns gives up, tells the board, and the next question still works', async () => {
    vi.useFakeTimers();
    try {
      let hang = true;
      (globalThis.fetch as unknown as ReturnType<typeof vi.fn>).mockImplementation(async (url: string, init?: RequestInit) => {
        const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
        if (url.includes('/speech/transcribe')) return hang ? new Promise<Response>(() => undefined) : ok({ text: transcript });
        if (url.endsWith('/assistant/history')) return ok((init?.method ?? 'GET') === 'GET' ? { messages: [] } : { saved: true });
        if (url.endsWith('/assistant')) return ok({ reply, actions: [], tookMs: 5 });
        return ok({});
      });
      renderPet();
      const first = handleSpeech(wav);
      await vi.advanceTimersByTimeAsync(31_000);
      await first;
      expect(events()).toContain('talk:error');
      expect(events()).not.toContain('talk:heard');
      hang = false;
      sent.length = 0;
      const second = handleSpeech(wav);
      await vi.advanceTimersByTimeAsync(2_000);
      await second;
      expect(events()).toContain('talk:heard');
      expect(sent.some((e) => e.s === 'error' && e.t === 'busy')).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it('a second recording while one is being answered is refused politely', async () => {
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => {
      void handleSpeech(wav);
      void handleSpeech(wav);
    });
    await waitForEvent('reply');
    expect(sent.filter((e) => e.s === 'error' && e.t === 'busy').length).toBe(1);
    expect(asked).toHaveLength(1);
  });

  it('the answer is read aloud: the same words as the card, without markdown, and the audio goes to the board', async () => {
    reply = '**Three things:** reply to `Priya`, see [the batch](https://example.com/very/long/link), then call at four.';
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => void handleSpeech(wav));
    await waitForEvent('reply');
    await waitFor(() => expect(spoken).toHaveLength(1), { timeout: 3000 });
    expect(spokenText).toHaveLength(1);
    expect(spokenText[0]).toBe('Three things: reply to Priya, see the batch, then call at four.');
    expect(atob(spoken[0]!)).toBe('\u0001\u0002\u0003\u0004\u0005');
  });

  it('if the Mac cannot make speech, the card still arrives and nothing breaks', async () => {
    speakWorks = false;
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => void handleSpeech(wav));
    await waitForEvent('reply');
    await new Promise((r) => setTimeout(r, 150));
    expect(spoken).toHaveLength(0);
    expect(events()).toContain('reply');
  });

  it('an error or silence is never spoken', async () => {
    transcript = '[BLANK_AUDIO]';
    renderPet();
    await screen.findByTestId('floating-pet');
    await act(async () => void handleSpeech(wav));
    await waitForEvent('talk:empty');
    await new Promise((r) => setTimeout(r, 100));
    expect(spoken).toHaveLength(0);
    expect(spokenText).toHaveLength(0);
  });
});

describe('what is spoken aloud', () => {
  it('strips markdown, links and code', () => {
    expect(spokenAnswer('Use `npm test`. See https://x.example/a/b/c. **Bold** and _under_ # head > quote')).toBe('Use npm test. See a link Bold and under head quote');
    expect(spokenAnswer('```js\nconsole.log(1)\n``` done')).toBe('(code omitted) done');
  });
  it('a short answer is read whole', () => {
    expect(spokenAnswer('Two things are urgent.')).toBe('Two things are urgent.');
  });
  it('a long answer is cut at a sentence end, never mid word, and never longer than the limit', () => {
    const long = 'The renewal is due on Friday. '.repeat(40);
    const s = spokenAnswer(long);
    expect(s.length).toBeLessThanOrEqual(DEVICE_SPOKEN_MAX);
    expect(s.endsWith('.')).toBe(true);
    expect(s).toMatch(/Friday\.$/);
  });
  it('a long answer with no sentence end is cut at a word and closed with a full stop', () => {
    const s = spokenAnswer('word '.repeat(300));
    expect(s.length).toBeLessThanOrEqual(DEVICE_SPOKEN_MAX + 1);
    expect(s.endsWith('.')).toBe(true);
    expect(s).not.toMatch(/wor\.$/);
  });
});
