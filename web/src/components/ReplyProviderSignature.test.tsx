/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { editorIn } from '../lib/mailSelection';
import type { InboxItem } from '../lib/api';
import { setInboxSimple } from '../lib/inboxSimple';

/**
 * A reply carries the signature the MAIL PROVIDER (Gmail) has for the account, shown under the editor exactly as the provider has it
 * (its own markup, its logo at the size it names), not inside the editor, which rewrites the markup it holds.
 */

const now = new Date().toISOString();
const mail: InboxItem = {
  id: 'gmail-a', source: 'gmail', title: 'Quarterly numbers', summary: 'numbers', sender: 'Priya', priority: 'high', status: 'pending', read: false, sourceTime: now,
  fullContent: 'From: Priya <priya@example.com>\n\nCan you send the numbers by Friday?',
} as unknown as InboxItem;

const GMAIL_SIG =
  '<div dir="ltr" class="gmail_signature"><div dir="ltr"><div>Bhargava Chinthoju<br></div><div>Architect, Equal</div><div><img src="https://ci3.googleusercontent.com/mail-sig/AIorK4x" width="200" height="100"><br></div></div></div>';

type Call = { url: string; method: string; body?: string };
let calls: Call[] = [];
let sigDelay = 0;
let providerHtml = GMAIL_SIG;

function mount(opts: { ownSignature?: string } = {}) {
  calls = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body ? String(init.body) : undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [mail], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@example.com', settings: { signature: opts.ownSignature ?? '' } }] });
    if (url.includes('/signature')) {
      if (sigDelay) await new Promise((r) => setTimeout(r, sigDelay));
      return ok({ html: providerHtml, source: providerHtml ? 'gmail' : '' });
    }
    if (url.includes('/reply-to')) return ok({ to: ['Priya <priya@example.com>'], cc: [] });
    if (url.endsWith('/reply')) return ok({ sent: true });
    if (url.includes('/full')) return ok({ messages: [] });
    return ok({});
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
}

const real = () => editorIn(screen.getByLabelText('Reply')) as unknown as {
  commands: { setContent(h: string, emit?: boolean): boolean };
  state: { doc: { textContent: string } };
  getHTML(): string;
};
async function openReply() {
  await screen.findByTestId('inbox-reader');
  fireEvent.click(screen.getByTestId('tool-reply'));
  await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
  await waitFor(() => expect(editorIn(screen.getByLabelText('Reply'))).not.toBeNull());
}
const replyBody = () => JSON.parse(calls.filter((c) => c.url.endsWith('/reply')).at(-1)!.body!) as { text: string; html?: string; signature?: string };

beforeEach(() => {
  localStorage.clear();
  setInboxSimple(false);
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
  sigDelay = 0;
  providerHtml = GMAIL_SIG;
});
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const shown = () => screen.queryByTestId('provider-signature');

describe('the reply box shows the mail provider\'s signature as the provider has it', () => {
  it('shows it under the editor with the logo at the width and height Gmail names, below a "-- " line', async () => {
    mount();
    await openReply();
    await waitFor(() => expect(shown()).not.toBeNull());
    expect(shown()!.textContent).toContain('Bhargava Chinthoju');
    const img = shown()!.querySelector('img')!;
    expect(img.getAttribute('src')).toBe('https://ci3.googleusercontent.com/mail-sig/AIorK4x');
    expect(img.getAttribute('width')).toBe('200');
    expect(img.getAttribute('height')).toBe('100');
    // The "-- " line comes first, before the signature's own markup.
    expect(Array.from(shown()!.querySelectorAll('div')).some((d) => d.textContent === '-- ')).toBe(true);
  });

  it('keeps it out of the editor, so the editor cannot rewrite it', async () => {
    mount();
    await openReply();
    await waitFor(() => expect(shown()).not.toBeNull());
    expect(real().state.doc.textContent).not.toContain('Bhargava Chinthoju');
    expect(real().getHTML()).not.toContain('mail-sig');
  });

  it('prefers it to the app\'s own text signature', async () => {
    mount({ ownSignature: 'Own text sig' });
    await openReply();
    await waitFor(() => expect(shown()).not.toBeNull());
    expect(real().state.doc.textContent).not.toContain('Own text sig');
    expect(shown()!.textContent).not.toContain('Own text sig');
  });

  it('keeps the app\'s own text signature in the editor for an account whose provider has none (Outlook)', async () => {
    providerHtml = '';
    mount({ ownSignature: 'Own text sig' });
    await openReply();
    await waitFor(() => expect(real().state.doc.textContent).toContain('Own text sig'));
    expect(shown()).toBeNull();
  });

  it('arriving after the box is open: the starting text signature leaves, what was typed stays', async () => {
    sigDelay = 400;
    mount({ ownSignature: 'Own text sig' });
    await openReply();
    act(() => void real().commands.setContent('<p>On it, will send by Friday.</p><p></p><p>Own text sig</p>', true));
    await waitFor(() => expect(shown()).not.toBeNull(), { timeout: 3000 });
    await waitFor(() => expect(real().state.doc.textContent).not.toContain('Own text sig'));
    expect(real().state.doc.textContent).toContain('On it, will send by Friday.');
  });

  it('never removes text you wrote that is not the signature', async () => {
    sigDelay = 400;
    mount();
    await openReply();
    act(() => void real().commands.setContent('<p>Thanks, Asha</p>', true));
    await waitFor(() => expect(real().state.doc.textContent).toContain('Thanks, Asha'));
    await new Promise((r) => setTimeout(r, 700));
    expect(real().state.doc.textContent).toContain('Thanks, Asha');
  });

  it('what is sent is the typed words as html plus the provider\'s signature block, byte for byte as the provider has it', async () => {
    mount();
    await openReply();
    await waitFor(() => expect(shown()).not.toBeNull());
    act(() => void real().commands.setContent('<p>Hi</p>', true));
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/reply'))).toBe(true));
    const sent = replyBody();
    expect(sent.html).toContain('Hi');
    expect(sent.signature).toContain('mail-sig/AIorK4x');
    expect(sent.signature).toContain('width="200"');
    expect(sent.signature).toContain('height="100"');
    expect(sent.html).not.toContain('Bhargava Chinthoju');
  });

  it('with the signature removed from this message, none is sent', async () => {
    mount();
    await openReply();
    await waitFor(() => expect(shown()).not.toBeNull());
    fireEvent.click(screen.getByLabelText('Remove the signature from this message'));
    expect(shown()).toBeNull();
    act(() => void real().commands.setContent('<p>Just this, no signature.</p>', true));
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/reply'))).toBe(true));
    const sent = replyBody();
    expect(sent.signature).toBeUndefined();
    expect(sent.html ?? '').not.toContain('mail-sig');
  });
});
