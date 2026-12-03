/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { OwlFrame, usePetBehaviour, type PetAnim } from './PetSprite';

function Probe({ thinking = false, home = false, onPat }: { thinking?: boolean; home?: boolean; onPat?: (f: () => void) => void }) {
  const pet = usePetBehaviour({ thinking, home });
  onPat?.(pet.pat);
  return <p data-testid="pet" data-anim={pet.anim} />;
}

describe('pet behaviour (site-pet cadence)', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('does things in place (never walks), changes activity, and thinks when asked', () => {
    const seen = new Set<string>();
    const { rerender } = render(<Probe />);
    for (let i = 0; i < 8 * 200; i++) {
      act(() => void vi.advanceTimersByTime(150));
      seen.add(screen.getByTestId('pet').dataset.anim!);
    }
    expect(seen.has('left') || seen.has('right')).toBe(false);
    expect([...seen].filter((a) => ['eat', 'meditate', 'play', 'read', 'sleep', 'stretch'].includes(a)).length).toBeGreaterThanOrEqual(3);
    rerender(<Probe thinking />);
    act(() => void vi.advanceTimersByTime(150));
    expect(screen.getByTestId('pet').dataset.anim).toBe('think');
  });

  it('is pleased when patted, and holds still while you type', () => {
    let pat = () => {};
    render(<Probe onPat={(f) => (pat = f)} />);
    act(() => pat());
    expect(screen.getByTestId('pet').dataset.anim).toBe('pet');
    act(() => void window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a' })));
    const before = screen.getByTestId('pet').outerHTML;
    act(() => void vi.advanceTimersByTime(1000));
    expect(screen.getByTestId('pet').outerHTML).toBe(before);
  });

  it('draws every animation', () => {
    const anims: PetAnim[] = ['idle1', 'idle2', 'idle3', 'left', 'right', 'pet', 'sleep', 'think', 'eat', 'meditate', 'play', 'read', 'stretch'];
    for (const a of anims) {
      const { container, unmount } = render(<OwlFrame anim={a} frame={3} id={a} />);
      expect(container.querySelector(`svg[data-anim="${a}"]`)).not.toBeNull();
      unmount();
    }
  });
});

describe('pet while the panel is open', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());
  it('stays with calm idles, attentive to you', () => {
    render(<Probe home />);
    const seen = new Set<string>();
    for (let i = 0; i < 8 * 40; i++) {
      act(() => void vi.advanceTimersByTime(150));
      seen.add(screen.getByTestId('pet').dataset.anim!);
    }
    expect([...seen].every((a) => a.startsWith('idle'))).toBe(true);
  });
});
