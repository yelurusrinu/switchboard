/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { draftToolFor } from '../lib/tools';

beforeEach(() => window.localStorage.clear());
afterEach(() => (cleanup(), vi.unstubAllGlobals()));

describe('which proposals can be kept as a draft', () => {
  it('a new email and a reply on an email thread, and nothing else', () => {
    expect(draftToolFor('tool.mail_send', { from: 'gmail', to: ['p@x.example'], subject: 'Hi', text: 'Hello' })).toEqual({ tool: 'mail_draft', args: { from: 'gmail', to: ['p@x.example'], cc: undefined, subject: 'Hi', text: 'Hello' } });
    expect(draftToolFor('inbox.reply', { id: 'gmail-thread-1', text: 'Yes' })).toEqual({ tool: 'inbox_reply_draft', args: { id: 'gmail-thread-1', text: 'Yes' } });
    expect(draftToolFor('inbox.reply', { ids: ['outlook-conv-9'], text: 'Yes' })?.tool).toBe('inbox_reply_draft');
    // Chats, tickets, GitHub and private notes have no drafts.
    expect(draftToolFor('inbox.reply', { id: 'slack-dm-D1', text: 'Yes' })).toBeNull();
    expect(draftToolFor('inbox.reply', { id: 'freshdesk-1', text: 'Yes' })).toBeNull();
    expect(draftToolFor('inbox.reply', { id: 'gmail-thread-1', text: 'Yes', note: true })).toBeNull();
    expect(draftToolFor('tool.slack_message', { to: 'me', text: 'hi' })).toBeNull();
    expect(draftToolFor('tool.mail_send', { text: '   ' })).toBeNull();
  });
});

// Through the pet: ask, close it, the popup has Send, Draft and Skip; Draft keeps it
// in the mail account and sends nothing.
function stub(actions: unknown[]) {
  const tools: { name: string; args: unknown }[] = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: () => undefined },
      petAsk: { postMessage: async (m: { op: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Home', focus: null, context: {}, suggestions: [], actions: [] }) : 'ok') },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.includes('/speech/status')) return ok({ available: false });
    if (url.endsWith('/assistant/history')) return ok({ messages: [] });
    if (url.endsWith('/assistant')) return ok({ reply: 'Here is the email to Priya.', actions, tookMs: 4 });
    const t = /\/tools\/([a-z_]+)$/.exec(url);
    if (t) return tools.push({ name: t[1], args: JSON.parse(String(init?.body ?? '{}')).args }), ok({ ok: true, text: 'Saved as a draft in Gmail (me@equal.in). Nothing was sent.' });
    return ok({});
  }));
  return tools;
}
const tap = (el: HTMLElement) => {
  fireEvent(el, new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
  fireEvent(el, new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
};
const ask = async (q: string) => {
  render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
  tap(screen.getByTestId('pet-button'));
  await screen.findByTestId('pet-chat');
  fireEvent.change(await screen.findByLabelText('Ask the assistant'), { target: { value: q } });
  fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
  tap(screen.getByTestId('pet-button'));
  return screen.findByTestId('answer-popup');
};

describe('Draft beside Send and Skip', () => {
  it('shows Send, Draft and Skip for a new email; Draft saves it as a draft and sends nothing', async () => {
    const tools = stub([{ type: 'tool.mail_send', label: 'Email Priya', params: { from: 'gmail', to: ['priya@acme.example'], subject: 'Renewal', text: 'Hi Priya, Friday works.' } }]);
    const popup = await ask('email Priya that Friday works');
    const labels = Array.from(popup.querySelectorAll('button')).map((b) => b.textContent);
    expect(labels).toEqual(expect.arrayContaining(['Send', 'Draft', 'Skip']));
    expect(labels.indexOf('Send')).toBeLessThan(labels.indexOf('Draft'));
    expect(labels.indexOf('Draft')).toBeLessThan(labels.indexOf('Skip'));
    fireEvent.click(screen.getByTestId('proposal-draft'));
    await waitFor(() => expect(tools).toEqual([{ name: 'mail_draft', args: { from: 'gmail', to: ['priya@acme.example'], subject: 'Renewal', text: 'Hi Priya, Friday works.' } }]));
    await waitFor(() => expect(screen.getByTestId('answer-popup').textContent).toContain('Saved as a draft in Gmail (me@equal.in). Nothing was sent.'));
    // It was never sent: only the draft tool ran.
    expect(tools.map((t) => t.name)).not.toContain('mail_send');
    // And the card is finished (no buttons to send it afterwards).
    expect(screen.queryByTestId('proposal-draft')).toBeNull();
  });

  it('uses the edited text: what you changed in the box is what is kept', async () => {
    const tools = stub([{ type: 'tool.mail_send', label: 'Email Priya', params: { from: 'gmail', to: ['priya@acme.example'], subject: 'Renewal', text: 'Hi Priya.' } }]);
    const popup = await ask('email Priya');
    fireEvent.change(popup.querySelector('textarea')!, { target: { value: 'Hi Priya, how about Thursday?' } });
    fireEvent.click(screen.getByTestId('proposal-draft'));
    await waitFor(() => expect((tools[0].args as { text: string }).text).toBe('Hi Priya, how about Thursday?'));
  });

  it('a reply on an email thread gets Draft too, and saves it in that thread', async () => {
    const tools = stub([{ type: 'inbox.reply', label: 'Reply to Sid', params: { id: 'gmail-thread-1a2b', text: 'Thanks Sid, on it.' } }]);
    await ask('reply to Sid');
    fireEvent.click(await screen.findByTestId('proposal-draft'));
    await waitFor(() => expect(tools).toEqual([{ name: 'inbox_reply_draft', args: { id: 'gmail-thread-1a2b', text: 'Thanks Sid, on it.' } }]));
  });

  it('has no Draft button for a Slack message', async () => {
    stub([{ type: 'tool.slack_message', label: 'Slack Sid', params: { to: 'me', text: 'on it' } }]);
    const popup = await ask('slack Sid');
    expect(Array.from(popup.querySelectorAll('button')).map((b) => b.textContent)).toEqual(expect.arrayContaining(['Send', 'Skip']));
    expect(screen.queryByTestId('proposal-draft')).toBeNull();
  });

  it('says so when the draft cannot be saved, and keeps the card so you can still send or skip', async () => {
    stub([{ type: 'tool.mail_send', label: 'Email Priya', params: { from: 'outlook', to: ['p@x.example'], subject: 'Hi', text: 'Hello' } }]);
    const base = globalThis.fetch as (url: string, init?: RequestInit) => Promise<Response>;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => (/\/tools\/mail_draft$/.test(url) ? new Response(JSON.stringify({ error: { code: 'X', message: 'saving a draft in Outlook needs the Mail.ReadWrite permission' } }), { status: 502 }) : base(url, init))));
    await ask('email P');
    fireEvent.click(screen.getByTestId('proposal-draft'));
    await waitFor(() => expect(screen.getByTestId('answer-popup').textContent).toContain('Mail.ReadWrite'));
  });
});
