import { afterEach, describe, expect, it } from 'vitest';
import { liveVoice } from './useVoice';

describe('liveVoice', () => {
  afterEach(() => (liveVoice.open = 0));
  it('starts closed so assistant read-aloud is allowed', () => {
    expect(liveVoice.open).toBe(0);
  });
});
