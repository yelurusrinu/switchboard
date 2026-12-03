/**
 * @vitest-environment jsdom
 */
import { describe, expect, it } from 'vitest';
import { columnFor, dropAction } from './TaskBoard';

describe('task board rules', () => {
  it('puts each state in its column', () => {
    expect(columnFor('open')).toBe('open');
    expect(columnFor('in_progress')).toBe('in_progress');
    expect(columnFor('waiting')).toBe('stuck');
    expect(columnFor('blocked')).toBe('stuck');
    expect(columnFor('done')).toBe('done');
  });

  it('turns a drop into the same change the buttons make, and nothing else', () => {
    expect(dropAction('open', 'done')).toBe('done');
    expect(dropAction('open', 'closed')).toBe('closed');
    expect(dropAction('done', 'open')).toBe('open');
    expect(dropAction('closed', 'open')).toBe('open');
    // The agent's own states and a running task are not a person's to set.
    expect(dropAction('open', 'in_progress')).toBeNull();
    expect(dropAction('open', 'stuck')).toBeNull();
    expect(dropAction('in_progress', 'done')).toBeNull();
    expect(dropAction('done', 'done')).toBeNull();
  });
});
