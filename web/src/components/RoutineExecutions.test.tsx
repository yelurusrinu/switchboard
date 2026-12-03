/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RoutineExecutions, took } from './RoutineExecutions';
import { RoutinesSection } from './RoutinesSection';

// The executions list: what each routine did, newest first, filterable, paged, with links.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); delete (window as unknown as Record<string, unknown>).__openSession; delete (window as unknown as Record<string, unknown>).__openInboxItem; });
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;
const t0 = '2026-11-03T10:00:00Z';
const routines = [
  { id: 'r1', name: 'PR review', space: '', agentSession: 'sess-a', agentTitle: 'A', instruction: 'x', enabled: true, createdAt: t0, running: 0 },
  { id: 'r2', name: 'Kit follow-up', space: 'RBI', agentSession: 'sess-b', agentTitle: 'B', instruction: 'x', enabled: true, createdAt: t0, running: 0 },
];
const run = (o: Record<string, unknown>) => ({ id: 'x', routineId: 'r1', itemId: 'item-1', subject: 'PR 520', state: 'reported', note: '', startedAt: '2026-11-03T10:00:00Z', finishedAt: '2026-11-03T10:00:42Z', seen: true, routineName: 'PR review', agentSession: 'sess-a', ...o });

function stub(all: unknown[]) {
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    calls.push(url);
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.includes('/routines/runs')) {
      const u = new URL(url, 'http://x');
      const rid = u.searchParams.get('routine') ?? '';
      const st = u.searchParams.get('state') ?? '';
      const limit = Number(u.searchParams.get('limit') ?? 50);
      const rows = (all as { routineId: string; state: string }[]).filter((r) => (!rid || r.routineId === rid) && (!st || r.state === st));
      return ok({ runs: rows.slice(0, limit), total: rows.length });
    }
    if (url.endsWith('/routines')) return ok({ routines });
    if (url.endsWith('/pet/routines')) return ok({ items: [] });
    return ok({});
  }));
  return calls;
}

