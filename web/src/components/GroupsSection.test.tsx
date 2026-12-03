/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { GroupsSection } from './GroupsSection';

// Preferences → Groups: say what belongs in a group or sub-group, and see (and forget) what the pet
// learned when you moved a message and said why.

const now = new Date().toISOString();
const spaces = { spaces: [
  { name: 'HDFC', waiting: 2, urgent: 0, total: 2, latest: now, issues: [{ name: 'Onboarding follow-ups', waiting: 1, urgent: 0, latest: now, items: [] }, { name: 'UAN verification', waiting: 1, urgent: 0, latest: now, items: [] }] },
  { name: 'Other', waiting: 1, urgent: 0, total: 1, latest: now, issues: [{ name: 'Newsletters', waiting: 1, urgent: 0, latest: now, items: [] }] },
  { name: 'No group', waiting: 0, urgent: 0, total: 1, latest: now, issues: [] },
  { name: 'Not sorted yet', waiting: 0, urgent: 0, total: 1, latest: now, issues: [] },
], days: 30 };
let notes: unknown[] = [];

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

function mount(initial: unknown[] = []) {
  notes = initial;
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox/spaces')) return ok(spaces);
    if (url.endsWith('/inbox/group-notes') && method === 'GET') return ok({ notes });
    if (url.endsWith('/group-notes/definition')) return ok({ saved: true });
    if (url.includes('/group-notes/') && method === 'DELETE') {
      const id = decodeURIComponent(url.split('/').pop()!);
      notes = (notes as { id: string }[]).filter((n) => n.id !== id);
      return ok({ deleted: true });
    }
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><GroupsSection /></QueryClientProvider>);
  return calls;
}
const block = (name: string) => screen.getAllByTestId('group-block').find((b) => within(b).queryByLabelText(`What belongs in ${name}`))!;

describe('Preferences → Groups', () => {
  it('lists the real groups and sub-groups, not the catch-alls', async () => {
    mount();
    await screen.findAllByTestId('group-block');
    expect(screen.getAllByTestId('group-block')).toHaveLength(1);
    expect(screen.getByLabelText('What belongs in HDFC')).toBeTruthy();
    expect(screen.getByLabelText('What belongs in UAN verification')).toBeTruthy();
    expect(screen.queryByLabelText('What belongs in Other')).toBeNull();
    expect(screen.queryByLabelText('What belongs in No group')).toBeNull();
  });

  it('saves what you write for a sub-group, with the group and sub-group it is for', async () => {
    const calls = mount();
    await screen.findAllByTestId('group-block');
    const sub = screen.getByLabelText('What belongs in Onboarding follow-ups');
    fireEvent.change(sub, { target: { value: 'candidates HDFC HR chases about their kit' } });
    fireEvent.click(within(sub.closest('[data-testid=sub-note]') as HTMLElement).getByTestId('definition-save'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/group-notes/definition'))).toBe(true));
    expect(JSON.parse(calls.find((c) => c.url.endsWith('/group-notes/definition'))!.body!)).toEqual({ space: 'HDFC', issue: 'Onboarding follow-ups', body: 'candidates HDFC HR chases about their kit' });
  });

  it('shows an existing definition and the lessons from moves, and forgets a lesson', async () => {
    const calls = mount([
      { id: 'd1', kind: 'definition', space: 'HDFC', issue: 'UAN verification', body: 'EPFO and UAN checks', createdAt: now },
      { id: 'l1', kind: 'lesson', space: 'HDFC', issue: 'UAN verification', body: 'it is about the UAN check', context: 'EPFO verification Confirmation', createdAt: now },
    ]);
    await screen.findAllByTestId('group-block');
    expect((screen.getByLabelText('What belongs in UAN verification') as HTMLInputElement).value).toBe('EPFO and UAN checks');
    const lessons = within(block('HDFC')).getByTestId('lessons');
    expect(lessons.textContent).toContain('it is about the UAN check');
    expect(lessons.textContent).toContain('EPFO verification Confirmation');
    fireEvent.click(within(lessons).getByTestId('lesson-forget'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/group-notes/l1'))).toBe(true));
    await waitFor(() => expect(screen.queryByTestId('lessons')).toBeNull());
  });

  it('does not offer Save until something changed', async () => {
    mount();
    await screen.findAllByTestId('group-block');
    const sub = screen.getByLabelText('What belongs in UAN verification').closest('[data-testid=sub-note]') as HTMLElement;
    expect((within(sub).getByTestId('definition-save') as HTMLButtonElement).disabled).toBe(true);
  });
});
