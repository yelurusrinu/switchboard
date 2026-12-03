import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { RecordingTab } from './RecordingTab';
import { SentTab } from './SentTab';

/**
 * An icon and the title beside it share ONE row. A big icon stacked over its title wastes the height of a screen, most of
 * all on a phone, so every empty state and header puts them side by side.
 */
beforeEach(() => (localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));
afterEach(() => vi.unstubAllGlobals());

const wrap = (ui: JSX.Element) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);
const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });

/** The icon and the title are children of the same flex row, in that order. */
function sameRow(title: HTMLElement) {
  const row = title.parentElement as HTMLElement;
  expect(row.className, `row of "${title.textContent}"`).toContain('flex');
  expect(row.className).toContain('items-center');
  const kids = [...row.children];
  expect(kids.length).toBeGreaterThanOrEqual(2);
  expect(kids[0].tagName.toLowerCase() === 'svg' || kids[0].querySelector('svg') !== null || kids[0].getAttribute('aria-hidden') === 'true', 'the icon comes first').toBe(true);
  expect(kids.includes(title)).toBe(true);
}

describe('icon and title on one row', () => {
  it('the Inbox connect page', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url.endsWith('/inbox') ? ok({ available: true, durable: true, items: [], sources: [{ source: 'gmail', connected: false, hasCredentials: true, syncing: false }] }) : ok({}))));
    wrap(<InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} />);
    const h = await screen.findByRole('heading', { name: 'What needs a reply, in one place' });
    sameRow(h);
    expect(h.className).not.toContain('mt-4');
  });

  it('the empty "Nothing is waiting on you"', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url.endsWith('/inbox') ? ok({ available: true, durable: true, items: [], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in' }] }) : ok({}))));
    wrap(<InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} />);
    sameRow(await screen.findByText('Nothing is waiting on you'));
  });

  it('the Recording and Sent panels', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ok({ items: [] })));
    const a = wrap(<RecordingTab meetingId={null} recording={false} onOpenNotes={() => {}} />);
    sameRow(await screen.findByText('Nothing recording'));
    a.unmount();
    wrap(<SentTab onOpen={() => {}} onSeen={() => {}} />);
    sameRow(await screen.findByText('Nothing sent yet'));
  });
});
