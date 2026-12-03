import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { PhoneTabBar } from './PhoneTabBar';

/** On the phone bar, Inbox comes first and Agents (the Sessions area) second. The desktop dock is checked with the whole app in App.test.tsx. */
describe('Inbox before Sessions', () => {
  it('on the phone bar, left to right', () => {
    const areas = [
      { area: 'sessions', label: 'Sessions', icon: 'chat-24' },
      { area: 'inbox', label: 'Inbox', icon: 'mail-multiple-24' },
      { area: 'tasks', label: 'Tasks', icon: 'clipboard-task-24' },
    ];
    render(<PhoneTabBar areas={areas} active="inbox" onArea={() => undefined} />);
    const order = screen.getAllByTestId(/^tab-/).map((b) => b.getAttribute('data-testid'));
    // The assistant button sits in the middle, between the two tabs either side of it.
    expect(order.filter((t) => t !== 'tab-assistant' && t !== 'tab-more')).toEqual(['tab-inbox', 'tab-sessions', 'tab-tasks']);
    expect(order.indexOf('tab-inbox')).toBeLessThan(order.indexOf('tab-sessions'));
  });
});
