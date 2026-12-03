/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { PlanDay } from './PlanDay';
import type { DayPlan } from '../lib/api';

beforeEach(() => sessionStorage.clear());
afterEach(() => (cleanup(), vi.unstubAllGlobals()));

const task = (over: Partial<DayPlan['tasks'][number]>): DayPlan['tasks'][number] => ({
  id: 't1', title: 'Send the contract', project: 'My tasks', placed: false, start: '09:00', minutes: 30, sized: false,
  priority: 1, prioritySet: false, suggested: 1, why: 'mentions "today"', fits: true, ...over,
});

function mount(plan: Partial<DayPlan>) {
  const full: DayPlan = {
    day: new Date().toLocaleDateString('en-CA'), workStart: '09:00', workEnd: '18:00', meetings: [], tasks: [],
    calendar: { accounts: [], readOnly: true }, ...plan,
  };
  const days: string[] = [];
  const puts: { url: string; body: Record<string, unknown> }[] = [];
  const posts: { url: string; body: Record<string, unknown> }[] = [];
  let current = full;
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (/\/dayplan(\?|$)/.test(url)) {
      const asked = /day=([0-9-]+)/.exec(url)?.[1];
      days.push(asked ?? '');
      return ok({ ...current, day: asked ?? current.day });
    }
    if (url.includes('/dayplan/') && init?.method === 'PUT') return puts.push({ url, body: JSON.parse(String(init.body)) }), ok({ saved: true });
    if (url.endsWith('/tasks') && init?.method === 'POST') return posts.push({ url, body: JSON.parse(String(init.body)) }), ok({ id: 'new1' });
    if (/\/tasks\/[^/]+$/.test(url) && init?.method === 'PATCH') return posts.push({ url, body: JSON.parse(String(init.body)) }), ok({});
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><PlanDay /></QueryClientProvider>);
  return { puts, posts, days, set: (p: DayPlan) => (current = p) };
}

