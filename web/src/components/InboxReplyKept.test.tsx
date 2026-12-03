/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import * as React from 'react';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';
import { readReplyDraft } from '../lib/replyDrafts';
import { setInboxSimple } from '../lib/inboxSimple';

// A reply box left half-written on one message is there, as it was, after
// looking at another message and coming back. Send or Discard forgets it.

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
const mailA: InboxItem = {
  id: 'gmail-a', source: 'gmail', title: 'Quarterly numbers', summary: 'numbers', sender: 'Priya', priority: 'high', status: 'pending', read: false, sourceTime: now,
  fullContent: 'From: Priya <priya@example.com>\n\nCan you send the numbers?',
};
const mailB: InboxItem = {
  id: 'gmail-b', source: 'gmail', title: 'Offsite plan', summary: 'offsite', sender: 'Dan', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  fullContent: 'From: Dan <dan@example.com>\n\nThoughts on the offsite?',
};
const slackC: InboxItem = {
  id: 'slack-c', source: 'slack', title: '#support', summary: 'help', sender: 'Sandy', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  fullContent: 'Sandy: can someone look at this?',
};

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => {
  localStorage.clear();
  setInboxSimple(false); // these cover the full layout; the simple one has its own tests (InboxSimple*.test.tsx)
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
});

function mount(opts: { slow?: number } = {}) {
  aborted.length = 0;
  const calls: { url: string; method: string }[] = [];
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET' });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox'))
      return ok({
        available: true, durable: true, items: [mailA, mailB, slackC],
        sources: [
          { source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@example.com' },
          { source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false },
        ],
      });
    if (url.includes('/reply-to')) return ok({ to: ['Priya <priya@example.com>'], cc: [] });
    if (url.includes('/compose')) {
      const signal = init?.signal;
      await new Promise<void>((resolve, reject) => {
        const t = setTimeout(resolve, opts.slow ?? 0);
        signal?.addEventListener('abort', () => (clearTimeout(t), aborted.push(url), reject(new DOMException('aborted', 'AbortError'))));
      });
      return ok({ text: 'Generated: numbers by Friday.', tookMs: 5 });
    }
    if (url.match(/\/inbox\/actions(\?|$)/)) return ok({ actions: [], suggestions: [], matching: [] });
    if (url.includes('/reply')) return ok({ sent: true });
    return ok({});
  });
  vi.stubGlobal('fetch', fetchMock);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  return calls;
}

const aborted: string[] = [];
const row = (title: string) => screen.getAllByTestId('inbox-row').find((r) => r.textContent?.includes(title))!;
const open = async (title: string) => {
  await screen.findAllByTestId('inbox-row');
  fireEvent.click(within(row(title)).getByText(title));
};

