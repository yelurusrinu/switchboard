import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ViewWizard } from './ViewWizard';
import { InboxRail } from './Inbox';
import type { InboxItem, View } from '../lib/api';

/**
 * Making a view, one question at a time: what you want to see (suggestions made from your own inbox, ideas, or your words),
 * what each line shows, how far back and how grouped, when it refreshes, then a check of the prompt before anything is made.
 */
beforeEach(() => localStorage.setItem('dispatch.inbox-simple', 'on'));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); localStorage.clear(); sessionStorage.clear(); });

const base = { priority: 'medium', read: true, sourceTime: new Date().toISOString() };
const hdfc = (n: number) => ({ ...base, id: `gmail-h${n}`, source: 'gmail', status: 'pending', kind: 'client', title: `t${n}`, sender: 'Pranay', fullContent: `--- d ---\nFrom: P <p${n}@hdfc.bank.in>\nTo: me@x.com\n\nhi` }) as InboxItem;
const view = (id: string, title: string): View => ({ id, docId: 'doc-' + id, title, brief: 'b', sources: ['mail'], position: 1, schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1, refreshing: false }) as View;

type Call = { method: string; url: string; body?: string };
let writeAnswer = 'Accounts I sell to.\nUrgent: waiting two days or more.';
function mount(items: InboxItem[] = [], have: View[] = []) {
  const calls: Call[] = [];
  const done: View[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ method: init?.method ?? 'GET', url, body: init?.body as string | undefined });
    const ok = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
    if (url.endsWith('/views')) return ok({ views: have, sources: [{ id: 'mail', label: 'Email' }, { id: 'tasks', label: 'Your tasks' }, { id: 'calendar', label: 'Calendar' }] });
    if (url.endsWith('/views/new')) return ok({ view: view('new1', 'Made') }, 201);
    if (url.endsWith('/views/write')) return writeAnswer ? ok({ text: writeAnswer }) : ok({ error: { message: 'offline' } }, 502);
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items, sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' }] });
    return ok({});
  }));
  let cancelled = 0;
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ViewWizard onDone={(v) => done.push(v)} onCancel={() => cancelled++} /></QueryClientProvider>);
  return { calls, done, cancelled: () => cancelled };
}
const step = () => screen.getByTestId('view-wizard').getAttribute('data-step');
const next = () => fireEvent.click(screen.getByTestId('wizard-next'));
const created = (calls: Call[]) => calls.find((c) => c.url.endsWith('/views/new'));