describe('Executions list', () => {
  it('says nothing has run yet, honestly', async () => {
    stub([]);
    render(wrap(<RoutineExecutions routines={routines} />));
    expect((await screen.findByTestId('exec-empty')).textContent).toContain('Nothing has run yet');
    expect(screen.getByTestId('exec-count').textContent).toBe('0 runs');
  });

  it('lists each run with its message, how it ended, which routine, and how long it took', async () => {
    stub([
      run({ id: 'a', subject: 'PR 522', state: 'running', finishedAt: '' }),
      run({ id: 'b', subject: 'PR 521', state: 'failed', note: 'could not reach the agent', finishedAt: '2026-11-03T10:00:03Z' }),
      run({ id: 'c', subject: 'Kit for Ravi', state: 'draft_ready', routineId: 'r2', routineName: 'Kit follow-up', agentSession: 'sess-b', note: 'A draft is on the message.', finishedAt: '2026-11-03T10:03:10Z' }),
    ]);
    render(wrap(<RoutineExecutions routines={routines} />));
    const rows = await screen.findAllByTestId('exec-row');
    expect(rows).toHaveLength(3);
    expect(rows[0].textContent).toContain('PR 522');
    expect(rows[0].textContent).toContain('Working on it');
    expect(rows[0].textContent).toContain('still going');
    expect(rows[1].textContent).toContain('Could not start');
    expect(rows[1].textContent).toContain('3 s');
    expect(within(rows[1]).getByTestId('exec-note').textContent).toBe('could not reach the agent');
    expect(rows[2].textContent).toContain('Kit follow-up');
    expect(rows[2].textContent).toContain('3 min');
    // A draft is on the message itself, so no note is repeated for it.
    expect(within(rows[2]).queryByTestId('exec-note')).toBeNull();
    expect(screen.getByTestId('exec-count').textContent).toBe('3 runs');
  });

  it('a run of a deleted routine is still there, named as such', async () => {
    stub([run({ routineId: 'gone', routineName: '', agentSession: '' })]);
    render(wrap(<RoutineExecutions routines={routines} />));
    const row = await screen.findByTestId('exec-row');
    expect(row.textContent).toContain('A deleted routine');
    // With no agent known there is no Agent button to open.
    expect(within(row).queryByTestId('exec-open-agent')).toBeNull();
  });

  it('filters by routine and by outcome through the server, and says when nothing matches', async () => {
    const calls = stub([run({ id: 'a' }), run({ id: 'b', routineId: 'r2', routineName: 'Kit follow-up', state: 'draft_ready' })]);
    render(wrap(<RoutineExecutions routines={routines} />));
    await screen.findAllByTestId('exec-row');
    fireEvent.change(screen.getByTestId('exec-routine'), { target: { value: 'r2' } });
    await waitFor(() => expect(screen.getAllByTestId('exec-row')).toHaveLength(1));
    expect(calls.some((u) => u.includes('routine=r2'))).toBe(true);
    fireEvent.change(screen.getByTestId('exec-state'), { target: { value: 'failed' } });
    await waitFor(() => expect(screen.getByTestId('exec-empty').textContent).toContain('No runs match that'));
    expect(calls.some((u) => u.includes('state=failed'))).toBe(true);
  });

  it('shows a page at a time and says how many are left', async () => {
    const many = Array.from({ length: 30 }, (_, i) => run({ id: `r${i}`, subject: `Msg ${i}` }));
    stub(many);
    render(wrap(<RoutineExecutions routines={routines} />));
    expect(await screen.findAllByTestId('exec-row')).toHaveLength(25);
    const more = screen.getByTestId('exec-more');
    expect(more.textContent).toContain('5 left');
    fireEvent.click(more);
    await waitFor(() => expect(screen.getAllByTestId('exec-row')).toHaveLength(30));
    expect(screen.queryByTestId('exec-more')).toBeNull();
  });

  it('changing a filter goes back to the first page', async () => {
    const calls = stub(Array.from({ length: 30 }, (_, i) => run({ id: `r${i}`, subject: `Msg ${i}` })));
    render(wrap(<RoutineExecutions routines={routines} />));
    await screen.findAllByTestId('exec-row');
    fireEvent.click(screen.getByTestId('exec-more'));
    await waitFor(() => expect(calls.some((u) => u.includes('limit=50'))).toBe(true));
    calls.length = 0;
    fireEvent.change(screen.getByTestId('exec-state'), { target: { value: 'reported' } });
    await waitFor(() => expect(calls.some((u) => u.includes('state=reported'))).toBe(true));
    // The filtered request is for ONE page again, not the 50 the person had paged to.
    expect(calls.filter((u) => u.includes('state=reported')).every((u) => u.includes('limit=25'))).toBe(true);
  });

  it('Message opens the message, and Report opens the agent when the agent reported', async () => {
    stub([run({ id: 'a', itemId: 'gmail-thread-9', state: 'reported' }), run({ id: 'b', itemId: 'gmail-thread-8', state: 'draft_ready', agentSession: 'sess-z' })]);
    const openItem = vi.fn();
    const openSession = vi.fn();
    (window as unknown as Record<string, unknown>).__openInboxItem = openItem;
    (window as unknown as Record<string, unknown>).__openSession = openSession;
    render(wrap(<RoutineExecutions routines={routines} />));
    const rows = await screen.findAllByTestId('exec-row');
    fireEvent.click(within(rows[0]).getByTestId('exec-open-message'));
    expect(openItem).toHaveBeenCalledWith('gmail-thread-9');
    const report = within(rows[0]).getByTestId('exec-open-agent');
    expect(report.textContent).toBe('Report');
    fireEvent.click(report);
    expect(openSession).toHaveBeenCalledWith('sess-a');
    expect(within(rows[1]).getByTestId('exec-open-agent').textContent).toBe('Agent');
  });

  it('is shown under the routines in the library', async () => {
    stub([run({})]);
    render(wrap(<RoutinesSection />));
    expect(await screen.findByTestId('routine-executions')).toBeTruthy();
    expect((await screen.findAllByTestId('exec-row')).length).toBe(1);
  });
});

describe('How long a run took', () => {
  it('reads as seconds, minutes, hours, or still going', () => {
    const at = (a: string, b?: string) => took({ startedAt: a, finishedAt: b });
    expect(at('2026-11-03T10:00:00Z', '2026-11-03T10:00:42Z')).toBe('42 s');
    expect(at('2026-11-03T10:00:00Z', '2026-11-03T10:07:00Z')).toBe('7 min');
    expect(at('2026-11-03T10:00:00Z', '2026-11-03T12:05:00Z')).toBe('2 h 5 min');
    expect(at('2026-11-03T10:00:00Z')).toBe('still going');
    // A clock that ran backwards must not print a negative time.
    expect(at('2026-11-03T10:00:10Z', '2026-11-03T10:00:00Z')).toBe('');
  });
});
