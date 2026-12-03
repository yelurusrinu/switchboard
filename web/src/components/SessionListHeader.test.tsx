import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { SessionListHeader } from './SessionListHeader';

/**
 * The row that replaced the sidebar's summary sentence.
 *
 * The sentence stated "45 of 64" and offered nothing to click, so the obvious
 * next question had no answer. These tests are mostly about that: the counts
 * and the controls that move through them have to agree.
 */

function setup(overrides: Partial<React.ComponentProps<typeof SessionListHeader>> = {}) {
  const props = {
    running: 1,
    shown: 45,
    total: 64,
    onLoadMore: undefined as (() => void) | undefined,
    status: 'ALL',
    onStatusChange: vi.fn(),
    ...overrides,
  };
  render(<SessionListHeader {...props} />);
  return props;
}

describe('the session list header', () => {
  /**
   * Three bare numbers are not a sentence.
   *
   * The row splits them into separate nodes so the running count can be
   * emphasised, which leaves a screen reader reading "1", "45", "64" with no
   * nouns attached. One label on the group says what they mean.
   */
  it('says what its numbers mean', () => {
    setup();
    expect(screen.getByLabelText('1 running, 45 of 64 sessions')).toBeTruthy();
  });

  /**
   * One number, always.
   *
   * The visible row used to carry "of 64" beside the count whenever the page
   * limit held rows back. It was answering a question nobody had: how many are
   * withheld is already written on the button that loads them, and stated
   * twice it read as a target to reach rather than a fact. The total survives
   * in the group's `aria-label`, where it costs no space and still gives a
   * screen reader the whole picture.
   */
  it('shows only what is listed, never a total beside it', () => {
    setup({ shown: 45, total: 64 });

    expect(screen.getByTitle('45 sessions listed')).toBeTruthy();
    expect(screen.queryByText(/^of \d+$/)).toBeNull();
  });

  /**
   * No load control unless there is something to load.
   *
   * This replaced prev/next arrows that were a page size being grown and
   * shrunk, and which were disabled every time anyone looked, because the page
   * holds 200 rows and most machines have fewer sessions than that. A control
   * that is always dead teaches people to stop looking at that corner.
   */
  it('offers nothing to load when the whole list is shown', () => {
    setup({ shown: 45, total: 45, onLoadMore: undefined });

    expect(screen.queryByRole('button', { name: /show more/i })).toBeNull();
  });

  it('offers to load the rest, and says how many are missing', async () => {
    const user = userEvent.setup();
    const onLoadMore = vi.fn();
    setup({ shown: 45, total: 64, onLoadMore });

    const button = screen.getByRole('button', { name: /19 more/i });
    await user.click(button);

    expect(onLoadMore).toHaveBeenCalledTimes(1);
  });

  /**
   * The three tabs, and what they are for.
   *
   * The create actions used to be here and are now in the Groups row below,
   * beside the other thing you can make; this row carries the status filter
   * instead, which is what the sidebar's second row used to be for.
   *
   * Icon-only, so the names are asserted through the accessible name rather
   * than the text: that is the thing a screen reader reads and the tooltip
   * shows on focus, and it is the only name these buttons have.
   */
  it('offers the three ways of cutting the list', () => {
    setup();

    expect(screen.getByRole('tab', { name: /all sessions/i })).toBeTruthy();
    expect(screen.getByRole('tab', { name: /running or needs you/i })).toBeTruthy();
    expect(screen.getByRole('tab', { name: /everything settled/i })).toBeTruthy();
  });

  /**
   * The current tab is marked, not merely coloured.
   *
   * `aria-selected` is what tells a screen reader which cut is in force. With
   * icon-only tabs there is no text to fall back on, so a purely visual
   * highlight would leave the state invisible to anyone not looking at it.
   */
  it('says which tab is in force', () => {
    setup({ status: 'ACTIVE' });

    expect(screen.getByRole('tab', { name: /running or needs you/i }).getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('tab', { name: /all sessions/i }).getAttribute('aria-selected')).toBe('false');
  });

  it('reports the tab you pick', async () => {
    const user = userEvent.setup();
    const props = setup();

    await user.click(screen.getByRole('tab', { name: /everything settled/i }));
    expect(props.onStatusChange).toHaveBeenCalledWith('OTHER');
  });

  // Both create actions moved into the Groups header below, next to each
  // other. Asserted as absent here so they cannot quietly come back and leave
  // two controls doing the same thing a row apart.
  it('no longer carries the create actions', () => {
    setup();
    expect(screen.queryByRole('button', { name: /new group/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /new session/i })).toBeNull();
  });

  /**
   * Filter left, counts right.
   *
   * Asserted by document position rather than by class, so the layout can be
   * restyled but not silently reordered.
   */
  it('puts the tabs before the counts', () => {
    setup();

    const tabs = screen.getByRole('tablist');
    const counts = screen.getByLabelText('1 running, 45 of 64 sessions');

    // Node.DOCUMENT_POSITION_FOLLOWING: the counts come after the tabs.
    expect(tabs.compareDocumentPosition(counts) & 4).toBeTruthy();
  });

  /**
   * The filter menu sits with the counts.
   *
   * It is passed in as a node, so this only checks it lands inside the counts
   * group: that is the whole of this row's responsibility for it, and the
   * menu's own behaviour is tested in SidebarFilters.
   */
  it('places the filter menu beside the counts', () => {
    setup({ filters: <button type="button">filters here</button> });

    const counts = screen.getByLabelText('1 running, 45 of 64 sessions');
    expect(counts.contains(screen.getByRole('button', { name: 'filters here' }))).toBe(true);
  });

  /**
   * There is no ownership banner any more.
   *
   * There were two tests here, for a "yours" label shown while the Mine filter
   * was on. Both are gone with the filter: sessions are private to whoever
   * created them, so "yours" is the permanent state of every list and a label
   * saying so on every screen would be noise rather than information. What
   * replaced them is the boundary itself, tested in the backend, and the empty
   * state below which explains ownership when there is nothing to show.
   */

  /**
   * The running chip appears only when something is running.
   *
   * A chip that reads 0 all day is one nobody looks at, which costs the moment
   * it finally says 1.
   */
  it('shows the running count only while something runs', () => {
    const { unmount } = render(
      <SessionListHeader
        running={0}
        shown={45}
        total={45}
        status="ALL"
        onStatusChange={vi.fn()}
      />,
    );
    expect(screen.queryByTitle(/running/i)).toBeNull();
    unmount();

    setup({ running: 2 });
    expect(screen.getByTitle('2 running')).toBeTruthy();
  });

  /**
   * The counts use the same chip the group rows use, so a number in this pane
   * always looks like a number that means something.
   */
  it('renders the counts as chips, like the rest of the sidebar', () => {
    setup({ running: 1, shown: 45, total: 45 });
    expect(screen.getByTitle('45 sessions listed')).toBeTruthy();
  });
});
