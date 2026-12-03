import { describe, expect, it } from 'vitest';
import { PAGE, rowsToDraw, windowSections } from './pageRows';

describe('rowsToDraw', () => {
  it('draws one page, then another each time more is asked for, never more than there are', () => {
    expect(rowsToDraw(800, 1, -1)).toBe(PAGE);
    expect(rowsToDraw(800, 2, -1)).toBe(PAGE * 2);
    expect(rowsToDraw(30, 1, -1)).toBe(30);
    expect(rowsToDraw(0, 1, -1)).toBe(0);
  });
  it('grows to include a row the keys moved to, or a picked one, beyond the page', () => {
    expect(rowsToDraw(800, 1, 120)).toBe(121);
    expect(rowsToDraw(800, 1, 10)).toBe(PAGE);
    expect(rowsToDraw(100, 1, 500)).toBe(100);
  });
});

describe('windowSections', () => {
  const days: [string, number[]][] = [['Today', [1, 2, 3]], ['Yesterday', [4, 5, 6, 7]], ['Friday', [8, 9]]];
  it('cuts across headings after the limit and drops headings with nothing left', () => {
    expect(windowSections(days, 5)).toEqual([['Today', [1, 2, 3]], ['Yesterday', [4, 5]]]);
    expect(windowSections(days, 3)).toEqual([['Today', [1, 2, 3]]]);
    expect(windowSections(days, 1)).toEqual([['Today', [1]]]);
  });
  it('keeps everything when the limit covers it', () => {
    expect(windowSections(days, 9)).toEqual(days);
    expect(windowSections(days, 100)).toEqual(days);
    expect(windowSections([], 5)).toEqual([]);
  });
});
