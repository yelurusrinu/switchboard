import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FirstPromptField } from './FirstPromptField';

/**
 * The first prompt of a session.
 *
 * It carries the whole task, so it is usually the longest prompt anyone types,
 * and it used to be a one-line input with no way to read it back.
 */

/** No speech server in a test, unless a case says otherwise. */
function noDictation() {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response('{}', { status: 404 })),
  );
}

beforeEach(() => {
  noDictation();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the first prompt field', () => {
  /**
   * A textarea, not an input.
   *
   * The shape of the control is the promise it makes about what belongs in it,
   * and a single line said "a few words" for the message that describes an
   * entire task.
   */
  it('gives the prompt room to be more than one line', () => {
    render(<FirstPromptField value="" onChange={vi.fn()} />);

    const box = screen.getByLabelText(/first prompt/i);
    expect(box.tagName).toBe('TEXTAREA');
    expect(Number(box.getAttribute('rows'))).toBeGreaterThan(1);
  });

  /**
   * Enter sends and Shift+Enter breaks the line, the same contract the
   * composer has. A different rule in each box is how people send half a
   * sentence.
   */
  it('submits on Enter and breaks the line on Shift+Enter', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    render(<FirstPromptField value="do the thing" onChange={vi.fn()} onSubmit={onSubmit} />);

    const box = screen.getByLabelText(/first prompt/i);
    await user.click(box);

    await user.keyboard('{Shift>}{Enter}{/Shift}');
    expect(onSubmit).not.toHaveBeenCalled();

    await user.keyboard('{Enter}');
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  /**
   * The expanded editor writes back rather than starting the session.
   *
   * Expanding is for reading a long prompt through before committing to it, so
   * finishing there must not be the same act as pressing Create.
   */
  it('expands into the larger editor and keeps the text', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<FirstPromptField value="a long prompt" onChange={onChange} />);

    await user.click(screen.getByRole('button', { name: /expand/i }));

    const editor = await screen.findByRole('dialog');
    expect(editor.textContent).toContain('Compose the first prompt');
    expect(screen.getByLabelText('First prompt')).toHaveProperty('value', 'a long prompt');
  });

  /**
   * No microphone unless something can actually transcribe.
   *
   * A control that can only ever fail is worse than no control: it invites the
   * one action the machine cannot perform.
   */
  it('offers no dictation when no speech server answered', async () => {
    render(<FirstPromptField value="" onChange={vi.fn()} />);

    // Settles asynchronously: the hook probes before deciding.
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.queryByRole('button', { name: /dictate/i })).toBeNull();
  });
});
