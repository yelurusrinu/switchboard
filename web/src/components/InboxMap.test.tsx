/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { mapOrder, nextOnMap, spacesToTree, where } from './InboxMap';
import type { InboxItem, InboxSpace } from '../lib/api';
import { setInboxSimple } from '../lib/inboxSimple';

// The Inbox as a map: List | Map in the header, spaces -> issues -> items
// waiting on you, urgent first; clicking an item reads it beside the map.

const now = new Date().toISOString();
const mailA: InboxItem = {
  id: 'gmail-a', source: 'gmail', title: 'RH1 kit error', summary: 'kit', sender: 'Priya Rao', priority: 'high', status: 'pending', read: false, sourceTime: now,
  fullContent: 'From: Priya <priya@example.com>\n\nThe kit fails for RH1.',
};
const mailB: InboxItem = {
  id: 'gmail-b', source: 'gmail', title: 'Offsite plan', summary: 'offsite', sender: 'Dan', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  fullContent: 'From: Dan <dan@example.com>\n\nThoughts on the offsite?',
};
const spaces: InboxSpace[] = [
  {
    name: 'Acme', waiting: 1, urgent: 1, total: 2, latest: now,
    issues: [
      { name: 'Onboarding kit', waiting: 1, urgent: 1, latest: now, items: [
        { id: 'gmail-a', source: 'gmail', title: 'RH1 kit error', sender: 'Priya Rao', ask: 'Fix the kit for RH1', urgency: 'high', waiting: true, unread: true, at: now },
        { id: 'gmail-old', source: 'gmail', title: 'Old kit thread', sender: 'Ops', waiting: false, unread: false, at: now },
      ] },
    ],
  },
  { name: 'Team', waiting: 1, urgent: 0, total: 1, latest: now, issues: [
    { name: 'Offsite', waiting: 1, urgent: 0, latest: now, items: [{ id: 'gmail-b', source: 'gmail', title: 'Offsite plan', sender: 'Dan', waiting: true, unread: true, at: now }] },
  ] },
  { name: 'Quiet', waiting: 0, urgent: 0, total: 1, latest: now, issues: [
    { name: 'Done thing', waiting: 0, urgent: 0, latest: now, items: [{ id: 'gmail-q', source: 'gmail', title: 'Old', sender: 'X', waiting: false, unread: false, at: now }] },
  ] },
  { name: 'Not sorted yet', waiting: 0, urgent: 0, total: 3, latest: now, issues: [] },
];

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => {
  localStorage.clear();
  setInboxSimple(false); // these cover the full layout; the simple one has its own tests (InboxSimple*.test.tsx)
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
});

