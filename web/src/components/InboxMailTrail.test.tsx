/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import * as React from 'react';
import { InboxPage } from './Inbox';
import { MailTrail } from './MailTrail';
import type { InboxItem } from '../lib/api';
import { readReplyDraft } from '../lib/replyDrafts';
import { setInboxSimple } from '../lib/inboxSimple';

// The earlier emails under a reply: shown where you write it, on by default, and your choice goes with the send.

vi.mock('@equal-work/ui', async (orig) => {
  const mod = await orig<typeof import('@equal-work/ui')>();
  const toHtml = (t: string) => (t ? t.split(/\n{2,}/).map((p) => `<p>${p.replace(/\n/g, '<br>')}</p>`).join('') : '');
  const toText = (h: string) => h.replace(/<\/p><p>/g, '\n\n').replace(/<br>/g, '\n').replace(/<[^>]+>/g, '');
  return {
    ...mod,
    // Like the real one: a box, and the toolbar's right end (where the AI write button sits) beside it.
    RichTextEditor: ({ value, onChange, placeholder, toolbarEnd }: { value: string; onChange: (h: string) => void; placeholder?: string; toolbarEnd?: React.ReactNode }) =>
      React.createElement(
        React.Fragment,
        null,
        toolbarEnd ? React.createElement('div', { 'data-testid': 'editor-toolbar-end' }, toolbarEnd) : null,
        React.createElement('textarea', { 'data-rich': '', value: toText(value), placeholder, onChange: (e: React.ChangeEvent<HTMLTextAreaElement>) => onChange(toHtml(e.target.value)) }),
      ),
  };
});
const editorIn = (label: string) => screen.getByLabelText(label).querySelector('textarea[data-rich]') as HTMLTextAreaElement;

const now = new Date().toISOString();
const gmail: InboxItem = {
  id: 'gmail-thread-A', source: 'gmail', title: 'Quote', summary: 'q', sender: 'Asha', priority: 'high', status: 'pending', read: false, sourceTime: now,
  fullContent: 'From: Asha <asha@client.example>\n\nOne question on the discount.',
};
const outlook: InboxItem = {
  id: 'outlook-conv-C1', source: 'outlook', conn: 'outlook', title: 'Contract', summary: 'c', sender: 'Ravi', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  fullContent: 'From: Ravi <ravi@client.example>\n\nPlease confirm.',
};
const TRAIL = {
  supported: true,
  cut: 2,
  messages: [
    { lead: 'On Mon, 26 Oct 2026 at 5:30 pm, Asha <asha@client.example> wrote:', text: 'Thanks, one question on the discount.' },
    { lead: 'On Sat, 24 Oct 2026 at 9:00 am, Me <me@x.in> wrote:', text: 'Sent the price list yesterday.' },
  ],
};

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => {
  localStorage.clear();
  setInboxSimple(false); // these cover the full layout; the simple one has its own tests (InboxSimple*.test.tsx)
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
});

function mount(items: InboxItem[], trail: unknown = TRAIL) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items, sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' }, { source: 'outlook', conn: 'outlook', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' }] });
    if (url.includes('/reply-to')) return ok({ to: ['Asha <asha@client.example>'], cc: [] });
    if (url.endsWith('/trail')) return ok(trail);
    if (url.match(/\/inbox\/actions(\?|$)/)) return ok({ actions: [], suggestions: [], matching: [] });
    if (url.includes('/reply')) return ok({ sent: true });
    return ok({});
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  return calls;
}
const openReply = async (title: string) => {
  await screen.findAllByTestId('inbox-row');
  fireEvent.click(within(screen.getAllByTestId('inbox-row').find((r) => r.textContent?.includes(title))!).getByText(title));
  fireEvent.click(await screen.findByTestId('tool-reply'));
  await screen.findByTestId('recipient-line');
};

