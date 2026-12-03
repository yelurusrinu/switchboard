/**
 * @vitest-environment jsdom
 */
import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { GroupTree, GROUP_MIME, SESSION_MIME } from './GroupTree';
import type { Group, SessionSummary } from '../lib/api';

/**
 * Drag-and-drop is the feature, so it is simulated rather than assumed. jsdom has
 * no real drag, but it does dispatch the events and carries a DataTransfer, which
 * is exactly the contract the component depends on.
 */

function group(id: string, name: string, extra: Partial<Group> = {}): Group {
  return {
    id,
    serverId: 'local',
    parentId: null,
    name,
    position: 0,
    collapsed: false,
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
    children: [],
    sessionIds: [],
    ...extra,
  };
}

function session(id: string, extra: Partial<SessionSummary> = {}): SessionSummary {
  return {
    sessionId: id,
    serverId: 'local',
    state: 'IDLE',
    rawStatus: 'idle',
    transcriptBytes: 1024,
    archived: false,
    watched: false,
    freshness: 'LIVE',
    ...extra,
  };
}

/**
 * Switchboard a drag event that actually carries clientY.
 *
 * fireEvent.dragOver drops mouse coordinates, because jsdom's DragEvent does not
 * implement them, and the edge-zone logic reads clientY. Constructing a MouseEvent
 * and attaching the pieces the handler needs is the only way to exercise it.
 */
function dragEventWithY(
  element: HTMLElement,
  type: 'dragover' | 'drop',
  clientY: number,
  data: ReturnType<typeof transfer>,
) {
  const event = new MouseEvent(type, { bubbles: true, cancelable: true, clientY });
  Object.defineProperty(event, 'dataTransfer', { value: data });
  // act() so the resulting state update is flushed before it is asserted.
  act(() => {
    element.dispatchEvent(event);
  });
}

/** A DataTransfer stand-in: jsdom does not construct one usable for drops. */
function transfer(entries: Record<string, string>) {
  const store = new Map(Object.entries(entries));
  return {
    types: Array.from(store.keys()),
    getData: (type: string) => store.get(type) ?? '',
    setData: (type: string, value: string) => void store.set(type, value),
    effectAllowed: 'move',
    dropEffect: 'move',
  };
}

const handlers = () => ({
  onSelectSession: vi.fn(),
  onSelectGroup: vi.fn(),
  onAssignSession: vi.fn(),
  onMoveGroup: vi.fn(),
  onReorderGroup: vi.fn(),
  onCreateGroup: vi.fn(),
  onRenameGroup: vi.fn(),
  onDeleteGroup: vi.fn(),
  onCreateSessionInGroup: vi.fn(),
  onNewSession: vi.fn(),
  onToggleCollapsed: vi.fn(),
});

/**
 * Renders and captures the tree's "start a new top-level group".
 *
 * That control moved out of this component's header and into the sidebar's,
 * beside the counts and the pager, so the tree publishes the trigger through
 * `onReadyToAddGroup` and the app calls it. Tests go through the same door:
 * clicking a button this component no longer renders would be testing the old
 * design.
 */
function renderTreeWithAdd(groups: Group[], sessions: SessionSummary[]) {
  let begin: (() => void) | undefined;
  const props = renderTree(groups, sessions, {
    onReadyToAddGroup: (fn: () => void) => {
      begin = fn;
    },
  });
  if (!begin) throw new Error('GroupTree never published its add-group trigger');
  return { props, begin };
}

function renderTree(groups: Group[], sessions: SessionSummary[], overrides = {}) {
  const props = { ...handlers(), ...overrides };
  render(
    <GroupTree
      groups={groups}
      sessions={sessions}
      selectedId={null}
      activeGroupId={null}
      renderSession={(s) => <div data-testid={`row-${s.sessionId}`}>{s.sessionId}</div>}
      {...props}
    />,
  );
  return props;
}

/**
 * Render with the ability to change props afterwards.
 *
 * Needed to prove that bucket expansion does not react to activeGroupId, which is
 * only observable across a re-render with a different value.
 */
function renderTreeForRerender(groups: Group[], sessions: SessionSummary[], overrides = {}) {
  const props = { ...handlers(), ...overrides };
  const element = (next: Record<string, unknown>) => (
    <GroupTree
      groups={groups}
      sessions={sessions}
      selectedId={null}
      activeGroupId={null}
      renderSession={(s) => <div data-testid={`row-${s.sessionId}`}>{s.sessionId}</div>}
      {...(next as typeof props)}
    />
  );
  const view = render(element(props));
  return { props, rerender: (next: Record<string, unknown>) => view.rerender(element(next)) };
}

