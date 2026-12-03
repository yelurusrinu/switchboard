/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import * as React from 'react';
import { InboxPage } from './Inbox';
import { actionPeople, mergeAdded } from './CustomActions';
import type { CustomAction, InboxItem } from '../lib/api';

// The rich editor cannot be typed into in jsdom: a textarea holding the HTML
// stands in (as in Inbox.test.tsx).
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
const pendency: InboxItem = {
  id: 'gmail-thread-p', source: 'gmail', title: 'Re: Ripple Hire || ATS || RITM7699541- 238777', summary: 'document pendency status', sender: 'Support Team RippleHire',
  priority: 'medium', status: 'pending', read: false, sourceTime: now,
  fullContent: '--- Tue, 06 Oct 2026 ---\nFrom: Support Team RippleHire <support@ripplehire.com>\nTo: swapnali@hdfc.bank.in, me@equal.in\n\nKindly check with the Equal Team regarding the document pendency status.',
};
const action: CustomAction = {
  id: 'act-1', name: 'Document pendency', mode: 'reply', addTo: ['simon@equal.in'], addCc: ['dhoorjati@equal.in', 'sarath@equal.in'],
  text: 'Hi Simon, could you check the pendency and respond on this thread?', keywords: ['pendency'], uses: 0,
};

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));

function mount(opts: { actions?: CustomAction[]; matching?: string[]; suggestion?: boolean; observeSuggests?: boolean } = {}) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [pendency], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@equal.in' }] });
    if (url.includes('/reply-to')) return ok({ to: ['Support Team RippleHire <support@ripplehire.com>', 'swapnali@hdfc.bank.in'], cc: ['ats_hr@hdfcbank.com'] });
    if (url.includes('/inbox/actions/observe'))
      return ok({ recorded: true, ...(opts.observeSuggests ? { suggestion: { sig: 's1', count: 3, name: 'Pendency', mode: 'reply', addTo: ['simon@equal.in'], addCc: ['dhoorjati@equal.in'], keywords: ['pendency'] } } : {}) });
    if (url.match(/\/inbox\/actions(\?|$)/) && (init?.method ?? 'GET') === 'GET')
      return ok({
        actions: opts.actions ?? [],
        suggestions: opts.suggestion ? [{ sig: 's1', count: 3, name: 'Pendency', mode: 'reply', addTo: ['simon@equal.in'], addCc: ['dhoorjati@equal.in', 'sarath@equal.in'], keywords: ['pendency'] }] : [],
        matching: opts.matching ?? [],
      });
    if (url.match(/\/inbox\/actions$/) && init?.method === 'POST') return ok({ ...JSON.parse(String(init.body)), id: 'act-new', uses: 0 });
    if (url.includes('/reply')) return ok({ sent: true });
    return ok({});
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  return calls;
}