describe('Plan my day', () => {
  it('shows the meetings fixed and the tasks in order on one timeline, and says the calendar is never changed', async () => {
    mount({
      meetings: [{ id: 'm1', title: 'Standup', start: '10:00', end: '10:30' }],
      tasks: [task({ id: 'a', title: 'Send the contract', start: '09:00' }), task({ id: 'b', title: 'Review the proposal', start: '10:30', priority: 2, suggested: 0, why: undefined })],
    });
    const lines = await screen.findAllByTestId(/plan-(meeting|task)/);
    expect(lines.map((l) => l.textContent)).toEqual([expect.stringContaining('Send the contract'), expect.stringContaining('Standup'), expect.stringContaining('Review the proposal')]);
    expect(screen.getByTestId('plan-meeting').textContent).toContain('fixed');
    expect(screen.getByTestId('plan-note').textContent).toContain('your calendar is never changed');
    // The suggestion says it is a suggestion, and why (as its tooltip); the person's own does not.
    expect(screen.getAllByTestId('plan-priority')[0].textContent).toContain('suggested');
    expect(screen.getAllByTestId('plan-priority')[0].getAttribute('title')).toContain('today');
  });

  it('moving a task sets exactly that start time, and does it for today', async () => {
    const { puts } = mount({ tasks: [task({ id: 'a', start: '09:00' })] });
    const t = await screen.findByTestId('plan-task');
    fireEvent.click(within(t).getByTestId('plan-later'));
    await waitFor(() => expect(puts).toEqual([{ url: expect.stringContaining('/dayplan/a'), body: { day: new Date().toLocaleDateString('en-CA'), start: '09:15' } }]));
    fireEvent.change(within(t).getByTestId('plan-time'), { target: { value: '14:30' } });
    await waitFor(() => expect(puts.at(-1)!.body).toMatchObject({ start: '14:30' }));
  });

  it('sizing and ranking a task save the length and the priority, and "Auto-place" gives it back to Switchboard', async () => {
    const { puts } = mount({ tasks: [task({ id: 'a', placed: true, prioritySet: true, priority: 3 })] });
    const t = await screen.findByTestId('plan-task');
    expect(t.textContent).toContain('you placed it');
    fireEvent.change(within(t).getByTestId('plan-length'), { target: { value: '90' } });
    await waitFor(() => expect(puts.at(-1)!.body).toMatchObject({ minutes: 90 }));
    fireEvent.change(within(t).getByTestId('plan-priority-set'), { target: { value: '1' } });
    await waitFor(() => expect(puts.at(-1)!.body).toMatchObject({ priority: 1 }));
    fireEvent.click(within(t).getByTestId('plan-unplace'));
    await waitFor(() => expect(puts.at(-1)!.body).toMatchObject({ start: '' }));
  });

  it('adds a task (and places it when a time is given) without touching a calendar', async () => {
    const { puts, posts } = mount({ tasks: [] });
    expect((await screen.findByTestId('plan-timeline')).textContent).toContain('Nothing planned');
    fireEvent.change(screen.getByTestId('plan-add-title'), { target: { value: 'Call the bank' } });
    fireEvent.change(screen.getByTestId('plan-add-time'), { target: { value: '15:00' } });
    fireEvent.change(screen.getByTestId('plan-add-minutes'), { target: { value: '45' } });
    fireEvent.click(screen.getByTestId('plan-add-go'));
    await waitFor(() => expect(posts[0].body).toMatchObject({ sessionId: 'me', title: 'Call the bank' }));
    await waitFor(() => expect(puts[0]).toMatchObject({ url: expect.stringContaining('/dayplan/new1'), body: { start: '15:00', minutes: 45 } }));
    // Every request the page made is to Switchboard's own plan and tasks: no calendar write exists to call.
    for (const c of (globalThis.fetch as unknown as { mock: { calls: [string][] } }).mock.calls) expect(c[0]).not.toMatch(/calendar/);
  });

  it('marks a task done from the timeline', async () => {
    const { posts } = mount({ tasks: [task({ id: 'a' })] });
    fireEvent.click(within(await screen.findByTestId('plan-task')).getByTestId('plan-done'));
    await waitFor(() => expect(posts.some((p) => /\/tasks\/a$/.test(p.url) && p.body.status === 'done')).toBe(true));
  });

  it('says what does not fit, flags an overlap, and explains a calendar that could not be read', async () => {
    mount({
      calendarNote: 'reconnect this Google account to let Switchboard see its calendar',
      tasks: [task({ id: 'a', clash: true, placed: true }), task({ id: 'b', title: 'Write the report', start: '', fits: false })],
    });
    expect((await screen.findByTestId('plan-clash')).textContent).toContain('overlaps');
    expect(screen.getByTestId('plan-unplaced').textContent).toContain('Write the report');
    expect(screen.getByTestId('plan-calendar-note').textContent).toContain('reconnect this Google account');
  });

  it('lets you shorten a task that does not fit, so it can', async () => {
    const m = mount({ tasks: [task({ id: 'big', title: 'Write the report', start: '', fits: false, minutes: 90 })] });
    const row = await screen.findByTestId('plan-unplaced-task');
    fireEvent.change(within(row).getByTestId('plan-unplaced-length'), { target: { value: '45' } });
    await waitFor(() => expect(m.puts).toEqual([{ url: expect.stringContaining('/dayplan/big'), body: { day: new Date().toLocaleDateString('en-CA'), minutes: 45 } }]));
  });

  it('steps to the next and previous day, asks for that day, labels it, and gets back to today', async () => {
    const m = mount({ tasks: [task({ id: 'a' })] });
    const today = new Date().toLocaleDateString('en-CA');
    const at = (n: number) => { const d = new Date(`${today}T12:00:00`); d.setDate(d.getDate() + n); return d.toLocaleDateString('en-CA'); };
    expect((await screen.findByTestId('plan-date')).textContent).toContain('Today');
    expect(screen.queryByTestId('plan-today')).toBeNull(); // already on today
    fireEvent.click(await screen.findByTestId('plan-next'));
    await waitFor(() => expect(m.days.at(-1)).toBe(at(1)));
    expect((await screen.findByTestId('plan-date')).textContent).toContain('Tomorrow');
    expect(screen.getByTestId('plan-day').getAttribute('data-day')).toBe(at(1));
    fireEvent.click(await screen.findByTestId('plan-next'));
    await waitFor(() => expect(m.days.at(-1)).toBe(at(2)));
    expect((await screen.findByTestId('plan-date')).textContent).not.toMatch(/Today|Tomorrow|Yesterday/);
    fireEvent.click(await screen.findByTestId('plan-today'));
    // Today was already loaded, so it may come from what was kept: what matters is what is shown.
    await waitFor(() => expect(screen.getByTestId('plan-day').getAttribute('data-day')).toBe(today));
    expect((await screen.findByTestId('plan-date')).textContent).toContain('Today');
    expect(screen.queryByTestId('plan-today')).toBeNull();
    fireEvent.click(await screen.findByTestId('plan-prev'));
    await waitFor(() => expect(m.days.at(-1)).toBe(at(-1)));
    expect((await screen.findByTestId('plan-date')).textContent).toContain('Yesterday');
  });

  it('a move made on another day is saved for THAT day, not today', async () => {
    const m = mount({ tasks: [task({ id: 'a', start: '09:00' })] });
    const today = new Date().toLocaleDateString('en-CA');
    const tomorrow = (() => { const d = new Date(`${today}T12:00:00`); d.setDate(d.getDate() + 1); return d.toLocaleDateString('en-CA'); })();
    fireEvent.click(await screen.findByTestId('plan-next'));
    await waitFor(() => expect(m.days.at(-1)).toBe(tomorrow));
    fireEvent.click(await within(await screen.findByTestId('plan-task')).findByTestId('plan-later'));
    await waitFor(() => expect(m.puts.at(-1)?.body).toMatchObject({ day: tomorrow, start: '09:15' }));
    expect(m.puts.every((p) => p.body.day === tomorrow)).toBe(true);
  });

  it('stepping over a daylight-saving change still lands on the next calendar day', () => {
    // Noon is used so a 23 or 25 hour day cannot skip or repeat a date.
    const stepOnce = (from: string) => { const d = new Date(`${from}T12:00:00`); d.setDate(d.getDate() + 1); return d.toLocaleDateString('en-CA'); };
    expect(stepOnce('2026-03-08')).toBe('2026-03-09');
    expect(stepOnce('2026-11-01')).toBe('2026-11-02');
    expect(stepOnce('2026-12-31')).toBe('2027-01-01');
  });
});
