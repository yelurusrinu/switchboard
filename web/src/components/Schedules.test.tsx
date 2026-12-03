import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { SchedulesPage, describeRule } from './Schedules';

afterEach(() => vi.unstubAllGlobals());

describe('describeRule', () => {
  it('says the rule in words', () => {
    expect(describeRule({ days: [1, 2, 3, 4, 5], atTime: '09:00' })).toBe('Weekdays at 09:00');
    expect(describeRule({ days: [0, 1, 2, 3, 4, 5, 6], atTime: '18:30' })).toBe('Every day at 18:30');
    expect(describeRule({ days: [1, 3], atTime: '08:00' })).toBe('Mon, Wed at 08:00');
    expect(describeRule({ days: [], everyMinutes: 120 })).toBe('Every 2 hours');
  });
});

describe('Schedules', () => {
  it('creates one from the editor and runs it now', async () => {
    let saved: Record<string, unknown> | null = null;
    const list: unknown[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/schedules') && init?.method === 'POST') {
        saved = JSON.parse(String(init.body));
        const sc = { ...saved, id: 'sched_1', runs: 0, createdAt: '', nextRunAt: new Date(Date.now() + 3600e3).toISOString() };
        list.push(sc);
        return new Response(JSON.stringify(sc), { status: 200 });
      }
      if (url.endsWith('/schedules')) return new Response(JSON.stringify({ items: list }), { status: 200 });
      if (url.endsWith('/schedules/sched_1/run')) return new Response(JSON.stringify({ sessionId: 'session_run' }), { status: 200 });
      if (url.endsWith('/projects')) return new Response(JSON.stringify({ items: [{ id: 'p', serverId: 'local', name: 'alerts', path: '/Users/me/alerts', favorite: false }] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    const onOpen = vi.fn();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><SchedulesPage onOpenSession={onOpen} /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('schedule-new'));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Morning alerts' } });
    fireEvent.change(screen.getByLabelText('Prompt'), { target: { value: 'Summarise overnight alerts' } });
    fireEvent.click(await screen.findByRole('button', { name: 'alerts' }));
    fireEvent.click(screen.getByRole('button', { name: 'Sat' }));
    expect(screen.getByTestId('schedule-editor').textContent).toContain('Mon, Tue, Wed, Thu, Fri, Sat at 09:00');
    fireEvent.click(screen.getByTestId('schedule-save'));
    await waitFor(() => expect(saved).not.toBeNull());
    expect(saved).toMatchObject({ name: 'Morning alerts', workingDir: '/Users/me/alerts', days: [1, 2, 3, 4, 5, 6], atTime: '09:00', everyMinutes: 0, runtime: 'jcode', enabled: true });
    const row = await screen.findByTestId('schedule-row');
    expect(row.textContent).toContain('next');
    fireEvent.click(screen.getByTestId('schedule-run'));
    await waitFor(() => expect(onOpen).toHaveBeenCalledWith('session_run'));
  });
});
