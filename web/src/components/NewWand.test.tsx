import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage, type InboxFilter } from './Inbox';

afterEach(() => (vi.unstubAllGlobals(), sessionStorage.clear()));

// The rich editor cannot be typed into in jsdom: a box that holds HTML stands in
// for it (the same stand-in the Inbox tests use). The editor is checked in a real
// browser against the installed app.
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
const editorBox = () => screen.getByLabelText('Message').querySelector('textarea[data-rich]') as HTMLTextAreaElement;

const sources = [
  { source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' },
  { source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false },
];

// The wand in New message and New email.
function page(filter: InboxFilter, reply = 'Hi Asha, does Friday work for you?', whole = false) {
  sessionStorage.setItem('dispatch.brief-closed', '1');
  const asked: Record<string, unknown>[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith('/inbox/compose-draft')) return asked.push(JSON.parse(String(init?.body))), new Response(JSON.stringify({ text: reply, mode: 'x', whole: whole, tookMs: 5 }), { status: 200 });
    if (url.endsWith('/inbox/slack/people')) return new Response(JSON.stringify({ people: [{ id: 'U1', name: 'asha', realName: 'Asha Rao', handle: 'asha' }], channels: [] }), { status: 200 });
    if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [], sources }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={filter} onFilter={() => {}} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
  return asked;
}

const openSlackMessage = async () => {
  fireEvent.click(await screen.findByTestId('compose-new'));
  fireEvent.change(await screen.findByTestId('new-message-to'), { target: { value: 'ash' } });
  fireEvent.click(await screen.findByText('Asha Rao'));
};

describe('The wand in New message and New email', () => {
  it('New message: rewrites what you typed in place, asks in rewrite mode, sends nothing', async () => {
    const asked = page({ view: 'waiting', source: 'slack' });
    await openSlackMessage();
    const wand = screen.getByTestId('new-message-wand');
    expect(wand.getAttribute('data-mode')).toBe('write');
    await userEvent.type(screen.getByTestId('new-message-text'), 'friday ok?');
    await waitFor(() => expect(screen.getByTestId('new-message-wand').getAttribute('data-mode')).toBe('message'));
    fireEvent.click(screen.getByTestId('new-message-wand'));
    await waitFor(() => expect((screen.getByTestId('new-message-text') as HTMLTextAreaElement).value).toBe('Hi Asha, does Friday work for you?'));
    expect(asked).toEqual([{ conn: 'slack', kind: 'message', to: 'Asha Rao', current: 'friday ok?', mode: 'rewrite' }]);
  });

  it('New message: with nothing typed it explains instead of asking the model', async () => {
    const asked = page({ view: 'waiting', source: 'slack' });
    await openSlackMessage();
    fireEvent.click(screen.getByTestId('new-message-wand'));
    expect((await screen.findByTestId('text-wand-error')).textContent).toContain('Type a few words first');
    expect(asked).toEqual([]);
  });

  it('New email: the wand is an icon and a word in the editor toolbar, not a floating circle', async () => {
    page({ view: 'waiting', source: 'gmail' });
    fireEvent.click(await screen.findByTestId('compose-new'));
    await screen.findByTestId('new-email');
    const wand = screen.getByTestId('new-email-wand');
    expect(screen.getByTestId('editor-toolbar-end').contains(wand)).toBe(true);
    expect(wand.textContent?.trim()).toBe('Write');
    expect(wand.querySelector('svg')).not.toBeNull();
    expect(wand.className).not.toContain('rounded-full');
    expect(wand.closest('[class*="absolute"]')).toBeNull();
  });

  it('New email: rewrites the body in the editor and asks in rewrite mode', async () => {
    const asked = page({ view: 'waiting', source: 'gmail' }, 'Hi Asha,\n\nCould you send the invoice?');
    fireEvent.click(await screen.findByTestId('compose-new'));
    await screen.findByTestId('new-email');
    fireEvent.change(editorBox(), { target: { value: 'send invoice pls' } });
    await waitFor(() => expect(screen.getByTestId('new-email-wand').getAttribute('data-mode')).toBe('message'));
    fireEvent.click(screen.getByTestId('new-email-wand'));
    await waitFor(() => expect(asked.length).toBe(1));
    expect(asked[0]).toMatchObject({ kind: 'email', current: 'send invoice pls', mode: 'rewrite' });
    await waitFor(() => expect(editorBox().value).toContain('Could you send the invoice?'));
    expect(editorBox().value).not.toContain('send invoice pls');
  });

  it('New email: nothing typed asks for a few words and does not call the model', async () => {
    const asked = page({ view: 'waiting', source: 'gmail' });
    fireEvent.click(await screen.findByTestId('compose-new'));
    await screen.findByTestId('new-email');
    fireEvent.click(screen.getByTestId('new-email-wand'));
    expect((await screen.findByTestId('text-wand-error')).textContent).toContain('Type a few words');
    expect(asked).toEqual([]);
  });
});
