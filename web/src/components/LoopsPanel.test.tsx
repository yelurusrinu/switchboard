/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { LoopsPanel, groupForSidebar } from './LoopsPanel';
import { isLoopKey, loopIdOfKey, loopTabKey, parseTabKey, openSession, initialTabs, tabOrder, pin, forget, serialise, restore } from '../lib/tabs';
import { sessionIdFromPath, pathForSession } from '../lib/useSessionRoute';
import type { Loop } from '../lib/api';

// The Loops fold in the Sessions sidebar, and loops as tabs beside sessions.

beforeEach(() => window.localStorage.clear());
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const now = new Date().toISOString();
const roles = [{ index: 0, name: 'Author', instruction: 'x', sessionId: 's1' }, { index: 1, name: 'Reviewer', instruction: 'y' }];
const loop = (o: Partial<Loop> = {}): Loop => ({ id: 'l1', name: 'PR 42', brief: 'b', workdir: '/w', state: 'running', turn: 0, maxRounds: 5, createdAt: now, roles, ...o });
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;
const serve = (loops: Loop[]) => vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ loops }), { status: 200 })));

describe('Loops fold in the Sessions sidebar', () => {
  it('shows nothing at all until there is a loop', async () => {
    serve([]);
    render(wrap(<LoopsPanel onOpen={() => {}} onNew={() => {}} />));
    await new Promise((r) => setTimeout(r, 30));
    expect(screen.queryByTestId('loops-panel')).toBeNull();
  });

  it('says in one line what needs you, lists the loops "Needs you" first, and opens one on click', async () => {
    serve([loop(), loop({ id: 'l2', name: 'Reply to Mamta', state: 'needs_you', note: 'Reviewer cannot agree with the other role. You decide.' }), loop({ id: 'l3', name: 'Old one', state: 'done' })]);
    const open = vi.fn();
    render(wrap(<LoopsPanel onOpen={open} onNew={() => {}} />));
    expect((await screen.findByTestId('loops-summary')).textContent).toBe('1 needs you, 1 working');
    expect(screen.getAllByTestId('loops-group').map((g) => g.getAttribute('data-title'))).toEqual(['Needs you', 'Working', 'Finished']);
    const rows = screen.getAllByTestId('loops-row'); // finished ones stay folded away until asked for
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('You decide');
    expect(rows[1].textContent).toContain('Round 1 of 5 · waiting on Author');
    fireEvent.click(rows[0]);
    expect(open).toHaveBeenCalledWith('l2');
    fireEvent.click(screen.getByTestId('loops-finished-toggle'));
    expect(screen.getAllByTestId('loops-row')).toHaveLength(3);
  });

  it('folds to one line with a dot when something needs you, and remembers it', async () => {
    serve([loop({ state: 'needs_approval' })]);
    const { unmount } = render(wrap(<LoopsPanel onOpen={() => {}} onNew={() => {}} />));
    fireEvent.click(await screen.findByTestId('loops-fold'));
    expect(screen.queryByTestId('loops-row')).toBeNull();
    expect(screen.getByTestId('loops-fold').getAttribute('aria-expanded')).toBe('false');
    unmount();
    render(wrap(<LoopsPanel onOpen={() => {}} onNew={() => {}} />));
    await screen.findByTestId('loops-fold');
    expect(screen.queryByTestId('loops-row')).toBeNull(); // still folded after a reload
  });

  it('"+" starts a new loop, and the grouping switch only appears once there is something to group', async () => {
    serve([loop(), loop({ id: 'l2' })]);
    const onNew = vi.fn();
    const { unmount } = render(wrap(<LoopsPanel onOpen={() => {}} onNew={onNew} />));
    fireEvent.click(await screen.findByTestId('loops-new'));
    expect(onNew).toHaveBeenCalled();
    expect(screen.queryByTestId('loops-by')).toBeNull(); // two loops: no switch yet
    unmount();
    cleanup();
    serve([loop(), loop({ id: 'l2' }), loop({ id: 'l3' })]);
    render(wrap(<LoopsPanel onOpen={() => {}} onNew={() => {}} />));
    expect(await screen.findByTestId('loops-by')).toBeTruthy();
  });

  it('groups by project or by group, the ones holding something for you first and the catch-all last', async () => {
    serve([
      loop({ id: 'a', name: 'A', project: 'hub', groups: ['IHub'] }),
      loop({ id: 'b', name: 'B', project: 'web', groups: [], state: 'needs_approval' }),
      loop({ id: 'c', name: 'C', project: undefined, groups: undefined }),
      loop({ id: 'd', name: 'D', project: 'hub', groups: ['IHub'] }),
    ]);
    render(wrap(<LoopsPanel onOpen={() => {}} onNew={() => {}} />));
    fireEvent.click(await screen.findByTestId('loops-by-project'));
    expect(screen.getAllByTestId('loops-group').map((g) => g.getAttribute('data-title'))).toEqual(['web', 'hub', 'No project']);
    expect(within(screen.getAllByTestId('loops-group')[1]).getAllByTestId('loops-row')).toHaveLength(2);
    fireEvent.click(screen.getByTestId('loops-by-group'));
    expect(screen.getAllByTestId('loops-group').map((g) => g.getAttribute('data-title'))).toEqual(['IHub', 'No group']);
    expect(window.localStorage.getItem('jcode-manager.loops.by')).toBe('group');
  });

  it('keeps the given order inside a section and drops empty sections', () => {
    const g = groupForSidebar([loop({ id: '1', state: 'done' }), loop({ id: '2' }), loop({ id: '3', state: 'running' })], 'state');
    expect(g.map((x) => [x.title, x.loops.map((l) => l.id)])).toEqual([['Working', ['2', '3']], ['Finished', ['1']]]);
  });
});

describe('A loop is a tab beside the sessions', () => {
  it('has its own key, which no session id can be mistaken for, and round-trips through the URL', () => {
    const key = loopTabKey('abc-123');
    expect(key).toBe('loop:abc-123');
    expect(isLoopKey(key)).toBe(true);
    expect(isLoopKey('session_cat_1_x')).toBe(false);
    expect(loopIdOfKey(key)).toBe('abc-123');
    expect(parseTabKey(key)).toEqual({ sessionId: 'loop:abc-123', page: null }); // handed back whole: no page
    expect(pathForSession(key)).toBe('/s/loop%3Aabc-123');
    expect(sessionIdFromPath('/s/loop%3Aabc-123')).toBe(key);
  });

  it('follows every tab rule: previewed, pinned, ordered beside sessions, closed, remembered across a restart', () => {
    let st = openSession(initialTabs(), 'session_a');
    st = pin(st, 'session_a');
    st = openSession(st, loopTabKey('l1'));
    expect(tabOrder(st)).toEqual(['session_a', 'loop:l1']);
    expect(st.preview).toBe('loop:l1');
    st = pin(st, 'loop:l1');
    expect(st.pinned).toEqual(['session_a', 'loop:l1']);
    const back = restore(serialise(st), null);
    expect(back.pinned).toEqual(['session_a', 'loop:l1']);
    // Archiving a session leaves the loop's tab alone (forget matches the session, not the loop).
    expect(tabOrder(forget(st, 'session_a'))).toEqual(['loop:l1']);
  });
});
