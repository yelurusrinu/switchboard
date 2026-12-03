import { describe, expect, it, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { TasksPage } from './Tasks';
import type { Task } from '../lib/api';

function wrap(node: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}
afterEach(() => vi.unstubAllGlobals());

describe('task undo', () => {
  it('undoes and redoes completing a task', async () => {
    const items = [{ id: 'a', sessionId: 's1', project: 'p', source: 'manual', title: 'Alpha', detail: '', owner: '', status: 'open', createdAt: '', updatedAt: '' } as Task];
    const patches: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'PATCH') {
        patches.push(`${url.split('/tasks/')[1]}=${JSON.parse(String(init.body)).status}`);
        return new Response(JSON.stringify(items[0]), { status: 200 });
      }
      return new Response(JSON.stringify({ items, counts: { open: 1 } }), { status: 200 });
    }));
    wrap(<TasksPage scope={{}} onScope={() => {}} onOpenSession={() => {}} runtimeOf={() => undefined} />);
    await screen.findByText('Alpha');
    fireEvent.click(screen.getByRole('checkbox', { name: 'Complete Alpha' }));
    await waitFor(() => expect(patches).toEqual(['a=done']));
    fireEvent.click(screen.getByTestId('undo'));
    await waitFor(() => expect(patches).toEqual(['a=done', 'a=open']));
    fireEvent.click(screen.getByTestId('redo'));
    await waitFor(() => expect(patches).toEqual(['a=done', 'a=open', 'a=done']));
  });
});
