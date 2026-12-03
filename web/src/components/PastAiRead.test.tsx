/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';

/**
 * Done, Drafts and Waiting on others make no new AI read, but the read made earlier is kept and shown (read-only).
 */
const now = new Date().toISOString();
const read = { suggestion: 'reply' as const, ask: 'Sign the contract by Friday', urgency: 'high' as const, forMe: true, reason: 'asks you', updatedAt: now };
const base: InboxItem = {
  id: 'gmail-thread-a', source: 'gmail', title: 'Contract renewal', summary: 'Can you sign by Friday?', sender: 'Jane Doe',
  priority: 'medium', status: 'pending', read: true, sourceTime: now, externalUrl: 'https://mail.google.com/x',
  fullContent: '--- Mon, 28 Sep 2026 10:00:00 +0530 ---\nFrom: Jane Doe <jane@acme.com>\nTo: me@x.com\n\nCan you sign by Friday?',
};

beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

function mount(item: InboxItem, view: 'waiting' | 'done' | 'drafts' | 'awaiting') {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/inbox/drafts')) return new Response(JSON.stringify({ items: [item], errors: {} }), { status: 200 });
    if (url.includes('/inbox/page')) {
      return new Response(JSON.stringify({ available: true, items: [item], total: 1, offset: 0, limit: 100, days: [], tabs: { all: 1, you: 0, mentions: 0, other: 0, kin: 0 }, counts: {}, awaiting: 0 }), { status: 200 });
    }
    if (url.endsWith('/inbox') || url.includes('/inbox?')) {
      return new Response(JSON.stringify({ available: true, durable: true, items: [item], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' }] }), { status: 200 });
    }
    return new Response(JSON.stringify({}), { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
}

const pick = async () => fireEvent.click((await screen.findAllByTestId('inbox-row'))[0]);

describe('the AI read made earlier', () => {
  it('shows on a done message, read-only', async () => {
    mount({ ...base, status: 'done', triage: { ...read, decision: 'accepted' } }, 'done');
    await pick();
    expect((await screen.findByTestId('past-read')).textContent).toContain('Sign the contract by Friday');
    expect(screen.queryByTestId('triage-accept')).toBeNull();
  });
  it('a draft carries its read: the live card while it is current, the kept read once acted on', async () => {
    mount({ ...base, hasDraft: true, triage: read }, 'drafts');
    await pick();
    expect(await screen.findByTestId('triage-card')).toBeTruthy();
    expect(screen.queryByTestId('past-read')).toBeNull();
    cleanup();
    mount({ ...base, hasDraft: true, triage: { ...read, decision: 'accepted' } }, 'drafts');
    await pick();
    expect(await screen.findByTestId('past-read')).toBeTruthy();
    expect(screen.queryByTestId('triage-card')).toBeNull();
  });
  it('waiting on others says a newer message came after the read', async () => {
    mount({ ...base, awaitingSince: now, triage: { ...read, stale: true } }, 'awaiting');
    await pick();
    expect((await screen.findByTestId('past-read')).textContent).toContain('newer message');
  });
  it('no read, no panel', async () => {
    mount({ ...base, status: 'done' }, 'done');
    await pick();
    await screen.findByTestId('inbox-reader');
    expect(screen.queryByTestId('past-read')).toBeNull();
  });
});
