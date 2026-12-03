import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage, type InboxFilter } from './Inbox';

afterEach(() => (vi.unstubAllGlobals(), sessionStorage.clear()));

const sources = [
  { source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' },
  { source: 'outlook', conn: 'outlook', connected: true, hasCredentials: true, syncing: false, account: 'me@y.in' },
  { source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false, account: 'OneEqual' },
];

function page(filter: InboxFilter) {
  sessionStorage.setItem('dispatch.brief-closed', '1');
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/inbox/slack/people')) return new Response(JSON.stringify({ people: [], channels: [] }), { status: 200 });
    if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [], sources }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={filter} onFilter={() => {}} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
}

describe('one New for email and messages', () => {
  it('opens on the account you are in and switches between email and a chat message with one tap', async () => {
    page({ view: 'waiting', source: 'slack' });
    fireEvent.click(await screen.findByTestId('compose-new'));
    // In Slack: a message to a person, with every account offered in "Send with".
    expect(await screen.findByTestId('new-message')).toBeTruthy();
    expect(screen.getByTestId('compose-via-slack').getAttribute('aria-checked')).toBe('true');
    expect(screen.getByRole('dialog').textContent).toContain('New message');
    // Gmail: the email composer (To, subject, editor).
    fireEvent.click(screen.getByTestId('compose-via-gmail'));
    expect(await screen.findByTestId('new-email')).toBeTruthy();
    expect(screen.queryByTestId('new-message')).toBeNull();
    expect(screen.getByRole('dialog').textContent).toContain('New email');
    expect(screen.getByPlaceholderText('Subject')).toBeTruthy();
    // Back to Slack.
    fireEvent.click(screen.getByTestId('compose-via-slack'));
    expect(await screen.findByTestId('new-message')).toBeTruthy();
  });

  it('c opens it on email from the main inbox', async () => {
    page({ view: 'waiting' });
    await screen.findByTestId('compose-new');
    fireEvent.keyDown(window, { key: 'c' });
    expect(await screen.findByTestId('new-email')).toBeTruthy();
    expect(screen.getByTestId('compose-via-gmail').getAttribute('aria-checked')).toBe('true');
  });
});
