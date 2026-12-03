/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';
import { setInboxSimple } from '../lib/inboxSimple';

// The grouped list: List | Grouped | Map. The same rows as the list, under their space and issue; a
// heading folds its group and that is remembered; a row still opens; j/k follow what is drawn.

const now = new Date().toISOString();
const mail = (id: string, title: string, space?: string, issue?: string, o: Partial<InboxItem> = {}): InboxItem => ({
  id, source: 'gmail', title, summary: title, sender: 'Priya Rao', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  fullContent: `From: Priya <priya@example.com>\n\nBody of ${title}.`,
  space: space ? { itemId: id, space, issue: issue ?? '' } : undefined,
  ...o,
});
// Newest first, as the list shows them: the newest (Lunch) is in the catch-all group, which is drawn
// LAST, so the order down the plain list and the order down the grouped list differ.
const at = (mins: number) => new Date(Date.now() - mins * 60_000).toISOString();
const items = [
  mail('gmail-5', 'Lunch on Friday?', undefined, undefined, { sourceTime: at(1) }),
  mail('gmail-4', 'Offsite plan', 'Team', 'Offsite plan', { sourceTime: at(2) }),
  mail('gmail-3', 'Invoice 42', 'HDFC', 'Billing', { sourceTime: at(3) }),
  mail('gmail-2', 'Report status', 'HDFC', 'BGV', { sourceTime: at(4) }),
  mail('gmail-1', 'Renewal quote', 'HDFC', 'BGV', { sourceTime: at(5) }),
];

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => {
  localStorage.clear();
  setInboxSimple(false); // these cover the full layout; the simple one has its own tests (InboxSimple*.test.tsx)
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
});

// A server that keeps what is changed (done, read), so the list moves on as the real one does.
let live: InboxItem[] = [];
function mount() {
  live = items.map((i) => ({ ...i }));
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (init?.method === 'PATCH') {
      const id = decodeURIComponent(url.split('/').pop()!);
      const patch = JSON.parse(String(init.body)) as Partial<InboxItem>;
      live = live.map((i) => (i.id === id ? { ...i, ...patch } : i));
      return ok({});
    }
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: live, sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' }] });
    if (url.endsWith('/inbox/spaces')) return ok({ spaces: [], days: 30 });
    if (url.match(/\/inbox\/actions(\?|$)/)) return ok({ actions: [], suggestions: [], matching: [] });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
}
const grouped = async () => {
  await screen.findAllByText('Renewal quote');
  fireEvent.click(screen.getByTestId('layout-grouped'));
  await screen.findAllByTestId('group');
};

