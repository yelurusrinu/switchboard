/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { GroupChip } from './GroupChip';
import type { InboxItem } from '../lib/api';

// The group and sub-group on a message's card: shown, changed (to one that
// exists or a new one), or taken out of every group.

const now = new Date().toISOString();
const base: InboxItem = { id: 'gmail-a', source: 'gmail', title: 'BGV triggers', summary: '', sender: 'D', priority: 'high', status: 'pending', read: false, sourceTime: now } as InboxItem;
const spaces = {
  spaces: [
    { name: 'HDFC', waiting: 2, urgent: 1, total: 2, latest: now, issues: [{ name: 'BGV document collection', waiting: 1, urgent: 1, latest: now, items: [] }, { name: 'RippleHire ATS tickets', waiting: 1, urgent: 0, latest: now, items: [] }] },
    { name: 'Infra', waiting: 1, urgent: 0, total: 1, latest: now, issues: [{ name: 'Production releases', waiting: 1, urgent: 0, latest: now, items: [] }] },
    { name: 'Not sorted yet', waiting: 0, urgent: 0, total: 3, latest: now, issues: [] },
  ],
  days: 30,
};

afterEach(() => vi.unstubAllGlobals());

function mount(item: InboxItem) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox/spaces')) return ok(spaces);
    if (url.includes('/space')) return ok({ space: '', issue: '' });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><GroupChip item={item} /></QueryClientProvider>);
  return calls;
}
const puts = (calls: { url: string; method: string; body?: string }[]) => calls.filter((c) => c.method === 'PUT' && c.url.endsWith('/gmail-a/space')).map((c) => JSON.parse(c.body!));

describe('GroupChip', () => {
  it('shows the group and sub-group, moves to another sub-group, and removes', async () => {
    const calls = mount({ ...base, space: { itemId: 'gmail-a', space: 'HDFC', issue: 'BGV document collection' } });
    const chip = screen.getByTestId('group-chip');
    expect(chip.textContent).toContain('HDFC');
    expect(chip.textContent).toContain('BGV document collection');
    fireEvent.click(chip);
    // Existing sub-groups of HDFC are offered; pick one and move.
    fireEvent.click(await screen.findByRole('button', { name: 'RippleHire ATS tickets' }));
    fireEvent.click(screen.getByTestId('group-save'));
    await waitFor(() => expect(puts(calls)).toEqual([{ space: 'HDFC', issue: 'RippleHire ATS tickets' }]));
    // Remove from the group.
    fireEvent.click(screen.getByTestId('group-chip'));
    fireEvent.click(await screen.findByTestId('group-remove'));
    await waitFor(() => expect(puts(calls).at(-1)).toEqual({ space: '', issue: '' }));
  });

  it('creates a new group, never offering the catch-alls', async () => {
    const calls = mount({ ...base, space: { itemId: 'gmail-a', space: '', issue: '', byPerson: true } });
    expect(screen.getByTestId('group-chip').textContent).toContain('No group');
    fireEvent.click(screen.getByTestId('group-chip'));
    await screen.findByRole('button', { name: 'HDFC' });
    expect(screen.queryByRole('button', { name: 'Not sorted yet' })).toBeNull();
    // Nothing to remove when it is in no group.
    expect(screen.queryByTestId('group-remove')).toBeNull();
    fireEvent.change(screen.getByTestId('group-space'), { target: { value: 'Board' } });
    fireEvent.change(screen.getByTestId('group-issue'), { target: { value: 'Q3 pack' } });
    expect(screen.getByTestId('group-save').textContent).toBe('Create & move');
    fireEvent.click(screen.getByTestId('group-save'));
    await waitFor(() => expect(puts(calls)).toEqual([{ space: 'Board', issue: 'Q3 pack' }]));
  });

  it('offers to add one when not filed yet', () => {
    mount(base);
    expect(screen.getByTestId('group-chip').textContent).toContain('Add to a group');
  });
});