describe('rendering the hierarchy', () => {
  it('shows nested groups at increasing depth', () => {
    const tree = [
      group('g1', 'Work', {
        children: [
          group('g2', 'Backend', {
            parentId: 'g1',
            children: [group('g3', 'Auth', { parentId: 'g2' })],
          }),
        ],
      }),
    ];
    renderTree(tree, []);

    // Sub-groups are the second half of the request, so all three levels must
    // render, not just the roots.
    expect(screen.getByText('Work')).toBeTruthy();
    expect(screen.getByText('Backend')).toBeTruthy();
    expect(screen.getByText('Auth')).toBeTruthy();

    const work = document.querySelector('[data-group-id="g1"]') as HTMLElement;
    const auth = document.querySelector('[data-group-id="g3"]') as HTMLElement;
    expect(parseInt(work.style.paddingLeft || '0', 10)).toBeLessThan(
      parseInt(auth.style.paddingLeft || '0', 10),
    );
  });

  it('hides children of a collapsed group', () => {
    const tree = [
      group('g1', 'Work', {
        collapsed: true,
        children: [group('g2', 'Backend', { parentId: 'g1' })],
      }),
    ];
    renderTree(tree, []);

    expect(screen.getByText('Work')).toBeTruthy();
    expect(screen.queryByText('Backend')).toBeNull();
  });

  it('counts the sessions in each group', () => {
    renderTree(
      [group('g1', 'Work')],
      [
        session('s1', { groupId: 'g1' }),
        session('s2', { groupId: 'g1' }),
        session('s3', { project: 'other' }),
      ],
    );

    // Two filed into the group; scope the assertion to the row, because project
    // buckets also show counts.
    const row = document.querySelector('[data-group-id="g1"]') as HTMLElement;
    expect(row.textContent).toContain('2');
    // The drop zone explains itself rather than restating a count the buckets
    // above already show.
    expect(screen.getByTestId('ungrouped-drop').textContent).toMatch(/remove it from its group/i);

    // The third is unfiled, so it appears under its project folder instead.
    const bucket = document.querySelector('[data-project-bucket="other"]') as HTMLElement;
    expect(bucket).toBeTruthy();
    expect(bucket.textContent).toContain('1');
  });

  it('buckets unfiled sessions by project folder, busiest first', () => {
    renderTree(
      [],
      [
        session('s1', { project: 'quiet' }),
        session('s2', { project: 'busy' }),
        session('s3', { project: 'busy' }),
        session('s4', { project: 'busy' }),
      ],
    );

    const buckets = Array.from(document.querySelectorAll('[data-project-bucket]'))
      .map((el) => el.getAttribute('data-project-bucket'));
    // Busiest folder first: that is where the user is most likely working.
    expect(buckets).toEqual(['busy', 'quiet']);
  });

  it('labels sessions with no project rather than dropping them', () => {
    renderTree([], [session('s1')]);
    // A session whose working directory the harness never reported must still be
    // reachable.
    expect(document.querySelector('[data-project-bucket="No project"]')).toBeTruthy();
  });

  it('surfaces running and attention counts on a project bucket', () => {
    renderTree(
      [],
      [
        session('s1', { project: 'app', state: 'RUNNING' }),
        session('s2', { project: 'app', attention: ['error'] }),
        session('s3', { project: 'app' }),
        // A quieter second folder. The busiest bucket opens by default, so a
        // collapsed bucket is needed to show counts appear without expanding.
        session('s4', { project: 'quiet' }),
      ],
    );

    // The point of the dashboard: which folder needs me, without expanding it.
    const bucket = document.querySelector('[data-project-bucket="app"]') as HTMLElement;
    expect(bucket.textContent).toContain('3');

    const quiet = document.querySelector('[data-project-bucket="quiet"]') as HTMLElement;
    expect(quiet.textContent).toContain('1');
    expect(quiet.getAttribute('aria-expanded')).toBe('false');
  });

  it('does not accept drops on a project bucket', () => {
    const props = renderTree([], [session('s1', { project: 'app' })]);

    const bucket = document.querySelector('[data-project-bucket="app"]') as HTMLElement;
    fireEvent.drop(bucket, { dataTransfer: transfer({ [SESSION_MIME]: 's1' }) });

    // Project is a fact about the working directory, not something the Manager can
    // reassign, so it must not look droppable.
    expect(props.onAssignSession).not.toHaveBeenCalled();
  });

  it('reports collapse state to assistive technology', () => {
    renderTree([group('g1', 'Work', { collapsed: true })], []);
    const toggle = screen.getByRole('button', { name: /expand work/i });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
  });

  it('never nests a scroller inside the sidebar', () => {
    // A project bucket used to cap its own height and scroll internally. Expanding
    // a busy folder such as /tmp then showed two scrollbars side by side, and it
    // was not obvious which one moved the rows you were looking at. The sidebar is
    // the only thing that scrolls.
    renderTree(
      [group('g1', 'Work')],
      Array.from({ length: 40 }, (_, i) => session(`s${i}`, { project: 'tmp' })),
    );

    const scrollers = Array.from(document.querySelectorAll('div')).filter((el) => {
      const cls = el.getAttribute('class') ?? '';
      return /overflow-(y-)?(auto|scroll)/.test(cls) || /max-h-\[/.test(cls);
    });
    expect(scrollers.map((el) => el.getAttribute('class'))).toEqual([]);
  });
});

describe('dragging a session onto a group', () => {
  it('assigns it to that group', () => {
    const props = renderTree([group('g1', 'Work')], [session('s1')]);

    const target = document.querySelector('[data-group-id="g1"]')!;
    fireEvent.drop(target, { dataTransfer: transfer({ [SESSION_MIME]: 's1' }) });

    expect(props.onAssignSession).toHaveBeenCalledWith('s1', 'g1');
  });

  it('assigns it to a nested sub-group', () => {
    const tree = [
      group('g1', 'Work', { children: [group('g2', 'Backend', { parentId: 'g1' })] }),
    ];
    const props = renderTree(tree, [session('s1')]);

    const nested = document.querySelector('[data-group-id="g2"]')!;
    fireEvent.drop(nested, { dataTransfer: transfer({ [SESSION_MIME]: 's1' }) });

    expect(props.onAssignSession).toHaveBeenCalledWith('s1', 'g2');
  });

  it('ungroups it when dropped on the ungrouped zone', () => {
    const props = renderTree([group('g1', 'Work')], [session('s1', { groupId: 'g1' })]);

    fireEvent.drop(screen.getByTestId('ungrouped-drop'), {
      dataTransfer: transfer({ [SESSION_MIME]: 's1' }),
    });

    // An empty group id is how the API expresses "no group".
    expect(props.onAssignSession).toHaveBeenCalledWith('s1', '');
  });

  it('highlights a group while a session hovers over it', () => {
    renderTree([group('g1', 'Work')], [session('s1')]);
    const target = document.querySelector('[data-group-id="g1"]') as HTMLElement;

    const before = target.className;
    fireEvent.dragOver(target, { dataTransfer: transfer({ [SESSION_MIME]: 's1' }) });
    // Without feedback the user cannot tell where the drop will land.
    expect(target.className).not.toBe(before);

    fireEvent.dragLeave(target, { dataTransfer: transfer({ [SESSION_MIME]: 's1' }) });
    expect(target.className).toBe(before);
  });
});

describe('dragging a group', () => {
  it('renests it under another group', () => {
    const props = renderTree([group('g1', 'Work'), group('g2', 'Personal')], []);

    const target = document.querySelector('[data-group-id="g1"]')!;
    fireEvent.drop(target, { dataTransfer: transfer({ [GROUP_MIME]: 'g2' }) });

    expect(props.onMoveGroup).toHaveBeenCalledWith('g2', 'g1');
  });

  it('moves it to the top level when dropped on the ungrouped zone', () => {
    const tree = [group('g1', 'Work', { children: [group('g2', 'Backend', { parentId: 'g1' })] })];
    const props = renderTree(tree, []);

    fireEvent.drop(screen.getByTestId('ungrouped-drop'), {
      dataTransfer: transfer({ [GROUP_MIME]: 'g2' }),
    });

    expect(props.onMoveGroup).toHaveBeenCalledWith('g2', null);
  });

  it('ignores a group dropped onto itself', () => {
    const props = renderTree([group('g1', 'Work')], []);

    const target = document.querySelector('[data-group-id="g1"]')!;
    fireEvent.drop(target, { dataTransfer: transfer({ [GROUP_MIME]: 'g1' }) });

    // A no-op locally, rather than a round trip the backend would refuse.
    expect(props.onMoveGroup).not.toHaveBeenCalled();
  });

  it('reorders siblings when dropped near a row\'s top edge', () => {
    const props = renderTree([group('g1', 'A'), group('g2', 'B')], []);
    const target = document.querySelector('[data-group-id="g1"]') as HTMLElement;

    // jsdom reports zero-size rects, so the geometry the component reads is
    // supplied explicitly: a drop in the top 30% means "before", not "inside".
    target.getBoundingClientRect = () =>
      ({ top: 100, height: 40, bottom: 140, left: 0, right: 200, width: 200, x: 0, y: 100, toJSON: () => ({}) }) as DOMRect;

    const data = transfer({ [GROUP_MIME]: 'g2' });
    dragEventWithY(target, 'dragover', 105, data);
    expect(target.getAttribute('data-drop-position')).toBe('before');

    dragEventWithY(target, 'drop', 105, data);
    expect(props.onReorderGroup).toHaveBeenCalledWith('g2', 'g1');
    // Reordering and nesting are different intents and must not both fire.
    expect(props.onMoveGroup).not.toHaveBeenCalled();
  });

  it('nests when dropped in the middle of a row', () => {
    const props = renderTree([group('g1', 'A'), group('g2', 'B')], []);
    const target = document.querySelector('[data-group-id="g1"]') as HTMLElement;
    target.getBoundingClientRect = () =>
      ({ top: 100, height: 40, bottom: 140, left: 0, right: 200, width: 200, x: 0, y: 100, toJSON: () => ({}) }) as DOMRect;

    const data = transfer({ [GROUP_MIME]: 'g2' });
    dragEventWithY(target, 'dragover', 130, data);
    expect(target.getAttribute('data-drop-position')).toBe('inside');

    dragEventWithY(target, 'drop', 130, data);
    expect(props.onMoveGroup).toHaveBeenCalledWith('g2', 'g1');
    expect(props.onReorderGroup).not.toHaveBeenCalled();
  });

  it('always nests a session, regardless of where on the row it lands', () => {
    const props = renderTree([group('g1', 'A')], [session('s1')]);
    const target = document.querySelector('[data-group-id="g1"]') as HTMLElement;
    target.getBoundingClientRect = () =>
      ({ top: 100, height: 40, bottom: 140, left: 0, right: 200, width: 200, x: 0, y: 100, toJSON: () => ({}) }) as DOMRect;

    // A session has no sibling order in the tree, so the edge zone must not turn
    // an assignment into a reorder.
    const data = transfer({ [SESSION_MIME]: 's1' });
    dragEventWithY(target, 'dragover', 102, data);
    expect(target.getAttribute('data-drop-position')).toBe('inside');

    dragEventWithY(target, 'drop', 102, data);
    expect(props.onAssignSession).toHaveBeenCalledWith('s1', 'g1');
    expect(props.onReorderGroup).not.toHaveBeenCalled();
  });

  it('reorders on a drop with no preceding dragover', () => {
    // The browser can deliver a drop whose position was never staged in state, and
    // earlier tests always sent dragover first, which primed it. Reading state in
    // the drop handler therefore looked correct here while failing in Chromium.
    const props = renderTree([group('g1', 'A'), group('g2', 'B')], []);
    const target = document.querySelector('[data-group-id="g1"]') as HTMLElement;
    target.getBoundingClientRect = () =>
      ({ top: 100, height: 40, bottom: 140, left: 0, right: 200, width: 200, x: 0, y: 100, toJSON: () => ({}) }) as DOMRect;

    dragEventWithY(target, 'drop', 102, transfer({ [GROUP_MIME]: 'g2' }));

    expect(props.onReorderGroup).toHaveBeenCalledWith('g2', 'g1');
    expect(props.onMoveGroup).not.toHaveBeenCalled();
  });

  it('nests on a mid-row drop with no preceding dragover', () => {
    const props = renderTree([group('g1', 'A'), group('g2', 'B')], []);
    const target = document.querySelector('[data-group-id="g1"]') as HTMLElement;
    target.getBoundingClientRect = () =>
      ({ top: 100, height: 40, bottom: 140, left: 0, right: 200, width: 200, x: 0, y: 100, toJSON: () => ({}) }) as DOMRect;

    dragEventWithY(target, 'drop', 135, transfer({ [GROUP_MIME]: 'g2' }));

    expect(props.onMoveGroup).toHaveBeenCalledWith('g2', 'g1');
    expect(props.onReorderGroup).not.toHaveBeenCalled();
  });

  it('sets a group payload when a group drag starts', () => {
    renderTree([group('g1', 'Work')], []);
    const row = document.querySelector('[data-group-id="g1"]') as HTMLElement;

    const data = transfer({});
    fireEvent.dragStart(row, { dataTransfer: data });

    // The MIME type is what lets a target distinguish a group from a session
    // during dragover, when values cannot be read.
    expect(data.getData(GROUP_MIME)).toBe('g1');
  });

  it('does not respond to a drag carrying nothing it understands', () => {
    const props = renderTree([group('g1', 'Work')], []);
    const target = document.querySelector('[data-group-id="g1"]') as HTMLElement;

    const before = target.className;
    fireEvent.dragOver(target, { dataTransfer: transfer({ 'text/plain': 'random' }) });
    expect(target.className).toBe(before);

    fireEvent.drop(target, { dataTransfer: transfer({ 'text/plain': 'random' }) });
    expect(props.onAssignSession).not.toHaveBeenCalled();
    expect(props.onMoveGroup).not.toHaveBeenCalled();
  });
});

describe('managing groups', () => {
  it('creates a top-level group', async () => {
    const user = userEvent.setup();
    const { props, begin } = renderTreeWithAdd([], []);

    await act(async () => begin());
    await user.type(screen.getByLabelText('Group name'), 'Work');
    await user.click(screen.getByRole('button', { name: 'Add' }));

    expect(props.onCreateGroup).toHaveBeenCalledWith('Work', null);
  });

  // Nesting is still supported by dragging one group onto another, which is
  // covered below. The per-row button that created a sub-group is gone: it sat
  // on every group row forever to serve something done rarely, and three
  // controls on a row made the two that matter harder to hit.
  it('offers no sub-group button on a group row', () => {
    renderTree([group('g1', 'Work')], []);

    expect(screen.queryByRole('button', { name: /sub-group/i })).toBeNull();
    // The actions that remain are the ones used constantly.
    expect(screen.getByRole('button', { name: /new session in work/i })).toBeTruthy();
    expect(screen.getByRole('button', { name: /delete work/i })).toBeTruthy();
  });

  /**
   * New group is in the Groups header, next to the word it acts on.
   *
   * It used to sit in the sidebar header beside New session, where only one of
   * the two buttons was about groups and a control reads as belonging to
   * whatever it is next to.
   */
  it('starts a new group from the Groups header', async () => {
    const user = userEvent.setup();
    const props = renderTree([], []);

    await user.click(screen.getByRole('button', { name: /new group/i }));
    await user.type(screen.getByLabelText('Group name'), 'Filing');
    await user.click(screen.getByRole('button', { name: 'Add' }));

    expect(props.onCreateGroup).toHaveBeenCalledWith('Filing', null);
  });

  /**
   * A visible way out of the name box.
   *
   * Escape already cancelled and Escape is invisible: someone who opened this
   * by accident faced a text box, one button disabled on an empty name, and no
   * apparent way to dismiss it. A keystroke nobody is told about is not an
   * exit.
   */
  it('can be cancelled without creating anything', async () => {
    const user = userEvent.setup();
    const props = renderTree([], []);

    await user.click(screen.getByRole('button', { name: /new group/i }));
    await user.type(screen.getByLabelText('Group name'), 'Never mind');
    await user.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(props.onCreateGroup).not.toHaveBeenCalled();
    expect(screen.queryByLabelText('Group name')).toBeNull();
  });

  it('does not create a group with a blank name', async () => {
    const user = userEvent.setup();
    const { props, begin } = renderTreeWithAdd([], []);

    await act(async () => begin());
    await user.type(screen.getByLabelText('Group name'), '   ');
    expect(screen.getByRole('button', { name: 'Add' })).toHaveProperty('disabled', true);
    expect(props.onCreateGroup).not.toHaveBeenCalled();
  });

  it('renames a group on double-click', async () => {
    const user = userEvent.setup();
    const props = renderTree([group('g1', 'Work')], []);

    await user.dblClick(screen.getByText('Work'));
    const field = screen.getByLabelText('Rename Work');
    await user.clear(field);
    await user.type(field, 'Work stuff{Enter}');

    expect(props.onRenameGroup).toHaveBeenCalledWith('g1', 'Work stuff');
  });

  it('abandons a rename on Escape', async () => {
    const user = userEvent.setup();
    const props = renderTree([group('g1', 'Work')], []);

    await user.dblClick(screen.getByText('Work'));
    await user.type(screen.getByLabelText('Rename Work'), 'discard me{Escape}');

    expect(props.onRenameGroup).not.toHaveBeenCalled();
  });

  it('toggles collapse', async () => {
    const user = userEvent.setup();
    const props = renderTree([group('g1', 'Work')], []);

    await user.click(screen.getByRole('button', { name: /collapse work/i }));
    expect(props.onToggleCollapsed).toHaveBeenCalledWith('g1', true);
  });

  it('deletes a group', async () => {
    const user = userEvent.setup();
    const props = renderTree([group('g1', 'Work')], []);

    await user.click(screen.getByRole('button', { name: /delete work/i }));
    expect(props.onDeleteGroup).toHaveBeenCalledWith('g1');
  });

  it('selects a group to expand its sessions', async () => {
    const user = userEvent.setup();
    const props = renderTree([group('g1', 'Work')], [session('s1', { groupId: 'g1' })]);

    await user.click(screen.getByText('Work'));
    expect(props.onSelectGroup).toHaveBeenCalledWith('g1');
  });

  it('shows a selected group\'s sessions inline', () => {
    renderTree([group('g1', 'Work')], [session('s1', { groupId: 'g1' })], {
      activeGroupId: 'g1',
    });
    expect(screen.getByTestId('row-s1')).toBeTruthy();
  });
});

describe('project buckets are independent of the group selection', () => {
  // The bug: bucket expansion was derived from activeGroupId, which also holds the
  // selected group. Clicking any group changed that variable, so an unrelated
  // project folder collapsed or re-opened. None of the existing tests noticed,
  // because each exercised buckets or groups but never both together.
  it('does not toggle a bucket when a group is selected', async () => {
    const user = userEvent.setup();
    const props = renderTree(
      [group('g1', 'Real group')],
      [session('s1', { project: 'alpha' }), session('s2', { project: 'beta' })],
    );

    const alpha = document.querySelector('[data-project-bucket="alpha"]') as HTMLElement;
    const before = alpha.getAttribute('aria-expanded');

    // Select the group, exactly as clicking its name does.
    await user.click(screen.getByText('Real group'));

    expect(props.onSelectGroup).toHaveBeenCalled();
    expect(alpha.getAttribute('aria-expanded')).toBe(before);
  });

  // Same failure from the other direction: clearing a group selection used to
  // re-open the busiest bucket.
  it('does not toggle a bucket when the active group changes', () => {
    const sessions = [session('s1', { project: 'alpha' }), session('s2', { project: 'beta' })];

    const { rerender, props } = renderTreeForRerender([group('g1', 'Real group')], sessions, {
      activeGroupId: null,
    });
    const readAlpha = () =>
      (document.querySelector('[data-project-bucket="alpha"]') as HTMLElement).getAttribute(
        'aria-expanded',
      );
    const before = readAlpha();

    // A group becomes active, then inactive again.
    rerender({ ...props, activeGroupId: 'g1' });
    expect(readAlpha()).toBe(before);

    rerender({ ...props, activeGroupId: null });
    expect(readAlpha()).toBe(before);
  });

  it('still toggles the bucket that was clicked', async () => {
    const user = userEvent.setup();
    renderTree([], [session('s1', { project: 'alpha' }), session('s2', { project: 'beta' })]);

    const alpha = document.querySelector('[data-project-bucket="alpha"]') as HTMLElement;
    const beta = document.querySelector('[data-project-bucket="beta"]') as HTMLElement;

    // Every bucket starts closed, so the sidebar opens as an index of projects
    // rather than one project's sessions pushing the rest off screen.
    expect(alpha.getAttribute('aria-expanded')).toBe('false');
    expect(beta.getAttribute('aria-expanded')).toBe('false');

    await user.click(alpha);
    expect(alpha.getAttribute('aria-expanded')).toBe('true');

    await user.click(beta);
    expect(beta.getAttribute('aria-expanded')).toBe('true');
    // Opening one must not close the other: they are independent.
    expect(alpha.getAttribute('aria-expanded')).toBe('true');

    await user.click(alpha);
    expect(alpha.getAttribute('aria-expanded')).toBe('false');
    expect(beta.getAttribute('aria-expanded')).toBe('true');
  });
});

describe('expanding a group shows its sessions', () => {
  // The bug: a group's sessions rendered only when the group was also "active", so
  // clicking the disclosure toggled aria-expanded and the chevron but revealed
  // nothing. Expanding must show the contents; that is what expanding means.
  it('renders the sessions of an expanded group without needing it selected', () => {
    renderTree(
      [group('g1', 'Work')],
      [session('s1', { project: 'alpha', groupId: 'g1' })],
      // Deliberately not the active group.
      { activeGroupId: null },
    );

    expect(document.querySelector('[data-group-sessions="g1"]')).toBeTruthy();
    expect(screen.getByTestId('row-s1')).toBeTruthy();
  });

  it('hides them again when the group is collapsed', () => {
    renderTree(
      [group('g1', 'Work', { collapsed: true })],
      [session('s1', { project: 'alpha', groupId: 'g1' })],
    );

    expect(document.querySelector('[data-group-sessions="g1"]')).toBeNull();
  });

  // Clicking the name is the same gesture as clicking the disclosure. It used to
  // only set the active group, which is why a click appeared to do nothing.
  it('toggles collapse when the group name is clicked', async () => {
    const user = userEvent.setup();
    const props = renderTree([group('g1', 'Work')], [session('s1', { groupId: 'g1' })]);

    await user.click(screen.getByText('Work'));

    expect(props.onToggleCollapsed).toHaveBeenCalledWith('g1', true);
  });

  // A collapsed group must not carry its sessions' rows into the DOM, or a large
  // group would cost render time while closed.
  it('does not mount rows for a collapsed group', () => {
    renderTree(
      [group('g1', 'Work', { collapsed: true })],
      [session('s1', { project: 'alpha', groupId: 'g1' })],
    );

    expect(screen.queryByTestId('row-s1')).toBeNull();
  });
});

describe('group row status and actions', () => {
  // A group is a folder of agents, and the one thing on its row that changes by
  // itself is whether anything inside is working.
  it('shows a running count on the group', () => {
    renderTree(
      [group('g1', 'Backend', { sessionIds: ['a', 'b'] })],
      [session('a', { groupId: 'g1', state: 'RUNNING' }), session('b', { groupId: 'g1' })],
    );

    // CountChip carries its meaning in `title` plus visually-hidden text.
    const chip = screen.getByTitle('1 running');
    expect(chip).toBeTruthy();
    // The same spinner used for a session and for a project bucket, so the shape
    // means "running" wherever it appears.
    expect(chip.querySelector('svg')).toBeTruthy();
  });

  it('says nothing when no session in the group is running', () => {
    renderTree(
      [group('g1', 'Backend', { sessionIds: ['a'] })],
      [session('a', { groupId: 'g1' })],
    );
    expect(screen.queryByTitle(/running/i)).toBeNull();
  });

  // The case a per-group count would get wrong: a collapsed parent whose only
  // running session lives in a child group.
  it('counts running sessions in nested groups too', () => {
    const child = group('g2', 'API', { parentId: 'g1', sessionIds: ['a'] });
    renderTree(
      [group('g1', 'Backend', { children: [child], collapsed: true })],
      [session('a', { groupId: 'g2', state: 'RUNNING' })],
    );

    // The parent is collapsed, so the child row is not rendered and this can
    // only come from the parent's own chip.
    expect(screen.queryByText('API')).toBeNull();
    expect(screen.getByTitle('1 running')).toBeTruthy();
  });

  // Hover-only, because two icons on every row of a dense tree compete with the
  // counts, which are the part that changes.
  it('hides the row actions until the row is hovered or focused', () => {
    renderTree([group('g1', 'Backend')], []);

    const create = screen.getByLabelText('New session in Backend');
    const remove = screen.getByLabelText('Delete Backend');
    const actions = create.parentElement;
    expect(actions).toBe(remove.parentElement);
    expect(actions?.className).toContain('opacity-0');
    // Revealed by hover and by keyboard focus: an action only a mouse can reach
    // is an action some people cannot use at all.
    expect(actions?.className).toContain('group-hover/row:opacity-100');
    expect(actions?.className).toContain('focus-within:opacity-100');
  });

  // Hidden is not the same as gone: they must still work.
  it('keeps the hidden actions operable', async () => {
    const user = userEvent.setup();
    const props = renderTree([group('g1', 'Backend')], []);

    await user.click(screen.getByLabelText('New session in Backend'));
    expect(props.onCreateSessionInGroup).toHaveBeenCalledWith('g1');

    await user.click(screen.getByLabelText('Delete Backend'));
    expect(props.onDeleteGroup).toHaveBeenCalledWith('g1');
  });
});

describe('sub-agents', () => {
  // jcode's swarm tool spawns agents that are full sessions, so they arrive
  // looking exactly like work a person started and bury it.
  it('nests a sub-agent under the session that spawned it', () => {
    renderTree(
      [group('g1', 'Work')],
      [
        session('boss', { groupId: 'g1' }),
        session('worker', { groupId: 'g1', coordinator: 'boss', agentLabel: 'api reviewer' }),
      ],
    );

    // The agent is not a peer row: it lives inside its coordinator's block.
    const block = document.querySelector('[data-agent-group="boss"]');
    expect(block).toBeTruthy();
    expect(block?.querySelector('[data-testid="row-boss"]')).toBeTruthy();

    // Collapsed by default: a swarm can be a dozen agents and the sidebar
    // answers "what am I working on", not "what did that session delegate".
    expect(screen.queryByTestId('row-worker')).toBeNull();
    expect(screen.getByText('1 sub-agent')).toBeTruthy();
  });

  it('reveals the agents when the disclosure is opened', async () => {
    const user = userEvent.setup();
    renderTree(
      [group('g1', 'Work')],
      [session('boss', { groupId: 'g1' }), session('worker', { groupId: 'g1', coordinator: 'boss' })],
    );

    await user.click(screen.getByText('1 sub-agent'));
    expect(screen.getByTestId('row-worker')).toBeTruthy();
  });

  // Filtered out of view is not the same as not existing. An agent whose
  // coordinator is missing must stay reachable rather than vanish.
  it('leaves an agent in the list when its coordinator is not shown', () => {
    renderTree([group('g1', 'Work')], [session('worker', { groupId: 'g1', coordinator: 'boss-gone' })]);

    expect(screen.getByTestId('row-worker')).toBeTruthy();
    expect(document.querySelector('[data-agent-group]')).toBeNull();
  });

  it('counts running agents on the collapsed disclosure', () => {
    renderTree(
      [group('g1', 'Work')],
      [
        session('boss', { groupId: 'g1' }),
        session('w1', { groupId: 'g1', coordinator: 'boss', state: 'RUNNING' }),
        session('w2', { groupId: 'g1', coordinator: 'boss' }),
      ],
    );

    expect(screen.getByText('2 sub-agents')).toBeTruthy();
    // Closed, but it still says something is working underneath.
    expect(screen.getByTitle('1 running')).toBeTruthy();
  });

  // A coordinator is ordinary work that happens to have delegated, so it keeps
  // its own place in whatever group or folder it belongs to.
  it('keeps the coordinator in its hand-made group', () => {
    renderTree(
      [group('g1', 'Backend', { sessionIds: ['boss'] })],
      [
        session('boss', { groupId: 'g1' }),
        session('worker', { groupId: 'g1', coordinator: 'boss' }),
      ],
    );

    const groupRow = document.querySelector('[data-group-id="g1"]');
    expect(groupRow).toBeTruthy();
    expect(document.querySelector('[data-agent-group="boss"]')).toBeTruthy();
    // One session in the group, not two: the agent is inside the coordinator.
    expect(screen.getByTitle('1 sessions in this group')).toBeTruthy();
  });
});

// A swarm can spawn a swarm. The middle session is a sub-agent and a
// coordinator at once, which is the case that could quietly drop a row.
describe('sub-agent chains', () => {
  it('keeps a grandchild reachable when an agent spawns its own agents', async () => {
    const user = userEvent.setup();
    renderTree(
      [group('g1', 'Work')],
      [
        session('boss', { groupId: 'g1' }),
        session('middle', { groupId: 'g1', coordinator: 'boss' }),
        session('leaf', { groupId: 'g1', coordinator: 'middle' }),
      ],
    );

    // Both descendants are counted, flattened under the session that started
    // the swarm. Nesting them as a tree of disclosures would bury the grandchild
    // behind two clicks for no gain: what the user wants to know is what this
    // session spawned.
    await user.click(screen.getByText('2 sub-agents'));
    expect(screen.getByTestId('row-middle')).toBeTruthy();
    // The one that would have vanished. A session nobody can reach cannot be
    // read or stopped, so its absence was the actual bug.
    expect(screen.getByTestId('row-leaf')).toBeTruthy();
  });
});

// The roster is a file nothing validates, so a session can name itself as its
// own coordinator. That one is reachable and did break: such a session was
// filtered out of the top level while having no parent to appear under, so it
// vanished from the sidebar entirely.
//
// Mutual cycles are deliberately not tested here. Each session names a single
// coordinator, so every member of a loop has a present parent and none is a
// root: the walk is never entered from one. `descendantsOf` still carries a
// seen set, but as defence in depth for a future caller, and claiming a test
// for it would be claiming coverage that does not exist.
describe('a corrupt swarm roster', () => {
  it('keeps a session that lists itself as its own coordinator', () => {
    renderTree(
      [group('g1', 'Work')],
      [session('solo', { groupId: 'g1', coordinator: 'solo' })],
    );
    expect(screen.getByTestId('row-solo')).toBeTruthy();
    // It has no parent to nest under, so it stays an ordinary row.
    expect(screen.queryByText(/sub-agent/)).toBeNull();
  });
});
