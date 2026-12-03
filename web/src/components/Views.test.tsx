/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ViewRecipe, scheduleWords, statusLine } from './ViewRecipe';
import { ViewPage, linkItems, openItemLink } from './Views';
import { PinPanel } from './PinPanel';
import type { Doc, View } from '../lib/api';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const now = new Date().toISOString();
const doc: Doc = { id: 'd1', title: 'My pipeline', kind: 'markdown', content: '# Accounts\n- Acme', version: 2, by: 'agent', shared: false, createdAt: now, updatedAt: now };
const sources = ['github', 'mail', 'meetings', 'calendar', 'tasks', 'tickets', 'chat'].map((id) => ({ id, label: { mail: 'Email (Gmail, Outlook)', chat: 'Slack and Teams', github: 'GitHub', tickets: 'Support tickets', meetings: 'Meeting recordings and notes', calendar: 'Your calendar', tasks: 'Your tasks' }[id]! }));
const baseView: View = { id: 'v1', docId: 'd1', title: 'My pipeline', brief: 'Show my accounts', sources: ['mail'], position: 1, schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1, refreshing: false, createdAt: now, version: 2 };
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;

type Call = { url: string; method: string; body?: string };
function stub(opts: { views?: View[]; onSave?: (b: Record<string, unknown>) => View; refreshing?: () => boolean; doc?: Doc } = {}) {
  const calls: Call[] = [];
  let views = opts.views ?? [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body as string | undefined });
    const ok = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
    if (url.endsWith('/views') && method === 'GET') return ok({ views: views.map((v) => ({ ...v, refreshing: opts.refreshing ? opts.refreshing() : v.refreshing })), sources });
    if (url.endsWith('/views') && method === 'PUT') {
      const b = JSON.parse(String(init?.body));
      const saved = opts.onSave ? opts.onSave(b) : { ...baseView, ...b, id: 'v1', sources: b.sources };
      views = [saved];
      return ok({ view: saved });
    }
    // As the real server does: once asked, the view reads as refreshing until the pet finishes.
    if (url.includes('/views/') && url.endsWith('/refresh')) { views = views.map((v) => ({ ...v, refreshing: true })); return ok({ view: { ...baseView, refreshing: true } }, 202); }
    if (url.includes('/views/') && method === 'DELETE') { views = []; return ok({ deleted: true }); }
    if (url.includes('/docs/d1')) return ok(opts.doc ?? doc);
    return ok({});
  }));
  return calls;
}
const sent = (calls: Call[], method: string, suffix: string) => calls.filter((c) => c.method === method && c.url.endsWith(suffix)).map((c) => JSON.parse(c.body ?? '{}'));

describe('Words for a schedule and for the last refresh', () => {
  it('says each schedule plainly', () => {
    expect(scheduleWords({ schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1 })).toContain('Manual');
    expect(scheduleWords({ schedule: 'daily', atTime: '07:30', dayOfWeek: 1, dayOfMonth: 1 })).toBe('Every day at 07:30');
    expect(scheduleWords({ schedule: 'weekly', atTime: '09:00', dayOfWeek: 0, dayOfMonth: 1 })).toBe('Every Sunday at 09:00');
    expect(scheduleWords({ schedule: 'weekly', atTime: '09:00', dayOfWeek: 4, dayOfMonth: 1 })).toBe('Every Thursday at 09:00');
    for (const [d, w] of [[1, '1st'], [2, '2nd'], [3, '3rd'], [4, '4th'], [11, '11th'], [12, '12th'], [13, '13th'], [21, '21st'], [22, '22nd'], [31, '31st']] as const) {
      expect(scheduleWords({ schedule: 'monthly', atTime: '09:00', dayOfWeek: 1, dayOfMonth: d })).toBe(`On the ${w} of each month at 09:00`);
    }
  });
  it('says what the last refresh did', () => {
    expect(statusLine({ ...baseView })).toBe('Not refreshed yet');
    expect(statusLine({ ...baseView, refreshing: true })).toBe('Refreshing…');
    const at = new Date(Date.now() - 5 * 60_000).toISOString();
    expect(statusLine({ ...baseView, lastRunAt: at, lastStatus: 'ok', lastNote: 'Updated to version 3.' })).toBe('Updated 5 min ago. Updated to version 3.');
    expect(statusLine({ ...baseView, lastRunAt: at, lastStatus: 'unchanged' })).toBe('Checked 5 min ago: nothing new');
    expect(statusLine({ ...baseView, lastRunAt: at, lastStatus: 'failed', lastNote: 'pet unavailable' })).toBe('Last refresh failed 5 min ago: pet unavailable');
  });
});

