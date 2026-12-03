import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FirstRunWelcome, SHOWCASE } from './FirstRunWelcome';

describe('FirstRunWelcome', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('shows what Switchboard does, not just a spinner', () => {
    render(<FirstRunWelcome />);
    expect(screen.getByText(/Getting things ready/)).toBeTruthy();
    expect(screen.getAllByRole('tab')).toHaveLength(SHOWCASE.length);
    expect(screen.getByTestId('showcase-panel').textContent).toContain(SHOWCASE[0].title);
  });

  it('turns to the next card by itself', () => {
    render(<FirstRunWelcome />);
    act(() => void vi.advanceTimersByTime(5100));
    expect(screen.getByTestId('showcase-panel').textContent).toContain(SHOWCASE[1].title);
  });

  it('a click chooses a card and stops the turning', () => {
    render(<FirstRunWelcome />);
    fireEvent.click(screen.getByTestId(`showcase-tab-${SHOWCASE[3].id}`));
    expect(screen.getByTestId('showcase-panel').textContent).toContain(SHOWCASE[3].title);
    act(() => void vi.advanceTimersByTime(20000));
    expect(screen.getByTestId('showcase-panel').textContent).toContain(SHOWCASE[3].title);
  });

  it('says so, and offers to try again, when the wait is long', () => {
    const retry = vi.fn();
    const { rerender } = render(<FirstRunWelcome onRetry={retry} />);
    expect(screen.queryByTestId('install-slow')).toBeNull();
    rerender(<FirstRunWelcome slow onRetry={retry} />);
    fireEvent.click(screen.getByText('Try again'));
    expect(retry).toHaveBeenCalled();
  });
});
