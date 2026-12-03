import { describe, expect, it } from 'vitest';
import { addressOf, parseConversation } from '../components/Inbox';
import type { InboxItem } from './api';

describe('sender address', () => {
  it('reads the address from a From header', () => {
    expect(addressOf('"Asha Rao" <asha@acme.com>')).toBe('asha@acme.com');
    expect(addressOf('asha@acme.com')).toBe('asha@acme.com');
    expect(addressOf('Asha Rao')).toBe('');
    expect(addressOf(undefined)).toBe('');
  });
  it('keeps it on each stored mail message', () => {
    const item = {
      id: 'gmail-thread-1',
      source: 'gmail',
      title: 'Hi',
      summary: '',
      fullContent: '--- Mon, 13 Oct 2026 10:00:00 +0530 ---\nFrom: Asha Rao <asha@acme.com>\nTo: me@x.com\n\nHello',
    } as InboxItem;
    const [m] = parseConversation(item);
    expect(m.who).toBe('Asha Rao');
    expect(m.email).toBe('asha@acme.com');
  });
});
