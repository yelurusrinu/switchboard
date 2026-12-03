/**
 * @vitest-environment jsdom
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { formatBytes, sessionLabel, StateBadge, StateIcon } from './StateBadge';
import type { SessionState, SessionSummary } from '../lib/api';

/**
 * Status presentation. §63 forbids relying on colour alone and §135 requires the
 * Manager to distinguish running, waiting, idle, error, disconnected, and
 * completed, so each state must carry its own word.
 */

const states: SessionState[] = [
  'IDLE',
  'RUNNING',
  'WAITING',
  'COMPLETED',
  'ERROR',
  'STOPPING',
  'DISCONNECTED',
  'RECONNECTING',
  'UNKNOWN',
];

describe('StateBadge', () => {
  it('gives every state a distinct word, not just a colour', () => {
    const labels = new Set<string>();
    for (const state of states) {
      const { unmount } = render(<StateBadge state={state} />);
      const text = document.body.textContent?.trim() ?? '';
      expect(text.length).toBeGreaterThan(0);
      labels.add(text);
      unmount();
    }
    // Distinct text per state is what makes this usable without colour vision and
    // meaningful to a screen reader.
    expect(labels.size).toBe(states.length);
  });

  it('shows an unmapped upstream status verbatim rather than hiding it', () => {
    // Flattening an unrecognized jcode status to "Unknown" would conceal an
    // upstream change from the user.
    render(<StateBadge state="UNKNOWN" rawStatus="some_new_jcode_status" />);
    expect(screen.getByText('some_new_jcode_status')).toBeTruthy();
  });

  it('prefers the mapped label when the state is known', () => {
    render(<StateBadge state="RUNNING" rawStatus="running" />);
    expect(screen.getByText('Running')).toBeTruthy();
  });

  it('falls back to Unknown when no raw status is supplied', () => {
    render(<StateBadge state="UNKNOWN" />);
    expect(screen.getByText('Unknown')).toBeTruthy();
  });
});

describe('formatBytes', () => {
  it.each([
    [0, '0 B'],
    [-5, '0 B'],
    [512, '512 B'],
    [1024, '1.0 KB'],
    [11049534, '11 MB'],
  ])('formats %i as %s', (input, expected) => {
    expect(formatBytes(input)).toBe(expected);
  });

  it('keeps large transcript sizes short enough for a dense list', () => {
    // A real session here is 11 MB; the list has very little room for it.
    expect(formatBytes(11049534).length).toBeLessThanOrEqual(6);
  });
});

describe('sessionLabel', () => {
  const base: SessionSummary = {
    sessionId: 'session_turkey_1786552523134_af811bcc9e8be001',
    serverId: 'local',
    state: 'IDLE',
    rawStatus: 'idle',
    transcriptBytes: 0,
    archived: false,
    watched: false,
    freshness: 'LIVE',
  };

  it('prefers a Manager display name above all else', () => {
    expect(sessionLabel({ ...base, displayName: 'My name', title: 'jcode title' })).toBe('My name');
  });

  it('falls back to the jcode title', () => {
    expect(sessionLabel({ ...base, title: 'jcode title' })).toBe('jcode title');
  });

  it('uses a readable fragment of an opaque id as a last resort', () => {
    // §20: the session id is opaque and no semantics may be derived from it, so
    // this is presentation only.
    expect(sessionLabel(base)).toBe('turkey');
  });

  it('returns the whole id when there is nothing to split on', () => {
    expect(sessionLabel({ ...base, sessionId: 'opaque' })).toBe('opaque');
  });
});

// A running session that was deduced rather than observed must say so.
//
// jcode's session list reports "idle" for every session, so RUNNING in the
// sidebar comes from recency of writes. That inference is right far more often
// than the old hardcoded "idle" was, but it can lag by up to the window, and a
// tool that hides its own uncertainty is the kind that gets distrusted wholesale
// the first time someone notices.
describe('inferred running state', () => {
  it('explains itself on hover when the state was inferred', () => {
    const { container } = render(
      <StateIcon state="RUNNING" stateSource="INFERRED" />,
    );
    const titled = container.querySelector('[title]');
    expect(titled?.getAttribute('title')).toMatch(/inferred from recent writes/i);
  });

  it('says nothing extra when a watcher actually observed it', () => {
    const { container } = render(<StateIcon state="RUNNING" stateSource="OBSERVED" />);
    expect(container.querySelector('[title]')?.getAttribute('title')).toBe('Running');
  });

  // The caveat belongs to running only. An idle session is idle whether or not
  // anyone was watching, so decorating it would be noise.
  it('leaves other states alone', () => {
    const { container } = render(<StateIcon state="IDLE" stateSource="INFERRED" />);
    expect(container.querySelector('[title]')?.getAttribute('title')).toBe('Idle');
  });

  it('keeps the announced label short for screen readers', () => {
    render(<StateIcon state="RUNNING" stateSource="INFERRED" />);
    // The paragraph is a tooltip, not something to read aloud on every row.
    expect(screen.getByText('Running')).toBeTruthy();
  });
});
