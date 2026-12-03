/**
 * @vitest-environment jsdom
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import groupTreeSource from './GroupTree.tsx?raw';
import { CountChip } from './CountChip';

/**
 * Counts in the sidebar.
 *
 * The pane had three treatments for the same idea: a bare digit after a project
 * folder, another bare digit after a group, and icon-plus-number pairs for the
 * running and attention counts. A bare digit at the end of a row does not read as
 * a count; it reads as a stray character, and two of them side by side are
 * ambiguous about which is which.
 */

describe('CountChip', () => {
  it('states what it counts, for hover and for assistive technology', () => {
    render(<CountChip count={7} label="sessions" />);
    // A number in a pill is meaningless on its own, so the word travels with it.
    expect(screen.getByTitle('7 sessions')).toBeTruthy();
    expect(screen.getByText('sessions')).toBeTruthy();
  });

  it('keeps one and two digit chips the same shape', () => {
    const { container: one } = render(<CountChip count={1} label="sessions" />);
    const { container: two } = render(<CountChip count={42} label="sessions" />);
    // Without a minimum width a column of chips jitters as counts change.
    for (const c of [one, two]) {
      expect(c.firstElementChild?.className).toContain('min-w-[18px]');
      expect(c.firstElementChild?.className).toContain('rounded-full');
    }
  });

  it('renders the total more quietly than the exceptional counts', () => {
    const { container: total } = render(<CountChip count={9} label="sessions" />);
    const { container: running } = render(<CountChip count={2} tone="brand" label="running" />);
    // The total is on nearly every row and is context; the eye should skip it
    // while scanning for the exceptions.
    expect(total.firstElementChild?.className).toContain('text-fg-subtle');
    expect(running.firstElementChild?.className).toContain('text-brand-300');
  });

  it('carries an icon when the kind is not obvious from position', () => {
    render(<CountChip count={3} tone="warning" label="need your attention" icon={<svg data-testid="i" />} />);
    expect(screen.getByTestId('i')).toBeTruthy();
    expect(screen.getByTitle('3 need your attention')).toBeTruthy();
  });
});

describe('the tree uses one count treatment everywhere', () => {
  it('renders every count through the chip, with no bare digits left', () => {
    // Three different shapes for one idea is what this replaced, so the check is
    // that the alternatives are gone rather than that the chip exists somewhere.
    expect(groupTreeSource).toContain('<CountChip');
    expect(groupTreeSource).not.toMatch(/>\{sessions\.length\}</);
    expect(groupTreeSource).not.toMatch(/>\{own\.length\}</);
  });

  it('reuses the shared state shapes for the running and attention counts', () => {
    // A spinner has to mean "running" wherever it appears, and a second
    // hand-drawn set would drift the first time one was touched.
    expect(groupTreeSource).toContain("from './StateIndicator'");
    expect(groupTreeSource).toContain('kind="running"');
    expect(groupTreeSource).toContain('kind="attention"');
    // The old Solar glyphs, which reused one bell for two meanings, are gone.
    expect(groupTreeSource).not.toContain('solar:play-bold-duotone');
    expect(groupTreeSource).not.toContain('solar:bell-bold-duotone');
  });
});
