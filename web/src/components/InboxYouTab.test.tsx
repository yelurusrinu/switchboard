/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { setInboxSimple } from '../lib/inboxSimple';
import type { InboxItem } from '../lib/api';

// The "You" tab, before Mentions: mail where the sender spoke to you by name. It is its own question,
// a message addressed to you is in You only (not repeated under Mentions or Other).

const now = new Date().toISOString();
const mail = (id: string, title: string, o: Partial<InboxItem> = {}): InboxItem => ({
  id, source: 'gmail', title, summary: title, sender: 'Priya Rao', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  fullContent: `From: Priya <priya@example.com>\n\nBody of ${title}.`, ...o,
});
const items = [
  mail('gmail-1', 'Hi Bhargava please approve', { addressed: true, mentioned: true, kind: 'client' }),
  mail('gmail-2', 'In To but nobody said my name', { mentioned: true, kind: 'client' }),
  mail('gmail-3', 'Copied weekly report', { kind: 'team' }),
  mail('gmail-4', 'Build failed', { kind: 'automated' }),
];

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
beforeEach(() => {
  localStorage.clear();
  // These are about the four-tab layout (All, You, Mentions, Other): Show everything. The simple two-tab layout has its own tests.
  setInboxSimple(false);
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
});

function mount(list: InboxItem[], hidden?: { mentions: number; other: number; you?: number }) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: list, hidden, sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' }] });
    if (url.endsWith('/inbox/spaces')) return ok({ spaces: [], days: 30 });
    if (url.match(/\/inbox\/actions(\?|$)/)) return ok({ actions: [], suggestions: [], matching: [] });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
}
const titles = () => screen.getAllByTestId('inbox-row').map((r) => r.textContent ?? '');

describe('the You tab', () => {
  it('sits before Mentions, in the order All, You, Mentions, Other', async () => {
    mount(items);
    await screen.findAllByTestId('inbox-row');
    const tabs = within(screen.getByRole('tablist', { name: 'Split' })).getAllByRole('tab').map((t) => t.textContent?.replace(/\d+$/, ''));
    expect(tabs).toEqual(['All', 'You', 'Mentions', 'Other']);
  });

  it('counts and lists only mail whose sender addressed you, not everything in Mentions', async () => {
    mount(items);
    await screen.findAllByTestId('inbox-row');
    expect(screen.getByTestId('split-you').textContent).toContain('1');
    expect(screen.getByTestId('split-mentions').textContent).toContain('1');
    expect(screen.getByTestId('split-other').textContent).toContain('2');
    // A tab is asked of the server, so its rows arrive a moment after the click.
    fireEvent.click(screen.getByTestId('split-you'));
    await waitFor(() => expect(titles()).toHaveLength(1));
    expect(titles()[0]).toContain('Hi Bhargava please approve');
    // Mail in You is not repeated under Mentions: only the one that is in To without being greeted.
    fireEvent.click(screen.getByTestId('split-mentions'));
    await waitFor(() => expect(titles()[0]).toContain('In To but nobody said my name'));
    expect(titles()).toHaveLength(1);
    expect(titles()[0]).not.toContain('Hi Bhargava');
  });

  it('is remembered like the other tabs', async () => {
    mount(items);
    await screen.findAllByTestId('inbox-row');
    fireEvent.click(screen.getByTestId('split-you'));
    expect(JSON.parse(localStorage.getItem('jcode-manager.inbox-split')!).tab).toBe('you');
    cleanup();
    mount(items);
    await screen.findAllByTestId('inbox-row');
    expect(screen.getByTestId('split-you').getAttribute('aria-selected')).toBe('true');
    expect(titles()).toHaveLength(1);
  });

  it('says why it is empty when your rules keep addressed mail out', async () => {
    mount(items.map((i) => ({ ...i, addressed: false })), { mentions: 0, other: 0, you: 3 });
    await screen.findAllByTestId('inbox-row');
    fireEvent.click(screen.getByTestId('split-you'));
    expect((await screen.findByTestId('empty-hidden')).textContent).toContain('keep 3 messages out of this tab');
  });
});