describe('custom message actions', () => {
  it('shows a matching action as a button; running it adds the people and the message, and sends only on Send', async () => {
    const calls = mount({ actions: [action], matching: ['act-1'] });
    fireEvent.click(await screen.findByTestId('custom-action'));
    // The composer opens as a reply named after the action, with Simon in To and Dhoorjati, Sarath in Cc.
    const composer = await screen.findByTestId('email-composer');
    expect(composer.getAttribute('data-action')).toBe('act-1');
    expect(composer.textContent).toContain('Document pendency');
    await waitFor(() => expect(screen.getByTestId('field-to').textContent).toContain('simon@equal.in'));
    expect(screen.getByTestId('field-cc').textContent).toContain('dhoorjati@equal.in');
    expect(screen.getByTestId('field-cc').textContent).toContain('sarath@equal.in');
    await waitFor(() => expect(editorIn('Reply').value).toContain('Hi Simon, could you check'));
    // Nothing went out yet.
    expect(calls.some((c) => c.url.endsWith('/gmail-thread-p/reply'))).toBe(false);
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => {
      const sent = calls.find((c) => c.url.endsWith('/gmail-thread-p/reply'));
      expect(sent && JSON.parse(sent.body!)).toMatchObject({
        to: ['Support Team RippleHire <support@ripplehire.com>', 'swapnali@hdfc.bank.in', 'simon@equal.in'],
        cc: ['ats_hr@hdfcbank.com', 'dhoorjati@equal.in', 'sarath@equal.in'],
      });
    });
    // Counted as a use, and not as a hand-made pattern.
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/actions/act-1/used'))).toBe(true));
    expect(calls.some((c) => c.url.includes('/inbox/actions/observe'))).toBe(false);
  });

  it('a reply that adds people by hand is recorded; on the third time, the offer to save it appears', async () => {
    const calls = mount({ observeSuggests: true });
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('To Support'));
    fireEvent.click(screen.getByTestId('recipient-line'));
    const add = screen.getByLabelText('To recipients');
    fireEvent.change(add, { target: { value: 'simon@equal.in' } });
    fireEvent.keyDown(add, { key: 'Enter' });
    // A link to save it right away is there too.
    expect(screen.getByTestId('compose-save-action')).toBeTruthy();
    fireEvent.change(editorIn('Reply'), { target: { value: 'Simon, please check.' } });
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => {
      const o = calls.find((c) => c.url.includes('/inbox/actions/observe'));
      expect(o && JSON.parse(o.body!)).toMatchObject({ itemId: 'gmail-thread-p', mode: 'reply', addTo: ['simon@equal.in'], addCc: [] });
    });
    const card = await screen.findByTestId('action-suggestion');
    expect(card.textContent).toContain('You have done this 3 times');
    // Save opens the editor filled in; saving posts it with the suggestion's sig.
    fireEvent.click(screen.getByTestId('suggestion-save'));
    const editor = await screen.findByTestId('action-editor');
    expect((screen.getByLabelText('To') as HTMLInputElement).value).toBe('simon@equal.in');
    expect((screen.getByLabelText('Offer it on messages that mention') as HTMLInputElement).value).toBe('pendency');
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Document pendency' } });
    fireEvent.submit(editor);
    await waitFor(() => {
      const saved = calls.find((c) => c.url.endsWith('/inbox/actions') && c.method === 'POST');
      expect(saved && JSON.parse(saved.body!)).toMatchObject({ name: 'Document pendency', addTo: ['simon@equal.in'], sig: 's1', keywords: ['pendency'] });
    });
  });

  it('an open suggestion shows on mail; Not now dismisses it', async () => {
    const calls = mount({ suggestion: true });
    const card = await screen.findByTestId('action-suggestion');
    expect(card.textContent).toContain('To simon · Cc dhoorjati, sarath');
    fireEvent.click(screen.getByRole('button', { name: 'Not now' }));
    await waitFor(() => {
      const d = calls.find((c) => c.url.endsWith('/inbox/actions/dismiss'));
      expect(d && JSON.parse(d.body!)).toEqual({ sig: 's1' });
    });
  });

  it('New action is in the Actions menu even with none saved', async () => {
    mount();
    fireEvent.click(await screen.findByTestId('custom-actions-menu'));
    fireEvent.click(await screen.findByTestId('custom-action-new'));
    expect(await screen.findByTestId('action-editor')).toBeTruthy();
  });
});

describe('mergeAdded', () => {
  it('adds to reply-all without repeats, and moves someone the action puts in To out of Cc', () => {
    expect(mergeAdded(['a@x.in'], ['Simon <SIMON@equal.in>', 'c@x.in'], ['simon@equal.in'], ['d@x.in', 'c@x.in'])).toEqual([
      ['a@x.in', 'simon@equal.in'],
      ['c@x.in', 'd@x.in'],
    ]);
  });
  it('says who an action adds in a few words', () => {
    expect(actionPeople(action)).toBe('To simon · Cc dhoorjati, sarath');
    expect(actionPeople({ mode: 'forward', addTo: ['Ops Team <ops@equal.in>'] })).toBe('Forward to Ops');
  });
});
