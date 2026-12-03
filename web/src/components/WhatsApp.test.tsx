import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConnectorsSection } from './Connectors';

/**
 * WhatsApp in Preferences → Connectors. Read only, in a window of the Mac app. The window is the Mac app's: here a stub
 * stands in for it, recording what the page asks of it.
 */
const asked: unknown[] = [];

function mac(on: boolean) {
  const w = window as unknown as { webkit?: unknown };
  if (on) w.webkit = { messageHandlers: { whatsapp: { postMessage: (b: unknown) => asked.push(b) } } };
  else delete w.webkit;
}

beforeEach(() => {
  asked.length = 0;
});
afterEach(() => {
  vi.unstubAllGlobals();
  mac(false);
});

const wa = (extra = {}) => ({ source: 'whatsapp', conn: 'whatsapp', connected: true, hasCredentials: true, syncing: false, account: 'WhatsApp Web', lastSyncAt: new Date().toISOString(), lastSyncCount: 1, settings: { channels: ['Ops team'], names: { 'Ops team': 'Ops team' } }, ...extra });

function serve(sources: unknown[], state = { state: 'ready', at: '', rows: 3, picked: ['Ops team'] }) {
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method) calls.push(`${init.method} ${url}`);
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [], sources }), { status: 200 });
    if (url.endsWith('/whatsapp/state')) return new Response(JSON.stringify(state), { status: 200 });
    if (url.includes('/options')) return new Response(JSON.stringify({ items: [{ id: 'Family', name: 'Family' }, { id: 'Ops team', name: 'Ops team' }] }), { status: 200 });
    if (url.includes('/connect')) return new Response(JSON.stringify({ connected: true, account: 'WhatsApp Web' }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  vi.stubGlobal('confirm', vi.fn(() => true));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ConnectorsSection /></QueryClientProvider>);
  return calls;
}

