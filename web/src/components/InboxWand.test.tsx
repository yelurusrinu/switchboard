/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { editorIn } from '../lib/mailSelection';
import type { InboxItem } from '../lib/api';
import { setInboxSimple } from '../lib/inboxSimple';

// The wand in the real reply box with the real rich editor: what it sends to the
// writer (nothing typed / typed text / a selection), where the rewrite lands, that
// the signature is never rewritten, and where the "what you changed" card appears.

const now = new Date().toISOString();
const mail: InboxItem = {
  id: 'gmail-a', source: 'gmail', title: 'Quarterly numbers', summary: 'numbers', sender: 'Priya', priority: 'high', status: 'pending', read: false, sourceTime: now,
  fullContent: 'From: Priya <priya@example.com>\n\nCan you send the numbers by Friday?',
};

type Call = { url: string; method: string; body?: string };
let calls: Call[] = [];
let reply = 'Rewritten.';

function mount(opts: { signature?: string } = {}) {
  calls = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body ? String(init.body) : undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [mail], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@example.com', settings: { signature: opts.signature ?? '' } }] });
    if (url.includes('/reply-to')) return ok({ to: ['Priya <priya@example.com>'], cc: [] });
    if (url.includes('/compose')) return ok({ text: reply, tookMs: 5 });
    if (url.includes('/learn')) return ok({ changed: true, observations: ['Shorter than the draft'], questions: [{ q: 'Keep replies short?', options: [{ label: 'Always', rule: 'Keep replies short' }, { label: 'Just this once', rule: '' }] }] });
    if (url.endsWith('/reply')) return ok({ sent: true });
    if (url.includes('/full')) return ok({ messages: [] });
    return ok({});
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
}

const real = () => editorIn(screen.getByLabelText('Reply')) as unknown as {
  commands: { setContent(h: string, emit?: boolean): boolean; setTextSelection(r: { from: number; to: number }): boolean };
  state: { doc: { textContent: string } };
  getHTML(): string;
};
const composeCalls = () => calls.filter((c) => c.url.includes('/compose')).map((c) => JSON.parse(c.body!));
async function openReply() {
  await screen.findByTestId('inbox-reader');
  fireEvent.click(screen.getByTestId('tool-reply'));
  await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
  await waitFor(() => expect(editorIn(screen.getByLabelText('Reply'))).not.toBeNull());
}

beforeEach(() => {
  localStorage.clear();
  setInboxSimple(false); // these cover the full layout; the simple one has its own tests (InboxSimple*.test.tsx)
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
});
afterEach(() => vi.unstubAllGlobals());

