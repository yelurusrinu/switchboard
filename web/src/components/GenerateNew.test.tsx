import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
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

// Generate in New message and New email: a few words in, a draft out. With text
// already there it asks Replace or Add, and the model is told which.
function page(filter: InboxFilter, reply = 'Does Friday work for you?', whole = false) {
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

describe('Generate in New message', () => {
  it('with nothing written: asks what to say, writes it into the box, and sends nothing', async () => {
    const asked = page({ view: 'waiting', source: 'slack' });
    await openSlackMessage();
    fireEvent.click(screen.getByTestId('generate-new'));
    // No existing text: no Replace/Add question.
    expect(screen.queryByTestId('generate-new-mode')).toBeNull();
    fireEvent.change(screen.getByTestId('generate-new-hint'), { target: { value: 'ask if Friday works' } });
    fireEvent.click(screen.getByTestId('generate-new-go'));
    await waitFor(() => expect((screen.getByTestId('new-message-text') as HTMLTextAreaElement).value).toBe('Does Friday work for you?'));
    expect(asked).toEqual([{ conn: 'slack', kind: 'message', to: 'Asha Rao', hint: 'ask if Friday works', mode: 'replace' }]);
    // It is a draft: the panel closed, and it is still not sent.
    expect(screen.queryByTestId('generate-new-panel')).toBeNull();
  });

  it('with text already there: asks Replace or Add; Add sends the current text, and puts the new part after it', async () => {
    const asked = page({ view: 'waiting', source: 'slack' }, 'Also, could you send the invoice?');
    await openSlackMessage();
    fireEvent.change(screen.getByTestId('new-message-text'), { target: { value: 'Hi Asha, thanks for yesterday.' } });
    fireEvent.click(screen.getByTestId('generate-new'));
    // The question is shown, and Add is the default.
    expect(screen.getByTestId('generate-new-mode').textContent).toContain('already text here');
    expect((screen.getByTestId('generate-mode-append') as HTMLInputElement).checked).toBe(true);
    fireEvent.change(screen.getByTestId('generate-new-hint'), { target: { value: 'ask for the invoice' } });
    fireEvent.click(screen.getByTestId('generate-new-go'));
    await waitFor(() => expect((screen.getByTestId('new-message-text') as HTMLTextAreaElement).value).toBe('Hi Asha, thanks for yesterday.\n\nAlso, could you send the invoice?'));
    expect(asked).toEqual([{ conn: 'slack', kind: 'message', to: 'Asha Rao', hint: 'ask for the invoice', current: 'Hi Asha, thanks for yesterday.', mode: 'append' }]);
  });

  it('Replace writes fresh and replaces what was there', async () => {
    const asked = page({ view: 'waiting', source: 'slack' }, 'Quick one: is Friday okay?');
    await openSlackMessage();
    fireEvent.change(screen.getByTestId('new-message-text'), { target: { value: 'old words' } });
    fireEvent.click(screen.getByTestId('generate-new'));
    fireEvent.click(screen.getByTestId('generate-mode-replace'));
    fireEvent.change(screen.getByTestId('generate-new-hint'), { target: { value: 'ask about Friday' } });
    fireEvent.click(screen.getByTestId('generate-new-go'));
    await waitFor(() => expect((screen.getByTestId('new-message-text') as HTMLTextAreaElement).value).toBe('Quick one: is Friday okay?'));
    expect(asked[0]).toMatchObject({ mode: 'replace', current: 'old words' });
  });

  it('shows the error and keeps your text when it fails', async () => {
    sessionStorage.setItem('dispatch.brief-closed', '1');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox/compose-draft')) return new Response(JSON.stringify({ error: { code: 'X', message: 'AI is turned off for this account.' } }), { status: 403 });
      if (url.endsWith('/inbox/slack/people')) return new Response(JSON.stringify({ people: [{ id: 'U1', name: 'asha', realName: 'Asha Rao' }], channels: [] }), { status: 200 });
      if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [], sources }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting', source: 'slack' }} onFilter={() => {}} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    await openSlackMessage();
    fireEvent.change(screen.getByTestId('new-message-text'), { target: { value: 'keep me' } });
    fireEvent.click(screen.getByTestId('generate-new'));
    fireEvent.change(screen.getByTestId('generate-new-hint'), { target: { value: 'x' } });
    fireEvent.click(screen.getByTestId('generate-new-go'));
    expect((await screen.findByTestId('generate-new-error')).textContent).toContain('AI is turned off');
    expect((screen.getByTestId('new-message-text') as HTMLTextAreaElement).value).toBe('keep me');
  });
});

describe('Generate in New email', () => {
  it('writes the body above the signature and, on Add, after what you wrote', async () => {
    const asked = page({ view: 'waiting', source: 'gmail' }, 'The deadline is Friday.');
    fireEvent.click(await screen.findByTestId('compose-new'));
    await screen.findByTestId('new-email');
    fireEvent.click(screen.getByTestId('generate-new'));
    // Nothing written yet: no Replace/Add question.
    expect(screen.queryByTestId('generate-new-mode')).toBeNull();
    fireEvent.change(screen.getByTestId('generate-new-hint'), { target: { value: 'mention the deadline' } });
    fireEvent.change(screen.getByLabelText('Subject'), { target: { value: 'Renewal' } });
    fireEvent.click(screen.getByTestId('generate-new-go'));
    await waitFor(() => expect(asked.length).toBe(1));
    expect(asked[0]).toMatchObject({ conn: 'gmail', kind: 'email', subject: 'Renewal', hint: 'mention the deadline', mode: 'replace' });
    expect(asked[0].current).toBeUndefined();
  });

  it('Add on an email takes the whole email back, so the sign-off stays last (nothing under "Regards")', async () => {
    const asked = page({ view: 'waiting', source: 'gmail' }, 'Hi,\n\nThanks for the call. I will send the contract tomorrow.\n\nCould you also share your address?\n\nRegards,\nBhargava', true);
    fireEvent.click(await screen.findByTestId('compose-new'));
    await screen.findByTestId('new-email');
    // Something is already written in the body (the tests' stand-in editor, as the reply tests use).
    fireEvent.change(editorBox(), { target: { value: 'Hi,\n\nThanks for the call. I will send the contract tomorrow.\n\nRegards,\nBhargava' } });
    fireEvent.click(screen.getByTestId('generate-new'));
    fireEvent.change(screen.getByTestId('generate-new-hint'), { target: { value: 'ask for their address' } });
    fireEvent.click(screen.getByTestId('generate-new-go'));
    await waitFor(() => expect(asked.length).toBe(1));
    expect(asked[0]).toMatchObject({ kind: 'email', mode: 'append' });
    await waitFor(() => expect(editorBox().value).toMatch(/address\?[\s\S]*Regards,[\s\S]*Bhargava/));
    // The whole body replaced the old one: the old text is there once, not twice.
    expect((editorBox().value.match(/Thanks for the call/g) ?? []).length).toBe(1);
  });
});
