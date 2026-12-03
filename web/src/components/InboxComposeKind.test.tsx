import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage, type InboxFilter } from './Inbox';

afterEach(() => (vi.unstubAllGlobals(), sessionStorage.clear()));

const sources = [
  { source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' },
  { source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false },
];

function page(filter: InboxFilter, sent: unknown[] = []) {
  sessionStorage.setItem('dispatch.brief-closed', '1');
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith('/inbox/slack/message')) return sent.push(JSON.parse(String(init?.body))), new Response(JSON.stringify({ sent: true }), { status: 200 });
    if (url.endsWith('/inbox/slack/people')) return new Response(JSON.stringify({ people: [{ id: 'U1', name: 'asha', realName: 'Asha Rao', handle: 'asha' }, { id: 'U2', name: 'ravi', realName: 'Ravi K' }], channels: [] }), { status: 200 });
    if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [], sources }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={filter} onFilter={() => {}} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
}

describe('the header’s New button follows where you are', () => {
  it('New email in mail, New message in Slack (and sends a DM), New recording in Meetings & notes', async () => {
    const a = page({ view: 'waiting', source: 'gmail' });
    expect((await screen.findByTestId('compose-new')).getAttribute('aria-label')).toBe('New email');
    a.unmount();
    const sent: unknown[] = [];
    const b = page({ view: 'waiting', source: 'slack' }, sent);
    const btn = await screen.findByTestId('compose-new');
    expect(btn.getAttribute('aria-label')).toBe('New message');
    fireEvent.click(btn);
    // Slack: pick the person from the workspace (sent by id).
    fireEvent.change(await screen.findByTestId('new-message-to'), { target: { value: 'ash' } });
    fireEvent.click(await screen.findByText('Asha Rao'));
    expect(screen.getByTestId('new-message-picked').textContent).toContain('Asha Rao');
    fireEvent.change(screen.getByTestId('new-message-text'), { target: { value: 'Hi Asha' } });
    fireEvent.click(screen.getByTestId('new-message-send'));
    await waitFor(() => expect(sent).toEqual([{ to: 'U1', text: 'Hi Asha', conn: 'slack' }]));
    b.unmount();
    page({ view: 'meetings' });
    expect((await screen.findByTestId('compose-new')).getAttribute('aria-label')).toBe('New recording');
  });
});