describe('the reply box shows what goes under your words', () => {
  it('lists the earlier emails newest first, on by default, and sends the reply with them', async () => {
    const calls = mount([gmail]);
    await openReply('Quote');
    const panel = await screen.findByTestId('reply-trail');
    expect(panel.getAttribute('data-include')).toBe('1');
    expect((within(panel).getByTestId('reply-trail-include') as HTMLInputElement).checked).toBe(true);
    expect(panel.textContent).toMatch(/Include the earlier emails\s*\(2\)/);
    // Folded until asked for; then exactly the preview, with a note about what was left out.
    expect(screen.queryByTestId('reply-trail-body')).toBeNull();
    fireEvent.click(within(panel).getByTestId('reply-trail-toggle'));
    const body = screen.getByTestId('reply-trail-body');
    expect(body.textContent).toContain('Thanks, one question on the discount.');
    expect(body.textContent?.indexOf('discount')).toBeLessThan(body.textContent?.indexOf('price list') ?? 0);
    expect(body.textContent).toContain('2 older emails are left out');
    fireEvent.change(editorIn('Reply'), { target: { value: 'The discount is 10%.' } });
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/reply') && c.method === 'POST')).toBe(true));
    const sent = JSON.parse(calls.find((c) => c.url.endsWith('/reply') && c.method === 'POST')!.body!);
    expect(sent.noTrail).toBeUndefined();
  });

  it('unticking leaves them out, says so, and the reply goes with noTrail', async () => {
    const calls = mount([gmail]);
    await openReply('Quote');
    const panel = await screen.findByTestId('reply-trail');
    fireEvent.click(within(panel).getByTestId('reply-trail-include'));
    expect(panel.getAttribute('data-include')).toBe('0');
    expect(within(panel).getByTestId('reply-trail-off').textContent).toContain('will not see the conversation so far');
    fireEvent.change(editorIn('Reply'), { target: { value: 'Just this.' } });
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/reply') && c.method === 'POST')).toBe(true));
    expect(JSON.parse(calls.find((c) => c.url.endsWith('/reply') && c.method === 'POST')!.body!).noTrail).toBe(true);
  });

  it('the choice is kept with the half-written reply, like the text', async () => {
    mount([gmail]);
    await openReply('Quote');
    fireEvent.click(within(await screen.findByTestId('reply-trail')).getByTestId('reply-trail-include'));
    fireEvent.change(editorIn('Reply'), { target: { value: 'Draft words.' } });
    await waitFor(() => expect(readReplyDraft('gmail-thread-A')?.noTrail).toBe(true), { timeout: 3000 });
  });

  it('Outlook adds the conversation itself: nothing to preview, but the choice is offered and sent', async () => {
    const calls = mount([outlook], { supported: false, messages: [] });
    await openReply('Contract');
    const panel = await screen.findByTestId('reply-trail');
    expect(panel.textContent).toContain('Outlook adds the conversation under your reply itself.');
    expect(within(panel).queryByTestId('reply-trail-toggle')).toBeNull();
    fireEvent.click(within(panel).getByTestId('reply-trail-include'));
    fireEvent.change(editorIn('Reply'), { target: { value: 'Confirmed.' } });
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/reply') && c.method === 'POST')).toBe(true));
    expect(JSON.parse(calls.find((c) => c.url.endsWith('/reply') && c.method === 'POST')!.body!).noTrail).toBe(true);
  });
});

describe('MailTrail on its own', () => {
  const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;
  it('says nothing for a thread with no earlier emails', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ supported: true, messages: [] }), { status: 200 })));
    render(wrap(<MailTrail itemId="gmail-thread-Z" include onInclude={() => {}} />));
    await new Promise((r) => setTimeout(r, 40));
    expect(screen.queryByTestId('mail-trail')).toBeNull();
  });
  it('a lone "cut" email is named in the singular', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ supported: true, cut: 1, messages: [{ lead: 'x wrote:', text: 'hi' }] }), { status: 200 })));
    render(wrap(<MailTrail itemId="gmail-thread-Z" include onInclude={() => {}} />));
    fireEvent.click(await screen.findByTestId('mail-trail-toggle'));
    expect(screen.getByTestId('mail-trail-body').textContent).toContain('1 older email is left out');
  });
});
