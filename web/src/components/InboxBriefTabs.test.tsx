import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';

// The brief opens by default in the three-panel layout: Show everything. The simple layout is in InboxSimple*.test.tsx.
beforeEach(() => localStorage.setItem('dispatch.inbox-simple', 'off'));
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const items = Array.from({ length: 3 }, (_, n) => ({
  id: `slack-${n}`, source: 'slack', conn: 'slack', title: `Question ${n}`, summary: 's', sender: `Person ${n}`, priority: 'medium',
  status: 'pending', read: false, sourceTime: now, createdAt: now, updatedAt: now, fullContent: `[x] Person ${n}: Question ${n}`,
})) as InboxItem[];

function renderPage() {
  const asked: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    asked.push(url);
    if (/\/dayplan(\?|$)/.test(url)) return new Response(JSON.stringify({ day: '2026-10-21', workStart: '09:00', workEnd: '18:00', meetings: [{ id: 'm', title: 'Standup', start: '10:00', end: '10:30' }], tasks: [{ id: 't', title: 'Send the contract', project: 'x', placed: false, start: '09:00', minutes: 30, sized: false, priority: 1, prioritySet: false, suggested: 1, fits: true }], calendar: { accounts: [], readOnly: true } }), { status: 200 });
    if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
  return asked;
}

describe("Today's brief has a Plan my day tab", () => {
  it('opens on the brief as before, and switches to the plan and back, without asking for the plan until it is opened', async () => {
    const asked = renderPage();
    const brief = await screen.findByTestId('morning-digest');
    expect(within(brief).getByTestId('brief-tab-brief').getAttribute('aria-selected')).toBe('true');
    expect(within(brief).getByTestId('brief-new')).toBeTruthy();
    expect(asked.some((u) => /dayplan/.test(u))).toBe(false);
    fireEvent.click(within(brief).getByTestId('brief-tab-plan'));
    expect(await within(brief).findByTestId('plan-day')).toBeTruthy();
    expect(within(brief).getByTestId('plan-meeting').textContent).toContain('Standup');
    expect(within(brief).getByTestId('plan-task').textContent).toContain('Send the contract');
    expect(within(brief).queryByTestId('brief-new')).toBeNull();
    // Back to the brief: it is as it was.
    fireEvent.click(within(brief).getByTestId('brief-tab-brief'));
    expect(await within(brief).findByTestId('brief-new')).toBeTruthy();
    expect(within(brief).queryByTestId('plan-day')).toBeNull();
  });

  it('remembers the tab for the session', async () => {
    renderPage();
    fireEvent.click(await screen.findByTestId('brief-tab-plan'));
    await screen.findByTestId('plan-day');
    expect(sessionStorage.getItem('dispatch.brief-tab')).toBe('plan');
    await waitFor(() => expect(screen.getByTestId('brief-tab-plan').getAttribute('aria-selected')).toBe('true'));
  });
});
