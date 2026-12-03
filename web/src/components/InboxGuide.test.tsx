import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { InboxGuide, GUIDE_STEPS, inboxGuideSeen, showInboxGuide } from './InboxGuide';
import { setInboxSimple } from '../lib/inboxSimple';

/**
 * The Inbox guide: four cards, once, each beside the real control it is about. Skip or Escape closes it for good; Preferences
 * asks for it again.
 */
beforeEach(() => {
  vi.useFakeTimers();
  localStorage.clear();
  sessionStorage.clear();
  setInboxSimple(true);
  // Put the four real controls on the page, each with a size, since jsdom draws nothing.
  document.body.insertAdjacentHTML(
    'beforeend',
    `<div id="fixture">
      <div role="tablist" aria-label="Split"></div>
      <div role="toolbar" aria-label="Actions"></div>
      <button data-testid="list-more"></button>
      <ul data-testid="rail-top-list"></ul>
    </div>`,
  );
  document.querySelectorAll<HTMLElement>('#fixture > *').forEach((el, i) => {
    el.getBoundingClientRect = () => ({ top: 100 + i * 50, left: 40, width: 200, height: 30, right: 240, bottom: 130 + i * 50, x: 40, y: 100 + i * 50, toJSON: () => ({}) });
  });
});
afterEach(() => {
  cleanup();
  document.getElementById('fixture')?.remove();
  vi.useRealTimers();
});

const open = () => act(() => void vi.advanceTimersByTime(1000));

describe('the Inbox guide', () => {
  it('has four cards, each pointing at something that exists in the simple Inbox', () => {
    expect(GUIDE_STEPS.map((s) => s.id)).toEqual(['tabs', 'actions', 'more', 'bar']);
    render(<InboxGuide ready />);
    open();
    for (const [i, step] of GUIDE_STEPS.entries()) {
      expect(screen.getByTestId('inbox-guide').getAttribute('data-step')).toBe(step.id);
      expect(document.querySelector(step.target), `${step.id} points at ${step.target}`).not.toBeNull();
      expect(screen.getByTestId('guide-count').textContent).toBe(`${i + 1} of 4`);
      if (i < 3) fireEvent.click(screen.getByTestId('guide-next'));
    }
  });

  it('draws a ring around the control the card is about', () => {
    render(<InboxGuide ready />);
    open();
    const ring = screen.getByTestId('guide-ring');
    expect(ring.style.top).toBe('97px');
    expect(ring.style.width).toBe('206px');
    fireEvent.click(screen.getByTestId('guide-next'));
    expect(screen.getByTestId('guide-ring').style.top).toBe('147px');
  });

  it('shows once the Inbox has something in it, not before', () => {
    const { rerender } = render(<InboxGuide ready={false} />);
    open();
    expect(screen.queryByTestId('inbox-guide')).toBeNull();
    rerender(<InboxGuide ready />);
    open();
    expect(screen.getByTestId('inbox-guide')).toBeTruthy();
  });

  it('Next and Back move between the cards, and the last says Got it', () => {
    render(<InboxGuide ready />);
    open();
    expect(screen.queryByTestId('guide-back')).toBeNull();
    fireEvent.click(screen.getByTestId('guide-next'));
    expect(screen.getByTestId('guide-title').textContent).toBe(GUIDE_STEPS[1].title);
    fireEvent.click(screen.getByTestId('guide-back'));
    expect(screen.getByTestId('guide-title').textContent).toBe(GUIDE_STEPS[0].title);
    for (let i = 0; i < 3; i++) fireEvent.click(screen.getByTestId('guide-next'));
    expect(screen.getByTestId('guide-next').textContent).toBe('Got it');
  });

  it('Skip closes it for good: it does not come back on the next visit', () => {
    const { unmount } = render(<InboxGuide ready />);
    open();
    fireEvent.click(screen.getByTestId('guide-skip'));
    expect(screen.queryByTestId('inbox-guide')).toBeNull();
    expect(inboxGuideSeen()).toBe(true);
    unmount();
    render(<InboxGuide ready />);
    open();
    expect(screen.queryByTestId('inbox-guide')).toBeNull();
  });

  it('Escape closes it for good', () => {
    render(<InboxGuide ready />);
    open();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByTestId('inbox-guide')).toBeNull();
    expect(inboxGuideSeen()).toBe(true);
  });

  it('finishing counts as seen', () => {
    render(<InboxGuide ready />);
    open();
    for (let i = 0; i < 3; i++) fireEvent.click(screen.getByTestId('guide-next'));
    fireEvent.click(screen.getByTestId('guide-next'));
    expect(screen.queryByTestId('inbox-guide')).toBeNull();
    expect(inboxGuideSeen()).toBe(true);
  });

  it('does not show in the full layout, which the guide is not about', () => {
    setInboxSimple(false);
    render(<InboxGuide ready />);
    open();
    expect(screen.queryByTestId('inbox-guide')).toBeNull();
  });

  it('Show the Inbox guide (Preferences) opens it again after it was seen', () => {
    localStorage.setItem('dispatch.inbox-guide', 'seen');
    render(<InboxGuide ready />);
    open();
    expect(screen.queryByTestId('inbox-guide')).toBeNull();
    act(() => showInboxGuide());
    expect(screen.getByTestId('guide-title').textContent).toBe(GUIDE_STEPS[0].title);
  });

  it('a request made before the Inbox is on screen is answered when it arrives', () => {
    localStorage.setItem('dispatch.inbox-guide', 'seen');
    showInboxGuide();
    render(<InboxGuide ready={false} />);
    expect(screen.getByTestId('inbox-guide')).toBeTruthy();
  });

  it('a card for a control that is not on screen still shows, without a ring', () => {
    document.querySelector('[data-testid=list-more]')!.remove();
    render(<InboxGuide ready />);
    open();
    fireEvent.click(screen.getByTestId('guide-next'));
    fireEvent.click(screen.getByTestId('guide-next'));
    expect(screen.getByTestId('inbox-guide').getAttribute('data-step')).toBe('more');
    expect(screen.queryByTestId('guide-ring')).toBeNull();
  });
});
