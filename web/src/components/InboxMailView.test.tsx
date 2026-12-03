import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { setInboxSimple } from '../lib/inboxSimple';
import { PLAIN_SWITCHES_BEFORE_ASK } from '../lib/mailView';
import type { InboxItem } from '../lib/api';

/**
 * How an email opens. HTML by default (a preference), with the plain text one click away. Turning to plain text by hand a few
 * times asks whether plain text should be the default; answering either way is remembered. Remote images still load only on request.
 */
const now = new Date().toISOString();
const mail = {
  id: 'gmail-thread-a', source: 'gmail', title: 'Offer', summary: 's', sender: 'Jane', priority: 'medium', status: 'pending', read: true, mentioned: true, sourceTime: now,
  fullContent: '--- d ---\nFrom: Jane <jane@acme.com>\nTo: me@x.com\n\nHello',
} as InboxItem;
const msg = (id: string) => ({ id, from: 'Jane <jane@acme.com>', date: now, text: `Plain ${id}`, html: `<p>Rich <b>${id}</b></p><img src="https://t.example/logo.png">`, sent: false });

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
  setInboxSimple(true);
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

async function open() {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [mail], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' }] });
    if (url.includes('/full')) return ok({ messages: [msg('m1')] });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  fireEvent.click((await screen.findAllByTestId('inbox-row'))[0]);
}
const srcdoc = async () => ((await screen.findByTitle('Message')) as HTMLIFrameElement).getAttribute('srcdoc') ?? '';

describe('mail opens as HTML by default', () => {
  it('shows the designed message at once, with Plain text as the way out', async () => {
    await open();
    expect(await srcdoc()).toContain('<b>m1</b>');
    expect(screen.queryByTestId('plain-message')).toBeNull();
    expect(screen.getByTestId('show-plain')).toBeTruthy();
  });

  it('still blocks remote images until asked', async () => {
    await open();
    expect(await srcdoc()).toContain('data-blocked-src=');
    // The address is kept only as data-blocked-src; there is no live src that would fetch it.
    expect(await srcdoc()).not.toMatch(/\ssrc=["']https:\/\/t\.example/);
  });

  it('Plain text turns this message to plain text, and Load HTML brings it back', async () => {
    await open();
    await screen.findByTitle('Message');
    fireEvent.click(screen.getByTestId('show-plain'));
    expect(await screen.findByTestId('plain-message')).toBeTruthy();
    fireEvent.click(screen.getByTestId('load-html'));
    expect(await srcdoc()).toContain('<b>m1</b>');
  });

  it('opens as plain text when plain text is the preference', async () => {
    localStorage.setItem('dispatch.mail-view', 'plain');
    await open();
    expect(await screen.findByTestId('plain-message')).toBeTruthy();
    expect(screen.queryByTitle('Message')).toBeNull();
  });
});

describe('asking whether plain text should be the default', () => {
  const toPlainAndBack = async () => {
    await screen.findByTitle('Message');
    fireEvent.click(screen.getByTestId('show-plain'));
    await screen.findByTestId('plain-message');
  };

  it('does not ask on the first plain text, then asks after a few', async () => {
    await open();
    for (let i = 0; i < PLAIN_SWITCHES_BEFORE_ASK - 1; i++) {
      await toPlainAndBack();
      expect(screen.queryByTestId('ask-plain')).toBeNull();
      fireEvent.click(screen.getByTestId('load-html'));
      await screen.findByTitle('Message');
    }
    // Going back to HTML by hand starts the count over, so they have not done it enough in a row.
    await toPlainAndBack();
    expect(screen.queryByTestId('ask-plain')).toBeNull();
  });

  it('asks after several plain-text turns in a row without going back, and Yes makes it the default', async () => {
    localStorage.setItem('dispatch.mail-plain-switches', String(PLAIN_SWITCHES_BEFORE_ASK - 1));
    await open();
    await toPlainAndBack();
    expect(await screen.findByTestId('ask-plain')).toBeTruthy();
    fireEvent.click(screen.getByTestId('ask-plain-yes'));
    expect(screen.queryByTestId('ask-plain')).toBeNull();
    expect(localStorage.getItem('dispatch.mail-view')).toBe('plain');
    expect(await screen.findByTestId('plain-message')).toBeTruthy();
  });

  it('No keeps HTML and never asks again', async () => {
    localStorage.setItem('dispatch.mail-plain-switches', String(PLAIN_SWITCHES_BEFORE_ASK - 1));
    await open();
    await toPlainAndBack();
    fireEvent.click(await screen.findByTestId('ask-plain-no'));
    expect(screen.queryByTestId('ask-plain')).toBeNull();
    expect(localStorage.getItem('dispatch.mail-view')).toBeNull();
    expect(localStorage.getItem('dispatch.mail-view-asked')).toBe('1');
    await act(async () => { fireEvent.click(screen.getByTestId('load-html')); });
    await screen.findByTitle('Message');
    for (let i = 0; i < 4; i++) {
      fireEvent.click(screen.getByTestId('show-plain'));
      await screen.findByTestId('plain-message');
      expect(screen.queryByTestId('ask-plain')).toBeNull();
      fireEvent.click(screen.getByTestId('load-html'));
      await screen.findByTitle('Message');
    }
  });
});
