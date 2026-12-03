/**
 * @vitest-environment jsdom
 */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { SessionList } from './SessionList';
import type { SessionSummary } from '../lib/api';

/**
 * The session list answers §56 ("what is the agent doing, is it waiting for me,
 * which project, which model") and §58 requires it to hold 50+ sessions without
 * architectural change.
 */

function session(overrides: Partial<SessionSummary> = {}): SessionSummary {
  return {
    sessionId: 'session_alpha_1',
    serverId: 'local',
    state: 'IDLE',
    rawStatus: 'idle',
    transcriptBytes: 2048,
    archived: false,
    watched: false,
    freshness: 'LIVE',
    ...overrides,
  };
}

const noop = () => {};

describe('SessionList', () => {
  it('shows project, model, and state', () => {
    render(
      <SessionList
        sessions={[
          session({
            sessionId: 'session_turkey_1',
            project: 'alpha',
            model: 'claude-sonnet-5',
            currentActivity: 'bash',
          }),
        ]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    // §56: each row must answer what the agent is doing and where.
    const row = screen.getByRole('listitem');
    expect(row.textContent).toContain('turkey');
    expect(row.textContent).toContain('alpha');
    expect(row.textContent).toContain('claude-sonnet-5');
    expect(row.textContent).toContain('Idle');
    // The tool the agent is running is deliberately absent: it changes several
    // times a second, so a row that showed it flickered, and the transcript
    // already reports it in the place people actually read it.
    expect(row.textContent).not.toContain('bash');
  });

  // The row shows state as an icon to save space, which is exactly the change
  // that quietly breaks this: an icon is invisible to a screen reader and a
  // tinted glyph is invisible to a colour-blind user. §134 wants waiting sessions
  // distinguishable and §63 forbids colour as the only signal, so the word has to
  // survive the visual change even though it is no longer painted.
  it('marks a session that needs attention with a word, not colour alone', () => {
    const { container } = render(
      <SessionList
        sessions={[session({ attention: ['error'] })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    // Announced to assistive technology...
    expect(screen.getByText(/Needs you/)).toBeTruthy();
    // ...and explained on hover for everyone else.
    const titled = container.querySelector('[title*="Needs you"]');
    expect(titled).toBeTruthy();
  });

  it('names every state in text, so an icon is never the only carrier', () => {
    const { container } = render(
      <SessionList
        sessions={[
          session({ sessionId: 'a', state: 'RUNNING' }),
          session({ sessionId: 'b', state: 'ERROR' }),
          session({ sessionId: 'c', state: 'IDLE' }),
        ]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    for (const word of ['Running', 'Error', 'Idle']) {
      expect(screen.getByText(word), `${word} should be readable`).toBeTruthy();
      expect(container.querySelector(`[title="${word}"]`), `${word} should be hoverable`).toBeTruthy();
    }
  });

  it('reports the selected row to assistive technology', () => {
    render(
      <SessionList
        sessions={[session({ sessionId: 'a' }), session({ sessionId: 'b' })]}
        selectedId="b"
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    const rows = screen.getAllByRole('listitem');
    expect(rows[1].getAttribute('aria-current')).toBe('true');
    expect(rows[0].getAttribute('aria-current')).toBe('false');
  });

  it('calls back with the session id when a row is clicked', async () => {
    const onSelect = vi.fn();
    const user = userEvent.setup();

    render(
      <SessionList
        sessions={[session({ sessionId: 'clicked-me' })]}
        selectedId={null}
        onSelect={onSelect}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    await user.click(screen.getByRole('listitem'));
    expect(onSelect).toHaveBeenCalledWith('clicked-me');
  });

  it('is keyboard reachable', async () => {
    const onSelect = vi.fn();
    const user = userEvent.setup();

    render(
      <SessionList
        sessions={[session({ sessionId: 'via-keyboard' })]}
        selectedId={null}
        onSelect={onSelect}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    // §63 requires keyboard navigation, so rows are buttons rather than divs.
    await user.tab();
    await user.keyboard('{Enter}');
    expect(onSelect).toHaveBeenCalledWith('via-keyboard');
  });

  it('renders 60 sessions without complaint', () => {
    const many = Array.from({ length: 60 }, (_, i) =>
      session({ sessionId: `session_s${i}`, project: `p${i}` }),
    );

    render(
      <SessionList
        sessions={many}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    // §58: at least 50 sessions with no architectural change.
    expect(screen.getAllByRole('listitem')).toHaveLength(60);
  });

  it('offers to load more only when there is more', async () => {
    const onLoadMore = vi.fn();
    const user = userEvent.setup();

    const { rerender } = render(
      <SessionList
        sessions={[session()]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore
        onLoadMore={onLoadMore}
        loadingMore={false}
      />,
    );

    await user.click(screen.getByRole('button', { name: /load more/i }));
    expect(onLoadMore).toHaveBeenCalled();

    rerender(
      <SessionList
        sessions={[session()]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={onLoadMore}
        loadingMore={false}
      />,
    );
    expect(screen.queryByRole('button', { name: /load more/i })).toBeNull();
  });

  it('shows a loading state rather than an empty list', () => {
    render(
      <SessionList
        sessions={[]}
        selectedId={null}
        onSelect={noop}
        loading
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );
    // §64: every async operation needs a clear state.
    expect(document.body.textContent).toContain('Loading sessions');
  });

  it('explains an empty result instead of showing nothing', () => {
    render(
      <SessionList
        sessions={[]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );
    // §65: a no-results state must say so.
    expect(screen.getByText(/no sessions match/i)).toBeTruthy();
  });
});

describe('row actions', () => {
  // The actions the user asked for repeatedly. They are icon buttons on the row
  // itself, not items behind a menu: two actions do not justify the extra click.
  it('offers rename and archive on a row', async () => {
    const onRename = vi.fn();
    const onArchive = vi.fn();
    const user = userEvent.setup();

    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'My session' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        onRename={onRename}
        onArchive={onArchive}
      />,
    );

    await user.click(screen.getByRole('button', { name: /rename my session/i }));
    expect(onRename).toHaveBeenCalledWith(expect.objectContaining({ sessionId: 'a' }));

    await user.click(screen.getByRole('button', { name: /archive my session/i }));
    expect(onArchive).toHaveBeenCalledWith(expect.objectContaining({ sessionId: 'a' }));
  });

  /**
   * Share, beside the other row actions.
   *
   * Only on sessions the viewer owns: the server answers 404 to anyone else,
   * so a button there would open a dialog that could only show an error.
   */
  it('offers share on a row the viewer owns', async () => {
    const onShare = vi.fn();
    const user = userEvent.setup();

    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'My session', createdBy: 'u1' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        onShare={onShare}
        canShare={(target) => target.createdBy === 'u1'}
      />,
    );

    await user.click(screen.getByRole('button', { name: /share my session/i }));
    expect(onShare).toHaveBeenCalledWith(expect.objectContaining({ sessionId: 'a' }));
  });

  it('does not offer share on someone else\'s session', () => {
    render(
      <SessionList
        sessions={[
          session({ sessionId: 'a', title: 'Mine', createdBy: 'u1' }),
          session({ sessionId: 'b', title: 'Theirs', createdBy: 'u2' }),
        ]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        onShare={vi.fn()}
        canShare={(target) => target.createdBy === 'u1'}
      />,
    );

    expect(screen.getByRole('button', { name: /share mine/i })).toBeTruthy();
    // A super administrator can see other people's sessions; offering to share
    // one from a hover control is how access gets handed out by accident.
    expect(screen.queryByRole('button', { name: /share theirs/i })).toBeNull();
  });

  // Nothing in the UI may offer to delete a session: the harness cannot do it.
  it('never offers to delete', () => {
    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'My session' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        onRename={noop}
        onArchive={noop}
      />,
    );

    expect(screen.queryByRole('button', { name: /delete/i })).toBeNull();
  });

  // An archived session needs the opposite action, or it is stranded.
  it('offers restore instead of archive once archived', async () => {
    const onRestore = vi.fn();
    const onArchive = vi.fn();
    const user = userEvent.setup();

    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'Old one', archived: true })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        onArchive={onArchive}
        onRestore={onRestore}
      />,
    );

    // The state is visible on the row, not only in the action.
    expect(screen.getByText('Archived')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /archive old one/i })).toBeNull();

    await user.click(screen.getByRole('button', { name: /restore old one/i }));
    expect(onRestore).toHaveBeenCalledWith(expect.objectContaining({ sessionId: 'a' }));
    expect(onArchive).not.toHaveBeenCalled();
  });

  // Acting on a row must not also open it, which would navigate away from the row
  // the user was working on.
  it('does not select the session when an action is used', async () => {
    const onSelect = vi.fn();
    const user = userEvent.setup();

    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'My session' })]}
        selectedId={null}
        onSelect={onSelect}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        onRename={noop}
      />,
    );

    await user.click(screen.getByRole('button', { name: /rename my session/i }));
    expect(onSelect).not.toHaveBeenCalled();
  });

  // Clicking the row selects it exactly once. The row and its inner button both
  // handle clicks, so a missing stopPropagation would fire the callback twice.
  it('selects once per click, not twice', async () => {
    const onSelect = vi.fn();
    const user = userEvent.setup();

    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'My session' })]}
        selectedId={null}
        onSelect={onSelect}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        onRename={noop}
      />,
    );

    await user.click(screen.getByText('My session'));
    expect(onSelect).toHaveBeenCalledTimes(1);
  });

  // With no handlers the row must stay a plain row, so other callers are unaffected.
  it('renders no actions when none are given', () => {
    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'My session' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    expect(screen.queryByRole('button', { name: /rename/i })).toBeNull();
    expect(screen.queryByRole('button', { name: /archive/i })).toBeNull();
  });

  // The size is the least important thing on the row, so it belongs on the
  // metadata line rather than competing with the state badge on the title line.
  it('shows the transcript size beside the name when there is nothing else to say', () => {
    const { container } = render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'My session', transcriptBytes: 4096 })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    const row = container.querySelector('[data-session-row]') as HTMLElement;
    expect(row.textContent).toContain('4.0 KB');
    // No project and no model means the second line would be empty, and an empty
    // line still costs a row's worth of height on every session in the list.
    expect(container.querySelector('[data-session-row] div.mt-0\\.5')).toBeNull();
  });

  it('moves the size to the metadata line once that line exists', () => {
    const { container } = render(
      <SessionList
        sessions={[
          session({ sessionId: 'a', title: 'My session', transcriptBytes: 4096, project: 'alpha' }),
        ]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    const meta = container.querySelector('[data-session-row] div.mt-0\\.5');
    expect(meta?.textContent).toContain('4.0 KB');
    expect(meta?.textContent).toContain('alpha');
    // And it is not printed twice.
    const row = container.querySelector('[data-session-row]') as HTMLElement;
    expect(row.textContent?.match(/4\.0 KB/g)).toHaveLength(1);
  });
});

