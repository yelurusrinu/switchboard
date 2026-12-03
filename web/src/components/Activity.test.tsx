import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ActivitySection } from './Activity';

afterEach(() => vi.unstubAllGlobals());

const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } });

function setup(calls: string[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      const path = String(url).replace(/^.*\/api\/v1/, '');
      calls.push(path);
      if (path === '/sleep/runs')
        return json({
          items: [
            { run: 'r2', at: '2026-11-08T03:30:00Z', trigger: 'nightly', tasks: 2, sessions: 0, archived: 3, memories: 0, lessons: 0, failed: 1, bytes: 0 },
            { run: 'r1', at: '2026-11-07T03:30:00Z', trigger: 'manual', tasks: 0, sessions: 0, archived: 0, memories: 0, lessons: 0, failed: 0, bytes: 0, undoneAt: '2026-11-07T04:00:00Z' },
          ],
        });
      if (path.startsWith('/sleep/runs/r2/events'))
        return json({
          counts: { session_archived: 2, task_closed: 1 },
          items: [
            { id: 1, run: 'r2', at: '', kind: 'session_archived', target: 'session_a', title: 'old chat', outcome: 'done', note: '20 days idle' },
            { id: 2, run: 'r2', at: '', kind: 'session_archived', target: 'session_b', title: 'other chat', outcome: 'failed', note: 'jcode refused' },
          ],
        });
      if (path.startsWith('/audit'))
        return json({
          areas: { sleep: 1, groups: 2 },
          items: [
            { id: 9, at: '2026-11-08T03:30:00Z', actor: 'dispatch', via: 'system', area: 'sleep', action: 'run', target: 'r2', outcome: 'partial', detail: '3 archived, 1 failed' },
            { id: 8, at: '2026-11-08T03:00:00Z', actor: 'bhargava', via: 'app', area: 'groups', action: '/groups', target: '/api/v1/groups', outcome: 'ok', requestId: 'req_x' },
          ],
        });
      return json({});
    }),
  );
}

const wrap = () => (
  <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <ActivitySection />
  </QueryClientProvider>
);

describe('ActivitySection', () => {
  it('lists Sleep runs, opens one to its per-item log, and shows the audit trail', async () => {
    const calls: string[] = [];
    setup(calls);
    render(wrap());
    const rows = await screen.findAllByTestId('sleep-run-row');
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('2 tasks closed, 3 hidden');
    expect(rows[0].textContent).toContain('1 failed');
    expect(rows[0].textContent).toContain('nightly');
    expect(rows[1].textContent).toContain('you pressed Run now');
    expect(rows[1].textContent).toContain('undone');

    await userEvent.click(within(rows[0]).getByTestId('sleep-run-open'));
    const events = await screen.findAllByTestId('sleep-event');
    expect(events).toHaveLength(2);
    expect(events[0].textContent).toContain('old chat');
    expect(events[1].textContent).toContain('jcode refused');
    expect(events[1].textContent).toContain('failed');

    // Narrowing by kind asks the server for that kind only.
    await userEvent.click(screen.getByRole('button', { name: /Task closed \(1\)/ }));
    await waitFor(() => expect(calls.some((c) => c.includes('/sleep/runs/r2/events') && c.includes('kind=task_closed'))).toBe(true));

    const audit = await screen.findAllByTestId('audit-row');
    expect(audit).toHaveLength(2);
    expect(audit[0].textContent).toContain('dispatch via Switchboard itself');
    expect(audit[1].textContent).toContain('bhargava via the app');

    await userEvent.click(screen.getByRole('button', { name: /^groups \(2\)/ }));
    await waitFor(() => expect(calls.some((c) => c.startsWith('/audit') && c.includes('area=groups'))).toBe(true));
  });
});