describe('the WhatsApp connector', () => {
  it('the account line says chats and read only, not Slack\'s DMs and channels', async () => {
    mac(true);
    serve([wa()]);
    const card = await screen.findByTestId('service-whatsapp');
    const row = within(card).getByTestId('account-row').textContent ?? '';
    expect(row).toMatch(/1 chat picked · read only/);
    expect(row).not.toMatch(/DMs|mentions|@here|channel|7 days/);
  });

  it('connects, then shows the window where you sign in', async () => {
    mac(true);
    const calls = serve([{ source: 'whatsapp', conn: 'whatsapp', connected: false, hasCredentials: true, syncing: false }]);
    const card = await screen.findByTestId('service-whatsapp');
    expect(card.textContent).toContain('Read only');
    fireEvent.click(within(card).getByTestId('connect-whatsapp'));
    await waitFor(() => expect(calls.some((c) => c.includes('/inbox/sources/whatsapp/connect'))).toBe(true));
    await waitFor(() => expect(asked).toContainEqual({ action: 'show' }));
  });

  it('outside the Mac app it says so and connects nothing', async () => {
    mac(false);
    const calls = serve([{ source: 'whatsapp', conn: 'whatsapp', connected: false, hasCredentials: true, syncing: false }]);
    const card = await screen.findByTestId('service-whatsapp');
    fireEvent.click(within(card).getByTestId('connect-whatsapp'));
    expect(await screen.findByTestId('whatsapp-needs-app')).toBeTruthy();
    expect(calls.some((c) => c.includes('/connect'))).toBe(false);
    expect(asked).toEqual([]);
  });

  it('says what the window is doing, in words, and offers the window', async () => {
    mac(true);
    serve([wa()], { state: 'qr', at: '', rows: 0, picked: [] });
    const card = await screen.findByTestId('service-whatsapp');
    fireEvent.click(within(within(card).getByTestId('account-row')).getByTitle('What this account syncs'));
    await waitFor(() => expect(screen.getByTestId('whatsapp-status').textContent).toMatch(/scan the code with your phone/i));
    fireEvent.click(screen.getByTestId('whatsapp-show'));
    expect(asked).toContainEqual({ action: 'show' });
  });

  it('says it plainly when WhatsApp did not accept the window, and that nothing is read', async () => {
    mac(true);
    serve([wa()], { state: 'unsupported', at: '', rows: 0, picked: [] });
    const card = await screen.findByTestId('service-whatsapp');
    fireEvent.click(within(within(card).getByTestId('account-row')).getByTitle('What this account syncs'));
    await waitFor(() => expect(screen.getByTestId('whatsapp-status').textContent).toMatch(/did not accept.*nothing is read/i));
  });

  it('does not claim to be reading when it is signed in but cannot read the list', async () => {
    mac(true);
    serve([wa()], { state: 'ready', at: '', rows: 0, picked: ['Ops team'] });
    const card = await screen.findByTestId('service-whatsapp');
    fireEvent.click(within(within(card).getByTestId('account-row')).getByTitle('What this account syncs'));
    await waitFor(() => expect(screen.getByTestId('whatsapp-status').textContent).toMatch(/could not read the chat list/i));
    expect(screen.getByTestId('whatsapp-status').textContent).not.toMatch(/is reading the chats you pick/i);
  });

  it('lets you pick chats from the ones the window has shown, and saves the pick', async () => {
    mac(true);
    const calls = serve([wa({ settings: {} })]);
    const card = await screen.findByTestId('service-whatsapp');
    fireEvent.click(within(within(card).getByTestId('account-row')).getByTitle('What this account syncs'));
    fireEvent.click(await screen.findByRole('button', { name: /Add chats/i }));
    expect(screen.getByLabelText('Filter chats')).toBeTruthy();
    expect(screen.queryByText(/Add channels/i)).toBeNull();
    fireEvent.click(await screen.findByLabelText(/Family/));
    await waitFor(() => expect(calls.some((c) => c.startsWith('PUT') && c.includes('/inbox/sources/whatsapp/settings'))).toBe(true));
  });

  it('disconnecting also signs the window out', async () => {
    mac(true);
    const calls = serve([wa()]);
    const card = await screen.findByTestId('service-whatsapp');
    fireEvent.click(within(within(card).getByTestId('account-row')).getByTestId('account-menu'));
    fireEvent.click(await screen.findByRole('menuitem', { name: /Disconnect/ }));
    expect((window.confirm as unknown as { mock: { calls: string[][] } }).mock.calls[0][0]).toMatch(/Your WhatsApp itself is not touched/);
    await waitFor(() => expect(calls.some((c) => c.startsWith('DELETE') && c.includes('/inbox/sources/whatsapp'))).toBe(true));
    await waitFor(() => expect(asked).toContainEqual({ action: 'forget' }));
  });

  it('the page can ask the window for nothing but show, start, stop and forget', async () => {
    const { whatsappWindow } = await import('../lib/whatsappBridge');
    mac(true);
    for (const a of ['show', 'start', 'stop', 'forget'] as const) expect(whatsappWindow(a)).toBe(true);
    expect(asked).toEqual([{ action: 'show' }, { action: 'start' }, { action: 'stop' }, { action: 'forget' }]);
    mac(false);
    expect(whatsappWindow('show')).toBe(false);
  });
});

import { InboxPage, parseConversation } from './Inbox';
import type { InboxItem } from '../lib/api';

const chat: InboxItem = {
  id: 'whatsapp-0123456789abcdef', source: 'whatsapp', title: 'Ops team', summary: 'KYC file is pending', sender: 'Ravi', channel: 'Ops team',
  folder: 'Chats', priority: 'medium', status: 'pending', read: false, sourceTime: new Date().toISOString(),
  fullContent: '[10:15 AM] Ravi: KYC file is pending\n\n[10:20 AM] You: On it\n\n(This is what Dispatch saw in WhatsApp Web. Older messages are only in WhatsApp.)',
} as InboxItem;

