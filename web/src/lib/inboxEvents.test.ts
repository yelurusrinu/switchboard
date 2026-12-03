import { describe, expect, it, vi } from 'vitest';
import type { QueryClient } from '@tanstack/react-query';
import { refreshOnInboxChange } from './inboxEvents';

// "Drafts created from the pet are not visible in the inbox": the page now reads its Inbox lists again when the
// server says a tool changed the Inbox.
function client() {
  const calls: unknown[][] = [];
  return { qc: { invalidateQueries: vi.fn((f: { queryKey: unknown[] }) => (calls.push(f.queryKey), Promise.resolve())) } as unknown as QueryClient, calls };
}

describe('refreshOnInboxChange', () => {
  it('reads the inbox, the drafts and the open conversation again when the Inbox changed', () => {
    const { qc, calls } = client();
    expect(refreshOnInboxChange([{ type: 'session.updated' }, { type: 'inbox.changed' }], qc)).toBe(true);
    expect(calls).toEqual([['inbox'], ['inbox-drafts'], ['inbox-full'], ['routines']]);
  });

  it('does nothing for other events', () => {
    const { qc, calls } = client();
    expect(refreshOnInboxChange([{ type: 'session.turn_completed' }, { type: 'approval.requested' }], qc)).toBe(false);
    expect(calls).toEqual([]);
  });
});
