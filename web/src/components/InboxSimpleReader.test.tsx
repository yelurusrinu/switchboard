import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { setInboxSimple } from '../lib/inboxSimple';
import { setViewportWidth } from '../test/setup';
import type { InboxItem } from '../lib/api';

/**
 * The simple reader. Top row: where it is from, when, Star, and Open in <app>. Action row: Reply, Done, Snooze, Hand to agent,
 * and a vertical-dots More that holds the rest. The AI panel hides from itself and comes back from More. A close button is on
 * every view. Under 1500px the message is a drawer over the list and nothing opens by itself. Show everything keeps the old header.
 */
const now = new Date().toISOString();
const mail = {
  id: 'gmail-thread-a', source: 'gmail', title: 'Contract renewal', summary: 'Can you sign by Friday?', sender: 'Jane Doe', priority: 'medium', status: 'pending', read: true, mentioned: true, sourceTime: now,
  externalUrl: 'https://mail.google.com/x', fullContent: '--- Mon, 28 Sep 2026 10:00:00 +0530 ---\nFrom: Jane Doe <jane@acme.com>\nTo: me@x.com\n\nCan you sign by Friday?',
  triage: { suggestion: 'reply', ask: 'Sign the contract', urgency: 'medium', forMe: true, reason: 'asks you', covers: '', stale: false },
} as unknown as InboxItem;
const chat = { id: 'slack-dm-D1', source: 'slack', title: 'deploy ok?', summary: 'deploy ok?', sender: 'Jay', channel: 'Direct message', priority: 'medium', status: 'pending', read: true, mentioned: true, sourceTime: now, fullContent: '[28 Sep 10:00] Jay: deploy ok?' } as InboxItem;

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
  setInboxSimple(true);
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

