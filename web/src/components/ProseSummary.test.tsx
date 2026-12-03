/**
 * @vitest-environment jsdom
 */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { ProseSummary } from './ProseSummary';

/**
 * Making a wall of agent prose scannable.
 *
 * The motivating case was measured, not imagined: a plan's "user intention" on
 * a real session was 1,647 characters, which is about sixty lines in a 284px
 * pane, sitting above the todo list that is the part anyone actually checks.
 */

const LONG = [
  'User handed me a CSV export and asked me to run the sync skill against it.',
  'I initially read the loaded skill at face value and started building my own scripts.',
  'Had I not made that discovery, I would have proceeded on reinvented logic.',
  'The numbers reported are correct, but the path there included interpretation drift.',
].join(' ');

describe('a long piece of agent prose', () => {
  it('shows the opening rather than the whole wall', () => {
    render(<ProseSummary text={LONG} />);

    expect(screen.getByText(/user handed me a csv export/i)).toBeTruthy();
    // The tail is held back until asked for.
    expect(screen.queryByText(/interpretation drift/i)).toBeNull();
  });

  /**
   * Nothing is truncated away permanently. This is the agent's own account of
   * what it thinks it was asked to do, and that is exactly what you want to
   * read when a session has gone wrong.
   */
  it('gives the rest back on request', async () => {
    const user = userEvent.setup();
    render(<ProseSummary text={LONG} />);

    await user.click(screen.getByRole('button', { name: /more/i }));

    expect(screen.getByText(/interpretation drift/i)).toBeTruthy();
    // And every sentence in between, in order.
    expect(screen.getByText(/had i not made that discovery/i)).toBeTruthy();
  });

  it('can be collapsed again', async () => {
    const user = userEvent.setup();
    render(<ProseSummary text={LONG} />);

    await user.click(screen.getByRole('button', { name: /more/i }));
    await user.click(screen.getByRole('button', { name: /less/i }));

    expect(screen.queryByText(/interpretation drift/i)).toBeNull();
  });

  /** One control, not two: both were showing at once while expanded. */
  it('shows a single control at a time', async () => {
    const user = userEvent.setup();
    render(<ProseSummary text={LONG} />);

    expect(screen.getAllByRole('button')).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: /more/i }));
    expect(screen.getAllByRole('button')).toHaveLength(1);
  });

  it('says how much is being held back', () => {
    render(<ProseSummary text={LONG} />);
    // Four sentences, two shown.
    expect(screen.getByRole('button', { name: /more \(2\)/i })).toBeTruthy();
  });

  /**
   * The paragraph is presented as points, not rewritten. Agent prose is
   * written as one block but is nearly always a sequence of steps.
   */
  it('splits into points without losing or reordering anything', async () => {
    const user = userEvent.setup();
    render(<ProseSummary text={LONG} />);
    await user.click(screen.getByRole('button', { name: /more/i }));

    const points = screen.getAllByRole('listitem').map((li) => li.textContent?.trim());
    expect(points).toHaveLength(4);
    // Every sentence, in the order it was written.
    expect(points[0]).toContain('User handed me a CSV export');
    expect(points[3]).toContain('interpretation drift');
  });

  /**
   * Splitting on a bare full stop would cut "scan_export.py", every version
   * number and every abbreviation — the exact vocabulary these paragraphs are
   * full of.
   */
  it('does not split inside filenames, versions or abbreviations', () => {
    const text =
      'I re-ran scan_export.py from scratch against the v1.2.3 build and cross-checked it byte for byte, which took a while. ' +
      'The results agree exactly with the earlier run, i.e. the numbers reported are correct and nothing needs redoing here.';
    render(<ProseSummary text={text} />);

    // Two sentences, both shown, so there is nothing to expand: the point of
    // this test is where the split fell, not the More control.
    const points = screen.getAllByRole('listitem').map((li) => li.textContent ?? '');
    expect(points).toHaveLength(2);
    expect(points[0]).toContain('scan_export.py');
    expect(points[0]).toContain('v1.2.3');
    expect(points[1]).toContain('i.e. the numbers');
  });

  /**
   * A short paragraph is left exactly as it was.
   *
   * Bulleting something that was already one glance adds furniture and takes
   * away a sentence.
   */
  it('leaves a short paragraph alone', () => {
    render(<ProseSummary text="Add a panel that shows the plan." />);

    expect(screen.getByText('Add a panel that shows the plan.')).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.queryByRole('listitem')).toBeNull();
  });

  /**
   * One enormous sentence is still one sentence.
   *
   * A bullet list of a single item claims a structure that is not there, so it
   * gets the expand control against the raw text instead.
   */
  it('does not claim structure a single long sentence does not have', () => {
    const oneSentence = 'a'.repeat(400);
    render(<ProseSummary text={oneSentence} />);

    expect(screen.queryByRole('listitem')).toBeNull();
    expect(screen.getByRole('button', { name: /more/i })).toBeTruthy();
  });

  /**
   * These paragraphs carry base64 ids, UUIDs and long paths, which have
   * nothing to wrap on and ran off the right edge of a 284px pane.
   */
  it('lets unbreakable tokens wrap instead of overflowing', () => {
    const text =
      'The request id is 4f300383-9e1c-480f-9be3-7c56344c971d0000000000000000 which is our own base64 idempotency format. ' +
      'It is not a request id native to their system, so the lookup fails and returns a 404 invalid request error instead. ' +
      'Two failures were observed under the same correlation id within a few hundred milliseconds of each other.';
    render(<ProseSummary text={text} />);

    for (const li of screen.getAllByRole('listitem')) {
      const span = li.querySelector('span:last-child');
      expect(span?.className).toContain('break-words');
    }
  });

  it('renders nothing for empty text', () => {
    const { container } = render(<ProseSummary text="   " />);
    expect(container.textContent).toBe('');
  });
});