describe('the wand in the reply box', () => {
  it('is an icon and a word in the formatting row, in line with the buttons beside it', async () => {
    mount();
    await openReply();
    const wand = screen.getByTestId('compose-generate');
    const row = screen.getByLabelText('Reply').querySelector('[data-testid=editor-toolbar]') as HTMLElement;
    expect(row.contains(wand)).toBe(true);
    expect(wand.querySelector('svg')).not.toBeNull();
    // The word: Write with nothing typed, Rewrite once there is a message, Rewrite selection with words picked, Stop while it works.
    expect(wand.textContent?.trim()).toBe('Write');
    expect(wand.className).toContain('h-7');
    expect(wand.className).not.toContain('rounded-full');
    expect(wand.className).not.toContain('w-8');
    expect(wand.closest('[class*="absolute"]')).toBeNull();
  });

  it('is the same icon-and-word button in the forward box', async () => {
    mount();
    await screen.findByTestId('inbox-reader');
    fireEvent.click(screen.getByTestId('tool-forward'));
    await waitFor(() => expect(screen.getByLabelText('Forward note')).toBeTruthy());
    const wand = await screen.findByTestId('compose-generate');
    const row = screen.getByLabelText('Forward note').querySelector('[data-testid=editor-toolbar]') as HTMLElement;
    expect(row.contains(wand)).toBe(true);
    expect(wand.textContent?.trim()).toBe('Write');
  });

  it('says Rewrite once there is a message to rewrite', async () => {
    mount();
    await openReply();
    act(() => void real().commands.setContent('<p>Yes, Friday works.</p>', true));
    await waitFor(() => expect(screen.getByTestId('compose-generate').textContent?.trim()).toBe('Rewrite'));
  });

  it('has no Regenerate button and no "what to say" box any more', async () => {
    mount();
    await openReply();
    expect(screen.queryByText(/Regenerate/)).toBeNull();
    expect(screen.queryByLabelText('What the draft should say')).toBeNull();
    expect(screen.getByTestId('mail-wand-slot').contains(screen.getByTestId('compose-generate'))).toBe(true);
  });

  it('with the whole message typed it sends that message, and no selection', async () => {
    reply = 'Hi Priya,\n\nYes, I will send the numbers by Friday.\n\nThanks';
    mount();
    await openReply();
    act(() => void real().commands.setContent('<p>yes will send friday</p>', true));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('message'));
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(real().state.doc.textContent).toContain('I will send the numbers by Friday'));
    const asked = composeCalls()[0];
    expect(asked).toMatchObject({ mode: 'reply', current: 'yes will send friday' });
    expect(asked.selection).toBeUndefined();
    expect(real().state.doc.textContent).not.toContain('yes will send friday');
  });

  it('with some text selected it sends the selection and changes only that', async () => {
    reply = 'I can send them by Friday';
    mount();
    await openReply();
    act(() => void real().commands.setContent('<p>Hi Priya, yes will send friday. Thanks, B</p>', true));
    const at = real().state.doc.textContent.indexOf('yes will send friday');
    act(() => void real().commands.setTextSelection({ from: at + 1, to: at + 1 + 'yes will send friday'.length }));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('selection'));
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(real().state.doc.textContent).toContain('Hi Priya, I can send them by Friday. Thanks, B'));
    expect(composeCalls()[0]).toMatchObject({ mode: 'reply', selection: 'yes will send friday', current: expect.stringContaining('Hi Priya') });
  });

  it('uses the selection as it is at the press, not as it was a moment ago', async () => {
    reply = 'Rewritten whole.';
    mount();
    await openReply();
    act(() => void real().commands.setContent('<p>Hi Priya, yes will send friday. Thanks, B</p>', true));
    const at = real().state.doc.textContent.indexOf('yes will send friday');
    act(() => void real().commands.setTextSelection({ from: at + 1, to: at + 1 + 'yes will send friday'.length }));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('selection'));
    // The selection is dropped (a click in the text) and the wand is pressed before the box has re-read it.
    act(() => void real().commands.setTextSelection({ from: at + 3, to: at + 3 }));
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(composeCalls()).toHaveLength(1));
    expect(composeCalls()[0].selection).toBeUndefined();
    expect(composeCalls()[0].current).toContain('Hi Priya');
  });

  it('never sends the signature to the writer, and keeps it as it was', async () => {
    reply = 'Hi Priya,\n\nSent by Friday.';
    mount({ signature: 'Bhargava\nEqual' });
    await openReply();
    await waitFor(() => expect(real().state.doc.textContent).toContain('Bhargava'));
    act(() => void real().commands.setContent('<p>will send friday</p><p></p><p>Bhargava<br>Equal</p>', true));
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(real().state.doc.textContent).toContain('Sent by Friday'));
    expect(composeCalls()[0].current).toBe('will send friday');
    expect(real().state.doc.textContent.endsWith('BhargavaEqual')).toBe(true);
    expect(real().state.doc.textContent.match(/Bhargava/g)).toHaveLength(1);
  });

  it('while writing the wand is the stop button, and nothing else on the box moves', async () => {
    mount();
    let release: (r: Response) => void = () => {};
    const f = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
    const orig = f.getMockImplementation() as (u: string, i?: RequestInit) => Promise<Response>;
    f.mockImplementation((url: string, init?: RequestInit) => (String(url).includes('/compose') ? new Promise<Response>((r) => (release = r)) : orig(url, init)));
    await openReply();
    act(() => void real().commands.setContent('<p>my start</p>', true));
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('busy'));
    expect(real().state.doc.textContent).toContain('my start');
    release(new Response(JSON.stringify({ text: 'Done.', tookMs: 1 }), { status: 200 }));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).not.toBe('busy'));
  });
});

describe('what you changed, after sending', () => {
  it('shows beside the reply box (under the Reply button), not at the bottom of the page', async () => {
    reply = 'Hi Priya,\n\nYes, I will send the numbers by Friday.\n\nThanks';
    mount();
    await openReply();
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(real().state.doc.textContent).toContain('Yes, I will send the numbers'));
    act(() => void real().commands.setContent('<p>Hi Priya, Friday.</p>', true));
    fireEvent.click(screen.getByTestId('compose-send'));
    const card = await screen.findByTestId('style-check');
    // In the thread's top area (where the tools and the reply box are), before the messages.
    const messages = screen.getByTestId('thread-card');
    expect(card.compareDocumentPosition(messages) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const thread = screen.getByTestId('inbox-thread');
    expect(thread.contains(card)).toBe(true);
    const toolbar = within(thread).getByRole('toolbar', { name: 'Thread' });
    expect(toolbar.compareDocumentPosition(card) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

