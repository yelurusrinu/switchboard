import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { TabStrip } from './TabStrip';
import type { TabsState } from '../lib/tabs';

const tabs: TabsState = { pinned: ['a', 'b', 'c'], preview: null, active: 'a' } as unknown as TabsState;
const noop = () => {};

function mount() {
  render(
    <TabStrip tabs={tabs} sessionsById={new Map()} onActivate={noop} onClose={noop} onTogglePin={noop} onMove={noop} />,
  );
  const strip = screen.getByTestId('tab-strip');
  // jsdom has no layout: say the strip is wider than its box.
  Object.defineProperty(strip, 'scrollWidth', { value: 2000, configurable: true });
  Object.defineProperty(strip, 'clientWidth', { value: 500, configurable: true });
  return strip;
}

describe('TabStrip wheel', () => {
  it('turns a vertical wheel into sideways scrolling', () => {
    const strip = mount();
    fireEvent.wheel(strip, { deltaY: 120 });
    expect(strip.scrollLeft).toBe(120);
  });
  it('leaves a horizontal swipe to the browser', () => {
    const strip = mount();
    fireEvent.wheel(strip, { deltaX: 80, deltaY: 5 });
    expect(strip.scrollLeft).toBe(0);
  });
  it('does nothing when every tab fits', () => {
    const strip = mount();
    Object.defineProperty(strip, 'scrollWidth', { value: 400, configurable: true });
    fireEvent.wheel(strip, { deltaY: 120 });
    expect(strip.scrollLeft).toBe(0);
  });
});
