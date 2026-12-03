/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';
import { GroupChip } from './GroupChip';
import type { InboxItem } from '../lib/api';

// The whole loop: move a message with the chip, the pet asks why, your answer is kept as a lesson for the
// group it went to (not as a general habit).

const now = new Date().toISOString();
const item = { id: 'gmail-a', source: 'gmail', title: 'EPFO verification Confirmation', summary: '', sender: 'Mamta', priority: 'high', status: 'pending', read: false, sourceTime: now, space: { itemId: 'gmail-a', space: 'HDFC', issue: 'Onboarding follow-ups' } } as InboxItem;
const spaces = { spaces: [{ name: 'HDFC', waiting: 2, urgent: 0, total: 2, latest: now, issues: [{ name: 'Onboarding follow-ups', waiting: 1, urgent: 0, latest: now, items: [] }, { name: 'UAN verification', waiting: 1, urgent: 0, latest: now, items: [] }] }], days: 30 };

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => localStorage.clear());

function mount(proposals: unknown[] = []) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox/spaces')) return ok(spaces);
    if (url.includes('/space')) return ok({ space: 'HDFC', issue: 'UAN verification' });
    if (url.endsWith('/inbox/group-notes/lesson')) return ok({ saved: true, proposals });
    if (url.endsWith('/inbox/group-rules') && (init?.method ?? 'GET') === 'PUT') return ok({ rule: { id: 'r1' }, filed: 0 });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><GroupChip item={item} /><Assistant /></QueryClientProvider>);
  return calls;
}

