import { describe, expect, it, vi, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { TasksPage } from './Tasks';
import type { Task } from '../lib/api';

function task(over: Partial<Task>): Task {
  return { id: 't1', sessionId: 's1', project: 'p', source: 'manual', title: 'One', detail: '', owner: '', status: 'open', createdAt: '', updatedAt: '', ...over } as Task;
}
function wrap(node: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}
afterEach(() => vi.unstubAllGlobals());

describe('selecting tasks', () => {
  it('shows no select boxes until asked, then a clear bar with Cancel', async () => {
    const items = [task({ id: 'a', title: 'Alpha' }), task({ id: 'b', title: 'Beta' })];
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ items, counts: { open: 2 } }), { status: 200 })));
    wrap(<TasksPage scope={{}} onScope={() => {}} onOpenSession={() => {}} runtimeOf={() => undefined} />);
    await screen.findByText('Alpha');
    expect(screen.queryAllByTestId('task-select')).toHaveLength(0);
    // ⌘-click a task selects it, and the boxes appear.
    fireEvent.click(screen.getByText('Alpha'), { metaKey: true });
    expect(screen.getByText('1 selected')).toBeTruthy();
    expect(screen.getAllByTestId('task-select')).toHaveLength(2);
    fireEvent.click(screen.getByTestId('tasks-select-cancel'));
    expect(screen.queryAllByTestId('task-select')).toHaveLength(0);
  });
});