describe('a reply in progress is kept per message', () => {
  it('email: switch away and back, the reply box is open with the text and people as left', async () => {
    mount();
    await open('Quarterly numbers');
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
    fireEvent.change(editorIn('Reply'), { target: { value: 'Numbers attached by Friday.' } });

    await open('Offsite plan');
    await waitFor(() => expect(screen.queryByTestId('email-composer')).toBeNull());
    // The list marks the message with a reply in progress.
    expect(within(row('Quarterly numbers')).getByTestId('row-reply-kept')).toBeTruthy();
    expect(within(row('Offsite plan')).queryByTestId('row-reply-kept')).toBeNull();

    await open('Quarterly numbers');
    await screen.findByTestId('email-composer');
    expect(editorIn('Reply').value).toContain('Numbers attached by Friday.');
    expect(screen.getByTestId('recipient-line').textContent).toContain('Priya');
  });

  it('email: Discard forgets it; coming back shows no box', async () => {
    mount();
    await open('Quarterly numbers');
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
    fireEvent.change(editorIn('Reply'), { target: { value: 'Not this one.' } });
    fireEvent.click(screen.getByLabelText('Discard'));
    expect(readReplyDraft('gmail-a')).toBeNull();
    await open('Offsite plan');
    await open('Quarterly numbers');
    await new Promise((r) => setTimeout(r, 400));
    expect(screen.queryByTestId('email-composer')).toBeNull();
    expect(readReplyDraft('gmail-a')).toBeNull();
  });

  it('email: Send forgets it', async () => {
    const calls = mount();
    await open('Quarterly numbers');
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
    fireEvent.change(editorIn('Reply'), { target: { value: 'Here you go.' } });
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/gmail-a/reply') && c.method === 'POST')).toBe(true));
    await waitFor(() => expect(screen.queryByTestId('email-composer')).toBeNull());
    await new Promise((r) => setTimeout(r, 400));
    expect(readReplyDraft('gmail-a')).toBeNull();
  });

  it('email: Generate keeps writing while you look at another message; the reply is there when you come back', async () => {
    mount({ slow: 300 });
    await open('Quarterly numbers');
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('busy'));
    await open('Offsite plan');
    // It lands on the message it was for, not the one on screen.
    await waitFor(() => expect(readReplyDraft('gmail-a')?.html).toContain('Generated: numbers by Friday.'), { timeout: 2000 });
    expect(readReplyDraft('gmail-b')).toBeNull();
    expect(screen.queryByTestId('email-composer')).toBeNull();
    await open('Quarterly numbers');
    await screen.findByTestId('email-composer');
    expect(editorIn('Reply').value).toContain('Generated: numbers by Friday.');
  });

  it('email: back before Generate is done shows Writing, then the text', async () => {
    mount({ slow: 500 });
    await open('Quarterly numbers');
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
    fireEvent.click(screen.getByTestId('compose-generate'));
    await open('Offsite plan');
    await open('Quarterly numbers');
    // Still writing: the wand shows it (a spinner, and it stops the writing when pressed).
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('busy'));
    await waitFor(() => expect(editorIn('Reply').value).toContain('Generated: numbers by Friday.'), { timeout: 2000 });
  });

  it('email: Discard while writing drops the result', async () => {
    mount({ slow: 300 });
    await open('Quarterly numbers');
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
    fireEvent.click(screen.getByTestId('compose-generate'));
    fireEvent.click(screen.getByLabelText('Discard'));
    await new Promise((r) => setTimeout(r, 600));
    expect(readReplyDraft('gmail-a')).toBeNull();
  });

  it('Slack: Generate keeps writing while away; the text is in the box on return', async () => {
    mount({ slow: 300 });
    await open('#support');
    await screen.findByLabelText('Reply in Slack');
    // The wand in the box's corner (the Generate button it replaced is gone).
    expect(screen.queryByRole('button', { name: /^Generate$/ })).toBeNull();
    fireEvent.click(screen.getByTestId('slack-generate'));
    await open('Offsite plan');
    await waitFor(() => expect(readReplyDraft('slack-c')?.text).toBe('Generated: numbers by Friday.'), { timeout: 2000 });
    await open('#support');
    expect(((await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement).value).toBe('Generated: numbers by Friday.');
  });

  it('email: Cancel while writing stops it (request aborted), keeps what you wrote, and shows no error', async () => {
    mount({ slow: 2000 });
    await open('Quarterly numbers');
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Priya'));
    fireEvent.change(editorIn('Reply'), { target: { value: 'My own start.' } });
    // The wand is the stop button while it writes (there is no separate Cancel).
    expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('message');
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('busy'));
    expect(screen.getByTestId('compose-generate').getAttribute('aria-label')).toBe('Stop writing');
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(aborted.some((u) => u.includes('/gmail-a/compose'))).toBe(true));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).not.toBe('busy'));
    expect(editorIn('Reply').value).toContain('My own start.');
    expect(screen.getByTestId('email-composer').textContent).not.toMatch(/abort/i);
    // The wand works again after a stop.
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('busy'));
  });

  it('Slack: the wand is the stop button while it writes, and stops it', async () => {
    mount({ slow: 2000 });
    await open('#support');
    await screen.findByLabelText('Reply in Slack');
    expect(screen.getByTestId('slack-generate').getAttribute('data-mode')).toBe('write');
    fireEvent.click(screen.getByTestId('slack-generate'));
    await waitFor(() => expect(screen.getByTestId('slack-generate').getAttribute('data-mode')).toBe('busy'));
    expect(screen.getByTestId('slack-generate').getAttribute('aria-label')).toBe('Stop writing');
    fireEvent.click(screen.getByTestId('slack-generate'));
    await waitFor(() => expect(aborted.some((u) => u.includes('/slack-c/compose'))).toBe(true));
    await waitFor(() => expect(screen.getByTestId('slack-generate').getAttribute('data-mode')).not.toBe('busy'));
    expect(readReplyDraft('slack-c')).toBeNull();
  });

  it('Slack: the text typed in the box is there after another message and back', async () => {
    mount();
    await open('#support');
    const box = (await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: 'On it, give me 10 min' } });
    await open('Offsite plan');
    await open('#support');
    expect(((await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement).value).toBe('On it, give me 10 min');
    // Emptying the box forgets it.
    fireEvent.change(screen.getByLabelText('Reply in Slack'), { target: { value: '' } });
    await waitFor(() => expect(readReplyDraft('slack-c')).toBeNull());
  });
});