describe('a WhatsApp chat in the Inbox', () => {
  beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));

  it('has no composer, says why, and can open the window', async () => {
    mac(true);
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`);
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [chat], sources: [wa()] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const note = await screen.findByTestId('whatsapp-readonly');
    expect(note.textContent).toMatch(/Read only\. Answer Ops team in WhatsApp/);
    // Not one of the other sources' reply boxes, and no reply is possible from here.
    expect(screen.queryByTestId('freshdesk-composer')).toBeNull();
    expect(screen.queryByLabelText(/Reply/i)).toBeNull();
    fireEvent.click(within(note).getByTestId('whatsapp-open'));
    expect(asked).toContainEqual({ action: 'show' });
    expect(calls.some((c) => c.includes('/reply'))).toBe(false);
  });

  it('outside the Mac app there is no button to open a window', async () => {
    mac(false);
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [chat], sources: [wa()] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const note = await screen.findByTestId('whatsapp-readonly');
    expect(within(note).queryByTestId('whatsapp-open')).toBeNull();
  });

  it('reads the stored chat back into who said what', () => {
    const m = parseConversation(chat);
    expect(m[0]).toMatchObject({ who: 'Ravi', when: '10:15 AM', body: 'KYC file is pending' });
    expect(m[1]).toMatchObject({ who: 'You', when: '10:20 AM', body: 'On it' });
  });
});

// The chat is one thread of messages, like Slack's: every message its own block, oldest first, with a real date.
describe('a WhatsApp chat reads as a thread of messages', () => {
  it('splits the stored thread into one message per block, with who and when', async () => {
    const { parseConversation } = await import('./Inbox');
    const thread = [
      '[9 Nov] Mamtha HDFC HR: This was visible in RH',
      '[10 Nov 10:12] Simon: Sure @ Nat\nsecond line: with a colon',
      '[10 Nov 10:20] You: On it',
      '(This is what Dispatch saw in WhatsApp Web. Older messages are only in WhatsApp.)',
    ].join('\n\n');
    const msgs = parseConversation({ id: 'whatsapp-1', source: 'whatsapp', title: 'HDFC war room', summary: 'On it', sender: 'Simon', fullContent: thread } as never);
    expect(msgs.slice(0, 3)).toEqual([
      { who: 'Mamtha HDFC HR', when: '9 Nov', body: 'This was visible in RH' },
      { who: 'Simon', when: '10 Nov 10:12', body: 'Sure @ Nat\nsecond line: with a colon' },
      { who: 'You', when: '10 Nov 10:20', body: 'On it' },
    ]);
    // The note about what Switchboard saw is shown once, last, and is not a message from anyone.
    expect(msgs).toHaveLength(4);
    expect(msgs[3]).toMatchObject({ who: 'Switchboard', body: '' });
  });
});

// "Load older messages" and the signed-out notice, on the chat itself.
describe('older messages and sign-in, on the chat', () => {
  beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));

  const open = async (state = 'ready') => {
    const calls: { m: string; url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ m: init?.method ?? 'GET', url, body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [chat], sources: [wa()] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [] }), { status: 200 });
      if (url.endsWith('/whatsapp/state')) return new Response(JSON.stringify({ state, at: '', rows: state === 'ready' ? 3 : 0, picked: ['Ops team'] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await screen.findByTestId('whatsapp-readonly');
    return calls;
  };

  it('says plainly when WhatsApp is signed out, with a button to show the code', async () => {
    mac(true);
    await open('qr');
    const warn = await screen.findByTestId('whatsapp-signedout');
    expect(warn.textContent).toMatch(/signed out/i);
    fireEvent.click(within(warn).getByTestId('whatsapp-signin'));
    expect(asked).toContainEqual({ action: 'show' });
    // Nothing can be loaded while signed out.
    expect((screen.getByTestId('whatsapp-older') as HTMLButtonElement).disabled).toBe(true);
  });

  it('shows no signed-out notice when it is signed in', async () => {
    mac(true);
    await open('ready');
    await waitFor(() => expect(screen.queryByTestId('whatsapp-signedout')).toBeNull());
  });

  it('asks first, with the warning and the choices, and only then loads: the request is recorded, then the window is asked', async () => {
    mac(true);
    const calls = await open('ready');
    expect(asked.some((a) => (a as { action?: string }).action === 'loadOlder')).toBe(false);
    fireEvent.click(screen.getByTestId('whatsapp-older'));
    const panel = await screen.findByTestId('whatsapp-older-panel');
    expect(panel.textContent).toMatch(/marks it as read/i);
    expect(panel.textContent).toMatch(/may not like/i);
    // Still nothing asked of the window until Load is pressed.
    expect(asked.some((a) => (a as { action?: string }).action === 'loadOlder')).toBe(false);
    fireEvent.click(within(panel).getByTestId('whatsapp-count-30'));
    fireEvent.click(within(panel).getByTestId('whatsapp-older-go'));
    await waitFor(() => expect(asked).toContainEqual({ action: 'loadOlder', chat: 'Ops team', count: 30 }));
    const post = calls.find((c) => c.m === 'POST' && c.url.endsWith('/whatsapp/history'));
    expect(JSON.parse(post!.body!)).toEqual({ chat: 'Ops team', count: 30 });
    expect(await screen.findByTestId('whatsapp-older-progress')).toBeTruthy();
  });

  it('shows progress, can be stopped, and says how it ended', async () => {
    mac(true);
    await open('ready');
    fireEvent.click(screen.getByTestId('whatsapp-older'));
    fireEvent.click(await screen.findByTestId('whatsapp-older-go'));
    await screen.findByTestId('whatsapp-older-progress');
    act(() => void window.dispatchEvent(new CustomEvent('whatsapp-history', { detail: { state: 'running', reason: '', steps: 4 } })));
    expect((await screen.findByTestId('whatsapp-older-progress')).textContent).toMatch(/4 steps/);
    fireEvent.click(screen.getByTestId('whatsapp-older-stop'));
    expect(asked).toContainEqual({ action: 'cancelOlder' });
    act(() => void window.dispatchEvent(new CustomEvent('whatsapp-history', { detail: { state: 'done', reason: 'start' } })));
    expect((await screen.findByTestId('whatsapp-older-result')).textContent).toMatch(/start of the chat/i);
  });

  it('says when it could not find the chat in the window', async () => {
    mac(true);
    await open('ready');
    act(() => void window.dispatchEvent(new CustomEvent('whatsapp-history', { detail: { state: 'done', reason: 'notfound' } })));
    expect((await screen.findByTestId('whatsapp-older-result')).textContent).toMatch(/not in the visible part/i);
  });

  it('offers the last 5, 10 or 30 messages, and nothing else', async () => {
    mac(true);
    await open('ready');
    fireEvent.click(screen.getByTestId('whatsapp-older'));
    const panel = await screen.findByTestId('whatsapp-older-panel');
    const ids = within(panel).getAllByRole('button').map((b) => b.getAttribute('data-testid')).filter((x) => x?.startsWith('whatsapp-count-'));
    expect(ids).toEqual(['whatsapp-count-5', 'whatsapp-count-10', 'whatsapp-count-30']);
    // 10 is the default.
    expect(within(panel).getByTestId('whatsapp-count-10').getAttribute('aria-pressed')).toBe('true');
  });

  it('says which step failed, in words a person can act on', async () => {
    mac(true);
    await open('ready');
    for (const [reason, words] of [['nolist', /not showing its chat list/i], ['noopen', /did not open it/i], ['noscroll', /could not be scrolled/i]] as const) {
      act(() => void window.dispatchEvent(new CustomEvent('whatsapp-history', { detail: { state: 'done', reason } })));
      await waitFor(() => expect(screen.getByTestId('whatsapp-older-result').textContent).toMatch(words));
    }
  });

  it('shows what the page looked like when it could not open the chat, to send back', async () => {
    mac(true);
    await open('ready');
    act(() => void window.dispatchEvent(new CustomEvent('whatsapp-history', { detail: { state: 'done', reason: 'noopen', detail: '{"main":true,"header":[],"selected":0,"messages":0,"rows":19}' } })));
    expect((await screen.findByTestId('whatsapp-older-detail')).textContent).toMatch(/"rows":19/);
  });

  it('outside the Mac app there is no way to load older messages', async () => {
    mac(false);
    await open('ready');
    expect(screen.queryByTestId('whatsapp-older')).toBeNull();
  });

  it('a refused request (the chat is not picked) shows the reason and never asks the window', async () => {
    mac(true);
    const calls = await open('ready');
    (globalThis.fetch as unknown as ReturnType<typeof vi.fn>).mockImplementation(async (url: string, init?: RequestInit) => {
      calls.push({ m: init?.method ?? 'GET', url });
      if (url.endsWith('/whatsapp/history')) return new Response(JSON.stringify({ error: { message: 'That chat is not one you picked.' } }), { status: 400 });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [chat], sources: [wa()] }), { status: 200 });
      return new Response('{}', { status: 200 });
    });
    fireEvent.click(screen.getByTestId('whatsapp-older'));
    fireEvent.click(await screen.findByTestId('whatsapp-older-go'));
    expect((await screen.findByTestId('whatsapp-older-error')).textContent).toMatch(/not one you picked/);
    expect(asked.some((a) => (a as { action?: string }).action === 'loadOlder')).toBe(false);
  });
});
