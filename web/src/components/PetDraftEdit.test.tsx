/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { PetEditCard, petEditNote, pickedRules, usePetDraftEdit } from './PetDraftEdit';
import { FloatingPet } from './FloatingPet';
import { PET_NOTE_EVENT, type PetNote } from '../lib/petNotes';
import type { PetEditQuestion } from '../lib/api';

// After you change a draft the pet announced, it asks what your edits say about how you write. Picking answers
// and "Teach it" saves the rules; "Just this once" and "Not now" keep nothing.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const edit: PetEditQuestion = {
  itemId: 'gmail-thread-T1', subject: 'Re: Report', at: '2026-10-28T10:00:00Z', observations: ['You dropped the greeting'],
  questions: [
    { q: 'No greeting, always?', options: [{ label: 'Always', rule: 'Open with just the first name, no greeting', source: 'gmail' }, { label: 'Just this once', rule: '' }] },
    { q: 'Shorter sign-off?', options: [{ label: 'Yes', rule: 'Sign off with just B' }, { label: 'No', rule: '' }] },
  ],
};

describe('pickedRules', () => {
  it('keeps the rule of each picked option, and nothing for "just this once"', () => {
    expect(pickedRules(edit, { 0: 0, 1: 0 })).toEqual([{ text: 'Open with just the first name, no greeting', source: 'gmail' }, { text: 'Sign off with just B', source: undefined }]);
    expect(pickedRules(edit, { 0: 1, 1: 1 })).toEqual([]);
    expect(pickedRules(edit, { 0: 0 })).toHaveLength(1);
  });
});

describe('petEditNote', () => {
  it('says what was changed and asks the questions, for the chat', () => {
    const t = petEditNote(edit);
    expect(t).toContain('Re: Report');
    expect(t).toContain('You dropped the greeting');
    expect(t).toContain('No greeting, always?');
    expect(t).toContain('Shorter sign-off?');
  });
});