describe('The recipe: what it is for, what it may read, when it refreshes', () => {
  it('starts manual, needs a brief, and sends exactly what was chosen', async () => {
    const calls = stub();
    const done = vi.fn();
    render(wrap(<ViewRecipe doc={doc} onDone={done} />));
    await screen.findByTestId('view-source-mail');
    const save = () => screen.getByTestId('view-save') as HTMLButtonElement;
    expect(save().disabled).toBe(true); // no brief
    expect(screen.getByTestId('view-schedule-words').textContent).toContain('Manual');
    expect(screen.queryByTestId('view-schedule-time')).toBeNull(); // manual: no time to pick
    fireEvent.change(screen.getByTestId('view-brief'), { target: { value: '  Each account and what to say next  ' } });
    expect(save().disabled).toBe(false);
    // Sources start with the four a person usually wants; toggling changes them.
    expect((screen.getByTestId('view-source-mail').getAttribute('aria-checked'))).toBe('true');
    expect(screen.getByTestId('view-source-github').getAttribute('aria-checked')).toBe('false');
    fireEvent.click(screen.getByTestId('view-source-github'));
    fireEvent.click(screen.getByTestId('view-source-calendar'));
    fireEvent.click(save());
    await waitFor(() => expect(done).toHaveBeenCalled());
    expect(sent(calls, 'PUT', '/views')[0]).toEqual({ docId: 'd1', brief: 'Each account and what to say next', sources: ['mail', 'meetings', 'tasks', 'github'], schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1 });
  });

  it('shows only the fields a schedule needs: a time for daily, plus a weekday for weekly, plus a day for monthly', async () => {
    stub();
    render(wrap(<ViewRecipe doc={doc} onDone={() => {}} />));
    await screen.findByTestId('view-source-mail');
    const kind = screen.getByTestId('view-schedule-kind');
    fireEvent.change(kind, { target: { value: 'daily' } });
    expect(screen.getByTestId('view-schedule-time')).toBeTruthy();
    expect(screen.queryByTestId('view-schedule-dow')).toBeNull();
    expect(screen.queryByTestId('view-schedule-dom')).toBeNull();
    fireEvent.change(kind, { target: { value: 'weekly' } });
    expect(screen.getByTestId('view-schedule-dow')).toBeTruthy();
    expect(screen.queryByTestId('view-schedule-dom')).toBeNull();
    fireEvent.change(kind, { target: { value: 'monthly' } });
    expect(screen.getByTestId('view-schedule-dom')).toBeTruthy();
    expect(screen.queryByTestId('view-schedule-dow')).toBeNull();
    // The sentence under it follows the choices, and says it only runs while Switchboard is open and costs nothing when nothing is new.
    fireEvent.change(screen.getByTestId('view-schedule-dom'), { target: { value: '15' } });
    fireEvent.change(screen.getByTestId('view-schedule-time'), { target: { value: '18:45' } });
    expect(screen.getByTestId('view-schedule-words').textContent).toContain('On the 15th of each month at 18:45');
    expect(screen.getByTestId('view-schedule-words').textContent).toContain('costs nothing');
  });

  it('sends a weekly schedule with its weekday and time, and a monthly one with its day', async () => {
    const calls = stub();
    const { unmount } = render(wrap(<ViewRecipe doc={doc} onDone={() => {}} />));
    await screen.findByTestId('view-source-mail');
    fireEvent.change(screen.getByTestId('view-brief'), { target: { value: 'weekly review' } });
    fireEvent.change(screen.getByTestId('view-schedule-kind'), { target: { value: 'weekly' } });
    fireEvent.change(screen.getByTestId('view-schedule-dow'), { target: { value: '5' } });
    fireEvent.change(screen.getByTestId('view-schedule-time'), { target: { value: '16:30' } });
    fireEvent.click(screen.getByTestId('view-save'));
    await waitFor(() => expect(sent(calls, 'PUT', '/views')).toHaveLength(1));
    expect(sent(calls, 'PUT', '/views')[0]).toMatchObject({ schedule: 'weekly', dayOfWeek: 5, atTime: '16:30' });
    unmount();
    render(wrap(<ViewRecipe doc={doc} onDone={() => {}} />));
    await screen.findByTestId('view-source-mail');
    fireEvent.change(screen.getByTestId('view-brief'), { target: { value: 'monthly review' } });
    fireEvent.change(screen.getByTestId('view-schedule-kind'), { target: { value: 'monthly' } });
    fireEvent.change(screen.getByTestId('view-schedule-dom'), { target: { value: '31' } });
    fireEvent.click(screen.getByTestId('view-save'));
    await waitFor(() => expect(sent(calls, 'PUT', '/views')).toHaveLength(2));
    expect(sent(calls, 'PUT', '/views')[1]).toMatchObject({ schedule: 'monthly', dayOfMonth: 31 });
    // Out-of-range days are clamped, not sent.
    fireEvent.change(screen.getByTestId('view-schedule-dom'), { target: { value: '99' } });
    expect((screen.getByTestId('view-schedule-dom') as HTMLInputElement).value).toBe('31');
  });

  it("editing starts from what the view already says, and shows the server's refusal", async () => {
    stub({ onSave: () => { throw new Error('unused'); } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/views') && init?.method === 'PUT') return new Response(JSON.stringify({ error: { message: 'That is not something a view can read: bank' } }), { status: 400 });
      return new Response(JSON.stringify({ views: [], sources }), { status: 200 });
    }));
    const v: View = { ...baseView, schedule: 'weekly', dayOfWeek: 3, atTime: '08:15', sources: ['tasks', 'calendar'], brief: 'Wednesday prep' };
    render(wrap(<ViewRecipe doc={doc} view={v} onDone={() => {}} />));
    await screen.findByTestId('view-source-mail');
    expect((screen.getByTestId('view-brief') as HTMLTextAreaElement).value).toBe('Wednesday prep');
    expect((screen.getByTestId('view-schedule-kind') as HTMLSelectElement).value).toBe('weekly');
    expect((screen.getByTestId('view-schedule-dow') as HTMLSelectElement).value).toBe('3');
    expect((screen.getByTestId('view-schedule-time') as HTMLInputElement).value).toBe('08:15');
    expect(screen.getByTestId('view-source-tasks').getAttribute('aria-checked')).toBe('true');
    expect(screen.getByTestId('view-source-mail').getAttribute('aria-checked')).toBe('false');
    expect(screen.getByTestId('view-save').textContent).toBe('Save changes');
    fireEvent.click(screen.getByTestId('view-save'));
    expect((await screen.findByTestId('view-error')).textContent).toContain('bank');
  });
});

