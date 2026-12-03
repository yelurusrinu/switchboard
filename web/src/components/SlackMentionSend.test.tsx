import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';

afterEach(() => vi.unstubAllGlobals());
// The day's brief opens in the reading pane once a day: shown as already seen, as the other Inbox tests do.
beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));

/**
 * The reply box turns "@Pawan Kumar Vishwakarma" into Slack's own <@ID> when it sends, whether the name was picked from
 * the list or typed in full by hand, so the person is really tagged (not shown as plain words).
 */
const slackItem = { id: 'slack-dm-D1', source: 'slack', title: 'update?', summary: 'update?', sender: 'Srijan', channel: 'Direct message', priority: 'medium', status: 'pending', read: true, sourceTime: new Date().toISOString(), fullContent: '[13 Nov 10:00] Srijan: update?' } as unknown as InboxItem;
const P = { id: 'U0969JV02UQ', name: 'Pawan Kumar Vishwakarma', realName: 'Pawan Kumar Vishwakarma', handle: 'pawan.k' };

function mount(directory: () => Response | Promise<Response>) {
  const calls: { url: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, body: init?.body as string });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [slackItem], sources: [{ source: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
    if (url.includes('/slack/people')) return directory();
    return new Response(JSON.stringify({ sent: true, recorded: true }), { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  return calls;
}
const sentText = (calls: { url: string; body?: string }[]) => {
  const c = calls.find((x) => x.url.includes('/reply'));
  return c ? JSON.parse(c.body!).text : undefined;
};

describe('a name in a Slack reply becomes a real mention', () => {
  it('picked from the suggestions', async () => {
    const calls = mount(() => new Response(JSON.stringify({ people: [P], channels: [] }), { status: 200 }));
    const box = (await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement;
    await waitFor(() => expect(calls.some((c) => c.url.includes('/slack/people'))).toBe(true));
    fireEvent.change(box, { target: { value: '@paw', selectionStart: 4 } });
    fireEvent.mouseDown(await screen.findByRole('option', { name: /@Pawan Kumar Vishwakarma/ }));
    await waitFor(() => expect(box.value).toBe('@Pawan Kumar Vishwakarma '));
    fireEvent.change(box, { target: { value: '@Pawan Kumar Vishwakarma - please check' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(sentText(calls)).toBe('<@U0969JV02UQ> - please check'));
  });

  it('typed in full by hand (never picked)', async () => {
    const calls = mount(() => new Response(JSON.stringify({ people: [P], channels: [] }), { status: 200 }));
    const box = (await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement;
    await waitFor(() => expect(calls.some((c) => c.url.includes('/slack/people'))).toBe(true));
    await new Promise((r) => setTimeout(r, 50));
    fireEvent.change(box, { target: { value: 'Hi @Pawan Kumar Vishwakarma - please check' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(sentText(calls)).toBe('Hi <@U0969JV02UQ> - please check'));
  });

  it('sent before the people list has arrived: the words still go, and the server makes the mention', async () => {
    // The list is slow. The message must not wait for it or fail: it is sent as written and the server turns the
    // name into the mention (the server has the list).
    const calls = mount(() => new Promise<Response>(() => undefined));
    const box = (await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: 'Hi @Pawan Kumar Vishwakarma - please check' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(sentText(calls)).toBe('Hi @Pawan Kumar Vishwakarma - please check'));
  });
});
