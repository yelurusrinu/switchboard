import { describe, expect, it } from 'vitest';
import { describePaste, isLongPaste, pasteFileName } from './longPaste';

describe('long paste', () => {
  it('leaves an ordinary paste inline', () => {
    expect(isLongPaste('fix the login bug')).toBe(false);
    expect(isLongPaste(Array(10).fill('line').join('\n'))).toBe(false);
  });

  it('attaches by line count or by size', () => {
    expect(isLongPaste(Array(60).fill('x').join('\n'))).toBe(true);
    // One enormous line, like minified JSON, costs as much as many short ones.
    expect(isLongPaste('x'.repeat(5000))).toBe(true);
  });

  it('names the file for what it looks like', () => {
    expect(pasteFileName('{"a": 1}')).toBe('pasted.json');
    expect(pasteFileName('{not json')).toBe('pasted.txt');
    expect(pasteFileName('diff --git a/x b/x\n@@ -1 +1 @@')).toBe('pasted.diff');
    expect(pasteFileName('Traceback (most recent call last):\n  File "x.py"')).toBe('pasted-log.txt');
    expect(pasteFileName('just some notes')).toBe('pasted.txt');
  });

  it('describes the size in lines', () => {
    expect(describePaste('a\nb\nc')).toBe('3 lines');
    expect(describePaste('a')).toBe('1 line');
  });
});
