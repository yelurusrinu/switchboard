import { describe, expect, it } from 'vitest';
import { draftShape, memoryText } from './drafts';

describe('memory drafts (# to remember)', () => {
  it('treats "# text" on one line as a memory, and nothing else', () => {
    expect(memoryText('# always use pnpm')).toBe('always use pnpm');
    expect(memoryText('   #   spaced  ')).toBe('spaced');
    expect(memoryText('#no-space')).toBeNull();
    expect(memoryText('## Plan')).toBeNull();
    expect(memoryText('# Title\nbody')).toBeNull();
    expect(memoryText('# ')).toBeNull();
    expect(draftShape('# use pnpm')).toBe('memory');
    expect(draftShape('hello')).toBe('text');
  });
});
