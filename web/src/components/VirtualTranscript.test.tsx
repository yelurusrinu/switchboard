/**
 * @vitest-environment jsdom
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { VirtualTranscript } from './VirtualTranscript';
import type { Entry } from '../lib/transcript';

/**
 * §102 requires that a long session does not render its whole transcript, and
 * that scroll position is preserved with a way back to the latest output.
 *
 * jsdom does no layout, so `src/test/setup.ts` supplies plausible geometry.
 * Real measurements are asserted by scripts/browser-check.mjs.
 */

function entries(count: number): Entry[] {
  return Array.from({ length: count }, (_, i) => ({
    id: `e${i}`,
    kind: 'assistant',
    text: `message ${i}`,
  }));
}

const renderEntry = (entry: Entry) => <div>{entry.text}</div>;

describe('VirtualTranscript', () => {
  it('mounts a window rather than every row', () => {
    render(<VirtualTranscript entries={entries(500)} loading={false} renderEntry={renderEntry} />);

    const mounted = document.querySelectorAll('[data-index]').length;
    // The whole point: 500 entries must not become 500 DOM subtrees.
    expect(mounted).toBeGreaterThan(0);
    expect(mounted).toBeLessThan(100);
  });

  it('sizes the scroll area for the full transcript, not the window', () => {
    render(<VirtualTranscript entries={entries(500)} loading={false} renderEntry={renderEntry} />);

    const inner = document.querySelector('[role="log"] > div') as HTMLElement;
    const height = parseInt(inner.style.height, 10);
    // Without this the scrollbar would not represent the real transcript length.
    expect(height).toBeGreaterThan(1000);
  });

  it('renders the first entries of a short transcript', () => {
    render(<VirtualTranscript entries={entries(3)} loading={false} renderEntry={renderEntry} />);
    expect(screen.getByText('message 0')).toBeTruthy();
    expect(screen.getByText('message 2')).toBeTruthy();
  });

  it('shows a loading state instead of an empty transcript', () => {
    render(<VirtualTranscript entries={[]} loading renderEntry={renderEntry} />);
    // §64: no indefinite blankness.
    expect(document.body.textContent).toContain('Loading transcript');
  });

  it('explains an empty transcript', () => {
    render(<VirtualTranscript entries={[]} loading={false} renderEntry={renderEntry} />);
    // §65: an empty state must say what to do next.
    expect(screen.getByText('No messages yet')).toBeTruthy();
    expect(document.body.textContent).toContain('Send a prompt');
  });

  it('does not announce every token to a screen reader', () => {
    render(<VirtualTranscript entries={entries(5)} loading={false} renderEntry={renderEntry} />);

    const log = document.querySelector('[role="log"]') as HTMLElement;
    // §143: announcing each delta would flood assistive technology.
    expect(log.getAttribute('aria-live')).toBe('off');
    expect(log.getAttribute('aria-label')).toBe('Conversation');
  });

  it('grows the mounted set as entries are added, without mounting everything', () => {
    const { rerender } = render(
      <VirtualTranscript entries={entries(10)} loading={false} renderEntry={renderEntry} />,
    );
    const before = document.querySelectorAll('[data-index]').length;

    rerender(<VirtualTranscript entries={entries(400)} loading={false} renderEntry={renderEntry} />);
    const after = document.querySelectorAll('[data-index]').length;

    expect(after).toBeGreaterThanOrEqual(before);
    // 400 entries must still be a bounded window.
    expect(after).toBeLessThan(100);
  });

  it('positions rows absolutely so they do not reflow the document', () => {
    render(<VirtualTranscript entries={entries(50)} loading={false} renderEntry={renderEntry} />);
    const row = document.querySelector('[data-index]') as HTMLElement;
    expect(row.style.transform).toMatch(/translateY/);
  });

  // Opening a session must show where the agent is now. Landing at message 0 of
  // 656 made every open start with a scroll to the bottom by hand.
  it('opens at the newest message', () => {
    render(
      <VirtualTranscript
        conversationId="s1"
        entries={entries(500)}
        loading={false}
        renderEntry={renderEntry}
      />,
    );
    const log = document.querySelector('[role="log"]') as HTMLElement;
    expect(log.scrollTop).toBe(log.scrollHeight);
  });

  it('jumps to the newest message when a different session is opened', () => {
    const { rerender } = render(
      <VirtualTranscript
        conversationId="s1"
        entries={entries(500)}
        loading={false}
        renderEntry={renderEntry}
      />,
    );
    const log = document.querySelector('[role="log"]') as HTMLElement;
    log.scrollTop = 0; // as if the user had scrolled up to read

    rerender(
      <VirtualTranscript
        conversationId="s2"
        entries={entries(300)}
        loading={false}
        renderEntry={renderEntry}
      />,
    );
    expect(log.scrollTop).toBe(log.scrollHeight);
  });

  // A transcript still loading has nothing to scroll to; jumping then would
  // leave the view stranded once the real entries arrive.
  it('waits for the transcript before scrolling to the end', () => {
    const { rerender } = render(
      <VirtualTranscript conversationId="s1" entries={[]} loading renderEntry={renderEntry} />,
    );
    rerender(
      <VirtualTranscript
        conversationId="s1"
        entries={entries(500)}
        loading={false}
        renderEntry={renderEntry}
      />,
    );
    const log = document.querySelector('[role="log"]') as HTMLElement;
    expect(log.scrollTop).toBe(log.scrollHeight);
  });
});
