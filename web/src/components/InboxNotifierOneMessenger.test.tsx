import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxNotifier } from './Inbox';
import { beatPetAlive } from '../lib/petAlive';
import { setPetNews } from '../lib/petNews';
import { setNotificationsEnabled } from '../lib/notifications';
import type { InboxItem } from '../lib/api';

/**
 * One messenger. When the pet is up and brings new messages, the system banner for a new message is
 * not shown beside it; with no pet (or the pet's news switched off) the banner still is, so a
 * message is never missed.
 */

const item = (id: string): InboxItem => ({
  id, source: 'slack', title: `Message ${id}`, summary: '', sender: 'Srijan', channel: 'Direct message', status: 'pending', read: false,
  sourceTime: '2026-11-10T05:00:00Z', conn: 'slack',
} as unknown as InboxItem);

let list: InboxItem[] = [];
let banners: string[] = [];

beforeEach(() => {
  localStorage.clear();
  banners = [];
  list = [item('a')];
  class FakeNotification {
    static permission = 'granted';
    onclick: (() => void) | null = null;
    constructor(title: string) { banners.push(title); }
    close() {}
  }
  vi.stubGlobal('Notification', FakeNotification);
  Object.defineProperty(window, 'Notification', { value: FakeNotification, configurable: true });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (new URL(url, 'http://x').pathname.endsWith('/inbox/page')) return ok({ available: true, items: list, total: list.length, offset: 0, limit: 100, days: [], tabs: { all: list.length, you: 0, mentions: 0, other: 0, kinds: {} } });
    return ok({});
  }));
  setNotificationsEnabled(true);
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

/** Mount, let the first look learn what is there, then a new message arrives. */
async function arrives() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={qc}><InboxNotifier onOpen={() => undefined} /></QueryClientProvider>);
  await waitFor(() => expect(qc.getQueryCache().getAll().some((q) => q.state.data)).toBe(true));
  list = [item('b'), item('a')];
  await qc.invalidateQueries({ queryKey: ['inbox'] });
  await new Promise((r) => setTimeout(r, 50));
}

describe('a new message: the pet or the banner, not both', () => {
  it('no system banner while the pet is up and brings the news', async () => {
    beatPetAlive();
    await arrives();
    expect(banners).toEqual([]);
  });

  it('the banner still shows with no pet, so a message is never missed', async () => {
    await arrives();
    expect(banners.length).toBe(1);
  });

  it('the banner still shows when the pet is up but its news is switched off', async () => {
    beatPetAlive();
    setPetNews(false);
    await arrives();
    expect(banners.length).toBe(1);
  });
});
