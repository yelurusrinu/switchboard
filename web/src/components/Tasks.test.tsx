import { describe, expect, it, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { TasksPage, SessionTasks } from './Tasks';
import type { Task } from '../lib/api';

function task(over: Partial<Task>): Task {
  return {
    id: 't1',
    sessionId: 's1',
    project: 'alpha',
    source: 'plan',
    title: 'Write the migration',
    status: 'open',
    needsYou: true,
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
    sessionTitle: 'Alpha work',
    ...over,
  };
}

function wrap(node: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}

function mockTasks(items: Task[]) {
  const calls: { url: string; init?: RequestInit }[] = [];
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, init });
    if (init?.method === 'PATCH') {
      return new Response(JSON.stringify({ ...items[0], status: 'done' }), { status: 200 });
    }
    if (init?.method === 'POST') {
      return new Response(JSON.stringify(task({ id: 'new', source: 'manual', title: 'Added' })), { status: 201 });
    }
    return new Response(JSON.stringify({ items, counts: { open: items.length, needsYou: items.length } }), { status: 200 });
  });
  vi.stubGlobal('fetch', fetchMock);
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

describe('TasksPage', () => {
  it('groups tasks by project and session, and completes one', async () => {
    const calls = mockTasks([
      task({}),
      task({ id: 't2', title: 'Review the PR', project: 'beta', sessionId: 's2', sessionTitle: 'Beta work' }),
    ]);
    wrap(<TasksPage scope={{}} onScope={() => {}} onOpenSession={() => {}} runtimeOf={() => undefined} />);

    expect(await screen.findByRole('region', { name: 'alpha' })).toBeTruthy();
    expect(screen.getByRole('region', { name: 'beta' })).toBeTruthy();
    expect(screen.getByText('Alpha work')).toBeTruthy();

    fireEvent.click(screen.getByRole('checkbox', { name: 'Complete Write the migration' }));
    await waitFor(() => expect(calls.some((c) => c.init?.method === 'PATCH' && c.url.includes('/tasks/t1'))).toBe(true));
    const patch = calls.find((c) => c.init?.method === 'PATCH');
    expect(JSON.parse(String(patch?.init?.body))).toEqual({ status: 'done' });
  });

  it('filters by text on the client', async () => {
    mockTasks([task({}), task({ id: 't2', title: 'Review the PR' })]);
    wrap(<TasksPage scope={{}} onScope={() => {}} onOpenSession={() => {}} runtimeOf={() => undefined} />);
    await screen.findByText('Write the migration');
    fireEvent.change(screen.getByLabelText('Filter tasks'), { target: { value: 'review' } });
    expect(screen.queryByText('Write the migration')).toBeNull();
    expect(screen.getByText('Review the PR')).toBeTruthy();
  });

  it('shows a running task with a spinner, and it cannot be ticked, selected or closed', async () => {
    const calls = mockTasks([task({ status: 'in_progress', title: 'Being done now' }), task({ id: 't2', title: 'Waiting on me' })]);
    wrap(<TasksPage scope={{}} onScope={() => {}} onOpenSession={() => {}} runtimeOf={() => undefined} />);
    await screen.findByText('Being done now');
    expect(screen.getByTestId('task-running')).toBeTruthy();
    expect(screen.queryByRole('checkbox', { name: 'Complete Being done now' })).toBeNull();
    // Select takes only what can be acted on; the running one stays unpickable.
    fireEvent.click(screen.getByTestId('tasks-select-mode'));
    expect(screen.getByText('1 selected')).toBeTruthy();
    expect((screen.getByRole('checkbox', { name: 'Select Being done now' }) as HTMLInputElement).disabled).toBe(true);
    expect(calls.some((c) => c.init?.method === 'PATCH')).toBe(false);
  });

  it('says so when nothing is waiting', async () => {
    mockTasks([]);
    wrap(<TasksPage scope={{}} onScope={() => {}} onOpenSession={() => {}} runtimeOf={() => undefined} />);
    expect(await screen.findByText('Nothing waiting on you.')).toBeTruthy();
  });
});

describe('SessionTasks', () => {
  it('adds a task to the session', async () => {
    const calls = mockTasks([task({})]);
    wrap(<SessionTasks sessionId="s1" />);
    await screen.findByText('Write the migration');
    fireEvent.click(screen.getByRole('button', { name: /Add task/ }));
    fireEvent.change(screen.getByLabelText('New task'), { target: { value: 'Ship it' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(calls.some((c) => c.init?.method === 'POST')).toBe(true));
    const post = calls.find((c) => c.init?.method === 'POST');
    expect(JSON.parse(String(post?.init?.body))).toMatchObject({ sessionId: 's1', title: 'Ship it' });
  });
});

describe('Task drawer', () => {
  it('opens a task in a drawer with its details', async () => {
    mockTasks([task({ detail: 'Add the users.email index first.' })]);
    wrap(<TasksPage scope={{}} onScope={() => {}} onOpenSession={() => {}} runtimeOf={() => undefined} />);
    fireEvent.click(await screen.findByTestId('task-open'));
    const drawer = await screen.findByTestId('task-drawer');
    expect(drawer.textContent).toContain('Write the migration');
    expect(drawer.textContent).toContain('Add the users.email index first.');
    expect(drawer.textContent).toContain("An agent's plan");
    // The drawer's own Complete (the row's tick is named "Complete <title>").
    expect(screen.getByRole('button', { name: /^Complete$/ })).toBeTruthy();
  });

  it('shows the message a task was made from, with a way back to it', async () => {
    const t = task({ id: 't9', sessionId: 'inbox:gmail-thread-x', project: 'Inbox', source: 'manual', title: 'Reply to Priya: SSO' });
    const item = {
      id: 'gmail-thread-x', source: 'gmail', title: 'Acme: SSO for 400 seats?', summary: 'IT needs SAML', sender: 'Priya Nair', priority: 'high',
      status: 'pending', read: false, sourceTime: new Date().toISOString(), externalUrl: 'https://mail.google.com/x', taskId: 't9',
      fullContent: '--- d ---\nFrom: Priya Nair <priya@acme.example>\n\nIT needs SAML SSO with Okta.',
    };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, items: [item], sources: [] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [{ id: 'm', from: 'Priya Nair <priya@acme.example>', to: 'me', date: item.sourceTime, text: 'IT needs SAML SSO with Okta.', sent: false }] }), { status: 200 });
      return new Response(JSON.stringify({ items: [t], counts: { open: 1 } }), { status: 200 });
    }));
    const onOpenInboxItem = vi.fn();
    wrap(<TasksPage scope={{}} onScope={() => {}} onOpenSession={() => {}} onOpenInboxItem={onOpenInboxItem} runtimeOf={() => undefined} />);
    fireEvent.click(await screen.findByTestId('task-open'));
    const msg = await screen.findByTestId('task-drawer-message');
    await waitFor(() => expect(msg.textContent).toContain('IT needs SAML SSO with Okta.'));
    expect(msg.textContent).toContain('Acme: SSO for 400 seats?');
    expect(msg.textContent).toContain('Waiting on you');
    expect(screen.getByRole('link', { name: /Open in Gmail/ }).getAttribute('href')).toBe('https://mail.google.com/x');
    fireEvent.click(screen.getByTestId('task-open-in-inbox'));
    expect(onOpenInboxItem).toHaveBeenCalledWith(expect.objectContaining({ id: 'gmail-thread-x' }));
  });
});
