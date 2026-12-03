import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage, InboxRail } from './Inbox';
import type { InboxItem } from '../lib/api';

// These cover the three-panel layout with the brief open by default: Show everything. The simple layout is in InboxSimple*.test.tsx.
beforeEach(() => localStorage.setItem('dispatch.inbox-simple', 'off'));
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const items: InboxItem[] = Array.from({ length: 8 }, (_, n) => ({
  id: `slack-${n}`, source: 'slack', conn: 'slack', title: `Question ${n}`, summary: 's', sender: `Person ${n}`, priority: n < 2 ? 'high' : 'medium',
  status: 'pending', read: false, sourceTime: now, createdAt: now, updatedAt: now, fullContent: `[x] Person ${n}: Question ${n}`,
})) as InboxItem[];

function stubFetch() {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
}
function renderPage() {
  stubFetch();
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
}

describe("Today's brief", () => {
  it('is open by default in the reading pane, lists items, opens one, and comes back from the rail or b', async () => {
    renderPage();
    const brief = await screen.findByTestId('morning-digest');
    // In the reading pane, not above the list.
    expect(brief.closest('section')?.getAttribute('aria-label')).toBe('Conversation');
    const fresh = within(brief).getByTestId('brief-new');
    expect(within(fresh).getAllByTestId('brief-item')).toHaveLength(5);
    fireEvent.click(within(fresh).getByText('Show all 8'));
    expect(within(fresh).getAllByTestId('brief-item')).toHaveLength(8);
    // Opening an item replaces the brief with it.
    fireEvent.click(within(fresh).getByText('Person 3'));
    expect(screen.queryByTestId('morning-digest')).toBeNull();
    expect((await screen.findByTestId('inbox-reader')).textContent).toContain('Question 3');
    // Back with b (the rail item is tested below), and away again.
    fireEvent.keyDown(window, { key: 'b' });
    expect(await screen.findByTestId('morning-digest')).toBeTruthy();
    fireEvent.keyDown(window, { key: 'b' });
    expect(screen.queryByTestId('morning-digest')).toBeNull();
    fireEvent.keyDown(window, { key: 'b' });
    // Close: the panel's X, the one Close there is. It stays closed until the next launch.
    fireEvent.click(await screen.findByTestId('reader-close'));
    expect(screen.queryByTestId('morning-digest')).toBeNull();
    expect(sessionStorage.getItem('dispatch.brief-closed')).toBe('1');
  });

  it('once closed, stays closed; the rail item brings it back', async () => {
    localStorage.setItem('dispatch.inbox-simple', 'off'), sessionStorage.setItem('dispatch.brief-closed', '1');
    stubFetch();
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <InboxRail filter={{ view: 'waiting' }} onFilter={() => {}} />
        <InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} />
      </QueryClientProvider>,
    );
    expect(await screen.findByTestId('inbox-reader')).toBeTruthy();
    expect(screen.queryByTestId('morning-digest')).toBeNull();
    fireEvent.click(await screen.findByTestId('rail-brief'));
    expect(await screen.findByTestId('morning-digest')).toBeTruthy();
  });
});

describe('awaitedFrom', () => {
  it('names the people you wrote to, not you or "3 messages"', async () => {
    const { awaitedFrom } = await import('./Inbox');
    const base = { id: 'g', source: 'gmail', title: 't', summary: '', sender: 'Me', channel: '3 messages', priority: 'medium', status: 'done', read: true, sourceTime: now, createdAt: now, updatedAt: now } as InboxItem;
    const mail = `--- a ---\nFrom: Asha <a@x.in>\nTo: Me <me@x.in>\n\nhi\n\n--- b ---\nFrom: Me <me@x.in>\nTo: Asha Rao <a@x.in>, "Rao, Ravi" <r@x.in>\n\nok`;
    expect(awaitedFrom({ ...base, fullContent: mail })).toBe('Asha Rao, Rao, Ravi');
    expect(awaitedFrom({ ...base, source: 'github', channel: 'o/r', fullContent: 'From: me' })).toBe('o/r');
    expect(awaitedFrom({ ...base, fullContent: '' })).toBe('Gmail');
  });

  it('has one Close, not two: the panel\'s X, and no Close button of its own in the brief', async () => {
    renderPage();
    const brief = await screen.findByTestId('morning-digest');
    expect(screen.queryByTestId('digest-dismiss')).toBeNull();
    expect(within(brief).queryByRole('button', { name: /^close$/i })).toBeNull();
    expect(screen.getAllByRole('button', { name: /^close/i })).toHaveLength(1);
    expect(screen.getByTestId('reader-close')).toBeTruthy();
  });

  it('Edit shows what the brief is made of, as a prompt, and makes it a view of your own', async () => {
    const calls = stubWithCalls();
    renderPageWith();
    fireEvent.click(await screen.findByTestId('brief-edit'));
    const prompt = (await screen.findByTestId('brief-prompt-text')) as HTMLTextAreaElement;
    for (const w of ['Urgent', 'New', 'Meetings today', 'Waiting on others', 'Your tasks']) expect(prompt.value).toContain(w);
    fireEvent.change(prompt, { target: { value: 'Only what is urgent, with the reason.' } });
    fireEvent.click(screen.getByTestId('brief-prompt-make'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/views/new'))).toBe(true));
    const sent = JSON.parse(calls.find((c) => c.url.endsWith('/views/new'))!.body!);
    expect(sent).toMatchObject({ title: 'My brief', brief: 'Only what is urgent, with the reason.', schedule: 'daily' });
    // The built-in brief is left as it is.
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
  });

  it('Edit can be closed without making anything', async () => {
    const calls = stubWithCalls();
    renderPageWith();
    fireEvent.click(await screen.findByTestId('brief-edit'));
    fireEvent.click(await screen.findByTestId('brief-prompt-close'));
    expect(screen.queryByTestId('brief-prompt')).toBeNull();
    expect(calls.some((c) => c.url.endsWith('/views/new'))).toBe(false);
  });
});

function stubWithCalls() {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string | undefined });
    if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.endsWith('/views/new')) return new Response(JSON.stringify({ view: { id: 'v9', title: 'My brief' } }), { status: 201 });
    if (url.endsWith('/views')) return new Response(JSON.stringify({ views: [], sources: [] }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false, account: 'a' }] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  return calls;
}
function renderPageWith() {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
}