describe('Pin to Inbox, from any doc', () => {
  it('offers Pin, pins with the recipe, and then says it is pinned with a way to open it', async () => {
    const calls = stub();
    const opened: string[] = [];
    render(wrap(<PinPanel doc={doc} onOpenView={(id) => opened.push(id)} />));
    fireEvent.click(await screen.findByTestId('pin-start'));
    fireEvent.change(await screen.findByTestId('view-brief'), { target: { value: 'my pipeline' } });
    fireEvent.click(screen.getByTestId('view-save'));
    await waitFor(() => expect(opened).toEqual(['v1']));
    expect(sent(calls, 'PUT', '/views')[0]).toMatchObject({ docId: 'd1', brief: 'my pipeline' });
    await waitFor(() => expect(screen.queryByTestId('view-recipe')).toBeNull());
  });
  it('a doc already pinned says so and opens its view; it cannot be pinned twice', async () => {
    stub({ views: [baseView] });
    const opened: string[] = [];
    render(wrap(<PinPanel doc={doc} onOpenView={(id) => opened.push(id)} />));
    expect((await screen.findByTestId('pin-panel')).textContent).toContain('Pinned to the Inbox');
    expect(screen.queryByTestId('pin-start')).toBeNull();
    fireEvent.click(screen.getByTestId('pin-open'));
    expect(opened).toEqual(['v1']);
  });
});