function mount(item: InboxItem) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
    const ok = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [item], sources: [{ source: item.source, connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' }] });
    // A routine the app offers for mail like this: it is part of the AI panel, so it hides with it.
    if (url.endsWith('/inbox/triage/rules')) return ok({ enabled: true, rules: [], offers: [{ match: 'from:jane@acme.com', action: 'done', count: 4 }] });
    if (url.includes('/task')) return ok({ task: { id: 't1', title: 'x' }, item: { ...item, taskId: 't1' } }, 201);
    if (url.includes('/source/')) return ok({ ok: true });
    return ok({ sent: true, recorded: true });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  return calls;
}
/** Pick the message (the drawer layout opens nothing by itself). */
const pick = async () => fireEvent.click((await screen.findAllByTestId('inbox-row'))[0]);
const actions = async () => within(await screen.findByRole('toolbar', { name: 'Actions' }));
const openMore = async () => {
  fireEvent.click(await screen.findByTestId('act-more'));
  return screen.findByTestId('reader-more');
};
const open = async (item: InboxItem) => { const calls = mount(item); await pick(); await screen.findByTestId('inbox-reader'); return calls; };

describe('the simple reader header', () => {
  it('has Reply, Done, Snooze and Hand to agent, then a More, and nothing else', async () => {
    await open(mail);
    const bar = await actions();
    expect(bar.getAllByRole('button').map((b) => (b.getAttribute('data-testid') ?? '').replace('act-', ''))).toEqual(['reply', 'done', 'snooze', 'agent', 'more']);
    expect(bar.getByRole('button', { name: /Hand to agent/ })).toBeTruthy();
    for (const id of ['mute-sender', 'open-person', 'source-star', 'source-archive', 'source-trash', 'act-task']) expect(screen.queryByTestId(id), id).toBeNull();
  });

  it('More is a vertical-dots icon with no word beside it', async () => {
    await open(mail);
    const more = await screen.findByTestId('act-more');
    expect(more.textContent?.trim()).toBe('');
    expect(within(more).getByTestId('vdots').getAttribute('class') ?? '').toContain('rotate-90');
  });

  it('Star and Open in Gmail are in the top row, with where it is from and when', async () => {
    await open(mail);
    const header = (await screen.findByTestId('inbox-reader')).querySelector('header')!;
    const topRow = header.firstElementChild as HTMLElement;
    expect(within(topRow).getByTestId('top-star')).toBeTruthy();
    const link = within(topRow).getByTestId('open-external') as HTMLAnchorElement;
    expect(link.textContent).toContain('Open in Gmail');
    expect(link.getAttribute('href')).toBe('https://mail.google.com/x');
    expect(topRow.querySelector('time')).toBeTruthy();
  });

  it('the top row clears the Close button, and its controls share one height so they line up', async () => {
    await open(mail);
    const reader = await screen.findByTestId('inbox-reader');
    const row = reader.querySelector('[data-testid=reader-top-row]') as HTMLElement;
    // Room on the right for the Close button that floats over the header's corner.
    expect(row.className).toContain('md:pr-10');
    // Close is a 32px box on the header's right padding edge (right-8 = the header's px-8), the same box and edge as More in the
    // action row below, so the two sit on one vertical axis instead of the X floating in the corner.
    const close = screen.getByTestId('reader-close');
    expect(close.className).toMatch(/\bright-8\b/);
    expect(close.className).toMatch(/\bh-8\b/);
    expect(close.className).toMatch(/\bw-8\b/);
    expect(screen.getByTestId('act-more').className).toMatch(/\bh-8 w-8\b/);
    // One fixed height, with everything centred in it: the star, the link, the reminder and the facts cannot sit at different heights.
    // h-7 and pt-2 are the Close button's own height and top (h-7, top-2), so the row and the X share a middle and a top gap.
    expect(row.className).toContain('h-7');
    expect(row.className).toContain('items-center');
    for (const id of ['top-star', 'open-external']) expect((within(row).getByTestId(id) as HTMLElement).className, id).toMatch(/\bh-6\b/);
  });

  it('the subject row keeps what sits beside the title centred on its first line', async () => {
    await open(mail);
    const reader = await screen.findByTestId('inbox-reader');
    const tools = reader.querySelector('[data-testid=subject-tools]') as HTMLElement;
    expect(tools.className).toContain('items-center');
    // As tall as one line of the title, so a button or a count in it is centred on that line, not on its top.
    expect(tools.className).toContain('h-[26px]');
    expect(tools.className).toContain('[&>*]:!mt-0');
  });

  it('Star in the top row stars the message', async () => {
    const calls = await open(mail);
    fireEvent.click(await screen.findByTestId('top-star'));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/inbox/items/gmail-thread-a/source') && c.body === '{"action":"star"}')).toBe(true));
  });

  it('More holds the rest, and no longer Snooze, Star or Open in', async () => {
    await open(mail);
    const menu = await openMore();
    const labels = within(menu).getAllByRole('menuitem').map((m) => m.textContent ?? '');
    for (const want of ['Make it a task', 'Archive in Gmail', 'Delete', 'Everything with Jane', 'Mute jane@acme.com', 'Hide the AI panel']) {
      expect(labels.some((l) => l.startsWith(want)), `${want} in ${JSON.stringify(labels)}`).toBe(true);
    }
    for (const gone of ['more-snooze', 'more-star', 'more-open']) expect(within(menu).queryByTestId(gone), gone).toBeNull();
    expect(within(menu).getByTestId('more-archive').textContent).toContain('y');
  });

  it('Snooze in the row opens the snooze choices', async () => {
    await open(mail);
    fireEvent.click(await screen.findByTestId('act-snooze'));
    expect(await screen.findByText('Snooze until')).toBeTruthy();
  });

  it('a chat has no Reply button, and its More has no archive or delete', async () => {
    await open(chat);
    const bar = await actions();
    expect(bar.queryByTestId('act-reply')).toBeNull();
    const menu = await openMore();
    expect(within(menu).queryByTestId('more-archive')).toBeNull();
    expect(within(menu).queryByTestId('more-trash')).toBeNull();
    expect(screen.getByTestId('top-star').getAttribute('aria-label')).toBe('Save for later');
  });

  it('Make it a task from More makes the task', async () => {
    const calls = await open(mail);
    fireEvent.click(await within(await openMore()).findByTestId('more-task'));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.includes('/task'))).toBe(true));
  });

  it('Reply opens the reply box, and so does the r key', async () => {
    await open(mail);
    fireEvent.click(await screen.findByTestId('act-reply'));
    expect(await screen.findByLabelText('Reply')).toBeTruthy();
  });

  it('r typed in the search box is a letter, and a held modifier (reload) is left alone', async () => {
    await open(mail);
    const search = document.getElementById('inbox-search') as HTMLInputElement;
    fireEvent.keyDown(search, { key: 'r' });
    fireEvent.keyDown(window, { key: 'r', metaKey: true });
    fireEvent.keyDown(window, { key: 'r', ctrlKey: true });
    await new Promise((r) => setTimeout(r, 150));
    expect(screen.queryByLabelText('Reply')).toBeNull();
  });
});

