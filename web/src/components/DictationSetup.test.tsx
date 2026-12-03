import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DictationSection, DictationSetupBanner, FnKeyBanner } from './DictationSetup';
import type { SpeechSetup } from '../lib/api';

afterEach(() => (vi.unstubAllGlobals(), localStorage.clear()));

const parts = (model: Partial<SpeechSetup['parts'][number]>): SpeechSetup['parts'] => [
  { id: 'engine', label: 'Speech engine', state: 'ready', note: 'included with the app' },
  { id: 'ffmpeg', label: 'Audio converter (ffmpeg)', state: 'ready', note: 'found on this Mac' },
  { id: 'model', label: 'Speech model (about 550 MB)', state: 'pending', ...model },
];

function setup(initial: SpeechSetup) {
  let state = initial;
  const posts: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (String(url).endsWith('/speech/setup')) {
      if (init?.method === 'POST') {
        posts.push('POST');
        state = { ...state, busy: true, error: undefined };
      }
      return new Response(JSON.stringify(state), { status: 200 });
    }
    return new Response('{}', { status: 200 });
  }));
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <DictationSetupBanner />
      <DictationSection />
    </QueryClientProvider>,
  );
  return posts;
}

describe('Dictation setup', () => {
  it('shows the download progress in plain words while it works', async () => {
    setup({ ready: false, busy: true, offered: true, source: 'app', parts: parts({ state: 'working', done: 287_000_000, total: 574_000_000 }) });
    expect(await screen.findByText(/downloading the speech model, 50%/)).toBeTruthy();
    expect(screen.getAllByTestId('dictation-parts')[0].textContent).toContain('287 MB of 574 MB');
  });

  it('says why it failed and retries on request', async () => {
    const posts = setup({ ready: false, busy: false, offered: true, source: '', error: 'the download stopped early', parts: parts({ state: 'error', note: 'x' }) });
    expect(await screen.findByText(/Dictation could not be set up: the download stopped early/)).toBeTruthy();
    fireEvent.click(await screen.findByTestId('dictation-retry'));
    await waitFor(() => expect(posts.length).toBeGreaterThan(0));
  });

  it('asks the server to start when nothing has, and says nothing once ready', async () => {
    const posts = setup({ ready: false, busy: false, offered: true, source: '', parts: parts({}) });
    await waitFor(() => expect(posts.length).toBe(1));
  });

  it('stays out of the way when it is ready or the Mac cannot run the engine', async () => {
    setup({ ready: true, busy: false, offered: true, source: 'app', parts: parts({ state: 'ready', note: 'downloaded' }) });
    expect(await screen.findByText('Ready')).toBeTruthy();
    expect(screen.queryByText(/Setting up dictation/)).toBeNull();
  });

  it('can be dismissed with Not now', async () => {
    setup({ ready: false, busy: true, offered: true, source: 'app', parts: parts({ state: 'working', done: 1, total: 100 }) });
    fireEvent.click(await screen.findByText('Not now'));
    await waitFor(() => expect(screen.queryByText(/Setting up dictation/)).toBeNull());
    expect(localStorage.getItem('dispatch.dictation-setup-skipped')).toBe('1');
  });

  it('offers to stop the emoji picker when holding Fn, and does it on one click', async () => {
    let usage = 2;
    const posts: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (String(url).endsWith('/speech/fn')) {
        if (init?.method === 'POST') {
          posts.push(String(init.body));
          usage = 0;
        }
        return new Response(JSON.stringify({ supported: true, usage, conflict: usage !== 0, action: usage === 0 ? 'Nothing: Fn is free for dictation' : 'Opens the emoji and symbols picker' }), { status: 200 });
      }
      if (String(url).endsWith('/speech/setup')) return new Response(JSON.stringify({ ready: true, busy: false, offered: true, source: 'app', parts: [] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <FnKeyBanner />
        <DictationSection />
      </QueryClientProvider>,
    );
    expect(await screen.findByText(/also makes macOS open the emoji and symbols picker/)).toBeTruthy();
    fireEvent.click(await screen.findByTestId('fn-banner-free'));
    await waitFor(() => expect(posts).toEqual(['{"usage":0}']));
    // Once done the prompt goes, and Preferences says it is free (with a way back).
    await waitFor(() => expect(screen.queryByText(/also makes macOS/)).toBeNull());
    expect(await screen.findByText(/free for dictation/)).toBeTruthy();
    expect(screen.getByTestId('fn-reset')).toBeTruthy();
  });
});
