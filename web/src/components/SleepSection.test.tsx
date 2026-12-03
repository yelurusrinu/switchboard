import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SleepSection } from './SleepSection';

afterEach(() => vi.unstubAllGlobals());

function setup(calls: string[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url).replace(/^.*\/api\/v1/, '');
      calls.push(`${init?.method ?? 'GET'} ${path} ${init?.body ?? ''}`.trim());
      if (path === '/sleep/skills' && (init?.method ?? 'GET') === 'GET')
        return new Response(JSON.stringify({ items: [{ id: 'skill_1', name: 'clear-follow-ups', description: 'Clear follow-up mail.', body: '# Steps', sessions: 3, days: 3, examples: ['Clear the follow-ups'] }] }), { status: 200, headers: { 'content-type': 'application/json' } });
      const body =
        path === '/sleep' && (init?.method ?? 'GET') === 'GET'
          ? {
              enabled: true,
              last: { run: 'r1', at: '2026-11-05T22:00:00Z', dryRun: false, tasks: [], sessions: [], bytes: 2_000_000, taskCount: 3, sessionCount: 9 },
              next: { run: '', at: '2026-11-06T10:00:00Z', dryRun: true, tasks: [{ id: 't1', sessionId: 's', title: 'Old step', idleDays: 20 }], sessions: [], bytes: 0, memory: { total: 100, junk: 2, duplicates: 5, refused: 0, examples: [], flagged: [] } },
            }
          : { run: 'r2', at: '', dryRun: true, tasks: [{ id: 't1', sessionId: 's', title: 'Old step', idleDays: 20 }], sessions: [], bytes: 0 };
      return new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } });
    }),
  );
}

describe('SleepSection', () => {
  it('shows the last run, previews without changing, runs and undoes', async () => {
    const calls: string[] = [];
    setup(calls);
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <SleepSection />
      </QueryClientProvider>,
    );
    expect((await screen.findByTestId('sleep-last')).textContent).toContain('3 tasks closed, 9 sessions moved (2 MB)');
    expect(screen.getByTestId('sleep-next').textContent).toContain('close 1 tasks');
    expect(screen.getByTestId('sleep-next').textContent).toContain('tidy 7 of 100 memories (2 one-word, 5 repeats)');
    await userEvent.click(screen.getByTestId('sleep-preview-btn'));
    expect((await screen.findByTestId('sleep-preview')).textContent).toContain('20 days idle · Old step');
    expect(calls.some((c) => c.includes('/sleep/run') && c.includes('"dryRun":true'))).toBe(true);
    expect(calls.some((c) => c.includes('"dryRun":false'))).toBe(false);
    await userEvent.click(screen.getByTestId('sleep-run'));
    await waitFor(() => expect(calls.some((c) => c.includes('"dryRun":false'))).toBe(true));
    expect((await screen.findByTestId('skill-draft')).textContent).toContain('/clear-follow-ups');
    await userEvent.click(screen.getByTestId('skill-approve'));
    await waitFor(() => expect(calls.some((c) => c.startsWith('POST /sleep/skills/skill_1/approve'))).toBe(true));
    await userEvent.click(screen.getByTestId('skill-reject'));
    await waitFor(() => expect(calls.some((c) => c.startsWith('POST /sleep/skills/skill_1/reject'))).toBe(true));
    await userEvent.click(screen.getByTestId('sleep-undo'));
    await waitFor(() => expect(calls.some((c) => c.startsWith('POST /sleep/undo'))).toBe(true));
  });
});
