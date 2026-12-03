import { describe, expect, it } from 'vitest';
import { canScroll, edgeScrollSpeed, EDGE_ZONE, MAX_SPEED } from './dragScroll';

describe('edgeScrollSpeed', () => {
  it('does nothing in the middle', () => {
    expect(edgeScrollSpeed(300, 0, 600)).toBe(0);
  });
  it('scrolls up near the top and down near the bottom', () => {
    expect(edgeScrollSpeed(EDGE_ZONE - 20, 0, 600)).toBeLessThan(0);
    expect(edgeScrollSpeed(600 - EDGE_ZONE + 20, 0, 600)).toBeGreaterThan(0);
  });
  it('speeds up toward the edge and caps past it', () => {
    const slow = edgeScrollSpeed(EDGE_ZONE - 5, 0, 600);
    const fast = edgeScrollSpeed(5, 0, 600);
    expect(Math.abs(fast)).toBeGreaterThan(Math.abs(slow));
    expect(edgeScrollSpeed(-500, 0, 600)).toBe(-MAX_SPEED);
    expect(edgeScrollSpeed(5000, 0, 600)).toBe(MAX_SPEED);
  });
  it('is safe for an empty or tiny box', () => {
    expect(edgeScrollSpeed(10, 100, 100)).toBe(0);
    expect(edgeScrollSpeed(1, 0, 6)).not.toBeNaN();
  });
});

describe('canScroll', () => {
  const el = (scrollTop: number) => ({ scrollTop, scrollHeight: 1000, clientHeight: 400 });
  it('stops at the ends', () => {
    expect(canScroll(el(0), -5)).toBe(false);
    expect(canScroll(el(600), 5)).toBe(false);
  });
  it('moves when there is room', () => {
    expect(canScroll(el(100), -5)).toBe(true);
    expect(canScroll(el(100), 5)).toBe(true);
    expect(canScroll(el(100), 0)).toBe(false);
  });
});