describe('An older server, or a failure, never takes a page down', () => {
  it('the Pin panel on a doc shows nothing, not a crash, when the views answer is missing or an error', async () => {
    for (const answer of [() => new Response('{}', { status: 200 }), () => new Response('{"views":null}', { status: 200 }), () => new Response('{"error":{"message":"nope"}}', { status: 404 })]) {
      vi.stubGlobal('fetch', vi.fn(async () => answer()));
      const { unmount } = render(wrap(<><PinPanel doc={doc} /><p data-testid="rest">the rest of the page</p></>));
      expect(await screen.findByTestId('rest')).toBeTruthy();
      await waitFor(() => expect(screen.queryByTestId('pin-panel')).toBeNull());
      unmount();
    }
  });
  it('a view page with a broken list says the view is gone instead of crashing', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 200 })));
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    expect((await screen.findByTestId('view-missing')).textContent).toContain('not here any more');
  });
});

describe('Links from a view to its messages', () => {
  it('rewrites the pet\'s message links so they survive, and only those', () => {
    expect(linkItems('- [Kit](dispatch:item/gmail-thread-1) waited\n- [Site](https://example.com) and [x](dispatch:item/outlook-conv-A=~2)')).toBe('- [Kit](#item:gmail-thread-1) waited\n- [Site](https://example.com) and [x](#item:outlook-conv-A%3D~2)');
    expect(linkItems('no links here')).toBe('no links here');
    expect(linkItems('(dispatch:item/)')).toBe('(dispatch:item/)'); // nothing to open
  });

  it('clicking a message link in a view opens that message in a drawer; other links and clicks are left alone', async () => {
    const opened: string[] = [];
    stub({ views: [baseView] });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/views') && (init?.method ?? 'GET') === 'GET') return ok({ views: [baseView], sources });
      return ok({ ...doc, content: '# Waiting\n- [Kit error](dispatch:item/gmail-thread-1) from Priya\n- [Docs](https://example.com/page)' });
    }));
    render(wrap(<ViewPage id="v1" onClose={() => {}} onOpenItem={(id) => opened.push(id)} />));
    const link = await screen.findByText('Kit error');
    expect(link.closest('a')?.getAttribute('href')).toBe('#item:gmail-thread-1');
    fireEvent.click(link);
    // It opens in the drawer beside the page; nothing is taken out of the view until "Open in Inbox" is pressed.
    expect((await screen.findByTestId('item-peek')).getAttribute('data-item')).toBe('gmail-thread-1');
    expect(opened).toEqual([]);
    // An ordinary link is not taken over.
    const ext = screen.getByText('Docs').closest('a')!;
    // jsdom cannot follow an external link: cancel it after our handler has had its say, and see whether WE cancelled it first.
    const evt = new MouseEvent('click', { bubbles: true, cancelable: true });
    let preventedByUs = false;
    ext.parentElement!.addEventListener('click', (e) => { preventedByUs = e.defaultPrevented; e.preventDefault(); }, { once: true });
    ext.dispatchEvent(evt);
    expect(preventedByUs).toBe(false);
    expect(opened).toEqual([]);
    // A click on plain text does nothing.
    fireEvent.click(screen.getByText(/from Priya/));
    expect(opened).toEqual([]);
  });

  it('the link is not followed (no jump to a #hash), and an id with = and ~ (Outlook ones) arrives whole', async () => {
    const opened: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/views') && (init?.method ?? 'GET') === 'GET') return ok({ views: [baseView], sources });
      return ok({ ...doc, content: '- [Notice](dispatch:item/outlook-conv-AAQk0=~2) waited' });
    }));
    render(wrap(<ViewPage id="v1" onClose={() => {}} onOpenItem={(id) => opened.push(id)} />));
    const a = (await screen.findByText('Notice')).closest('a')!;
    const evt = new MouseEvent('click', { bubbles: true, cancelable: true });
    a.dispatchEvent(evt);
    expect(evt.defaultPrevented).toBe(true); // we took it: the page does not jump to #item:...
    expect((await screen.findByTestId('item-peek')).getAttribute('data-item')).toBe('outlook-conv-AAQk0=~2');
    expect(opened).toEqual([]);
  });

  it('openItemLink ignores a target with no link', () => {
    const open = vi.fn();
    openItemLink({ target: document.createElement('span'), preventDefault: () => {} } as unknown as React.MouseEvent, open);
    expect(open).not.toHaveBeenCalled();
  });
});

