import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { GroupPicker, NO_GROUP } from './GroupPicker';
import type { Group } from '../lib/api';

/**
 * Choosing where a new session gets filed.
 *
 * Before this, the destination was decided by which button opened the dialog:
 * a group's row filed the session there, the sidebar header filed it nowhere,
 * and neither could be changed without closing the dialog and starting again.
 */

function group(id: string, name: string, children: Group[] = []): Group {
  return { id, name, children } as Group;
}

const TREE = [
  group('a', 'Alpha', [group('a1', 'Alpha Nested')]),
  group('b', 'Beta'),
];

/** The picker with its state held the way the dialog holds it. */
function Harness({
  groups = TREE,
  onSubmit,
}: {
  groups?: Group[];
  onSubmit?: (value: string, newName: string | null) => void;
}) {
  const [value, setValue] = useState(NO_GROUP);
  const [newName, setNewName] = useState<string | null>(null);
  return (
    <>
      <GroupPicker
        groups={groups}
        value={value}
        onChange={setValue}
        newGroupName={newName}
        onNewGroupNameChange={setNewName}
      />
      <button type="button" onClick={() => onSubmit?.(value, newName)}>
        submit
      </button>
    </>
  );
}

async function openList(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: /no group|group/i }));
}

describe('choosing a group for a new session', () => {
  it('offers every group in the tree, however deeply nested', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await openList(user);

    // A flat `.find` on the top level would miss this one.
    expect(screen.getByText('Alpha Nested')).toBeTruthy();
    expect(screen.getByText('Alpha')).toBeTruthy();
    expect(screen.getByText('Beta')).toBeTruthy();
  });

  /** "No group" is a destination, not the absence of one. */
  it('offers no group at all as an explicit choice', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    render(<Harness onSubmit={onSubmit} />);

    await user.click(screen.getByRole('button', { name: /submit/i }));
    expect(onSubmit).toHaveBeenCalledWith(NO_GROUP, null);
  });

  it('reports the group that was picked', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    render(<Harness onSubmit={onSubmit} />);

    await openList(user);
    await user.click(screen.getByText('Alpha Nested'));
    await user.click(screen.getByRole('button', { name: /submit/i }));

    expect(onSubmit).toHaveBeenCalledWith('a1', null);
  });

  /**
   * Creating a group is one more answer to "where does this go".
   *
   * The moment you want it is the moment you have opened this list and found
   * nothing that fits, which is why it is in the list rather than beside it.
   */
  it('lets a new group be named without leaving the dialog', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    render(<Harness onSubmit={onSubmit} />);

    await openList(user);
    await user.click(screen.getByText(/new group/i));

    const field = screen.getByRole('textbox', { name: /new group name/i });
    await user.type(field, 'Fresh');
    await user.click(screen.getByRole('button', { name: /submit/i }));

    // A name, and no group id: nothing exists to file into yet.
    expect(onSubmit).toHaveBeenCalledWith(NO_GROUP, 'Fresh');
  });

  /**
   * And a way back out of it.
   *
   * Picking "New group…" by accident otherwise leaves the dialog demanding a
   * name for a group nobody wanted.
   */
  it('can back out of naming a new group', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    render(<Harness onSubmit={onSubmit} />);

    await openList(user);
    await user.click(screen.getByText(/new group/i));
    expect(screen.getByRole('textbox', { name: /new group name/i })).toBeTruthy();

    await user.click(screen.getByRole('button', { name: /^cancel$/i }));

    expect(screen.queryByRole('textbox', { name: /new group name/i })).toBeNull();
    await user.click(screen.getByRole('button', { name: /submit/i }));
    expect(onSubmit).toHaveBeenCalledWith(NO_GROUP, null);
  });

  /**
   * Selecting a real group after starting to name one must abandon the name.
   *
   * Otherwise both are live at submit time and the caller has to guess which
   * the user meant — and it would guess the new group, silently ignoring the
   * one just clicked.
   */
  it('drops a half-typed name when an existing group is picked', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    render(<Harness onSubmit={onSubmit} />);

    await openList(user);
    await user.click(screen.getByText(/new group/i));
    await user.type(screen.getByRole('textbox', { name: /new group name/i }), 'Abandoned');

    await openList(user);
    await user.click(screen.getByText('Beta'));
    await user.click(screen.getByRole('button', { name: /submit/i }));

    expect(onSubmit).toHaveBeenCalledWith('b', null);
  });

  /** Indent, not a path: the group's own name is what is being looked for. */
  it('shows nesting without burying the name at the end of a path', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await openList(user);

    const nested = screen.getByText('Alpha Nested');
    expect(nested.textContent).toBe('Alpha Nested');
    expect(nested.getAttribute('style')).toMatch(/padding-left/);

    // The top-level group is not indented, so the indent means something.
    const top = screen.getByText('Beta');
    expect(top.getAttribute('style')).toMatch(/padding-left:\s*0/);
  });

  it('works when there are no groups yet', async () => {
    const user = userEvent.setup();
    render(<Harness groups={[]} />);
    await openList(user);

    // The only two options that do not depend on a group existing. Scoped to
    // the listbox, because the trigger also reads "No group".
    const list = screen.getByRole('listbox');
    expect(within(list).getByText(/no group/i)).toBeTruthy();
    expect(within(list).getByText(/new group/i)).toBeTruthy();
    expect(screen.queryByText('Alpha')).toBeNull();
  });
});
