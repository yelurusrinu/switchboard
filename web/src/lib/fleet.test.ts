import { describe, expect, it } from 'vitest';
import { ago, doingFrom } from './fleet';

const ev = (type: string, t: number, name?: string) => ({ type, seq: t, timestamp: new Date(t * 1000).toISOString(), payload: name ? { name } : undefined });

describe('doingFrom', () => {
  it('reads the current tool, the last one and the turn start', () => {
    const d = doingFrom([ev('session.turn_started', 100), ev('tool.started', 110, 'bash'), ev('tool.completed', 120, 'bash'), ev('tool.execution', 125, 'edit')]);
    expect(d).toMatchObject({ tool: 'edit', lastTool: 'bash', tools: 1, turnSince: new Date(100000).toISOString(), toolSince: new Date(125000).toISOString() });
  });
  it('notes a failed tool, and forgets it all when the turn ends', () => {
    expect(doingFrom([ev('session.turn_started', 1), ev('tool.failed', 2, 'grep')])).toMatchObject({ lastTool: 'grep', lastFailed: true });
    expect(doingFrom([ev('session.turn_started', 1), ev('tool.started', 2, 'bash'), ev('session.turn_completed', 3)])).toBeNull();
    expect(doingFrom([])).toBeNull();
  });
  it('says how long ago', () => {
    expect(ago(new Date(0).toISOString(), 45_000)).toBe('45s');
    expect(ago(new Date(0).toISOString(), 3_900_000)).toBe('1h 5m');
  });
});