describe('A view open in the Inbox', () => {
  it('shows the doc, the status, a Refresh that runs in the background, and the schedule in words', async () => {
    const at = new Date(Date.now() - 60 * 60_000).toISOString();
    const calls = stub({ views: [{ ...baseView, schedule: 'daily', atTime: '07:00', lastRunAt: at, lastStatus: 'ok', lastNote: 'Updated to version 2.', nextRunAt: new Date(Date.now() + 3_600_000).toISOString() }] });
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    expect(await screen.findByText('Acme')).toBeTruthy(); // the doc's own text
    const status = screen.getByTestId('view-status');
    expect(status.textContent).toContain('Updated 1 h ago');
    expect(status.textContent).toContain('Every day at 07:00');
    expect(status.getAttribute('data-state')).toBe('ok');
    fireEvent.click(screen.getByTestId('view-refresh'));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/views/v1/refresh'))).toBe(true));
    // It does not wait for the model: the button goes to "Refreshing" and cannot be pressed twice.
    await waitFor(() => expect((screen.getByTestId('view-refresh') as HTMLButtonElement).disabled).toBe(true));
    expect(screen.getByTestId('view-refresh').textContent).toContain('Refreshing');
    fireEvent.click(screen.getByTestId('view-refresh'));
    expect(calls.filter((c) => c.method === 'POST' && c.url.endsWith('/refresh'))).toHaveLength(1);
  });

  it('a slow answer to Refresh cannot be pressed again while it is in flight', async () => {
    let release: () => void = () => {};
    const gate = new Promise<void>((r) => (release = r));
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const ok = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
      if (url.endsWith('/refresh')) { calls.push(url); await gate; return ok({ view: { ...baseView, refreshing: true } }, 202); }
      if (url.endsWith('/views') && (init?.method ?? 'GET') === 'GET') return ok({ views: [baseView], sources });
      return ok(doc);
    }));
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    const button = await screen.findByTestId('view-refresh');
    fireEvent.click(button);
    await waitFor(() => expect((screen.getByTestId('view-refresh') as HTMLButtonElement).disabled).toBe(true));
    fireEvent.click(screen.getByTestId('view-refresh'));
    expect(calls).toHaveLength(1);
    release();
  });

  it('while it refreshes the list is read again by itself, and the new text shows when it ends', async () => {
    let busy = true;
    let text = '# Accounts\n- Acme';
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/views') && (init?.method ?? 'GET') === 'GET') return ok({ views: [{ ...baseView, refreshing: busy, lastStatus: busy ? undefined : 'ok', lastRunAt: busy ? undefined : new Date().toISOString() }], sources });
      if (url.includes('/docs/d1')) return ok({ ...doc, content: text });
      return ok({});
    }));
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      render(wrap(<ViewPage id="v1" onClose={() => {}} />));
      expect(await screen.findByText('Acme')).toBeTruthy();
      expect(screen.getByTestId('view-status').getAttribute('data-state')).toBe('refreshing');
      busy = false;
      text = '# Accounts\n- Globex is new';
      await vi.advanceTimersByTimeAsync(2500);
      await waitFor(() => expect(screen.getByTestId('view-status').getAttribute('data-state')).toBe('ok'));
      expect(await screen.findByText('Globex is new')).toBeTruthy();
    } finally {
      vi.useRealTimers();
    }
  });

  it('a failed or unchanged refresh says so, and a refused refresh shows why', async () => {
    const at = new Date().toISOString();
    stub({ views: [{ ...baseView, lastRunAt: at, lastStatus: 'failed', lastNote: 'pet unavailable' }] });
    const { unmount } = render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    expect((await screen.findByTestId('view-status')).textContent).toContain('failed just now: pet unavailable');
    unmount();
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/refresh')) return new Response(JSON.stringify({ error: { message: 'AI is switched off for every account this view reads.' } }), { status: 403 });
      if (url.endsWith('/views')) return new Response(JSON.stringify({ views: [{ ...baseView, lastRunAt: at, lastStatus: 'unchanged' }], sources }), { status: 200 });
      return new Response(JSON.stringify(doc), { status: 200 });
    }));
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    expect((await screen.findByTestId('view-status')).textContent).toContain('nothing new');
    fireEvent.click(screen.getByTestId('view-refresh'));
    expect((await screen.findByTestId('view-refresh-error')).textContent).toContain('AI is switched off');
  });

  it('Settings opens the recipe', async () => {
    stub({ views: [baseView] });
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    await screen.findByTestId('view-page');
    fireEvent.click(screen.getByTestId('view-edit'));
    expect(await screen.findByTestId('view-sources')).toBeTruthy();
  });

  it('Remove is in the header, asks first, and a view made from a brief goes with its page unless you keep it', async () => {
    const calls = stub({ views: [{ ...baseView, ownsDoc: true }] });
    const closed = vi.fn();
    render(wrap(<ViewPage id="v1" onClose={closed} />));
    fireEvent.click(await screen.findByTestId('view-remove'));
    expect(screen.getByTestId('remove-view').textContent).toContain('Keep the page in Docs');
    // Cancel does nothing.
    fireEvent.click(screen.getByTestId('remove-cancel'));
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
    expect(closed).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId('view-remove'));
    fireEvent.click(screen.getByTestId('remove-confirm'));
    await waitFor(() => expect(closed).toHaveBeenCalled());
    expect(calls.filter((c) => c.method === 'DELETE').map((c) => c.url)).toEqual([expect.stringMatching(/\/views\/v1\?doc=1$/)]);
  });

  it('keeping the page removes only the view', async () => {
    const calls = stub({ views: [{ ...baseView, ownsDoc: true }] });
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    fireEvent.click(await screen.findByTestId('view-remove'));
    fireEvent.click(screen.getByTestId('remove-keep-page'));
    fireEvent.click(screen.getByTestId('remove-confirm'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE')).toBe(true));
    expect(calls.find((c) => c.method === 'DELETE')!.url).toMatch(/\/views\/v1$/);
  });

  it('a page pinned from Docs is never offered for removal, and the view alone goes', async () => {
    const calls = stub({ views: [{ ...baseView, ownsDoc: false }] });
    const closed = vi.fn();
    render(wrap(<ViewPage id="v1" onClose={closed} />));
    fireEvent.click(await screen.findByTestId('view-remove'));
    expect(screen.queryByTestId('remove-keep-page')).toBeNull();
    expect(screen.getByTestId('remove-view').textContent).toContain('stays in Docs');
    fireEvent.click(screen.getByTestId('remove-confirm'));
    await waitFor(() => expect(closed).toHaveBeenCalled());
    expect(calls.find((c) => c.method === 'DELETE')!.url).toMatch(/\/views\/v1$/);
  });

  it('a view that is gone says so instead of a blank page', async () => {
    stub({ views: [] });
    render(wrap(<ViewPage id="nope" onClose={() => {}} />));
    expect((await screen.findByTestId('view-missing')).textContent).toContain('not here any more');
    expect(within(screen.getByTestId('view-missing')).getByRole('button')).toBeTruthy();
  });
});

