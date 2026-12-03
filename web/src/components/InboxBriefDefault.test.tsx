import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useState } from 'react';
import { InboxPage, InboxRail, type InboxFilter } from './Inbox';
import type { InboxItem } from '../lib/api';

// These cover the full left bar: Show everything. The simple bar is in InboxSimpleRail.test.tsx.
beforeEach(() => localStorage.setItem('dispatch.inbox-simple', 'off'));
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const items = Array.from({ length: 3 }, (_, n) => ({
  id: `slack-${n}`, source: 'slack', conn: 'slack', title: `Question ${n}`, summary: 's', sender: `Person ${n}`, priority: 'medium',
  status: n === 2 ? 'done' : 'pending', read: false, sourceTime: now, createdAt: now, updatedAt: now, fullContent: `Question ${n}`,
})) as InboxItem[];

function Both() {
  const [filter, setFilter] = useState<InboxFilter>({ view: 'waiting' });
  return (
    <>
      <InboxRail filter={filter} onFilter={setFilter} />
      <InboxPage filter={filter} onFilter={setFilter} onOpenSession={() => {}} onStartSession={async () => ''} />
    </>
  );
}

describe("Today's brief and Waiting on you", () => {
  it('only the brief is selected by default; Waiting on you replaces it with the list; the brief button brings it back', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Both /></QueryClientProvider>);
    await screen.findByTestId('morning-digest');
    const brief = await screen.findByTestId('rail-brief');
    const waiting = screen.getAllByRole('button', { name: /Waiting on you/ })[0];
    const on = (el: HTMLElement) => el.className.includes('bg-brand-500/10');
    expect(on(brief)).toBe(true);
    expect(on(waiting)).toBe(false);
    expect(document.querySelector('[data-testid="inbox-row"][aria-selected="true"]')).toBeNull();
    // Waiting on you replaces the brief with the list.
    fireEvent.click(waiting);
    expect(screen.queryByTestId('morning-digest')).toBeNull();
    expect(on(screen.getByRole('button', { name: /Waiting on you/ }))).toBe(true);
    expect(on(screen.getByTestId('rail-brief'))).toBe(false);
    // The brief button brings it back, and Waiting on you lets go.
    fireEvent.click(screen.getByTestId('rail-brief'));
    expect(await screen.findByTestId('morning-digest')).toBeTruthy();
    expect(on(screen.getByTestId('rail-brief'))).toBe(true);
    expect(on(screen.getAllByRole('button', { name: /Waiting on you/ })[0])).toBe(false);
  });

  it('Tasks is a provider in the rail: your own tasks in folders, never the agent plans', async () => {
    const mk = (id: string, source: string, title: string, project: string) => ({ id, sessionId: 's', project, source, title, status: 'open', needsYou: true, createdAt: now, updatedAt: now });
    const tasks = [mk('a', 'manual', 'Call the bank', ''), mk('b', 'manual', 'Review PR', 'jcode-manager'), mk('c', 'plan', 'Agent step', 'jcode-manager')];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/tasks')) return new Response(JSON.stringify({ items: tasks, counts: {} }), { status: 200 });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Both /></QueryClientProvider>);
    await screen.findByTestId('morning-digest');
    // The brief lists only your tasks.
    expect(await screen.findAllByTestId('brief-task')).toHaveLength(2);
    // The rail counts yours and lists their folders.
    expect((await screen.findByTestId('rail-tasks')).textContent).toContain('2');
    expect((await screen.findAllByTestId('rail-task-folder')).map((e) => e.textContent)).toEqual(['My tasks1', 'jcode-manager1']);
    fireEvent.click(screen.getByTestId('rail-tasks'));
    expect(await screen.findByTestId('my-tasks')).toBeTruthy();
    expect(screen.queryByTestId('morning-digest')).toBeNull();
    expect(screen.getAllByTestId('task-row')).toHaveLength(2);
    expect(screen.queryByText('Agent step')).toBeNull();
    fireEvent.click(screen.getAllByTestId('rail-task-folder')[1]);
    expect(screen.getAllByTestId('task-row')).toHaveLength(1);
  });
});