function mount(sp: InboxSpace[] = spaces) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox'))
      return ok({ available: true, durable: true, items: [mailA, mailB], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@example.com' }] });
    if (url.endsWith('/inbox/spaces')) return ok({ spaces: sp, days: 30 });
    if (url.endsWith('/inbox/spaces/sort')) return ok({ filed: 3 });
    if (url.match(/\/inbox\/actions(\?|$)/)) return ok({ actions: [], suggestions: [], matching: [] });
    return ok({});
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  return calls;
}

describe('Inbox map', () => {
  it('reads the space and issue from a node id', () => {
    expect(where('space:Acme')).toEqual({ space: 'Acme', issue: '' });
    expect(where('issue:Acme\u0000Onboarding kit')).toEqual({ space: 'Acme', issue: 'Onboarding kit' });
  });

  it('renames a space by double-clicking it', async () => {
    localStorage.setItem('inbox.layout', 'map');
    const calls = mount();
    const map = await screen.findByTestId('inbox-map');
    fireEvent.doubleClick(await within(map).findByText('Acme'));
    const input = await within(map).findByTestId('map-rename-input');
    fireEvent.change(input, { target: { value: 'Acme Bank' } });
    fireEvent.blur(input);
    await waitFor(() => expect(calls.find((c) => c.url.endsWith('/inbox/spaces/rename'))?.body).toBe(JSON.stringify({ space: 'Acme', issue: '', name: 'Acme Bank' })));
    // Esc leaves it as it was.
    fireEvent.doubleClick(within(map).getByText('Team'));
    const again = await within(map).findByTestId('map-rename-input');
    fireEvent.change(again, { target: { value: 'Nope' } });
    fireEvent.keyDown(again, { key: 'Escape' });
    expect(calls.filter((c) => c.url.endsWith('/inbox/spaces/rename'))).toHaveLength(1);
  });

  it('renames from the pencil, with no +/- button, and a double-click does not fold', async () => {
    localStorage.setItem('inbox.layout', 'map');
    const calls = mount();
    const map = await screen.findByTestId('inbox-map');
    await within(map).findByText('Acme');
    // The +/- is gone; a group shows folded or open as a mark, not a button.
    expect(within(map).queryByTestId('map-toggle')).toBeNull();
    const acme = within(map).getByText('Acme').closest('[data-testid=map-node]') as HTMLElement;
    const state = () => acme.querySelector('[data-testid=map-fold-state]')!.getAttribute('data-folded');
    const was = state();
    // The pencil renames without touching the fold.
    fireEvent.click(within(acme).getByTestId('map-rename'));
    const input = await within(map).findByTestId('map-rename-input');
    expect(state()).toBe(was);
    fireEvent.change(input, { target: { value: 'Acme Corp' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    fireEvent.blur(input);
    await waitFor(() => expect(calls.find((c) => c.url.endsWith('/inbox/spaces/rename'))?.body).toBe(JSON.stringify({ space: 'Acme', issue: '', name: 'Acme Corp' })));
    // A double-click renames and never folds (the fold waits out the second click).
    fireEvent.click(acme);
    fireEvent.doubleClick(acme);
    await within(map).findByTestId('map-rename-input');
    await new Promise((r) => setTimeout(r, 320));
    expect(state()).toBe(was);
  });

  it('a single click on a group still folds it, after the double-click window', async () => {
    localStorage.setItem('inbox.layout', 'map');
    mount();
    const map = await screen.findByTestId('inbox-map');
    const acme = (await within(map).findByText('Acme')).closest('[data-testid=map-node]') as HTMLElement;
    const state = () => acme.querySelector('[data-testid=map-fold-state]')!.getAttribute('data-folded');
    const was = state();
    fireEvent.click(acme);
    expect(state()).toBe(was);
    await waitFor(() => expect(state()).not.toBe(was), { timeout: 1000 });
  });

  it('builds space -> issue -> waiting items, hiding quiet branches unless done is shown', () => {
    const t = spacesToTree(spaces);
    expect(t.badge).toBe(2);
    expect(t.children!.map((c) => c.label)).toEqual(['Acme', 'Team']);
    const acme = t.children![0];
    expect(acme.tone).toBe('danger');
    expect(acme.children![0].children!.map((c) => c.label)).toEqual(['Fix the kit for RH1']);
    expect(acme.children![0].children![0].detail).toBe('Priya · RH1 kit error');
    const all = spacesToTree(spaces, true);
    expect(all.children!.map((c) => c.label)).toContain('Quiet');
    expect(all.children![0].children![0].children).toHaveLength(2);
    // Each message shows where it came from.
    expect(acme.children![0].children![0].icon).toBeTruthy();
  });

  it('switches List | Map, remembers it, opens an item beside the map, and closes back to the whole map', async () => {
    mount();
    await screen.findAllByText('RH1 kit error');
    fireEvent.click(screen.getByTestId('layout-map'));
    const map = await screen.findByTestId('inbox-map');
    expect(localStorage.getItem('inbox.layout')).toBe('map');
    // The whole map, nothing open yet.
    expect(screen.getByLabelText('Conversation').className).toContain('hidden');
    const issue = await within(map).findByText('Onboarding kit');
    expect(within(map).queryByText('Fix the kit for RH1')).toBeNull();
    // Unfold the issue to see its messages.
    fireEvent.click(issue);
    const node = await within(map).findByText('Fix the kit for RH1');
    expect(within(map).getByText('Acme')).toBeTruthy();
    expect(within(map).queryByText('Quiet')).toBeNull();
    fireEvent.click(node);
    await waitFor(() => expect(screen.getByLabelText('Conversation').className).not.toContain('hidden'));
    expect(await screen.findByText(/The kit fails for RH1/)).toBeTruthy();
    fireEvent.click(screen.getByTestId('map-close-reader'));
    await waitFor(() => expect(screen.getByLabelText('Conversation').className).toContain('hidden'));
    // Back to the list.
    fireEvent.click(screen.getByTestId('layout-list'));
    expect(screen.queryByTestId('inbox-map')).toBeNull();
    expect(localStorage.getItem('inbox.layout')).toBe('list');
  });

  it('Done on the map opens the next message in the same sub-group', async () => {
    const two: InboxSpace[] = [{ ...spaces[0], waiting: 2, issues: [{ ...spaces[0].issues[0], waiting: 2, items: [
      { id: 'gmail-a', source: 'gmail', title: 'RH1 kit error', sender: 'Priya Rao', ask: 'Fix the kit for RH1', urgency: 'high', waiting: true, unread: true, at: now },
      { id: 'gmail-b', source: 'gmail', title: 'Offsite plan', sender: 'Dan', ask: 'Plan the offsite', waiting: true, unread: true, at: now },
    ] }] }, ...spaces.slice(1)];
    localStorage.setItem('inbox.layout', 'map');
    mount(two);
    const map = await screen.findByTestId('inbox-map');
    fireEvent.click(await within(map).findByText('Onboarding kit'));
    fireEvent.click(await within(map).findByText('Fix the kit for RH1'));
    expect(await screen.findByText(/The kit fails for RH1/)).toBeTruthy();
    fireEvent.keyDown(window, { key: 'e' });
    expect(await screen.findByText(/Thoughts on the offsite/)).toBeTruthy();
  });

  it('⌘-click picks messages or a whole sub-group on the map, with the bulk bar', async () => {
    localStorage.setItem('inbox.layout', 'map');
    const calls = mount();
    const map = await screen.findByTestId('inbox-map');
    expect(screen.getByTestId('map-pick-hint')).toBeTruthy();
    fireEvent.click(await within(map).findByText('Onboarding kit'), { metaKey: true });
    expect(screen.getByTestId('bulk-bar').textContent).toContain('1 selected');
    // ⌘-click it again: unpicked.
    fireEvent.click(within(map).getByText('Onboarding kit'), { metaKey: true });
    expect(screen.queryByTestId('bulk-bar')).toBeNull();
    // Pick a whole group, then Done them all.
    fireEvent.click(within(map).getByText('Team'), { metaKey: true });
    fireEvent.click(within(map).getByText('Acme'), { metaKey: true });
    expect(screen.getByTestId('bulk-bar').textContent).toContain('2 selected');
    fireEvent.click(within(screen.getByTestId('bulk-bar')).getByTitle('Done (e)'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/done') && c.method === 'POST')).toBe(true));
  });

  it('a tick box on a group picks all of it; Done and Tasks act on them', async () => {
    localStorage.setItem('inbox.layout', 'map');
    const calls = mount();
    const map = await screen.findByTestId('inbox-map');
    await within(map).findByText('Acme');
    // Tick the Acme group: its waiting message is picked.
    fireEvent.click(within(map).getByRole('checkbox', { name: 'Pick Acme' }));
    expect(screen.getByTestId('bulk-bar').textContent).toContain('1 selected');
    expect(within(map).getByRole('checkbox', { name: 'Unpick Acme' }).getAttribute('aria-checked')).toBe('true');
    // And Team: two picked. Make tasks from them.
    fireEvent.click(within(map).getByRole('checkbox', { name: 'Pick Team' }));
    expect(screen.getByTestId('bulk-bar').textContent).toContain('2 selected');
    fireEvent.click(within(screen.getByTestId('bulk-bar')).getByTitle('Make a task from each'));
    await waitFor(() => expect(calls.filter((c) => c.method === 'POST' && /\/inbox\/items\/gmail-[ab]\/task$/.test(c.url)).map((c) => c.url.split('/').at(-2)).sort()).toEqual(['gmail-a', 'gmail-b']));
    // Pick again and mark them done.
    fireEvent.click(within(map).getByRole('checkbox', { name: 'Pick Acme' }));
    fireEvent.click(within(map).getByRole('checkbox', { name: 'Pick Team' }));
    fireEvent.click(within(screen.getByTestId('bulk-bar')).getByTitle('Done (e)'));
    await waitFor(() => {
      const d = calls.find((c) => c.url.endsWith('/inbox/done') && c.method === 'POST');
      expect(d && JSON.parse(d.body!).ids.sort()).toEqual(['gmail-a', 'gmail-b']);
    });
  });

  it('m steps list, grouped, map and back; Sort files what is not sorted yet', async () => {
    const calls = mount();
    await screen.findAllByText('RH1 kit error');
    // The first press is the grouped list; the second is the map.
    fireEvent.keyDown(window, { key: 'm' });
    await waitFor(() => expect(localStorage.getItem('inbox.layout')).toBe('grouped'));
    expect(screen.queryByTestId('inbox-map')).toBeNull();
    fireEvent.keyDown(window, { key: 'm' });
    await screen.findByTestId('inbox-map');
    fireEvent.click(await screen.findByTestId('map-sort'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/spaces/sort') && c.method === 'POST')).toBe(true));
    fireEvent.click(screen.getByTestId('map-show-done'));
    expect(await within(screen.getByTestId('inbox-map')).findByText('Quiet')).toBeTruthy();
    fireEvent.keyDown(window, { key: 'm' });
    await waitFor(() => expect(screen.queryByTestId('inbox-map')).toBeNull());
  });
});

describe('map order and next', () => {
  const sp: InboxSpace[] = [
    { name: 'A', waiting: 3, urgent: 0, total: 3, latest: now, issues: [
      { name: 'a1', waiting: 2, urgent: 0, latest: now, items: [
        { id: 'm1', source: 'gmail', title: '', sender: '', waiting: true, unread: true, at: now },
        { id: 'm2', source: 'gmail', title: '', sender: '', waiting: true, unread: true, at: now },
        { id: 'done', source: 'gmail', title: '', sender: '', waiting: false, unread: false, at: now },
      ] },
      { name: 'a2', waiting: 1, urgent: 0, latest: now, items: [{ id: 'm3', source: 'gmail', title: '', sender: '', waiting: true, unread: true, at: now }] },
    ] },
    { name: 'B', waiting: 1, urgent: 0, total: 1, latest: now, issues: [
      { name: 'b1', waiting: 1, urgent: 0, latest: now, items: [{ id: 'm4', source: 'gmail', title: '', sender: '', waiting: true, unread: true, at: now }] },
    ] },
  ];
  const order = mapOrder(sp);
  it('walks waiting messages in map order', () => {
    expect(order.map((o) => o.id)).toEqual(['m1', 'm2', 'm3', 'm4']);
  });
  it('stays in the sub-group, then the group, then moves on', () => {
    expect(nextOnMap(order, 'm1')).toBe('m2'); // same sub-group
    expect(nextOnMap(order, 'm2')).toBe('m1'); // last in its sub-group: the one before in it
    expect(nextOnMap(order, 'm3')).toBe('m2'); // sub-group empty: the nearest in the same group
    expect(nextOnMap(order, 'm4')).toBe('m3'); // last group, nothing after: the one before
    expect(nextOnMap([{ id: 'x', space: 'S', issue: 'i' }], 'x')).toBeNull();
  });
});

describe('map search', () => {
  it('opens every group and small sub-group when filtered', async () => {
    const { InboxMap } = await import('./InboxMap');
    const { render, screen } = await import('@testing-library/react');
    const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query');
    const mk = (id: string, space: string, issue: string) =>
      ({ id, source: 'gmail', title: id, summary: '', sender: 'A', status: 'pending', read: false, sourceTime: '2026-10-14T10:00:00Z', space: { itemId: id, space, issue } }) as import('../lib/api').InboxItem;
    render(
      <QueryClientProvider client={new QueryClient()}>
        <InboxMap items={[mk('a', 'Infosec', 'Audit'), mk('b', 'Infosec', 'Audit'), mk('c', 'HDFC', 'BGV')]} filtered search="infosec" title="Waiting on you" showDone={false} onShowDone={() => {}} onOpen={() => {}} />
      </QueryClientProvider>,
    );
    // Groups, sub-groups and the messages under them all show (no folding).
    const nodes = await screen.findAllByTestId('map-node');
    expect(nodes.filter((n) => n.dataset.nodeId?.startsWith('item:')).length).toBe(3);
  });
});

// The tabs, the search and Focus are the same in every layout of the center panel: the list, the grouped list and the map.
describe('The center panel is the same in every layout', () => {
  const names = (el: HTMLElement) => within(el).getAllByRole('tab').map((t) => t.textContent);

  for (const layout of ['list', 'grouped', 'map'] as const) {
    it(`${layout}: shows the tabs, the search box and Focus, and no select-all row`, async () => {
      localStorage.setItem('inbox.layout', layout);
      mount();
      const tabs = await screen.findByRole('tablist', { name: 'Split' });
      expect(names(tabs).map((t) => t!.replace(/\d+$/, ''))).toEqual(['All', 'You', 'Mentions', 'Other']);
      expect(screen.getByLabelText('Search the inbox')).toBeTruthy();
      expect(await screen.findByTestId('focus-start')).toBeTruthy();
      // The row for a "select all" box is gone: nothing is picked, so nothing for it to show.
      expect(screen.queryByTestId('pick-all')).toBeNull();
      expect(screen.queryByTestId('bulk-bar')).toBeNull();
    });
  }

  it('on the map a tab narrows what the map draws, and Focus can be turned on from it', async () => {
    localStorage.setItem('inbox.layout', 'map');
    // One message spoken to you by name, one not.
    // The map draws the visible messages under the group each one is filed in.
    const you = { ...mailA, addressed: true, space: { itemId: 'gmail-a', space: 'Acme', issue: 'Onboarding kit' } };
    const other = { ...mailB, space: { itemId: 'gmail-b', space: 'Team', issue: 'Offsite' } };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [you, other], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@example.com' }] });
      if (url.endsWith('/inbox/spaces')) return ok({ spaces, days: 30 });
      if (url.match(/\/inbox\/actions(\?|$)/)) return ok({ actions: [], suggestions: [], matching: [] });
      return ok({});
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const map = await screen.findByTestId('inbox-map');
    await within(map).findByText('Acme');
    expect(within(map).queryByText('Team')).not.toBeNull(); // All: both groups
    fireEvent.click(screen.getByTestId('split-you'));
    await waitFor(() => expect(within(screen.getByTestId('inbox-map')).queryByText('Team')).toBeNull());
    expect(within(screen.getByTestId('inbox-map')).queryByText('Acme')).not.toBeNull(); // only what is addressed to you
    fireEvent.click(screen.getByTestId('split-all'));
    await waitFor(() => expect(within(screen.getByTestId('inbox-map')).queryByText('Team')).not.toBeNull());
    // Focus: the same button as in the list. Choosing a time turns it on, and the map shows the Focus bar.
    fireEvent.click(screen.getByTestId('focus-start'));
    fireEvent.click(within(await screen.findByTestId('focus-options')).getByText('1 hour'));
    expect(await screen.findByTestId('focus-on')).toBeTruthy();
    expect(screen.queryByTestId('focus-start')).toBeNull(); // replaced by the bar while it is on
  });
});