describe('project label', () => {
  // Inside a project folder the heading already names the project, so repeating it
  // on every row wasted a line each in the densest part of the UI.
  it('omits the project when the container already names it', () => {
    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'Row', project: 'tmp', model: 'sonnet' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        hideProject
      />,
    );

    expect(screen.queryByText('tmp')).toBeNull();
    // The model is still shown: only the redundant project is dropped.
    expect(screen.getByText('sonnet')).toBeTruthy();
  });

  // Everywhere else, e.g. flat search results, the folder is real context.
  it('shows the project by default', () => {
    render(
      <SessionList
        sessions={[session({ sessionId: 'a', title: 'Row', project: 'tmp', model: 'sonnet' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    expect(screen.getByText('tmp')).toBeTruthy();
  });

});

/**
 * Row alignment and count chips.
 *
 * Both were fixed after looking at a real screenshot rather than a test: the
 * metadata line sat 20px left of the name it belonged under, and the counts were
 * bare digits floating at the end of a row.
 */
describe('row structure', () => {
  // A hand-tuned left padding was wrong the moment a row also showed the
  // attention icon, because the gutter is then two icons wide rather than one.
  // Structure has to do the aligning, not a magic number.
  it('puts the metadata in the same column as the name, not a padded sibling', () => {
    const { container } = render(
      <SessionList
        sessions={[session({ sessionId: 'a', project: 'alpha', model: 'claude-sonnet-5' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    const meta = container.querySelector('[data-session-row] div.mt-0\\.5') as HTMLElement;
    expect(meta).toBeTruthy();
    // No hardcoded indent: the shared column is what lines them up.
    expect(meta.className).not.toMatch(/\bpl-/);

    // The name and the metadata share one parent, so they cannot drift apart.
    const name = screen.getByText('alpha').closest('div');
    expect(meta.parentElement).toBe(name?.parentElement);
  });

  it('keeps that alignment when an attention icon widens the gutter', () => {
    const { container } = render(
      <SessionList
        sessions={[
          session({ sessionId: 'a', project: 'alpha', model: 'm', attention: ['waiting'] }),
        ]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    // Two indicators now, and the metadata is still inside the text column
    // rather than offset by a padding tuned for one.
    const meta = container.querySelector('[data-session-row] div.mt-0\\.5') as HTMLElement;
    expect(meta.className).not.toMatch(/\bpl-/);
    expect(screen.getByText(/Needs you/)).toBeTruthy();
  });
});

/**
 * Badge placement.
 *
 * The left gutter answers one question, "is this one working", which is what a
 * list is scanned for and the only question every row can answer. Exceptions
 * used to share that gutter, which made its width vary per row, so names
 * started at different horizontal positions down the list and the column
 * stopped being scannable. This asserts document order rather than styling,
 * because order is the part that survives a redesign.
 */
describe('badge placement in a row', () => {
  it('puts the attention icon after the name, not before it', () => {
    render(
      <SessionList
        sessions={[
          session({
            sessionId: 'session_alpha_1',
            title: 'Alpha session',
            state: 'RUNNING',
            attention: ['error'],
          }),
        ]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    const name = screen.getByText('Alpha session');
    // The run-state icon is labelled by its state word; the attention icon by
    // its reason. Both are titled, which is how they are found here.
    const row = name.closest('[class*="flex"]')?.parentElement ?? document.body;
    const text = row.textContent ?? '';

    const attention = screen.getByTitle(/error/i);
    // Node.compareDocumentPosition: 4 means "name precedes attention".
    expect(name.compareDocumentPosition(attention) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(text).toContain('Alpha session');
  });

  it('keeps the run-state icon before the name', () => {
    render(
      <SessionList
        sessions={[session({ sessionId: 'session_beta_1', title: 'Beta session', state: 'RUNNING' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    const name = screen.getByText('Beta session');
    const state = screen.getByTitle(/running/i);
    expect(state.compareDocumentPosition(name) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

/**
 * Which agent runs a session.
 *
 * Two runtimes now share one sidebar, and a row gave no clue which was which:
 * a Claude Code session looked exactly like a jcode one, so its different
 * abilities came as a surprise only after opening it.
 *
 * Deliberately not folded into the state indicator. That gutter answers one
 * question, "is this working", which is what makes a long list scannable;
 * encoding the runtime there would multiply nine states by two runtimes and
 * make a reader decode a shape to learn either fact.
 */
describe('runtime marking', () => {
  const list = (overrides: Partial<SessionSummary>) =>
    render(
      <SessionList
        sessions={[session(overrides)]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

  it('marks a Claude Code session', () => {
    const { container } = list({ runtime: 'claude-code' });
    const mark = container.querySelector('[data-runtime-mark="claude-code"]');
    expect(mark).toBeTruthy();
    // Named in full for anyone who cannot see it or does not recognise a logo.
    expect(mark?.textContent).toContain('Claude Code session');
  });

  /**
   * The third runtime is marked too, and differently.
   *
   * This used to be "CC" lettering, on the reasoning that both runtimes were
   * Claude underneath so any logo would be the same logo twice. Codex made
   * that false, and two runtimes sharing one glyph would be worse than the
   * lettering it replaced.
   */
  it('marks a Codex session with its own mark', () => {
    const { container } = list({ runtime: 'codex' });
    const mark = container.querySelector('[data-runtime-mark="codex"]');
    expect(mark).toBeTruthy();
    expect(mark?.textContent).toContain('Codex session');
  });

  it('draws the runtime as a mark rather than lettering', () => {
    const claude = list({ runtime: 'claude-code' }).container.querySelector(
      '[data-runtime-mark] svg path',
    );
    expect(claude?.getAttribute('d')).toBeTruthy();

    // And the two marks are different shapes, not one glyph reused.
    const codex = list({ runtime: 'codex' }).container.querySelector(
      '[data-runtime-mark] svg path',
    );
    expect(codex?.getAttribute('d')).not.toBe(claude?.getAttribute('d'));
  });

  it('leaves jcode rows unmarked, because a mark on every row marks nothing', () => {
    // jcode is the default and the overwhelming majority. Badging it too would
    // make the unusual row harder to spot, not easier.
    const { container } = list({ runtime: 'jcode' });
    expect(container.querySelector('[data-runtime-mark]')).toBeNull();
  });

  it('treats a session that reports no runtime as jcode', () => {
    // An older server says nothing, and that has always meant jcode.
    const { container } = list({});
    expect(container.querySelector('[data-runtime-mark]')).toBeNull();
  });

  it('keeps the state gutter answering only "is this working"', () => {
    // The runtime mark must not displace or duplicate the state indicator.
    const { container } = list({ runtime: 'claude-code', state: 'RUNNING' });
    expect(container.querySelector('[data-runtime-mark]')).toBeTruthy();
    expect(screen.getByText('Running')).toBeTruthy();
  });
});

/**
 * Taking a session out of a group.
 *
 * Dragging it onto the "remove from group" strip already did this, but a drag
 * target is invisible until you are already dragging, which is a poor way to
 * discover an action. The row now carries a button.
 */
describe('moving a session out of its group', () => {
  it('offers the control and reports which session', async () => {
    const onUngroup = vi.fn();
    const user = userEvent.setup();

    render(
      <SessionList
        sessions={[session({ sessionId: 'filed-away' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
        onUngroup={onUngroup}
      />,
    );

    await user.click(screen.getByRole('button', { name: /out of its group/i }));

    expect(onUngroup).toHaveBeenCalledTimes(1);
    expect(onUngroup.mock.calls[0][0].sessionId).toBe('filed-away');
  });

  // Absent rather than disabled where it would do nothing: a session that is
  // not in a group has nothing to be removed from, and a dead control teaches
  // nothing about why.
  it('is absent when the caller offers no handler', () => {
    render(
      <SessionList
        sessions={[session({ sessionId: 'ungrouped' })]}
        selectedId={null}
        onSelect={noop}
        loading={false}
        hasMore={false}
        onLoadMore={noop}
        loadingMore={false}
      />,
    );

    expect(screen.queryByRole('button', { name: /out of its group/i })).toBeNull();
  });
});