describe('the card', () => {
  const mount = (onAnswer = vi.fn(), onClose = vi.fn(), onFinished = vi.fn()) => {
    render(<PetEditCard edit={edit} onAnswer={onAnswer} onClose={onClose} onFinished={onFinished} />);
    return { onAnswer, onClose, onFinished };
  };

  it('shows what it saw and the questions, and Teach it waits until every question has an answer', () => {
    mount();
    expect(screen.getByTestId('pet-draft-edit-saw').textContent).toContain('You dropped the greeting');
    const teach = screen.getByTestId('pet-draft-edit-save') as HTMLButtonElement;
    expect(teach.disabled).toBe(true);
    fireEvent.click(screen.getByRole('radio', { name: 'Always' }));
    expect(teach.disabled).toBe(true);
    fireEvent.click(screen.getByRole('radio', { name: 'Yes' }));
    expect(teach.disabled).toBe(false);
  });

  it('Teach it sends the picked rules and says it will write like that', async () => {
    const { onAnswer } = mount();
    fireEvent.click(screen.getByRole('radio', { name: 'Always' }));
    fireEvent.click(screen.getByRole('radio', { name: 'Yes' }));
    fireEvent.click(screen.getByTestId('pet-draft-edit-save'));
    await waitFor(() => expect(onAnswer).toHaveBeenCalledWith([{ text: 'Open with just the first name, no greeting', source: 'gmail' }, { text: 'Sign off with just B', source: undefined }]));
    expect(screen.getByTestId('pet-draft-edit-thanks').textContent).toContain('write like that');
  });

  it('"Just this once" on every question sends no rules and says so', async () => {
    const { onAnswer } = mount();
    fireEvent.click(screen.getByRole('radio', { name: 'Just this once' }));
    fireEvent.click(screen.getByRole('radio', { name: 'No' }));
    fireEvent.click(screen.getByTestId('pet-draft-edit-save'));
    await waitFor(() => expect(onAnswer).toHaveBeenCalledWith([]));
    expect(screen.getByTestId('pet-draft-edit-thanks').textContent).toContain('just this once');
  });

  it('after teaching, it stays to say so, then finishes; it never reports a dismissal', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const { onClose, onFinished } = mount();
      fireEvent.click(screen.getByRole('radio', { name: 'Always' }));
      fireEvent.click(screen.getByRole('radio', { name: 'Yes' }));
      fireEvent.click(screen.getByTestId('pet-draft-edit-save'));
      await waitFor(() => expect(screen.getByTestId('pet-draft-edit-thanks')).toBeTruthy());
      expect(onFinished).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(1700);
      expect(onFinished).toHaveBeenCalledTimes(1);
      expect(onClose).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it('Not now closes it and answers nothing', () => {
    const { onAnswer, onClose } = mount();
    fireEvent.click(screen.getByTestId('pet-draft-edit-dismiss'));
    expect(onClose).toHaveBeenCalled();
    expect(onAnswer).not.toHaveBeenCalled();
  });
});

describe('in the pet', () => {
  function stubServer(items: PetEditQuestion[]) {
    const posted: { action: string; [k: string]: unknown }[] = [];
    const calls: { method: string; url: string; body?: string }[] = [];
    vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: (m: { action: string }) => posted.push(m) }, petAsk: { postMessage: async () => '' } } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ method: init?.method ?? 'GET', url: String(url), body: init?.body as string | undefined });
      if (String(url).endsWith('/pet/draft-edits') && !init?.method) return new Response(JSON.stringify({ items }), { status: 200 });
      if (String(url).includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
      if (String(url).endsWith('/pet/drafts') || String(url).endsWith('/pet/routines')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    return { posted, calls };
  }
  const mountPet = () => render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);

  it('shows the card, asks the Mac for a window big enough to hold it, and keeps the question in the chat', async () => {
    const { posted } = stubServer([edit]);
    const notes: PetNote[] = [];
    window.addEventListener(PET_NOTE_EVENT, (e) => notes.push((e as CustomEvent<PetNote>).detail));
    mountPet();
    expect(await screen.findByTestId('pet-draft-edit')).toBeTruthy();
    const sizes = posted.filter((m) => m.action === 'size');
    expect(sizes[sizes.length - 1]).toMatchObject({ size: 'news', open: true });
    await waitFor(() => expect(notes.some((n) => n.text.includes('No greeting, always?') && n.itemId === 'gmail-thread-T1')).toBe(true));
  });

  it('Teach it posts the picked rules to the server, once', async () => {
    const { calls } = stubServer([edit]);
    mountPet();
    await screen.findByTestId('pet-draft-edit');
    fireEvent.click(screen.getByRole('radio', { name: 'Always' }));
    fireEvent.click(screen.getByRole('radio', { name: 'Yes' }));
    fireEvent.click(screen.getByTestId('pet-draft-edit-save'));
    await waitFor(() => expect(calls.filter((c) => c.method === 'POST' && c.url.endsWith('/pet/draft-edits/gmail-thread-T1/answer'))).toHaveLength(1));
    const post = calls.find((c) => c.method === 'POST' && c.url.includes('/answer'))!;
    expect(JSON.parse(post.body!).rules).toHaveLength(2);
    // The card stays up to say so (the server's list may be refreshed meanwhile), and is not yanked away.
    expect(screen.getByTestId('pet-draft-edit-thanks').textContent).toContain('write like that');
    expect(screen.getByTestId('pet-draft-edit')).toBeTruthy();
  });

  it('Not now tells the server to forget it', async () => {
    const { calls } = stubServer([edit]);
    mountPet();
    fireEvent.click(await screen.findByTestId('pet-draft-edit-dismiss'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/draft-edits/gmail-thread-T1'))).toBe(true));
  });

  it('stays up to say "Got it" even though the server forgets the question the moment it is answered', async () => {
    let answered = false;
    vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: () => undefined }, petAsk: { postMessage: async () => '' } } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.endsWith('/pet/draft-edits') && !init?.method) return new Response(JSON.stringify({ items: answered ? [] : [edit] }), { status: 200 });
      if (u.includes('/answer')) { answered = true; return new Response('{"rules":1,"remembered":1}', { status: 200 }); }
      if (u.includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
      if (u.endsWith('/pet/drafts') || u.endsWith('/pet/routines')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
    await screen.findByTestId('pet-draft-edit');
    fireEvent.click(screen.getByRole('radio', { name: 'Always' }));
    fireEvent.click(screen.getByRole('radio', { name: 'Yes' }));
    fireEvent.click(screen.getByTestId('pet-draft-edit-save'));
    await waitFor(() => expect(answered).toBe(true));
    // The list now comes back empty; the card must still be there, saying so.
    await new Promise((r) => setTimeout(r, 300));
    expect(screen.getByTestId('pet-draft-edit-thanks').textContent).toContain('write like that');
  });

  it('nothing is shown when the pet has no question', async () => {
    stubServer([]);
    mountPet();
    await new Promise((r) => setTimeout(r, 150));
    expect(screen.queryByTestId('pet-draft-edit')).toBeNull();
  });
});

describe('the hook', () => {
  it('is quiet while off (no question comes back)', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ items: [], off: true }), { status: 200 })));
    function Probe() {
      const e = usePetDraftEdit();
      return <p data-testid="probe">{e.edit ? 'ask' : 'quiet'}</p>;
    }
    render(<QueryClientProvider client={new QueryClient()}><Probe /></QueryClientProvider>);
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('quiet'));
  });
});
