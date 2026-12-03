/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render as rtlRender, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import type { ReactElement } from 'react';
import { Overview } from './Overview';
import type { SessionSummary } from '../lib/api';

/*
 * The page now holds a composer, which asks the Manager which runtimes exist.
 * Every render therefore needs a query client. Wrapped here rather than in each
 * test so the tests stay about the page.
 */
function render(ui: ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return rtlRender(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

function session(overrides: Partial<SessionSummary> = {}): SessionSummary {
  return {
    sessionId: 'session_rat_123',
    serverId: 'local',
    state: 'IDLE',
    rawStatus: 'idle',
    transcriptBytes: 1024,
    archived: false,
    watched: false,
    freshness: 'LIVE',
    ...overrides,
  };
}

function renderOverview(overrides: Partial<React.ComponentProps<typeof Overview>> = {}) {
  const props = {
    sessions: [] as SessionSummary[],
    onOpenSession: vi.fn(),
    onCompose: vi.fn(),
    ...overrides,
  };
  render(<Overview {...props} />);
  return props;
}

describe('Overview', () => {
  // The whole reason this pane exists: the sidebar is sorted by recency and
  // scoped by filters, so a session asking for you can sit below the fold.
  it('leads with the agents that need you, and says why', () => {
    renderOverview({
      sessions: [
        session({ sessionId: 'session_ant_1', state: 'RUNNING' }),
        session({
          sessionId: 'session_bee_2',
          displayName: 'Migration',
          state: 'ERROR',
          attention: ['error'],
        }),
      ],
    });

    expect(screen.getByText(/1 agent/i).textContent).toMatch(/1 agent/i);
    const section = screen.getByRole('region', { name: /needs you/i });
    expect(section.textContent).toMatch(/Migration/);
    // The reason in words, not a status code.
    expect(section.textContent).toMatch(/hit an error/i);
  });

  it('names the most serious reason when a session reports several', () => {
    renderOverview({
      sessions: [session({ displayName: 'Both', attention: ['completed', 'error'] })],
    });

    // "finished" is true but useless next to an error; the one needing a human wins.
    expect(screen.getByRole('region', { name: /needs you/i }).textContent).toMatch(/hit an error/i);
  });

  /**
   * The attention panel is a card like every other panel on this page.
   *
   * It only renders when something needs a human, so a live sweep of the
   * dashboard cannot see it on a quiet machine — which is exactly how it could
   * drift back to a hand-rolled border unnoticed. Asserted here, where the
   * section can be made to exist on demand.
   */
  it('renders the attention panel as a card', () => {
    renderOverview({
      sessions: [session({ displayName: 'Broken', attention: ['error'] })],
    });

    const region = screen.getByRole('region', { name: /needs you/i });
    expect(region.classList.contains('card')).toBe(true);
  });

  it('opens the session you click', async () => {
    const props = renderOverview({
      sessions: [session({ sessionId: 'session_bee_2', displayName: 'Migration', attention: ['waiting'] })],
    });

    await userEvent.click(screen.getByRole('button', { name: /Migration/ }));
    expect(props.onOpenSession).toHaveBeenCalledWith('session_bee_2');
  });

  // A section that vanishes when empty makes the reader remember whether it
  // exists. But two ways of saying "nothing" is worse than one, so the heading
  // carries it alone.
  it('says nothing needs you exactly once when nothing does', () => {
    renderOverview({ sessions: [session({ state: 'IDLE' })] });

    expect(screen.getByText(/nothing needs you/i)).toBeTruthy();
    expect(screen.queryByRole('region', { name: /needs you/i })).toBeNull();
    expect(screen.queryAllByText(/nothing is waiting on you/i)).toHaveLength(0);
  });

  it('counts what is working, and says so when nothing is', () => {
    renderOverview({
      sessions: [
        session({ sessionId: 'session_a_1', state: 'RUNNING' }),
        session({ sessionId: 'session_b_2', state: 'RUNNING' }),
        session({ sessionId: 'session_c_3', state: 'IDLE' }),
      ],
    });

    expect(screen.getByText(/nothing needs you/i)).toBeTruthy();
    expect(screen.getByText(/2 working right now/i)).toBeTruthy();
    expect(screen.getByRole('region', { name: /working/i }).textContent).toContain('2');
  });

  /**
   * Recent is a shortcut back, not a second session list.
   *
   * It showed eight, which competed with the sidebar's own list and won
   * nothing: that one can be searched, filtered and grouped, and this cannot.
   * The heading still carries the true total.
   */
  it('shows only the last three recent sessions', () => {
    renderOverview({
      sessions: [
        session({ sessionId: 's1', title: 'One' }),
        session({ sessionId: 's2', title: 'Two' }),
        session({ sessionId: 's3', title: 'Three' }),
        session({ sessionId: 's4', title: 'Four' }),
        session({ sessionId: 's5', title: 'Five' }),
      ],
    });

    const recent = screen.getByRole('region', { name: /recent/i });
    expect(within(recent).getAllByRole('listitem')).toHaveLength(3);
    expect(within(recent).getByText('One')).toBeTruthy();
    expect(within(recent).queryByText('Four')).toBeNull();
    // The count is of everything, not of what is drawn.
    expect(recent.textContent).toContain('5');
  });

  // These two situations need different words, and the second is far more common.
  it('tells an empty machine apart from filters that hide everything', () => {
    const { unmount } = render(
      <Overview
        sessions={[]}
        onOpenSession={vi.fn()}
        onCompose={vi.fn()}
      />,
    );
    expect(screen.getByText(/no agents yet/i)).toBeTruthy();
    unmount();

    render(<Overview
        sessions={[]}
        filtered
        onOpenSession={vi.fn()}
        onCompose={vi.fn()}
      />);
    expect(screen.getByText(/nothing matches the current filters/i)).toBeTruthy();
    // And it says what to do about it.
    expect(screen.getByText(/widen the time range/i)).toBeTruthy();
  });

  /**
   * No "New session" button anywhere on this page.
   *
   * There were two, and both opened a dialog whose first tab was the composer
   * that is already on the page. The box *is* the new session, so a button
   * offering one was a longer route to something already on screen.
   */
  it('puts the message box on the first page, running in the default agent folder, with no group to choose', () => {
    render(<Overview sessions={[]} onOpenSession={vi.fn()} onCompose={vi.fn()} />);

    expect(screen.getByRole('textbox', { name: /what should the agent do/i })).toBeTruthy();
    // Where it runs is said in the box before anything is pressed.
    expect(screen.getByRole('button', { name: /choose a folder to run in/i }).textContent?.trim()).toBe('default-agent');
    // No group chip, and no door cards.
    expect(screen.queryByRole('button', { name: /choose a group/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /start something new/i })).toBeNull();
  });

  it('starts a session from the box with no group, in the default location', async () => {
    const user = userEvent.setup();
    const props = renderOverview({ sessions: [] });

    await user.type(screen.getByRole('textbox', { name: /what should the agent do/i }), 'summarise this repo');
    await user.click(screen.getByRole('button', { name: /start this session/i }));

    expect(props.onCompose).toHaveBeenCalledWith(
      expect.objectContaining({ prompt: 'summarise this repo', runtime: 'jcode', workingDir: '/tmp', groupId: null }),
    );
  });

  it('says which group a group row sent you here for, and lets you drop it', async () => {
    const user = userEvent.setup();
    const onDropGroup = vi.fn();
    renderOverview({ sessions: [], intoGroup: 'IHub', onDropGroup });

    expect(screen.getByTestId('home-into-group').textContent).toMatch(/IHub/);
    await user.click(screen.getByRole('button', { name: /don.t file it/i }));
    expect(onDropGroup).toHaveBeenCalled();
  });

  it('keeps Continue, Resume and Import one tap away, under the box', async () => {
    const user = userEvent.setup();
    const onResume = vi.fn();
    const onImport = vi.fn();
    renderOverview({ sessions: [], onResume, onImport });

    await user.click(screen.getByRole('button', { name: /resume a session/i }));
    await user.click(screen.getByRole('button', { name: /import one/i }));
    expect(onResume).toHaveBeenCalled();
    expect(onImport).toHaveBeenCalled();
    expect(screen.getByRole('button', { name: /continue a project/i })).toBeTruthy();
  });

  /**
   * Resuming lives inside a project now.
   *
   * It used to be a global search from the landing page, which is the same
   * failure the sidebar has: a list of every session ever, when the one you
   * want is in the repository you are thinking about. Scoping it to a project
   * is the whole reason "Continue" exists as its own door.
   */
  it('reaches resume through a project rather than from the landing page', async () => {
    const user = userEvent.setup();
    render(<Overview sessions={[]} onOpenSession={vi.fn()} onCompose={vi.fn()} />);

    expect(screen.queryByRole('textbox', { name: /search sessions/i })).toBeNull();

    await user.click(screen.getByRole('button', { name: /continue a project/i }));
    expect(await screen.findByRole('heading', { name: /which project/i })).toBeTruthy();
  });

  it('sums the fleet from the list it already has', () => {
    renderOverview({
      sessions: [
        session({ sessionId: 'session_a_1', transcriptBytes: 2048, model: 'claude-opus-5', project: 'api' }),
        session({ sessionId: 'session_b_2', transcriptBytes: 1024, model: 'claude-opus-5', project: 'web' }),
      ],
    });

    const fleet = screen.getByRole('region', { name: /across all agents/i });
    expect(fleet.textContent).toMatch(/3\.0 KB/);
    // The largest single transcript, not another copy of the total.
    expect(fleet.textContent).toMatch(/2\.0 KB/);
    expect(fleet.textContent).toMatch(/claude-opus-5/);
  });

  // Usage is only populated for sessions the harness currently has open, so a
  // token total would read 0 on almost every landing.
  it('does not show a token total it cannot honestly compute', () => {
    renderOverview({
      sessions: [session({ usage: { input: 0, output: 0, cacheReadInput: 0 } })],
    });

    expect(screen.queryByText(/^tokens$/i)).toBeNull();
  });

  it('falls back to the readable part of the id when a session has no name', () => {
    renderOverview({ sessions: [session({ sessionId: 'session_rat_17879' })] });

    expect(screen.getByRole('button', { name: /^rat$/ })).toBeTruthy();
    // Not the raw id, which is what a naive slice would give.
    expect(screen.queryByText(/session_rat_/)).toBeNull();
  });

  it('shows a skeleton rather than an empty page while loading', () => {
    renderOverview({ loading: true });

    expect(screen.getByLabelText(/loading overview/i)).toBeTruthy();
    // Crucially not the "no agents yet" message, which would be a lie mid-flight.
    expect(screen.queryByText(/no agents yet/i)).toBeNull();
  });

  /**
   * The first impression, for the person who has nothing yet.
   *
   * A fresh machine used to be greeted with "Nothing needs you" and a table of
   * zeroes, which answers a question a newcomer has not asked and reports on a
   * fleet they do not have.
   */
  it('greets a newcomer with the promise instead of a fleet status', () => {
    renderOverview({ sessions: [], firstTime: true });

    expect(screen.getByRole('heading', { level: 2 }).textContent).toMatch(/what are we building/i);
    expect(screen.queryByText(/nothing needs you/i)).toBeNull();
    // And the reassurance that the hard parts come free.
    const assurances = screen.getByRole('region', { name: /without building it/i });
    expect(assurances.textContent).toMatch(/scalable/i);
    expect(assurances.textContent).toMatch(/secure/i);
    expect(assurances.textContent).toMatch(/compliant/i);
  });

  /**
   * The default window is three days, so a brand new account is technically
   * filtered. Saying so greets a first visit with a complaint about a control
   * they have not touched, describing sessions that do not exist.
   */
  it('does not complain about filters to someone with no sessions at all', () => {
    renderOverview({ sessions: [], filtered: true, firstTime: true });

    expect(screen.queryByText(/nothing matches the current filters/i)).toBeNull();
    expect(screen.queryByText(/no agents yet/i)).toBeNull();
  });

  it('greets them by first name when it knows one', () => {
    renderOverview({ sessions: [], firstTime: true, userName: 'Asha' });

    expect(screen.getByRole('heading', { level: 2 }).textContent).toMatch(/building, Asha/i);
  });

  /**
   * Filters that hide everything are not a fresh machine.
   *
   * Both render zero sessions, and pitching the product at someone whose
   * filter is simply too narrow would be the wrong page for them entirely.
   */
  it('keeps the dashboard voice when filters are what emptied the page', () => {
    renderOverview({ sessions: [], filtered: true, firstTime: false });

    expect(screen.getByText(/nothing matches the current filters/i)).toBeTruthy();
    expect(screen.queryByRole('region', { name: /without building it/i })).toBeNull();
  });

  /**
   * A week away is not a first day.
   *
   * The default window is three days, so a returning user's list is empty and
   * unfiltered-looking in every way this page can see on its own. Pitching the
   * product at them would be the tell that the greeting is not real.
   */
  it('does not pitch the product at someone who has used it before', () => {
    renderOverview({ sessions: [], firstTime: false });

    expect(screen.queryByRole('region', { name: /without building it/i })).toBeNull();
  });

  // Undefined means the unfiltered question has not come back yet. Guessing
  // either way flashes the wrong page at somebody.
  it('waits for the answer rather than guessing which page this is', () => {
    renderOverview({ sessions: [] });

    expect(screen.queryByRole('region', { name: /without building it/i })).toBeNull();
    expect(screen.getByText(/no agents yet/i)).toBeTruthy();
  });

  // A project chooser you opened by mistake must cost nothing to close.
  it('goes back to the box from the project chooser', async () => {
    const user = userEvent.setup();
    renderOverview({ sessions: [] });

    await user.click(screen.getByRole('button', { name: /continue a project/i }));
    await user.click(screen.getByRole('button', { name: /^back$/i }));

    expect(screen.getByRole('textbox', { name: /what should the agent do/i })).toBeTruthy();
  });

  /**
   * The dashboard survives the redesign.
   *
   * The doors are what the page is for, but "is anything waiting for me" is
   * what people arrive asking, and losing that answer to make room for a
   * pitch would trade the returning user for the new one.
   */
  it('still answers what needs you, under the box', () => {
    renderOverview({
      sessions: [session({ displayName: 'Broken', attention: ['error'] })],
    });

    expect(screen.getByRole('textbox', { name: /what should the agent do/i })).toBeTruthy();
    expect(screen.getByRole('region', { name: /needs you/i }).textContent).toMatch(/Broken/);
  });

  it('shows a skeleton rather than an empty page while loading', () => {
    renderOverview({ loading: true });

    expect(screen.getByLabelText(/loading overview/i)).toBeTruthy();
    // Crucially not the "no agents yet" message, which would be a lie mid-flight.
    expect(screen.queryByText(/no agents yet/i)).toBeNull();
  });

  /**
   * The first impression, for the person who has nothing yet.
   *
   * A fresh machine used to be greeted with "Nothing needs you" and a table of
   * zeroes, which answers a question a newcomer has not asked and reports on a
   * fleet they do not have.
   */
  it('greets a newcomer with the promise instead of a fleet status', () => {
    renderOverview({ sessions: [], firstTime: true });

    expect(screen.getByRole('heading', { level: 2 }).textContent).toMatch(/what are we building/i);
    expect(screen.queryByText(/nothing needs you/i)).toBeNull();
    // And the reassurance that the hard parts come free.
    const assurances = screen.getByRole('region', { name: /without building it/i });
    expect(assurances.textContent).toMatch(/scalable/i);
    expect(assurances.textContent).toMatch(/secure/i);
    expect(assurances.textContent).toMatch(/compliant/i);
  });

  /**
   * The default window is three days, so a brand new account is technically
   * filtered. Saying so greets a first visit with a complaint about a control
   * they have not touched, describing sessions that do not exist.
   */
  it('does not complain about filters to someone with no sessions at all', () => {
    renderOverview({ sessions: [], filtered: true, firstTime: true });

    expect(screen.queryByText(/nothing matches the current filters/i)).toBeNull();
    expect(screen.queryByText(/no agents yet/i)).toBeNull();
  });

  it('greets them by first name when it knows one', () => {
    renderOverview({ sessions: [], firstTime: true, userName: 'Asha' });

    expect(screen.getByRole('heading', { level: 2 }).textContent).toMatch(/building, Asha/i);
  });

  /**
   * Filters that hide everything are not a fresh machine.
   *
   * Both render zero sessions, and pitching the product at someone whose
   * filter is simply too narrow would be the wrong page for them entirely.
   */
  it('keeps the dashboard voice when filters are what emptied the page', () => {
    renderOverview({ sessions: [], filtered: true, firstTime: false });

    expect(screen.getByText(/nothing matches the current filters/i)).toBeTruthy();
    expect(screen.queryByRole('region', { name: /without building it/i })).toBeNull();
  });

  /**
   * A week away is not a first day.
   *
   * The default window is three days, so a returning user's list is empty and
   * unfiltered-looking in every way this page can see on its own. Pitching the
   * product at them would be the tell that the greeting is not real.
   */
  it('does not pitch the product at someone who has used it before', () => {
    renderOverview({ sessions: [], firstTime: false });

    expect(screen.queryByRole('region', { name: /without building it/i })).toBeNull();
  });

  // Undefined means the unfiltered question has not come back yet. Guessing
  // either way flashes the wrong page at somebody.
  it('waits for the answer rather than guessing which page this is', () => {
    renderOverview({ sessions: [] });

    expect(screen.queryByRole('region', { name: /without building it/i })).toBeNull();
    expect(screen.getByText(/no agents yet/i)).toBeTruthy();
  });

});
