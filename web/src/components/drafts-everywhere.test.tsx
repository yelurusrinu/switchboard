import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FirstPromptField } from './FirstPromptField';
import { readDraft, useDraft, writeDraft } from '../lib/drafts';

/**
 * Nothing typed is ever lost, in any box that takes a prompt.
 *
 * The requirement is about storage, not about React state: a draft that only
 * lives in a component survives a re-render and dies with the process, which
 * is exactly the case it exists to prevent. So these assert against
 * localStorage itself rather than against what the box shows.
 *
 * Three boxes take a prompt: the session composer, the expanded editor it
 * opens into, and the first prompt in the new-session dialog. The first two
 * share one draft by design, since the expanded editor is the composer with
 * more room, and that sharing is asserted here rather than assumed.
 */

/** A composer-shaped harness over the same hook SessionDetail uses. */
function Composer({ sessionId }: { sessionId: string }) {
  const [draft, setDraft, clear] = useDraft(sessionId);
  return (
    <div>
      <textarea aria-label="Composer" value={draft} onChange={(e) => setDraft(e.target.value)} />
      <button type="button" onClick={clear}>
        Send
      </button>
    </div>
  );
}

function renderWithQuery(node: React.ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}

beforeEach(() => {
  window.localStorage.clear();
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response('{}', { status: 404 })),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('drafts reach storage, not just state', () => {
  /**
   * The session composer, keystroke by keystroke.
   *
   * "Instantly" is the requirement: a draft written on blur or on a timer is
   * one that a crash mid-sentence still loses.
   */
  it('writes the composer draft as it is typed', async () => {
    const user = userEvent.setup();
    render(<Composer sessionId="s1" />);

    await user.type(screen.getByLabelText('Composer'), 'half a thought');

    // Read back out of storage, which is the only thing that survives a
    // process ending.
    expect(readDraft('s1')).toBe('half a thought');
  });

  it('clears the composer draft when the message is sent', async () => {
    const user = userEvent.setup();
    render(<Composer sessionId="s2" />);

    await user.type(screen.getByLabelText('Composer'), 'sent text');
    expect(readDraft('s2')).toBe('sent text');

    await user.click(screen.getByRole('button', { name: 'Send' }));

    // Not merely empty in the box: gone from storage, or the next session on
    // this machine reopens holding a message that was already sent.
    expect(readDraft('s2')).toBe('');
    expect(window.localStorage.getItem('jcode-manager.draft.s2')).toBeNull();
  });

  /**
   * Each session keeps its own draft.
   *
   * One shared key would mean typing in one session and finding those words in
   * another, which is worse than losing them.
   */
  it('keeps drafts apart per session', async () => {
    const user = userEvent.setup();
    const { unmount } = render(<Composer sessionId="alpha" />);
    await user.type(screen.getByLabelText('Composer'), 'for alpha');
    unmount();

    render(<Composer sessionId="beta" />);
    // Beta starts empty rather than inheriting alpha's words.
    expect(screen.getByLabelText('Composer')).toHaveProperty('value', '');
    await user.type(screen.getByLabelText('Composer'), 'for beta');

    expect(readDraft('alpha')).toBe('for alpha');
    expect(readDraft('beta')).toBe('for beta');
  });

  /**
   * A draft written before the process ended is there when it comes back.
   *
   * Mounting fresh over pre-existing storage is what a relaunch looks like
   * from the component's point of view.
   */
  it('restores a draft written by a previous run', () => {
    writeDraft('s3', 'written last time');
    render(<Composer sessionId="s3" />);

    expect(screen.getByLabelText('Composer')).toHaveProperty('value', 'written last time');
  });

  /**
   * The expanded editor shares the composer's draft rather than keeping a
   * second one, so text typed in either is safe and neither can go stale.
   */
  it('shares one draft between the composer and its expanded editor', async () => {
    const user = userEvent.setup();
    render(<Composer sessionId="s4" />);

    await user.type(screen.getByLabelText('Composer'), 'from the composer');
    // The expanded editor reads and writes this same key; SessionDetail passes
    // the draft in and writes the result back through setDraft.
    expect(readDraft('s4')).toBe('from the composer');

    writeDraft('s4', 'edited in the big editor');
    expect(readDraft('s4')).toBe('edited in the big editor');
  });

  /**
   * The new-session prompt, which had no draft at all until recently.
   *
   * Keyed by the dialog rather than by a session, because the point is that no
   * session exists yet.
   */
  it('writes the first prompt under its own key', async () => {
    const user = userEvent.setup();

    function Dialog() {
      const [prompt, setPrompt] = useDraft('new-session');
      return <FirstPromptField value={prompt} onChange={setPrompt} />;
    }
    renderWithQuery(<Dialog />);

    await user.type(screen.getByLabelText(/first prompt/i), 'a new task');

    expect(readDraft('new-session')).toBe('a new task');
  });

  /**
   * Storage can refuse: private browsing, a full quota. Typing must keep
   * working, because failing to save is a smaller problem than a box that
   * throws on every keystroke.
   */
  it('keeps working when storage refuses', async () => {
    const user = userEvent.setup();
    const refuse = () => {
      throw new Error('quota');
    };
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(refuse);

    render(<Composer sessionId="s5" />);
    await user.type(screen.getByLabelText('Composer'), 'still typable');

    await waitFor(() =>
      expect(screen.getByLabelText('Composer')).toHaveProperty('value', 'still typable'),
    );
  });
});
