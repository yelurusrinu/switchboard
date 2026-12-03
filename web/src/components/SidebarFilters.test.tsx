/**
 * @vitest-environment jsdom
 */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { SidebarFilters } from './SidebarFilters';

/**
 * Everything that shapes the list now sits behind one icon, so the sidebar
 * header is a single row.
 *
 * The risk in that trade is not layout, which a browser check measures, but
 * honesty: a filter you cannot see is how a user comes to believe sessions
 * have gone missing. These cover that the state stays reachable and stays
 * stated, which matters more now the time window is hidden too.
 */

const WINDOWS = [
  { key: 24, label: 'Today' },
  { key: 72, label: '3 days' },
  { key: 0, label: 'All time' },
] as const;

function setup(overrides: Partial<Parameters<typeof SidebarFilters>[0]> = {}) {
  const props = {
    windows: WINDOWS,
    sinceHours: 0 as number,
    onSinceChange: vi.fn(),
    showEmpty: false,
    onShowEmptyChange: vi.fn(),
    showArchived: false,
    onShowArchivedChange: vi.fn(),
    ...overrides,
  };
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  render(<SidebarFilters {...(props as any)} />);
  return props;
}

async function openMenu() {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: /^filters/i }));
  return user;
}

describe('the sidebar filter menu', () => {
  it('offers every recency window', async () => {
    setup();
    await openMenu();

    for (const option of WINDOWS) {
      expect(await screen.findByText(option.label)).toBeTruthy();
    }
  });

  it('reports the recency window as a number, not the string the menu carries', async () => {
    const onSinceChange = vi.fn();
    setup({ onSinceChange, sinceHours: 72 });
    const user = await openMenu();

    await user.click(await screen.findByText('All time'));

    // A string "0" would be truthy and quietly reinstate the window it removes.
    expect(onSinceChange).toHaveBeenCalledWith(0);
    expect(typeof onSinceChange.mock.calls[0][0]).toBe('number');
  });

  /**
   * The chosen window has to be visible from inside the menu.
   *
   * It used to be written on a dropdown trigger, where it could be read
   * without clicking. Hidden behind an icon, the only way to know which window
   * is in force is the tick beside it, so that tick is load-bearing rather
   * than decorative.
   */
  it('marks which window is in force', async () => {
    setup({ sinceHours: 24 });
    await openMenu();

    const chosen = await screen.findByText('Today');
    const other = screen.getByText('3 days');
    expect(chosen.closest('[role="menuitem"]')?.querySelector('svg')).toBeTruthy();
    expect(other.closest('[role="menuitem"]')?.querySelector('svg')).toBeNull();
  });

  /**
   * A filter that is hiding something says so on the trigger.
   *
   * This is the whole safeguard for moving the window into a menu: with the
   * labels gone from the row, the only clue that the list is not showing
   * everything is the dot. "All time" with both toggles off is the default and
   * withholds nothing, so it must stay undotted, or the mark means nothing.
   */
  it('marks the trigger only when a filter is actually doing something', () => {
    const { unmount } = render(
      <SidebarFilters
        windows={WINDOWS}
        sinceHours={0}
        onSinceChange={vi.fn()}
        showEmpty={false}
        onShowEmptyChange={vi.fn()}
        showArchived={false}
        onShowArchivedChange={vi.fn()}
      />,
    );
    expect(screen.queryByRole('button', { name: /filters \(active\)/i })).toBeNull();
    unmount();

    setup({ sinceHours: 24 });
    expect(screen.getByRole('button', { name: /filters \(active\)/i })).toBeTruthy();
  });

  it('marks the trigger when a visibility toggle is on', () => {
    setup({ showArchived: true });
    expect(screen.getByRole('button', { name: /filters \(active\)/i })).toBeTruthy();
  });

  it('keeps the two rare toggles reachable', async () => {
    const props = setup();
    const user = await openMenu();

    await user.click(await screen.findByText('Show archived sessions'));

    expect(props.onShowArchivedChange).toHaveBeenCalledWith(true);
  });

  it('names the reverse action once a toggle is on, so it is never a one-way door', async () => {
    setup({ showEmpty: true, showArchived: true });
    await openMenu();

    expect(await screen.findByText('Hide never-used sessions')).toBeTruthy();
    expect(screen.getByText('Hide archived sessions')).toBeTruthy();
  });
});
