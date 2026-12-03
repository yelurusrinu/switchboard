import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RoutineLine, fallbackAbout } from './RoutineLine';
import type { InboxItem } from '../lib/api';

afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const item = {
  id: 'gmail-thread-d1', source: 'gmail', title: 'RE: Pending checks for RH648396', sender: 'Kavisha Jain <kavisha@hdfc.bank.in>', summary: 's', priority: 'medium', status: 'pending', read: false, sourceTime: now,
  triage: { itemId: 'gmail-thread-d1', covers: '', ask: 'HDFC (Kavisha Jain, escalating Anil Rao): checks not triggered for RH648396', urgency: 'normal', forMe: true, suggestion: 'handover', updatedAt: now },
  space: { itemId: 'gmail-thread-d1', space: 'HDFC', issue: '' },
  routine: { none: true, reason: '' },
} as unknown as InboxItem;

type Call = { method: string; url: string; body?: string };
function mount(draft: () => Response | Promise<Response>) {
  const calls: Call[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ method: init?.method ?? 'GET', url, body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/routine/draft')) return draft();
    if (url.endsWith('/routines') && (init?.method ?? 'GET') === 'GET') return ok({ routines: [] });
    if (url.endsWith('/inbox/spaces')) return ok({ spaces: [{ name: 'HDFC', issues: [] }] });
    if (url.includes('/sessions')) return ok({ items: [{ sessionId: 's1', title: 'HDFC checks agent' }], total: 1 });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RoutineLine item={item} /></QueryClientProvider>);
  return calls;
}

const STEPS = '1. Extract the candidate details from the message (id, stage).\n2. Check whether the checks were triggered on our side.\n3. Find which checks are pending.\n4. Investigate whether the problem is ours or someone else\'s.\n5. If it is ours, prepare a fix and open a pull request.\n6. Draft a reply for my review.';

describe('Create a routine from a message: the two boxes are about the KIND of message', () => {
  it('fills "the message is about" and "what it should do" from the draft, not from this message', async () => {
    const calls = mount(() => new Response(JSON.stringify({ description: 'HDFC: mentions Equal checks not triggered, or checks pending, or a concealment error', instruction: STEPS, by: 'model' }), { status: 200 }));
    fireEvent.click(await screen.findByTestId('routine-create'));
    const form = await screen.findByTestId('routine-form');
    const about = within(form).getByTestId('routine-description-input') as HTMLTextAreaElement;
    expect(about.value).toBe('HDFC: mentions Equal checks not triggered, or checks pending, or a concealment error');
    const what = within(form).getByTestId('routine-what') as HTMLTextAreaElement;
    expect(what.value).toBe(STEPS);
    expect(what.value.split('\n')).toHaveLength(6);
    // Neither box carries what only fits this message.
    for (const leak of ['Kavisha', 'Anil', 'RH648396']) {
      expect(about.value).not.toContain(leak);
      expect(what.value).not.toContain(leak);
    }
    // It was asked for once, for this message, and nothing was saved by opening it.
    expect(calls.filter((c) => c.url.endsWith('/routine/draft'))).toHaveLength(1);
    expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/routines'))).toBe(false);
    expect(screen.getByTestId('routine-draft-note').textContent).toMatch(/KIND of message/);
  });

  it('shows that it is writing, and does not show a form with the old text meanwhile', async () => {
    let release: (r: Response) => void = () => {};
    mount(() => new Promise<Response>((r) => (release = r)));
    fireEvent.click(await screen.findByTestId('routine-create'));
    expect(await screen.findByTestId('routine-draft-pending')).toBeTruthy();
    expect(screen.queryByTestId('routine-form')).toBeNull();
    release(new Response(JSON.stringify({ description: 'HDFC: checks pending', instruction: '1. Check.\n2. Draft a reply for my review.', by: 'model' }), { status: 200 }));
    expect(await screen.findByTestId('routine-form')).toBeTruthy();
    expect(screen.queryByTestId('routine-draft-pending')).toBeNull();
  });

  it('when no suggestion can be written it says so and still gives something to edit, never an id', async () => {
    mount(() => new Response(JSON.stringify({ description: 'Pending checks', instruction: '1. Read it.\n2. Draft a reply for my review.', by: 'you', why: 'A suggestion could not be written, so this is a starting point. Edit it.' }), { status: 200 }));
    fireEvent.click(await screen.findByTestId('routine-create'));
    const form = await screen.findByTestId('routine-form');
    expect(screen.getByTestId('routine-draft-note').textContent).toMatch(/could not be written/);
    expect((within(form).getByTestId('routine-description-input') as HTMLTextAreaElement).value).toBe('Pending checks');
  });

  it('if the request itself fails the form still opens, with the plain starting point', async () => {
    mount(() => new Response('{}', { status: 500 }));
    fireEvent.click(await screen.findByTestId('routine-create'));
    const form = await screen.findByTestId('routine-form');
    expect(form).toBeTruthy();
    // Not the triage line that names people and ids.
    const v = (within(form).getByTestId('routine-description-input') as HTMLTextAreaElement).value;
    expect(v).not.toMatch(/Kavisha|Anil|RH648396/);
  });

  it('what is saved is what was in the boxes after the person edited them', async () => {
    const calls = mount(() => new Response(JSON.stringify({ description: 'HDFC: checks pending', instruction: STEPS, by: 'model' }), { status: 200 }));
    fireEvent.click(await screen.findByTestId('routine-create'));
    const form = await screen.findByTestId('routine-form');
    fireEvent.change(within(form).getByTestId('routine-description-input'), { target: { value: 'HDFC: checks pending or a concealment error' } });
    await waitFor(() => expect(within(form).getByRole('option', { name: /HDFC checks agent/ })).toBeTruthy());
    fireEvent.click(within(form).getByRole('option', { name: /HDFC checks agent/ }));
    fireEvent.click(within(form).getByTestId('routine-save'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/routines'))).toBe(true));
    const sent = JSON.parse(calls.find((c) => c.method === 'PUT' && c.url.endsWith('/routines'))!.body!);
    expect(sent.description).toBe('HDFC: checks pending or a concealment error');
    expect(sent.instruction).toBe(STEPS);
  });

  it('the failed-request fallback strips Re:, ids, numbers, emails and brackets', () => {
    expect(fallbackAbout('RE: Pending checks for RH648396')).toBe('Pending checks');
    expect(fallbackAbout('Fwd: RE: Invoice INV-20931 due 12/11/2026')).toBe('Invoice');
    expect(fallbackAbout('Priya (priya@x.in) asks about ticket #4821')).toBe('Priya asks about ticket');
    expect(fallbackAbout('RITM7894491 - RH654664 : RED Error')).toBe('RED Error');
    expect(fallbackAbout('Weekly sync notes')).toBe('Weekly sync notes');
    expect(fallbackAbout('RH648396')).toBe('');
  });
});