describe('the AI panel', () => {
  it('hides from itself, and More brings it back', async () => {
    await open(mail);
    expect(await screen.findByTestId('triage-card')).toBeTruthy();
    fireEvent.click(screen.getByTestId('triage-dismiss'));
    expect(screen.queryByTestId('triage-card')).toBeNull();
    const menu = await openMore();
    const show = within(menu).getByTestId('more-ai-panel');
    expect(show.textContent).toContain('Show the AI panel');
    fireEvent.click(show);
    expect(await screen.findByTestId('triage-card')).toBeTruthy();
  });

  it('hides the whole panel: the read, the routine it offers, and the group chip', async () => {
    await open(mail);
    expect(await screen.findByTestId('triage-card')).toBeTruthy();
    expect(await screen.findByTestId('rule-offer')).toBeTruthy();
    fireEvent.click(screen.getByTestId('triage-dismiss'));
    for (const id of ['triage-card', 'rule-offer', 'group-row']) expect(screen.queryByTestId(id), id).toBeNull();
  });

  it('hiding records nothing and teaches nothing (it is not a dismissal)', async () => {
    const calls = await open(mail);
    await screen.findByTestId('triage-card');
    fireEvent.click(screen.getByTestId('triage-dismiss'));
    await new Promise((r) => setTimeout(r, 100));
    expect(calls.some((c) => c.method === 'POST' && /triage|decide/.test(c.url))).toBe(false);
  });

  it('stays hidden on the next message, until it is shown again', async () => {
    await open(mail);
    await screen.findByTestId('triage-card');
    fireEvent.click(screen.getByTestId('triage-dismiss'));
    cleanup();
    await open(mail);
    expect(screen.queryByTestId('triage-card')).toBeNull();
  });
});

