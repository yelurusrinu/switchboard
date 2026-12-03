/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { LoopDetail, NewLoopModal, loopProgress } from './Loops';
import { RoutinesSection } from './RoutinesSection';
import type { Loop } from '../lib/api';

// The real session view is the Sessions screen itself (a terminal, a composer); here it is a marker with its session id.
vi.mock('./SessionDetail', () => ({ SessionDetail: ({ sessionId, noPanel }: { sessionId: string; noPanel?: boolean }) => <div data-testid="session-detail" data-session={sessionId} data-nopanel={noPanel ? '1' : '0'} /> }));

// Loops: the list, starting one from a template, the timeline, the three decisions, and a routine that starts a loop.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const now = new Date().toISOString();
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;
const roles = [{ index: 0, name: 'Author', instruction: 'x', sessionId: 's1' }, { index: 1, name: 'Reviewer', instruction: 'y' }];
const loop = (o: Partial<Loop> = {}): Loop => ({ id: 'l1', name: 'PR 42', brief: 'b', workdir: '/w', state: 'running', turn: 0, maxRounds: 5, createdAt: now, roles, ...o });

type Call = { url: string; method: string; body?: string };
function stub(state: { loops?: Loop[]; events?: unknown[]; routines?: unknown[]; notes?: { id: string; workdir: string; note: string; createdAt: string }[] } = {}) {
  const calls: Call[] = [];
  const loops = state.loops ?? [];
  let notes = state.notes ?? [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/loops') && method === 'GET') return ok({ loops });
    if (url.endsWith('/loops') && method === 'POST') return ok({ ...loop({ id: 'new' }), ...JSON.parse(String(init?.body)), state: 'running', roles });
    if (url.endsWith('/memory')) return ok({ notes });
    if (url.includes('/loops/memory/') && method === 'DELETE') { notes = notes.filter((n) => !url.endsWith(n.id)); return ok({ forgotten: true }); }
    if (url.endsWith('/decide')) return ok(loop({ state: 'running' }));
    if (/\/loops\/[^/]+$/.test(url)) return ok({ loop: loops[0], events: state.events ?? [] });
    if (url.endsWith('/projects')) return ok({ items: [{ id: 'p', serverId: 'local', name: 'web', path: '/code/web', favorite: false }] });
    if (url.endsWith('/routines') && method === 'GET') return ok({ routines: state.routines ?? [] });
    if (url.endsWith('/routines') && method === 'PUT') return ok({ routine: { ...JSON.parse(String(init?.body)), id: 'r', createdAt: now, running: 0 } });
    if (url.endsWith('/inbox/spaces')) return ok({ spaces: [], days: 30 });
    if (url.includes('/sessions')) return ok({ items: [], total: 0 });
    return ok({});
  }));
  return calls;
}
const posted = (calls: Call[], suffix: string) => calls.filter((c) => c.method !== 'GET' && c.url.endsWith(suffix)).map((c) => JSON.parse(c.body!));

describe('loopProgress', () => {
  it('says the round and who it is waiting on, and uses the note once it has stopped', () => {
    expect(loopProgress(loop({ turn: 0 }))).toBe('Round 1 of 5 · waiting on Author');
    expect(loopProgress(loop({ turn: 3 }))).toBe('Round 2 of 5 · waiting on Reviewer');
    expect(loopProgress(loop({ state: 'needs_approval', note: 'Reviewer thinks this is ready. Confirm to go on.' }))).toContain('Reviewer thinks this is ready');
    expect(loopProgress(loop({ state: 'stopped' }))).toBe('Stopped');
  });
});

