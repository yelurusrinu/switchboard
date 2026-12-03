/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConnectorsSection } from './Connectors';
import { InboxPage, parseConversation } from './Inbox';
import type { InboxItem } from '../lib/api';

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));

const client = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

const ticket: InboxItem = {
  id: 'freshdesk-101', source: 'freshdesk', title: '#101 Cannot log in', summary: 'Help, locked out', sender: 'Asha Rao', channel: 'Billing',
  folder: 'Unassigned', priority: 'high', status: 'pending', read: false, sourceTime: new Date().toISOString(),
  externalUrl: 'https://acme.freshdesk.com/a/tickets/101',
  fullContent: 'From: Asha Rao <asha@cust.com>\nTicket #101 · Open · Urgent priority · Billing · Unassigned\n\nHelp, locked out',
} as InboxItem;

describe('Freshdesk connector', () => {
  it('asks for the helpdesk and API key, and sends them to connect', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method) calls.push({ url, body: init.body as string | undefined });
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, durable: true, items: [], sources: [
          { source: 'gmail', conn: 'gmail', connected: false, hasCredentials: true, syncing: false },
          { source: 'freshdesk', conn: 'freshdesk', connected: false, hasCredentials: true, syncing: false },
        ] }), { status: 200 });
      if (url.includes('/freshdesk/connect')) return new Response(JSON.stringify({ connected: true, account: 'me@acme.com · acme.freshdesk.com' }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={client()}><ConnectorsSection /></QueryClientProvider>);
    const card = await screen.findByTestId('service-freshdesk');
    fireEvent.click(within(card).getByTestId('connect-freshdesk'));
    const form = within(card).getByTestId('freshdesk-connect');
    fireEvent.change(within(form).getByLabelText('Freshdesk helpdesk address'), { target: { value: 'acme' } });
    fireEvent.change(within(form).getByLabelText('Freshdesk API key'), { target: { value: 'k123' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(calls.find((c) => c.url.includes('/freshdesk/connect'))?.body).toBe(JSON.stringify({ domain: 'acme', key: 'k123' })));
  });

  it('on the hosted Manager lists only what the server offers, with the team note', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, shared: true, durable: true, items: [], sources: [
          { source: 'freshdesk', conn: 'freshdesk', connected: false, hasCredentials: true, syncing: false },
        ] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={client()}><ConnectorsSection /></QueryClientProvider>);
    await screen.findByTestId('service-freshdesk');
    expect(screen.queryByTestId('service-gmail')).toBeNull();
    expect(screen.queryByTestId('service-slack')).toBeNull();
    expect(screen.getByTestId('connectors-shared').textContent).toMatch(/everyone signed in/);
  });
});

describe('Freshdesk tickets in the Inbox', () => {
  it('reads the customer with their address, and replies or adds a private note', async () => {
    const calls: { url: string; method: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string | undefined });
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, durable: true, items: [ticket], sources: [
          { source: 'freshdesk', conn: 'freshdesk', connected: true, hasCredentials: true, syncing: false, account: 'me@acme.com · acme.freshdesk.com' },
        ] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [] }), { status: 200 });
      if (url.includes('/reply')) return new Response(JSON.stringify({ sent: true }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={client()}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const box = await screen.findByTestId('freshdesk-composer');
    // The customer's address shows beside their name.
    expect(screen.getByTestId('msg-from-email').textContent).toBe('<asha@cust.com>');
    const area = within(box).getByLabelText('Reply on the ticket');
    fireEvent.change(area, { target: { value: 'Reset sent' } });
    fireEvent.click(within(box).getByRole('button', { name: /^Reply/ }));
    await waitFor(() => expect(calls.find((c) => c.url.endsWith('/freshdesk-101/reply'))?.body).toBe(JSON.stringify({ text: 'Reset sent', undo: true })));
    fireEvent.click(within(box).getByTestId('freshdesk-note'));
    fireEvent.change(within(box).getByLabelText('Private note on the ticket'), { target: { value: 'Check SSO' } });
    fireEvent.click(within(box).getByRole('button', { name: /^Add note/ }));
    await waitFor(() => expect(calls.filter((c) => c.url.endsWith('/freshdesk-101/reply')).at(-1)?.body).toBe(JSON.stringify({ text: 'Check SSO', undo: true, note: true })));
  });

  it('parses the stored ticket into a message with facts', () => {
    const [m] = parseConversation(ticket);
    expect(m.who).toBe('Asha Rao');
    expect(m.email).toBe('asha@cust.com');
    expect(m.meta).toBe('Ticket #101 · Open · Urgent priority · Billing · Unassigned');
    expect(m.body).toBe('Help, locked out');
  });
});