describe('the grouped list', () => {
  it('is a third choice beside List and Map, and is remembered', async () => {
    mount();
    await screen.findAllByText('Renewal quote');
    const sw = screen.getByTestId('layout-switch');
    expect(within(sw).getAllByRole('tab').map((t) => t.getAttribute('data-testid'))).toEqual(['layout-list', 'layout-grouped', 'layout-map']);
    fireEvent.click(screen.getByTestId('layout-grouped'));
    expect(localStorage.getItem('inbox.layout')).toBe('grouped');
    expect(screen.getByTestId('layout-grouped').getAttribute('aria-selected')).toBe('true');
    expect(screen.queryByTestId('inbox-map')).toBeNull();
  });

  it('puts each message under its space and issue, the unsorted ones last, and drops the day headings', async () => {
    mount();
    await grouped();
    const spaces = screen.getAllByTestId('group').map((g) => g.getAttribute('data-space'));
    expect(spaces).toEqual(['HDFC', 'Team', 'Not sorted yet']);
    const hdfc = screen.getAllByTestId('group')[0];
    expect(within(hdfc).getAllByTestId('issue').map((i) => i.getAttribute('data-issue'))).toEqual(['BGV', 'Billing']);
    // The rows are the list's own rows, under their headings.
    const bgv = within(hdfc).getAllByTestId('issue')[0];
    expect(bgv.textContent).toContain('Renewal quote');
    expect(bgv.textContent).toContain('Report status');
    expect(bgv.textContent).not.toContain('Invoice 42');
    expect(screen.queryByText('Today')).toBeNull();
  });

  it('shows no sub-heading for a lone message that only repeats its own subject', async () => {
    mount();
    await grouped();
    const team = screen.getAllByTestId('group')[1];
    expect(within(team).queryByTestId('issue-heading')).toBeNull();
    expect(team.textContent).toContain('Offsite plan');
  });

  it('folds a group and a sub-group by their heading, and remembers it on this device', async () => {
    mount();
    await grouped();
    const hdfc = () => screen.getAllByTestId('group')[0];
    fireEvent.click(within(hdfc()).getAllByTestId('issue-heading')[0]);
    expect(hdfc().textContent).not.toContain('Renewal quote');
    expect(hdfc().textContent).toContain('Invoice 42');
    fireEvent.click(within(hdfc()).getAllByTestId('group-heading')[0]);
    expect(hdfc().textContent).not.toContain('Invoice 42');
    expect(within(hdfc()).getByTestId('group-heading').getAttribute('aria-expanded')).toBe('false');
    expect(JSON.parse(localStorage.getItem('inbox.grouped-folded')!).sort()).toEqual(['HDFC', 'HDFC\u0000BGV']);
    // Unfolding brings the rows back.
    fireEvent.click(within(hdfc()).getAllByTestId('group-heading')[0]);
    expect(hdfc().textContent).toContain('Invoice 42');
  });

  it('keeps folded groups folded when it opens again', async () => {
    localStorage.setItem('inbox.layout', 'grouped');
    localStorage.setItem('inbox.grouped-folded', JSON.stringify(['HDFC']));
    mount();
    await screen.findAllByTestId('group');
    expect(screen.getAllByTestId('group')[0].textContent).not.toContain('Renewal quote');
    expect(screen.getAllByTestId('group')[1].textContent).toContain('Offsite plan');
  });

  it('opens a message from its row, as in the list', async () => {
    mount();
    await grouped();
    fireEvent.click(within(screen.getAllByTestId('group')[0]).getAllByText('Invoice 42')[0]);
    expect(await screen.findByText(/Body of Invoice 42/)).toBeTruthy();
  });

  it('opens on the first row as drawn, not on the newest message', async () => {
    mount();
    await grouped();
    // The newest message (Lunch) is in the group drawn last; the first row drawn is Report status
    // (newest of HDFC's first issue), and that is what the reader shows.
    expect(await screen.findByText(/Body of Report status/)).toBeTruthy();
    expect(screen.queryByText(/Body of Lunch on Friday/)).toBeNull();
  });

  it('j and k walk the rows in the order they are drawn, and skip what is folded', async () => {
    mount();
    await grouped();
    expect(await screen.findByText(/Body of Report status/)).toBeTruthy();
    // Down: the next row in the same issue, then the next issue, then the next group: not the list's order.
    fireEvent.keyDown(window, { key: 'j' });
    expect(await screen.findByText(/Body of Renewal quote/)).toBeTruthy();
    fireEvent.keyDown(window, { key: 'j' });
    expect(await screen.findByText(/Body of Invoice 42/)).toBeTruthy();
    fireEvent.keyDown(window, { key: 'j' });
    expect(await screen.findByText(/Body of Offsite plan/)).toBeTruthy();
    // Fold HDFC and go back up: the rows hidden under it are skipped.
    fireEvent.click(within(screen.getAllByTestId('group')[0]).getAllByTestId('group-heading')[0]);
    fireEvent.keyDown(window, { key: 'k' });
    await waitFor(() => expect(screen.queryByText(/Body of Invoice 42/)).toBeNull());
  });

  it('after Done, moves to the next row as drawn (not the next in the plain list)', async () => {
    mount();
    await grouped();
    expect(await screen.findByText(/Body of Report status/)).toBeTruthy();
    fireEvent.keyDown(window, { key: 'j' });
    fireEvent.keyDown(window, { key: 'j' });
    expect(await screen.findByText(/Body of Invoice 42/)).toBeTruthy();
    // Invoice 42 is the last row of HDFC. The plain list would go on to Report status (the next-newest);
    // the grouped list goes to the next row DRAWN, the first of the next group: Offsite plan.
    fireEvent.keyDown(window, { key: 'e' });
    expect(await screen.findByText(/Body of Offsite plan/)).toBeTruthy();
  });

  it('m steps List, Grouped, Map and back', async () => {
    mount();
    await screen.findAllByText('Renewal quote');
    for (const want of ['grouped', 'map', 'list']) {
      fireEvent.keyDown(window, { key: 'm' });
      await waitFor(() => expect(localStorage.getItem('inbox.layout')).toBe(want));
    }
  });
});