describe('the new view wizard', () => {
  it('asks one question at a time, with the step it is on', async () => {
    mount();
    expect(step()).toBe('What');
    expect(screen.getByTestId('wizard-count').textContent).toBe('Step 1 of 5');
    expect(screen.getByRole('heading', { name: 'What do you want to see?' })).toBeTruthy();
    expect((screen.getByTestId('wizard-next') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByTestId('wizard-about'), { target: { value: 'Every account I sell to' } });
    next();
    expect(step()).toBe('Shows');
    expect(screen.getByRole('heading', { name: 'What should each line show?' })).toBeTruthy();
    next();
    expect(step()).toBe('Range');
    next();
    expect(step()).toBe('Refresh');
    next();
    expect(step()).toBe('Check');
    expect(screen.getByTestId('wizard-count').textContent).toBe('Step 5 of 5');
    expect(screen.queryByTestId('wizard-next')).toBeNull();
  });

  it('shows ideas for anyone, with a sentence each', async () => {
    mount();
    const ideas = screen.getAllByTestId('wizard-idea');
    expect(ideas.length).toBeGreaterThanOrEqual(4);
    expect(ideas[0].textContent).toMatch(/My accounts/);
    expect(screen.queryByTestId('wizard-suggestions')).toBeNull();
  });

  it('suggests views made from the inbox, with the reason, and fills the answers from the one you pick', async () => {
    mount(Array.from({ length: 8 }, (_, n) => hdfc(n)));
    const card = await screen.findByTestId('wizard-suggestion');
    expect(card.textContent).toContain('Everything from HDFC');
    expect(card.textContent).toContain('8 messages from hdfc.bank.in wait on you');
    expect(screen.getByText('Or start from an idea')).toBeTruthy();
    fireEvent.click(card);
    expect(step()).toBe('Shows');
    // Its answers are already there: Next all the way is one press each.
    expect(screen.getByTestId('wizard-line-last').getAttribute('aria-checked')).toBe('true');
    next(); next(); next();
    expect(step()).toBe('Check');
    expect((screen.getByTestId('view-title') as HTMLInputElement).value).toBe('Everything from HDFC');
    expect((screen.getByTestId('view-brief') as HTMLTextAreaElement).value).toContain('Every conversation with people at HDFC (hdfc.bank.in)');
  });

  it('does not suggest a view the person already has', async () => {
    mount(Array.from({ length: 8 }, (_, n) => hdfc(n)), [view('v', 'Everything from HDFC')]);
    await waitFor(() => expect(screen.queryByTestId('wizard-suggestion')).toBeNull());
    expect(screen.queryByTestId('wizard-suggestions')).toBeNull();
  });

  it('turns the answers into the prompt, which is shown before anything is made, and can be changed', async () => {
    const { calls, done } = mount();
    fireEvent.click(screen.getAllByTestId('wizard-idea')[0]);
    fireEvent.click(screen.getByTestId('wizard-line-dates'));
    next();
    fireEvent.click(screen.getByTestId('wizard-range-week'));
    fireEvent.click(screen.getByTestId('wizard-group-topic'));
    next();
    fireEvent.click(screen.getByTestId('wizard-refresh-daily'));
    next();
    const brief = screen.getByTestId('view-brief') as HTMLTextAreaElement;
    expect(brief.value).toContain('Each customer or account I am working with.');
    expect(brief.value).toContain('any deadline or amount');
    expect(brief.value).toContain('Look at the last 7 days.');
    expect(brief.value).toContain('Order them by topic.');
    expect(screen.getByTestId('view-schedule-words').textContent).toBe('Every day at 09:00.');
    expect(created(calls)).toBeUndefined();
    fireEvent.change(brief, { target: { value: 'My own words for it' } });
    expect(screen.getByTestId('wizard-reset-prompt')).toBeTruthy();
    fireEvent.click(screen.getByTestId('view-save'));
    await waitFor(() => expect(created(calls)).toBeTruthy());
    const sent = JSON.parse(created(calls)!.body!);
    expect(sent).toMatchObject({ title: 'My accounts', brief: 'My own words for it', schedule: 'daily' });
    expect(sent.docId).toBeUndefined();
    await waitFor(() => expect(done.map((v) => v.id)).toEqual(['new1']));
  });

  it('Write it again from my answers brings the composed prompt back', async () => {
    mount();
    fireEvent.click(screen.getAllByTestId('wizard-idea')[1]);
    next(); next(); next();
    const brief = screen.getByTestId('view-brief') as HTMLTextAreaElement;
    const composed = brief.value;
    fireEvent.change(brief, { target: { value: 'changed' } });
    fireEvent.click(screen.getByTestId('wizard-reset-prompt'));
    expect((screen.getByTestId('view-brief') as HTMLTextAreaElement).value).toBe(composed);
  });

  it('Back keeps what was chosen, and you cannot go on with nothing picked', async () => {
    mount();
    fireEvent.click(screen.getAllByTestId('wizard-idea')[0]);
    fireEvent.click(screen.getByTestId('wizard-line-last'));
    fireEvent.click(screen.getByTestId('wizard-line-owes'));
    fireEvent.click(screen.getByTestId('wizard-line-next'));
    expect((screen.getByTestId('wizard-next') as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByRole('alert').textContent).toContain('Pick at least one');
    fireEvent.click(screen.getByTestId('wizard-line-from'));
    next();
    fireEvent.click(screen.getByTestId('wizard-back'));
    expect(step()).toBe('Shows');
    expect(screen.getByTestId('wizard-line-from').getAttribute('aria-checked')).toBe('true');
  });

  it('what it may read is shown at the end, with the promise that it never sends', async () => {
    const { calls } = mount();
    fireEvent.change(screen.getByTestId('wizard-about'), { target: { value: 'Mine' } });
    next(); next(); next(); next();
    const sources = await screen.findByTestId('view-sources');
    // The server says what there is to read and what to call it (until it answers, built-in names stand in).
    await waitFor(() => expect(within(sources).getAllByRole('checkbox').map((b) => b.textContent)).toEqual(['Email', 'Your tasks', 'Calendar']));
    expect(screen.getByText(/never sends, replies or changes a message/)).toBeTruthy();
    fireEvent.click(screen.getByTestId('view-source-tasks'));
    fireEvent.click(screen.getByTestId('view-save'));
    await waitFor(() => expect(created(calls)).toBeTruthy());
    expect(JSON.parse(created(calls)!.body!).sources).not.toContain('tasks');
  });

  it('one press makes one view, however the form is submitted', async () => {
    const { calls } = mount();
    fireEvent.change(screen.getByTestId('wizard-about'), { target: { value: 'Mine' } });
    next(); next(); next(); next();
    const form = screen.getByTestId('view-wizard');
    fireEvent.submit(form);
    fireEvent.submit(form);
    fireEvent.click(screen.getByTestId('view-save'));
    await waitFor(() => expect(calls.filter((c) => c.url.endsWith('/views/new')).length).toBeGreaterThan(0));
    await new Promise((r) => setTimeout(r, 100));
    expect(calls.filter((c) => c.url.endsWith('/views/new'))).toHaveLength(1);
  });

  it('Cancel makes nothing', async () => {
    const { calls, cancelled } = mount();
    fireEvent.click(screen.getByTestId('view-cancel'));
    expect(cancelled()).toBe(1);
    expect(calls.some((c) => c.url.endsWith('/views/new'))).toBe(false);
  });
});

describe('opening the wizard from the left bar', () => {
  function rail() {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/views')) return ok({ views: [], sources: [{ id: 'mail', label: 'Email' }] });
      if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' }] });
      return ok({});
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRail filter={{ view: 'waiting' }} onFilter={() => {}} /></QueryClientProvider>);
  }
  it('the + and the empty-state line both open it, on its first step', async () => {
    rail();
    fireEvent.click(await screen.findByTestId('rail-new-view'));
    expect(within(await screen.findByTestId('new-view-dialog')).getByTestId('view-wizard').getAttribute('data-step')).toBe('What');
    fireEvent.click(within(screen.getByTestId('new-view-dialog')).getByTestId('view-cancel'));
    expect(screen.queryByTestId('new-view-dialog')).toBeNull();
    fireEvent.click(await screen.findByTestId('rail-new-view-empty'));
    expect(await screen.findByTestId('new-view-dialog')).toBeTruthy();
  });

  describe('Plan or Dashboard, and Write', () => {
    const own = (text: string) => fireEvent.change(screen.getByTestId('wizard-about'), { target: { value: text } });
    const toCheck = () => { for (let i = 0; i < 3; i++) next(); }; // after the first Next (to Shows), three more reach Check

    it('offers Dashboard first and Plan beside it, and says what each is', () => {
      mount();
      const group = screen.getByTestId('wizard-format');
      expect(within(group).getAllByRole('radio').map((r) => r.getAttribute('data-testid'))).toEqual(['wizard-format-dashboard', 'wizard-format-plan']);
      expect(screen.getByTestId('wizard-format-dashboard').getAttribute('aria-checked')).toBe('true');
      expect(group.textContent).toContain('widgets');
      expect(group.textContent).toContain('text');
    });

    it('a dashboard is created with format dashboard and the prompt asks for a widget per category', async () => {
      const { calls } = mount();
      own('Every account I sell to');
      next(); toCheck(); // Shows .. Check
      expect((document.getElementById('wizard-prompt') as HTMLTextAreaElement).value).toContain('Show each category as its own widget');
      expect(screen.getByTestId('wizard-format-note').textContent).toContain('dashboard');
      fireEvent.click(screen.getByTestId('view-save'));
      await waitFor(() => expect(created(calls)).toBeTruthy());
      expect(JSON.parse(created(calls)!.body!)).toMatchObject({ format: 'dashboard' });
    });

    it('a plan is created with format plan and without the widget sentence', async () => {
      const { calls } = mount();
      fireEvent.click(screen.getByTestId('wizard-format-plan'));
      own('Every account I sell to');
      next(); toCheck();
      expect((document.getElementById('wizard-prompt') as HTMLTextAreaElement).value).not.toContain('widget');
      expect(screen.getByTestId('wizard-format-note').textContent).toContain('plan');
      fireEvent.click(screen.getByTestId('view-save'));
      await waitFor(() => expect(created(calls)).toBeTruthy());
      expect(JSON.parse(created(calls)!.body!)).toMatchObject({ format: 'plan' });
    });

    it('Write is off until there are words, then shows a suggestion beside them and changes nothing', async () => {
      const { calls } = mount();
      expect((screen.getByTestId('write-button') as HTMLButtonElement).disabled).toBe(true);
      own('my sales accounts');
      fireEvent.click(screen.getByTestId('write-button'));
      expect(await screen.findByTestId('write-suggestion-text')).toBeTruthy();
      expect(screen.getByTestId('write-suggestion-text').textContent).toContain('Urgent: waiting two days');
      // What was typed is still there.
      expect((screen.getByTestId('wizard-about') as HTMLTextAreaElement).value).toBe('my sales accounts');
      const sent = JSON.parse(calls.find((c) => c.url.endsWith('/views/write'))!.body!);
      expect(sent).toEqual({ text: 'my sales accounts', format: 'dashboard' });
    });

    it('Use this puts the suggestion in; Keep mine leaves the words alone', async () => {
      mount();
      own('my sales accounts');
      fireEvent.click(screen.getByTestId('write-button'));
      fireEvent.click(await screen.findByTestId('write-keep'));
      expect(screen.queryByTestId('write-suggestion')).toBeNull();
      expect((screen.getByTestId('wizard-about') as HTMLTextAreaElement).value).toBe('my sales accounts');
      fireEvent.click(screen.getByTestId('write-button'));
      fireEvent.click(await screen.findByTestId('write-use'));
      expect((screen.getByTestId('wizard-about') as HTMLTextAreaElement).value).toContain('Urgent: waiting two days');
    });

    it('a suggestion made for older words is not offered for newer ones', async () => {
      mount();
      own('my sales accounts');
      fireEvent.click(screen.getByTestId('write-button'));
      await screen.findByTestId('write-suggestion');
      own('my sales accounts and renewals');
      expect(screen.queryByTestId('write-suggestion')).toBeNull();
    });

    it('Write on the check step works on the whole prompt and "Use this" replaces it', async () => {
      const { calls } = mount();
      own('Every account I sell to');
      next(); toCheck();
      fireEvent.click(screen.getByTestId('write-button'));
      fireEvent.click(await screen.findByTestId('write-use'));
      expect((document.getElementById('wizard-prompt') as HTMLTextAreaElement).value).toContain('Urgent: waiting two days');
      const sent = JSON.parse(calls.filter((c) => c.url.endsWith('/views/write')).pop()!.body!);
      expect(sent.text).toContain('Every account I sell to');
      fireEvent.click(screen.getByTestId('view-save'));
      await waitFor(() => expect(created(calls)).toBeTruthy());
      expect(JSON.parse(created(calls)!.body!).brief).toContain('Urgent: waiting two days');
    });

    it('when Write fails it says so and the words are untouched', async () => {
      writeAnswer = '';
      mount();
      own('my sales accounts');
      fireEvent.click(screen.getByTestId('write-button'));
      expect((await screen.findByRole('alert')).textContent).toBeTruthy();
      expect((screen.getByTestId('wizard-about') as HTMLTextAreaElement).value).toBe('my sales accounts');
      writeAnswer = 'Accounts I sell to.\nUrgent: waiting two days or more.';
    });
  });

  it('Back, Cancel and Create stay at the bottom of the popup while a long prompt scrolls', async () => {
    mount();
    const row = screen.getByTestId('wizard-actions');
    expect(row.className).toContain('sticky');
    expect(row.className).toContain('z-10');
    // Opaque, so text scrolling underneath never shows through the buttons.
    expect(row.className).toMatch(/\bbg-/);
    expect(within(row).getByTestId('view-cancel')).toBeTruthy();
  });
});