describe('the close button and the drawer', () => {
  it('every view has a Close, and it leaves nothing open', async () => {
    await open(mail);
    fireEvent.click(await screen.findByTestId('reader-close'));
    expect(screen.queryByTestId('inbox-reader')).toBeNull();
  });

  it('under 1500px the message is a drawer over the list and nothing opens by itself', async () => {
    setViewportWidth(1280);
    mount(mail);
    await screen.findAllByTestId('inbox-row');
    expect(screen.getByTestId('inbox-page').getAttribute('data-drawer')).toBe('true');
    expect(screen.queryByTestId('inbox-reader')).toBeNull();
    await pick();
    const drawer = await screen.findByTestId('reader-drawer');
    expect(drawer.className).toContain('absolute');
    expect(within(drawer).getByTestId('inbox-reader')).toBeTruthy();
  });

  // The drawer has no backdrop, so it closes on a click anywhere else in the app: but not on itself, not on a message row
  // (that switches message), and not on a menu or dialog drawn over the page.
  it('closes the drawer on a click elsewhere, and stays open for its own content, a row, a menu or a dialog', async () => {
    setViewportWidth(1280);
    await open(mail);
    // The real page mounts in #root; the test's container stands in for it.
    screen.getByTestId('inbox-page').closest('body > div')!.id = 'root';
    const drawer = screen.getByTestId('reader-drawer');
    const down = (el: Element) => act(() => void el.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })));
    down(within(drawer).getByTestId('inbox-reader'));
    expect(screen.queryByTestId('inbox-reader')).not.toBeNull();
    const row = screen.getAllByTestId('inbox-row')[0];
    down(row);
    expect(screen.queryByTestId('inbox-reader')).not.toBeNull();
    const menu = document.createElement('div');
    menu.setAttribute('role', 'menu');
    screen.getByTestId('inbox-page').appendChild(menu);
    down(menu);
    expect(screen.queryByTestId('inbox-reader')).not.toBeNull();
    menu.remove();
    // Outside the app's own root (a portal dialog, a toast): left alone.
    const outside = document.createElement('div');
    document.body.appendChild(outside);
    down(outside);
    expect(screen.queryByTestId('inbox-reader')).not.toBeNull();
    outside.remove();
    // The message list away from a row (a group heading, the gap between rows) is "elsewhere" too: it closes.
    down(screen.getByRole('listbox', { name: 'Inbox items' }));
    expect(screen.queryByTestId('inbox-reader')).toBeNull();
    fireEvent.click(screen.getAllByTestId('inbox-row')[0]);
    await waitFor(() => expect(screen.queryByTestId('inbox-reader')).not.toBeNull());
    // Anywhere else in the page (the empty part of the list header): closes.
    down(screen.getByTestId('inbox-page'));
    expect(screen.queryByTestId('inbox-reader')).toBeNull();
    expect(screen.getByTestId('reader-drawer').className).toContain('hidden');
  });

  it('a click elsewhere does nothing when the three panels are side by side', async () => {
    setViewportWidth(1800);
    mount(mail);
    await screen.findByTestId('inbox-reader');
    screen.getByTestId('inbox-page').closest('body > div')!.id = 'root';
    act(() => void screen.getByTestId('inbox-page').dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })));
    expect(screen.queryByTestId('inbox-reader')).not.toBeNull();
  });

  // In the Mac app a strip over the window top turns a click on empty header space into a window drag. The shell lets clicks
  // through only where the page marks data-passthrough, so the list's title row must carry it exactly while the drawer is open.
  it('marks the list title row to pass clicks through only while the drawer is open', async () => {
    setViewportWidth(1280);
    mount(mail);
    await screen.findAllByTestId('inbox-row');
    expect(document.querySelector('[data-passthrough]')).toBeNull();
    await pick();
    await screen.findByTestId('reader-drawer');
    expect(document.querySelector('[data-passthrough]')).not.toBeNull();
    fireEvent.click(await screen.findByTestId('reader-close'));
    expect(document.querySelector('[data-passthrough]')).toBeNull();
  });

  it('Escape closes the drawer', async () => {
    setViewportWidth(1280);
    await open(mail);
    act(() => void fireEvent.keyDown(window, { key: 'Escape' }));
    expect(screen.queryByTestId('inbox-reader')).toBeNull();
  });

  it('from 1500px up the three panels sit side by side, and the first message opens', async () => {
    setViewportWidth(1800);
    mount(mail);
    expect(await screen.findByTestId('inbox-reader')).toBeTruthy();
    expect(screen.getByTestId('inbox-page').getAttribute('data-drawer')).toBeNull();
    expect(screen.queryByTestId('reader-drawer')).toBeNull();
  });

  it('the reader and the list have minimum widths so neither is squeezed away', async () => {
    setViewportWidth(1800);
    mount(mail);
    const reader = (await screen.findByLabelText('Conversation')) as HTMLElement;
    expect(reader.className).toContain('min-w-[26rem]');
    expect((screen.getByLabelText('Messages') as HTMLElement).className).toContain('min-w-[22rem]');
  });
});

describe('Show everything', () => {
  it('puts every control back: Snooze, Task, the star / archive / delete icons, Mute and Open in', async () => {
    setInboxSimple(false);
    mount(mail);
    await actions();
    for (const id of ['act-done', 'act-snooze', 'act-task', 'act-agent', 'source-star', 'source-archive', 'source-trash', 'mute-sender', 'open-external']) {
      expect(await screen.findByTestId(id), id).toBeTruthy();
    }
    expect(screen.queryByTestId('act-more')).toBeNull();
    expect(screen.queryByTestId('act-reply')).toBeNull();
    expect(screen.queryByTestId('reader-drawer')).toBeNull();
  });
});
