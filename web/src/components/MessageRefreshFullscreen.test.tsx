/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';

/**
 * Two things on every message of a thread: Refresh (read the conversation again from the source now, so a draft an agent
 * rewrote shows) and Full screen (a wide email over the whole window, since the side panel cannot hold it).
 */

const now = new Date().toISOString();
const item: InboxItem = {
  id: 'gmail-thread-a', source: 'gmail', title: 'Contract renewal', summary: 'Can you sign by Friday?', sender: 'Jane Doe',
  priority: 'medium', status: 'pending', read: false, sourceTime: now, externalUrl: 'https://mail.google.com/x', hasDraft: true,
  fullContent: '--- Mon, 28 Sep 2026 10:00:00 +0530 ---\nFrom: Jane Doe <jane@acme.com>\nTo: me@x.com\n\nCan you sign by Friday?',
};

beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));
afterEach(() => vi.unstubAllGlobals());

function mount(fullBody: (fresh: boolean) => unknown) {
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    calls.push(url);
    if (url.endsWith('/inbox')) {
      return new Response(JSON.stringify({ available: true, durable: true, items: [item], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' }] }), { status: 200 });
    }
    if (url.includes('/full')) return new Response(JSON.stringify(fullBody(url.includes('fresh=1'))), { status: 200 });
    return new Response(JSON.stringify({}), { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
  return calls;
}

const msgs = (draftText: string) => ({
  messages: [
    { id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: 'Can you sign by Friday?', html: '<p>Can you sign by Friday?</p>' },
    { id: draftText === 'old draft' ? 'd1' : 'd2', from: 'Me <me@x.com>', to: 'Jane Doe <jane@acme.com>', date: now, text: draftText, html: `<p>${draftText}</p>`, draft: true },
  ],
});

describe('Refresh on a message', () => {
  it('reads the conversation again from the source, and the new text replaces the old', async () => {
    const calls = mount((fresh) => msgs(fresh ? 'new draft' : 'old draft'));
    await screen.findAllByTestId('thread-message');
    await waitFor(() => expect(screen.getByTestId('reader-refresh')).toBeTruthy());
    expect(calls.some((c) => c.includes('fresh=1'))).toBe(false);
    fireEvent.click(screen.getByTestId('reader-refresh'));
    await waitFor(() => expect(calls.some((c) => c.includes('/gmail-thread-a/full?fresh=1'))).toBe(true));
    // The thread now carries the new draft's message id (Gmail changes it each time the draft changes).
    await waitFor(() => {
      const frames = Array.from(document.querySelectorAll('iframe[title="Message"]')) as HTMLIFrameElement[];
      expect(frames.some((f) => (f.getAttribute('srcdoc') ?? '').includes('new draft'))).toBe(true);
    });
  });

  it('says so when it could not read again, and the thread stays as it was', async () => {
    mount((fresh) => msgs(fresh ? 'new draft' : 'old draft'));
    await screen.findAllByTestId('thread-message');
    await waitFor(() => expect(screen.getByTestId('reader-refresh')).toBeTruthy());
    // From now on the provider cannot be reached.
    const ok = globalThis.fetch as unknown as (u: string) => Promise<Response>;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url.includes('fresh=1') ? new Response(JSON.stringify({ error: { message: 'Gmail is busy' } }), { status: 502 }) : ok(url))));
    fireEvent.click(screen.getByTestId('reader-refresh'));
    expect(await screen.findByTestId('refresh-error')).toBeTruthy();
    // Not stuck busy, and the old text is still there.
    await waitFor(() => expect((screen.getByTestId('reader-refresh') as HTMLButtonElement).disabled).toBe(false));
    const frames = Array.from(document.querySelectorAll('iframe[title="Message"]')) as HTMLIFrameElement[];
    expect(frames.some((f) => (f.getAttribute('srcdoc') ?? '').includes('old draft'))).toBe(true);
  });
});

describe('Where the controls sit', () => {
  it('refresh is in the reader header, not among the message tools', async () => {
    mount((fresh) => msgs(fresh ? 'new draft' : 'old draft'));
    await screen.findAllByTestId('thread-message');
    const refresh = await screen.findByTestId('reader-refresh');
    expect(refresh.closest('[data-testid=thread-message]')).toBeNull();
    expect(document.querySelectorAll('[data-testid=message-refresh]').length).toBe(0);
  });

  it('full screen shares a row with the message tools (Copy), so they line up', async () => {
    mount((fresh) => msgs(fresh ? 'new draft' : 'old draft'));
    await screen.findAllByTestId('thread-message');
    const fs = (await screen.findAllByTestId('message-fullscreen'))[0];
    const copy = within(fs.parentElement as HTMLElement).queryAllByRole('button').map((b) => b.textContent ?? '');
    expect(copy.some((t) => /Copy|Plain text|Load/.test(t))).toBe(true);
  });
});

describe('Full screen on a message', () => {
  it('shows that one message over the whole window, and Escape or Close brings the thread back', async () => {
    mount(() => msgs('old draft'));
    await screen.findAllByTestId('thread-message');
    await waitFor(() => expect(screen.getAllByTestId('message-fullscreen').length).toBeGreaterThan(0));
    expect(screen.queryByTestId('message-full')).toBeNull();
    fireEvent.click(screen.getAllByTestId('message-fullscreen')[0]);
    const full = await screen.findByTestId('message-full');
    // Over the whole window (a fixed layer on the page, not inside the side panel), and showing the message.
    expect(full.className).toContain('fixed inset-0');
    expect(full.parentElement).toBe(document.body);
    expect(full.textContent).toContain('Jane Doe');
    // Wide: the email's frame is not held to the readable 60rem.
    const frame = full.querySelector('iframe[title="Message"]') as HTMLIFrameElement;
    expect(frame).toBeTruthy();
    expect(frame.className).not.toContain('max-w-[60rem]');
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByTestId('message-full')).toBeNull());
    // And again, closed by its button.
    fireEvent.click(screen.getAllByTestId('message-fullscreen')[0]);
    fireEvent.click(await screen.findByTestId('message-full-close'));
    await waitFor(() => expect(screen.queryByTestId('message-full')).toBeNull());
  });
});
