/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TasksTab, groupTasks } from './TasksTab';
import type { Task } from '../lib/api';

afterEach(() => (vi.unstubAllGlobals(), localStorage.clear()));
const t = (o: Partial<Task>): Task => ({ id: 'x', sessionId: 's1', project: 'P', source: 'plan', title: 'a', status: 'open', needsYou: false, createdAt: '', updatedAt: '2026-10-30T10:00:00Z', ...o });

describe('groupTasks', () => {
  it('puts yours first, then the most recently active project; newest first inside', () => {
    const got = groupTasks([
      t({ id: 'old', project: 'Alpha', updatedAt: '2026-10-01T00:00:00Z' }),
      t({ id: 'mine', project: 'My tasks', source: 'manual', updatedAt: '2026-09-01T00:00:00Z' }),
      t({ id: 'new', project: 'Beta', updatedAt: '2026-10-31T00:00:00Z' }),
      t({ id: 'old2', project: 'Alpha', updatedAt: '2026-10-20T00:00:00Z', needsYou: true }),
    ]);
    expect(got.map((g) => g.label)).toEqual(['My tasks', 'Beta', 'Alpha']);
    expect(got[2].tasks.map((x) => x.id)).toEqual(['old2', 'old']);
    expect(got[2].needsYou).toBe(1);
  });
});

function mount(items: Task[], onOpen = vi.fn()) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url: String(url), method: init?.method ?? 'GET', body: init?.body as string });
    if (String(url).includes('/tasks') && (init?.method ?? 'GET') === 'GET') return new Response(JSON.stringify({ items, counts: { open: items.length, needsYou: items.filter((i) => i.needsYou).length } }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><TasksTab onOpen={onOpen} /></QueryClientProvider>);
  return { calls, onOpen };
}

describe('TasksTab', () => {
  it('groups by project: yours open, the others folded; a header opens and closes its group and it is remembered', async () => {
    mount([t({ id: 'm', project: 'My tasks', source: 'manual', title: 'Call the bank' }), t({ id: 'a', project: 'Hub', title: 'Agent thing' }), t({ id: 'b', project: 'Hub', title: 'Another' })]);
    const groups = await screen.findAllByTestId('tasks-group');
    expect(groups.map((g) => g.getAttribute('data-group'))).toEqual(['My tasks', 'Hub']);
    expect(groups[0].getAttribute('data-open')).toBe('1');
    expect(groups[1].getAttribute('data-open')).toBe('0');
    expect(screen.queryByText('Agent thing')).toBeNull();
    expect(screen.getAllByTestId('tasks-group-count').map((e) => e.textContent)).toEqual(['1', '2']);
    fireEvent.click(screen.getAllByTestId('tasks-group-head')[1]);
    expect(screen.getByText('Agent thing')).toBeTruthy();
    fireEvent.click(screen.getAllByTestId('tasks-group-head')[0]);
    expect(screen.queryByText('Call the bank')).toBeNull();
    expect(JSON.parse(localStorage.getItem('pet.tasks.open')!)).toEqual({ Hub: true, 'My tasks': false });
  });

  it('Expand all and Collapse all', async () => {
    mount([t({ id: 'a', project: 'A', title: 'one' }), t({ id: 'b', project: 'B', title: 'two' })]);
    fireEvent.click(await screen.findByTestId('tasks-toggle-all'));
    expect(screen.getByText('one')).toBeTruthy();
    expect(screen.getByText('two')).toBeTruthy();
    fireEvent.click(screen.getByTestId('tasks-toggle-all'));
    expect(screen.queryByText('one')).toBeNull();
  });

  it('says "all need you" once in the header, and marks rows only when some do not', async () => {
    localStorage.setItem('pet.tasks.open', JSON.stringify({ All: true, Some: true }));
    mount([t({ id: '1', project: 'All', needsYou: true }), t({ id: '2', project: 'All', needsYou: true }), t({ id: '3', project: 'Some', needsYou: true, title: 'urgent one' }), t({ id: '4', project: 'Some', title: 'calm one' })]);
    await screen.findAllByTestId('tasks-group');
    const heads = screen.getAllByTestId('tasks-group-needs').map((e) => e.textContent);
    expect(heads.sort()).toEqual(['1 need you', 'all need you']);
    const rows = screen.getAllByTestId('tasks-item');
    const marked = rows.filter((r) => r.textContent?.includes('Needs you'));
    expect(marked.length).toBe(1);
    expect(marked[0].textContent).toContain('urgent one');
  });

  it('ticking marks it done on the server; adding posts to your own list', async () => {
    localStorage.setItem('pet.tasks.open', JSON.stringify({ P: true }));
    const { calls } = mount([t({ id: 'a', project: 'P', title: 'Agent thing' })]);
    fireEvent.click(await screen.findByTestId('tasks-check'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/tasks/a') && c.body === JSON.stringify({ status: 'done' }))).toBe(true));
    fireEvent.change(screen.getByTestId('tasks-add-input'), { target: { value: 'Call the bank' } });
    fireEvent.click(screen.getByTestId('tasks-add'));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/tasks') && JSON.parse(c.body!).sessionId === 'me' && JSON.parse(c.body!).title === 'Call the bank')).toBe(true));
    await waitFor(() => expect((screen.getByTestId('tasks-add-input') as HTMLInputElement).value).toBe(''));
  });

  it('shows an empty state', async () => {
    mount([]);
    expect(await screen.findByTestId('tasks-empty')).toBeTruthy();
  });

  it('tapping a task opens it', async () => {
    localStorage.setItem('pet.tasks.open', JSON.stringify({ P: true }));
    const { onOpen } = mount([t({ id: 'a', project: 'P', title: 'Agent thing' })]);
    fireEvent.click(await screen.findByTestId('tasks-open'));
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: 'a', sessionId: 's1' }));
  });
});