describe('A dashboard view, and the header', () => {
  const page = '<!doctype html><html><head><style>.w{padding:8px}</style></head><body><div class="w"><a href="dispatch:item/gmail-9">Priya: KYC pending</a></div></body></html>';
  const dashDoc: Doc = { ...doc, kind: 'html', content: page };
  const dash: View = { ...baseView, format: 'dashboard' };

  it('a dashboard is drawn in the panel (a widget page), not in a small frame', async () => {
    stub({ views: [dash], doc: dashDoc });
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    expect(await screen.findByTestId('dashboard-view')).toBeTruthy();
    expect(screen.queryByTestId('doc-html')).toBeNull();
    expect(screen.getByTestId('dashboard-view').shadowRoot?.textContent).toContain('Priya: KYC pending');
  });

  it('a row opens its message', async () => {
    stub({ views: [dash], doc: dashDoc });
    const opened: string[] = [];
    render(wrap(<ViewPage id="v1" onClose={() => {}} onOpenItem={(id) => opened.push(id)} />));
    const host = await screen.findByTestId('dashboard-view');
    await waitFor(() => expect(host.shadowRoot?.querySelector('a')).toBeTruthy());
    fireEvent.click(host.shadowRoot!.querySelector('a') as HTMLElement);
    expect((await screen.findByTestId('item-peek')).getAttribute('data-item')).toBe('gmail-9');
    // The dashboard is still on screen behind the drawer, and the Inbox has not been asked to open anything.
    expect(screen.getByTestId('dashboard-view')).toBeTruthy();
    expect(opened).toEqual([]);
  });

  it('a plan is unchanged: Markdown, with its links opening messages', async () => {
    stub({ views: [baseView] });
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    await screen.findByTestId('view-body');
    expect(screen.queryByTestId('dashboard-view')).toBeNull();
    expect(screen.getByTestId('view-body').textContent).toContain('Acme');
  });

  it('a plan whose document happens to be a page keeps the framed page and is not drawn as a dashboard', async () => {
    stub({ views: [baseView], doc: dashDoc });
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    expect(await screen.findByTestId('doc-html')).toBeTruthy();
    expect(screen.queryByTestId('dashboard-view')).toBeNull();
  });

  it('a dashboard view whose page is not HTML yet is shown as the plan it still is, not blank', async () => {
    stub({ views: [dash], doc });
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    expect((await screen.findByTestId('view-body')).textContent).toContain('Acme');
    expect(screen.queryByTestId('dashboard-view')).toBeNull();
  });

  it('the header leaves room for the panel\'s Close, and the settings toggle is not called Close', async () => {
    stub({ views: [baseView] });
    render(wrap(<ViewPage id="v1" onClose={() => {}} />));
    const header = await screen.findByTestId('view-header');
    expect(header.className).toContain('pr-14');
    const toggle = screen.getByTestId('view-edit');
    expect(toggle.textContent).toBe('Settings');
    fireEvent.click(toggle);
    expect(toggle.textContent).toBe('Hide settings');
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(screen.queryByRole('button', { name: /^close$/i })).toBeNull();
  });

  describe('a row opens its message in a drawer', () => {
    const item = { id: 'gmail-9', source: 'gmail', conn: 'gmail', title: 'KYC pending', summary: 'Please send the form', sender: 'Priya', priority: 'high', status: 'pending', read: false, sourceTime: now, createdAt: now, updatedAt: now, externalUrl: 'https://mail.google.com/x', fullContent: '--- d ---\nFrom: Priya <p@x.in>\n\nPlease send the KYC form today.' };
    function open(onOpenItem?: (id: string) => void) {
      const page = '<!doctype html><html><body><div><a href="dispatch:item/gmail-9">Priya: KYC pending</a></div></body></html>';
      vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
        const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
        if (url.endsWith('/views') && (init?.method ?? 'GET') === 'GET') return ok({ views: [{ ...baseView, format: 'dashboard' }], sources });
        if (url.includes('/docs/d1')) return ok({ ...doc, kind: 'html', content: page });
        if (url.includes('/inbox/items/gmail-9/full')) return ok({ messages: [{ from: 'Priya <p@x.in>', sent: false, text: 'Please send the KYC form today.', date: 'Today' }] });
        if (url.includes('/inbox/items/gmail-9')) return ok(item);
        return ok({});
      }));
      render(wrap(<ViewPage id="v1" onClose={() => {}} onOpenItem={onOpenItem} />));
    }
    const clickRow = async () => {
      const host = await screen.findByTestId('dashboard-view');
      await waitFor(() => expect(host.shadowRoot?.querySelector('a')).toBeTruthy());
      fireEvent.click(host.shadowRoot!.querySelector('a') as HTMLElement);
    };

    it('shows who wrote and what they said, with Open in Inbox and Open in Gmail', async () => {
      open();
      await clickRow();
      const peek = await screen.findByTestId('item-peek');
      await waitFor(() => expect(peek.textContent).toContain('KYC pending'));
      expect(peek.textContent).toContain('Priya');
      await waitFor(() => expect(peek.textContent).toContain('Please send the KYC form today.'));
      expect(within(peek).getByTestId('task-open-in-inbox').textContent).toContain('Open in Inbox');
      expect(within(peek).getByText(/Open in Gmail/)).toBeTruthy();
    });

    it('Open in Inbox closes the drawer and only then opens the message in the Inbox', async () => {
      const opened: string[] = [];
      open((id) => opened.push(id));
      await clickRow();
      const peek = await screen.findByTestId('item-peek');
      await waitFor(() => expect(within(peek).getByTestId('task-open-in-inbox')).toBeTruthy());
      expect(opened).toEqual([]);
      fireEvent.click(within(peek).getByTestId('task-open-in-inbox'));
      expect(opened).toEqual(['gmail-9']);
      await waitFor(() => expect(screen.queryByTestId('item-peek')).toBeNull());
    });

    it('a message that has left the Inbox says so instead of an empty drawer', async () => {
      vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
        const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
        if (url.endsWith('/views') && (init?.method ?? 'GET') === 'GET') return ok({ views: [{ ...baseView, format: 'dashboard' }], sources });
        if (url.includes('/docs/d1')) return ok({ ...doc, kind: 'html', content: '<!doctype html><html><body><a href="dispatch:item/gone-1">Old</a></body></html>' });
        if (url.includes('/inbox/items/gone-1')) return new Response('{}', { status: 404 });
        if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [], sources: [] });
        return ok({});
      }));
      render(wrap(<ViewPage id="v1" onClose={() => {}} />));
      const host = await screen.findByTestId('dashboard-view');
      await waitFor(() => expect(host.shadowRoot?.querySelector('a')).toBeTruthy());
      fireEvent.click(host.shadowRoot!.querySelector('a') as HTMLElement);
      await waitFor(() => expect(screen.getByTestId('item-peek').textContent).toContain('no longer in the Inbox'));
    });
  });
});