describe('moving a message and saying why', () => {
  it('asks why after a move, and an answer becomes a lesson for the group it went to', async () => {
    const calls = mount();
    fireEvent.click(screen.getByTestId('group-chip'));
    fireEvent.click(await screen.findByRole('button', { name: 'UAN verification' }));
    fireEvent.click(screen.getByTestId('group-save'));
    const bubble = await screen.findByTestId('pet-why');
    expect(bubble.textContent).toContain('from HDFC › Onboarding follow-ups to HDFC › UAN verification');
    fireEvent.change(screen.getByLabelText('Your answer'), { target: { value: 'it is about the UAN check' } });
    fireEvent.click(screen.getByRole('button', { name: 'Tell' }));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/group-notes/lesson'))).toBe(true));
    const lesson = JSON.parse(calls.find((c) => c.url.endsWith('/inbox/group-notes/lesson'))!.body!);
    expect(lesson).toEqual({ itemId: 'gmail-a', space: 'HDFC', issue: 'UAN verification', why: 'it is about the UAN check' });
    // Not also filed as a general habit.
    expect(calls.some((c) => c.url.endsWith('/inbox/why'))).toBe(false);
  });

  const moveAndExplain = async () => {
    fireEvent.click(screen.getByTestId('group-chip'));
    fireEvent.click(await screen.findByRole('button', { name: 'UAN verification' }));
    fireEvent.click(screen.getByTestId('group-save'));
    await screen.findByTestId('pet-why');
    fireEvent.change(screen.getByLabelText('Your answer'), { target: { value: 'it is about the UAN check' } });
    fireEvent.click(screen.getByRole('button', { name: 'Tell' }));
  };
  const proposals = [{ filter: 'domain:hdfc.bank.in', matches: 5, inGroup: 3, wouldMove: 2, why: 'sent from hdfc.bank.in' }, { filter: 'subject:uan', matches: 2, inGroup: 2, wouldMove: 0, why: 'x' }];

  it('after the answer, offers filters with how many mails each catches, and saves one only when you press Keep', async () => {
    const calls = mount(proposals);
    await moveAndExplain();
    const card = await screen.findByTestId('pet-why-filters');
    expect(card.textContent).toContain('Should mail like it go there on its own?');
    expect(card.textContent).toContain('domain:hdfc.bank.in');
    expect(card.textContent).toContain('Catches 5 mails, 2 would move');
    expect(card.textContent).toContain('Catches 2 mails');
    // Offered, not applied.
    expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/inbox/group-rules'))).toBe(false);
    fireEvent.click(screen.getAllByTestId('pet-why-keep')[0]);
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/inbox/group-rules'))).toBe(true));
    const saved = JSON.parse(calls.find((c) => c.url.endsWith('/inbox/group-rules'))!.body!);
    expect(saved).toEqual({ space: 'HDFC', issue: 'UAN verification', filter: 'domain:hdfc.bank.in', enabled: true, applyNow: false });
    await waitFor(() => expect(screen.getByTestId('pet-why-filters').textContent).toContain('now goes to HDFC › UAN verification'));
  });

  it('"No thanks" closes it and saves no filter; with no proposals it just says thanks', async () => {
    const calls = mount(proposals);
    await moveAndExplain();
    fireEvent.click(await screen.findByTestId('pet-why-nofilter'));
    await waitFor(() => expect(screen.queryByTestId('pet-why')).toBeNull());
    expect(calls.some((c) => c.url.endsWith('/inbox/group-rules'))).toBe(false);
  });

  it('with nothing to offer, the old thanks and no filter card', async () => {
    mount([]);
    await moveAndExplain();
    await waitFor(() => expect(screen.getByTestId('pet-why').textContent).toContain("Thanks, I'll remember that."));
    expect(screen.queryByTestId('pet-why-filters')).toBeNull();
  });

  it('the group chip says when one of your filters filed the mail', async () => {
    const filed = { ...item, space: { itemId: 'gmail-a', space: 'HDFC', issue: 'UAN verification', ruleId: 'r1' } } as InboxItem;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(url.endsWith('/group-rules') ? { rules: [{ id: 'r1', space: 'HDFC', issue: 'UAN verification', filter: 'subject:uan', enabled: true, applied: 1, createdAt: now }] } : {}), { status: 200 })));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><GroupChip item={filed} /></QueryClientProvider>);
    expect(await screen.findByTestId('group-chip-rule')).toBeTruthy();
    await waitFor(() => expect(screen.getByTestId('group-chip').getAttribute('title')).toContain('subject:uan'));
  });

  it('the group chip says when the group\'s description filed the mail, and a filter\'s mark wins over it', async () => {
    const mk = (space: object) => ({ ...item, space: { itemId: 'gmail-a', space: 'HDFC', issue: 'UAN verification', ...space } }) as InboxItem;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(url.endsWith('/group-rules') ? { rules: [] } : {}), { status: 200 })));
    const wrapQ = (it: InboxItem) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><GroupChip item={it} /></QueryClientProvider>;
    render(wrapQ(mk({ byDesc: true })));
    expect(await screen.findByTestId('group-chip-desc')).toBeTruthy();
    expect(screen.queryByTestId('group-chip-rule')).toBeNull();
    expect(screen.getByTestId('group-chip').getAttribute('title')).toContain('what you wrote this group is for');
    cleanup();
    render(wrapQ(mk({ ruleId: 'r1', byDesc: true })));
    expect(await screen.findByTestId('group-chip-rule')).toBeTruthy();
    expect(screen.queryByTestId('group-chip-desc')).toBeNull();
    cleanup();
    render(wrapQ(mk({})));
    await screen.findByTestId('group-chip');
    expect(screen.queryByTestId('group-chip-desc')).toBeNull();
    expect(screen.queryByTestId('group-chip-rule')).toBeNull();
  });

  it('does not ask when the pet is told to stop asking', async () => {
    localStorage.setItem('jcode-manager.pet-why', JSON.stringify({ off: true }));
    const calls = mount();
    fireEvent.click(screen.getByTestId('group-chip'));
    fireEvent.click(await screen.findByRole('button', { name: 'UAN verification' }));
    fireEvent.click(screen.getByTestId('group-save'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/gmail-a/space'))).toBe(true));
    await new Promise((r) => setTimeout(r, 100));
    expect(screen.queryByTestId('pet-why')).toBeNull();
  });
});