describe('New loop', () => {
  it('starts a loop from the Code review template: no folder or name to fill in, only the work', async () => {
    const calls = stub();
    render(wrap(<NewLoopModal onClose={() => {}} />));
    await screen.findByTestId('loop-form');
    expect(screen.queryByTestId('loop-workdir')).toBeNull();
    expect(screen.queryByTestId('loop-name')).toBeNull();
    expect(screen.getAllByTestId('loop-role')).toHaveLength(2);
    expect((screen.getByTestId('loop-start') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByTestId('loop-brief'), { target: { value: 'Review https://github.com/acme/hub/pull/42' } });
    fireEvent.change(screen.getByTestId('loop-rounds'), { target: { value: '3' } });
    fireEvent.click(screen.getByTestId('loop-start'));
    await waitFor(() => expect(posted(calls, '/loops')).toHaveLength(1));
    const b = posted(calls, '/loops')[0];
    expect(b).toMatchObject({ brief: 'Review https://github.com/acme/hub/pull/42', maxRounds: 3 });
    expect(b.workdir).toBeUndefined();
    expect(b.roles.map((r: { name: string }) => r.name)).toEqual(['Author', 'Reviewer']);
    expect(b.roles[0].sessionId).toBeUndefined(); // new agents
    expect(b.roles[1].instruction).toContain('VERDICT: approve');
  });

  it('each role picks its agent the same way as everywhere: "a new agent" or "an agent I already have", then the agent list', async () => {
    const calls = stub();
    const sessionList = { items: [{ sessionId: 'session_a', title: 'IHub review', project: 'hub', archived: false, state: 'IDLE' }, { sessionId: 'session_b', displayName: 'Docs helper', archived: false, state: 'IDLE' }, { sessionId: 'session_old', title: 'Gone', archived: true, state: 'IDLE' }], total: 3 };
    const inner = globalThis.fetch;
    vi.stubGlobal('fetch', vi.fn(async (u: string, init?: RequestInit) => {
      const url = String(u);
      if (url.includes('/sessions')) return new Response(JSON.stringify(sessionList), { status: 200 });
      if (url.endsWith('/groups')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
      return inner(u, init);
    }));
    render(wrap(<NewLoopModal onClose={() => {}} />));
    await screen.findByTestId('loop-form');
    // Both roles start as "a new agent", with the two cards each.
    expect(screen.getByTestId('loop-role-0').getAttribute('data-mode')).toBe('new');
    expect(screen.getByTestId('loop-role-0-new').textContent).toContain('A new agent');
    expect(screen.getByTestId('loop-role-0-existing').textContent).toContain('An agent I already have');
    expect(screen.queryByTestId('loop-role-0-list')).toBeNull();
    fireEvent.change(screen.getByTestId('loop-brief'), { target: { value: 'Fix the export bug' } });
    expect((screen.getByTestId('loop-start') as HTMLButtonElement).disabled).toBe(false);

    // "An agent I already have" shows the shared list (archived ones are not offered) and Start waits for a pick.
    fireEvent.click(screen.getByTestId('loop-role-0-existing'));
    const list = await screen.findByTestId('loop-role-0-list');
    await waitFor(() => expect(within(list).getAllByTestId('agent-option').map((o) => o.textContent)).toEqual([expect.stringContaining('IHub review'), expect.stringContaining('Docs helper')]));
    expect((screen.getByTestId('loop-start') as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId('loop-role-0-unpicked')).toBeTruthy();
    fireEvent.click(within(list).getAllByTestId('agent-option')[0]);
    expect((screen.getByTestId('loop-start') as HTMLButtonElement).disabled).toBe(false);

    // One agent, one role: the second role's list does not offer the one the first took.
    fireEvent.click(screen.getByTestId('loop-role-1-existing'));
    const second = await screen.findByTestId('loop-role-1-list');
    await waitFor(() => expect(within(second).getAllByTestId('agent-option').map((o) => o.textContent)).toEqual([expect.stringContaining('Docs helper')]));

    fireEvent.click(screen.getByTestId('loop-start'));
    await waitFor(() => expect(posted(calls, '/loops')).toHaveLength(0)); // the second role has no agent yet: still waiting
    fireEvent.click(within(second).getAllByTestId('agent-option')[0]);
    fireEvent.click(screen.getByTestId('loop-start'));
    await waitFor(() => expect(posted(calls, '/loops')).toHaveLength(1));
    const b = posted(calls, '/loops')[0];
    expect(b.roles[0].sessionId).toBe('session_a');
    expect(b.roles[1].sessionId).toBe('session_b');
  });

  it('going back to "a new agent" lets go of the one picked, and it is not sent', async () => {
    const calls = stub();
    const inner = globalThis.fetch;
    vi.stubGlobal('fetch', vi.fn(async (u: string, init?: RequestInit) => {
      const url = String(u);
      if (url.includes('/sessions')) return new Response(JSON.stringify({ items: [{ sessionId: 'session_a', title: 'IHub review', archived: false, state: 'IDLE' }], total: 1 }), { status: 200 });
      if (url.endsWith('/groups')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
      return inner(u, init); // the first stub, which records the calls
    }));
    render(wrap(<NewLoopModal onClose={() => {}} />));
    await screen.findByTestId('loop-form');
    fireEvent.change(screen.getByTestId('loop-brief'), { target: { value: 'Fix the export bug' } });
    fireEvent.click(screen.getByTestId('loop-role-0-existing'));
    fireEvent.click((await within(await screen.findByTestId('loop-role-0-list')).findAllByTestId('agent-option'))[0]);
    fireEvent.click(screen.getByTestId('loop-role-0-new'));
    expect(screen.queryByTestId('loop-role-0-list')).toBeNull();
    fireEvent.click(screen.getByTestId('loop-start'));
    await waitFor(() => expect(posted(calls, '/loops')).toHaveLength(1));
    expect(posted(calls, '/loops')[0].roles[0].sessionId).toBeUndefined();
  });

  it('switching to Blank gives two empty roles, a role can be added up to four and removed down to two', async () => {
    stub();
    render(wrap(<NewLoopModal onClose={() => {}} />));
    await screen.findByTestId('loop-form');
    fireEvent.click(screen.getByTestId('loop-template-blank'));
    expect(screen.getAllByTestId('loop-role-name').map((i) => (i as HTMLInputElement).value)).toEqual(['', '']);
    expect(screen.queryByTestId('loop-role-remove')).toBeNull(); // two is the least
    fireEvent.click(screen.getByTestId('loop-role-add'));
    fireEvent.click(screen.getByTestId('loop-role-add'));
    expect(screen.getAllByTestId('loop-role')).toHaveLength(4);
    expect(screen.queryByTestId('loop-role-add')).toBeNull(); // four is the most
    fireEvent.click(screen.getAllByTestId('loop-role-remove')[3]);
    expect(screen.getAllByTestId('loop-role')).toHaveLength(3);
  });
});

describe('Loop detail', () => {
  const events = [
    { id: 'e1', loopId: 'l1', turn: 1, role: 'Author', verdict: 'handoff', text: 'Added the button.\nVERDICT: handoff', at: now },
    { id: 'e2', loopId: 'l1', turn: 2, role: 'Reviewer', verdict: 'approve', text: 'Nothing open.\nVERDICT: approve', at: now },
  ];

  it('shows each hand-off without the verdict line, and the role sessions side by side', async () => {
    stub({ loops: [loop({ state: 'needs_approval', turn: 2, note: 'Reviewer thinks this is ready. Confirm to go on.', project: 'hub', groups: ['IHub'] })], events });
    const open = vi.fn();
    render(wrap(<LoopDetail id="l1" onBack={() => {}} onOpenSession={open} />));
    const items = await screen.findAllByTestId('loop-event');
    expect(items).toHaveLength(2);
    expect(items[0].textContent).toContain('Added the button.');
    expect(items[0].textContent).not.toContain('VERDICT');
    expect(items[1].textContent).toContain('thinks it is ready');
    expect(screen.getByTestId('loop-where').textContent).toBe('hub · IHub');
    const panes = screen.getAllByTestId('loop-pane');
    expect(panes).toHaveLength(2);
    expect(within(panes[0]).getByTestId('session-detail').getAttribute('data-session')).toBe('s1');
    expect(within(panes[0]).getByTestId('session-detail').getAttribute('data-nopanel')).toBe('1'); // the whole pane is the conversation
    expect(within(panes[1]).queryByTestId('session-detail')).toBeNull(); // the reviewer has no session yet
    expect(within(panes[1]).getByTestId('loop-pane-pending').textContent).toContain('starts when its turn comes');
    fireEvent.click(within(panes[0]).getByTestId('loop-role-open'));
    expect(open).toHaveBeenCalledWith('s1');
  });

  it('marks whose turn it is while running, and shows three panes at a time with the rest scrolling', async () => {
    const four = ['A', 'B', 'C', 'D'].map((n, i) => ({ index: i, name: n, instruction: '', sessionId: `s${i}` }));
    stub({ loops: [loop({ state: 'running', turn: 6, roles: four })] }); // 6 hand-offs over 4 roles: C is up
    render(wrap(<LoopDetail id="l1" onBack={() => {}} />));
    const panes = await screen.findAllByTestId('loop-pane');
    expect(panes).toHaveLength(4);
    expect(panes.map((p) => p.getAttribute('data-active'))).toEqual(['0', '0', '1', '0']);
    const split = screen.getByTestId('loop-split');
    expect(split.className).toContain('overflow-x-auto');
    // Four panes: each is a third of the width, so the fourth is reached by scrolling.
    expect((split.children[0] as HTMLElement).style.flex.startsWith('0 0 ')).toBe(true); // fixed width, not shrunk to fit
    expect(split.getAttribute('data-panes')).toBe('4');
    expect(screen.getByText(/Three agents show at a time/)).toBeTruthy();
  });

  it('at the approval gate: Accept, Keep going with words, and Stop (after confirming) each say what they do', async () => {
    const calls = stub({ loops: [loop({ state: 'needs_approval', turn: 2 })], events });
    vi.stubGlobal('confirm', () => true);
    render(wrap(<LoopDetail id="l1" onBack={() => {}} />));
    await screen.findByTestId('loop-decide');
    fireEvent.click(screen.getByTestId('loop-accept'));
    await waitFor(() => expect(posted(calls, '/decide')).toHaveLength(1));
    expect(posted(calls, '/decide')[0].action).toBe('accept');
    fireEvent.change(screen.getByTestId('loop-say'), { target: { value: 'Also add a test.' } });
    fireEvent.click(screen.getByTestId('loop-continue'));
    await waitFor(() => expect(posted(calls, '/decide')).toHaveLength(2));
    expect(posted(calls, '/decide')[1]).toMatchObject({ action: 'continue', message: 'Also add a test.' });
    fireEvent.click(screen.getByTestId('loop-stop'));
    await waitFor(() => expect(posted(calls, '/decide')).toHaveLength(3));
    expect(posted(calls, '/decide')[2].action).toBe('stop');
  });

  it('a running loop offers only Stop; a disagreement offers Keep going but not Accept; an ended loop offers nothing', async () => {
    stub({ loops: [loop({ state: 'running' })] });
    const { unmount } = render(wrap(<LoopDetail id="l1" onBack={() => {}} />));
    await screen.findByTestId('loop-decide');
    expect(screen.queryByTestId('loop-accept')).toBeNull();
    expect(screen.queryByTestId('loop-continue')).toBeNull();
    expect(screen.getByTestId('loop-stop')).toBeTruthy();
    unmount();
    stub({ loops: [loop({ state: 'needs_you' })] });
    const second = render(wrap(<LoopDetail id="l1" onBack={() => {}} />));
    await screen.findByTestId('loop-continue');
    expect(screen.queryByTestId('loop-accept')).toBeNull();
    second.unmount();
    stub({ loops: [loop({ state: 'done' })] });
    render(wrap(<LoopDetail id="l1" onBack={() => {}} />));
    await screen.findByTestId('loop-detail');
    expect(screen.queryByTestId('loop-decide')).toBeNull();
  });
});

describe('Lessons on a loop', () => {
  it('shows what earlier loops learned about the folder, and forgets one on request', async () => {
    const calls = stub({ loops: [loop()], notes: [{ id: 'n1', workdir: '/w', note: 'The export API is public.', createdAt: now }, { id: 'n2', workdir: '/w', note: 'Tests live next to the code.', createdAt: now }] });
    render(wrap(<LoopDetail id="l1" onBack={() => {}} />));
    expect((await screen.findAllByTestId('loop-lesson')).map((n) => n.textContent)).toEqual(['The export API is public.', 'Tests live next to the code.']);
    fireEvent.click(screen.getAllByTestId('loop-lesson-forget')[0]);
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/loops/memory/n1'))).toBe(true));
    await waitFor(() => expect(screen.getAllByTestId('loop-lesson')).toHaveLength(1));
  });

  it('shows nothing when there are no lessons', async () => {
    stub({ loops: [loop()] });
    render(wrap(<LoopDetail id="l1" onBack={() => {}} />));
    await screen.findByTestId('loop-detail');
    expect(screen.queryByTestId('loop-lessons')).toBeNull();
  });
});

describe('Routine that starts a loop', () => {
  it('"Start a loop" shows the roles, asks for no folder, and saves the loop with the routine', async () => {
    const calls = stub();
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-new'));
    fireEvent.change(await screen.findByTestId('routine-match'), { target: { value: 'from:github.com' } });
    fireEvent.click(screen.getByTestId('routine-action-loop'));
    const box = screen.getByTestId('routine-loop');
    expect(within(box).getAllByTestId('loop-role')).toHaveLength(2);
    expect(screen.queryByTestId('routine-agent')).toBeNull(); // no single agent to pick
    expect(screen.queryByTestId('routine-loop-dir')).toBeNull();
    expect(within(box).queryByTestId('loop-role-agent')).toBeNull(); // a routine starts a fresh loop for every message
    fireEvent.change(screen.getByTestId('routine-loop-rounds'), { target: { value: '4' } });
    fireEvent.click(screen.getByTestId('routine-save'));
    await waitFor(() => expect(posted(calls, '/routines')).toHaveLength(1));
    const b = posted(calls, '/routines')[0];
    expect(b).toMatchObject({ action: 'loop', agentSession: '', instruction: '', match: 'from:github.com' });
    expect(b.loop).toMatchObject({ maxRounds: 4 });
    expect(b.loop.workdir).toBeUndefined();
    expect(b.loop.roles.map((r: { name: string }) => r.name)).toEqual(['Author', 'Reviewer']);
  });

  it('a saved loop routine says what it starts', async () => {
    stub({ routines: [{ id: 'r1', name: 'PRs', space: '', match: 'from:github.com', agentSession: '', agentTitle: '', instruction: '', enabled: true, createdAt: now, running: 0, action: 'loop', loop: { workdir: '/w', roles } }] });
    render(wrap(<RoutinesSection />));
    expect((await screen.findByTestId('routine-does')).textContent).toBe('Starts a loop: Author and Reviewer');
  });
});
