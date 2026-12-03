/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { PetDraftCard, usePetDraft } from './PetDraft';
import { PetMemorySection } from './PetMemorySection';

// The pet's "Draft ready" card: shows a draft an agent left, opens it, is closed for good (until the draft
// goes), and can be turned off.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const at = new Date().toISOString();

function Harness({ onOpen }: { onOpen: (id: string) => void }) {
  const p = usePetDraft();
  return p.draft ? <PetDraftCard draft={p.draft} more={p.more} onClose={() => p.dismiss(p.draft!)} onOpen={onOpen} /> : <span data-testid="none">none</span>;
}

function stub(items: unknown[], off = false, keepOnDismiss = false) {
  const calls: { url: string; method: string; body?: string }[] = [];
  let current = items;
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/pet/drafts') && method === 'GET') return ok({ items: current, off });
    if (url.includes('/pet/drafts/') && method === 'DELETE') {
      const id = decodeURIComponent(url.split('/').pop()!);
      if (!keepOnDismiss) current = (current as { itemId: string }[]).filter((d) => d.itemId !== id);
      return ok({ ok: true });
    }
    if (url.endsWith('/pet/drafts/off')) return ok({ off: JSON.parse(String(init?.body)).off });
    if (url.includes('/pet/memory')) return ok({ memories: [] });
    if (url.includes('/pet/briefing')) return ok({});
    return ok({});
  }));
  return calls;
}
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;

describe('Draft ready card', () => {
  it('shows the subject and who it is to, says nothing is sent, and opens the draft', async () => {
    stub([{ itemId: 'gmail-thread-1', subject: 'Re: Onboarding Kit Not approved', to: 'Mamta Todai', at }]);
    const onOpen = vi.fn();
    render(wrap(<Harness onOpen={onOpen} />));
    const card = await screen.findByTestId('pet-draft');
    expect(screen.getByTestId('pet-draft-subject').textContent).toBe('Re: Onboarding Kit Not approved');
    expect(card.textContent).toContain('To Mamta Todai');
    expect(card.textContent).toContain('Nothing is sent from here');
    fireEvent.click(screen.getByTestId('pet-draft-open'));
    expect(onOpen).toHaveBeenCalledWith('gmail-thread-1');
  });

  it('closing it tells the server and shows the next one, with a count', async () => {
    const calls = stub([{ itemId: 'a', subject: 'First', at }, { itemId: 'b', subject: 'Second', at }]);
    render(wrap(<Harness onOpen={() => {}} />));
    expect((await screen.findByTestId('pet-draft')).textContent).toContain('+1 more');
    fireEvent.click(screen.getByTestId('pet-draft-close'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/drafts/a'))).toBe(true));
    await waitFor(() => expect(screen.getByTestId('pet-draft-subject').textContent).toBe('Second'));
  });

  it('a closed card stays closed even if the server still lists the draft', async () => {
    // The server forgets a draft when closed, but the next look can race it; the card must not pop back.
    stub([{ itemId: 'a', subject: 'First', at }], false, true);
    render(wrap(<Harness onOpen={() => {}} />));
    await screen.findByTestId('pet-draft');
    fireEvent.click(screen.getByTestId('pet-draft-close'));
    await waitFor(() => expect(screen.queryByTestId('pet-draft')).toBeNull());
    await new Promise((r) => setTimeout(r, 150));
    expect(screen.queryByTestId('pet-draft')).toBeNull();
  });

  it('shows nothing when there are no drafts', async () => {
    stub([]);
    render(wrap(<Harness onOpen={() => {}} />));
    expect(await screen.findByTestId('none')).toBeTruthy();
  });

  it('can be turned off and on from Preferences → Your pet', async () => {
    const calls = stub([], false);
    render(wrap(<PetMemorySection />));
    const box = (await screen.findByTestId('draft-ready-on')) as HTMLInputElement;
    expect(box.checked).toBe(true);
    fireEvent.click(box);
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/pet/drafts/off'))).toBe(true));
    expect(JSON.parse(calls.find((c) => c.url.endsWith('/pet/drafts/off'))!.body!)).toEqual({ off: true });
  });
});
