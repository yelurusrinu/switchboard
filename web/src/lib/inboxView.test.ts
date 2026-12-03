import { describe, expect, it } from 'vitest';
import { viewFor } from './inboxView';

describe('viewFor', () => {
  it('opens a message in the view it is in now', () => {
    expect(viewFor('pending')).toBe('waiting');
    expect(viewFor('done')).toBe('done');
    expect(viewFor('snoozed')).toBe('snoozed');
  });
  it('falls back to Waiting for a message it does not know', () => {
    expect(viewFor(undefined)).toBe('waiting');
    expect(viewFor('something-new')).toBe('waiting');
  });
});
