import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { ApprovalsTray } from './ApprovalsTray';
import { beatPetAlive, clearPetAlive, petIsAlive, STALE_MS } from '../lib/petAlive';

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

const appr = { id: 'appr_1', clientId: 'c1', client: 'Claude Desktop', tool: 'send_reply', summary: 'Reply to Asha: "Yes, Friday works."', status: 'pending', createdAt: '2026-11-10T05:00:00Z' };
const ask = { sessionId: 's1', title: 'EPFO Debug', question: 'Deactivate the IAM user?', at: '2026-10-24T10:00:00Z' };

function stub(approvals: () => unknown[], asks: unknown[] = []) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('webkit', {
    messageHandlers: {
      pet: { postMessage: () => undefined },
      petAsk: { postMessage: async (m: { op: string }) => (m.op === 'snapshot' ? JSON.stringify({ page: 'Home', context: {}, suggestions: [], actions: [] }) : 'ok') },
    },
  });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
    if (url.endsWith('/mcp/approvals')) return new Response(JSON.stringify({ items: approvals() }), { status: 200 });
    if (url.includes('/mcp/approvals/')) return new Response(JSON.stringify({ status: init?.body?.toString().includes('decline') ? 'declined' : 'done', result: 'sent' }), { status: 200 });
    if (url.endsWith('/pet/asks')) return new Response(JSON.stringify({ items: asks }), { status: 200 });
    if (url.includes('/pet/briefing')) return new Response(JSON.stringify({ today: null, unseen: null, settings: {} }), { status: 200 });
    if (url.includes('/speech/status')) return new Response(JSON.stringify({ available: false }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: false }), { status: 200 });
    if (url.endsWith('/meetings')) return new Response(JSON.stringify({ items: [], templates: [] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  return calls;
}

const wrap = (ui: JSX.Element) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

describe('a send waiting for your yes comes from the pet', () => {
  it('shows who asked and what it would send, and Approve sends the yes', async () => {
    let pending = [appr];
    const calls = stub(() => pending);
    wrap(<FloatingPet />);
    const card = await screen.findByTestId('pet-approval');
    expect(card.textContent).toContain('Claude Desktop');
    expect(screen.getByTestId('pet-approval-what').textContent).toContain('send reply');
    expect(screen.getByTestId('pet-approval-summary').textContent).toContain('Friday works');
    pending = [];
    fireEvent.click(screen.getByTestId('approval-approve'));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/mcp/approvals/appr_1') && c.body === JSON.stringify({ decision: 'approve' }))).toBe(true));
    // The answer is seen for a moment even though the list no longer has it.
    expect((await screen.findByTestId('pet-approval-done')).textContent).toContain('Approved and sent');
    expect(screen.queryByTestId('approval-approve')).toBeNull();
  });

  it('Decline sends the no and says nothing was sent', async () => {
    let pending = [appr];
    const calls = stub(() => pending);
    wrap(<FloatingPet />);
    await screen.findByTestId('pet-approval');
    pending = [];
    fireEvent.click(screen.getByTestId('approval-decline'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/mcp/approvals/appr_1') && c.body === JSON.stringify({ decision: 'decline' }))).toBe(true));
    expect((await screen.findByTestId('pet-approval-done')).textContent).toContain('nothing was sent');
  });

  it('comes before an agent that is asking a question, which follows once it is decided', async () => {
    let pending = [appr];
    stub(() => pending, [ask]);
    wrap(<FloatingPet />);
    await screen.findByTestId('pet-approval');
    expect(screen.queryByTestId('pet-ask')).toBeNull();
    pending = [];
    fireEvent.click(screen.getByTestId('approval-decline'));
    await screen.findByTestId('pet-approval-done');
    fireEvent.click(screen.getByTestId('pet-approval-close'));
    expect(await screen.findByTestId('pet-ask')).toBeTruthy();
  });

  it('says how many more are waiting', async () => {
    stub(() => [appr, { ...appr, id: 'appr_2' }, { ...appr, id: 'appr_3' }]);
    wrap(<FloatingPet />);
    const card = await screen.findByTestId('pet-approval');
    expect(card.textContent).toContain('+2 more');
  });

  it('the pet announces it is up, so the main window does not draw its own copy', async () => {
    stub(() => []);
    wrap(<FloatingPet />);
    await waitFor(() => expect(petIsAlive()).toBe(true));
  });
});

describe('the corner card steps aside only while the pet is up', () => {
  it('with no pet (a browser, a phone, the pet switched off) it still shows, so a request is never missed', async () => {
    stub(() => [appr]);
    wrap(<ApprovalsTray />);
    expect(await screen.findByTestId('approvals')).toBeTruthy();
  });

  it('with the pet up it shows nothing: one messenger', async () => {
    beatPetAlive();
    const calls = stub(() => [appr]);
    wrap(<ApprovalsTray />);
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/mcp/approvals'))).toBe(true));
    await new Promise((r) => setTimeout(r, 100));
    expect(screen.queryByTestId('approvals')).toBeNull();
  });

  it('a pet that stopped beating (closed, crashed) no longer counts', () => {
    const t0 = 1_000_000;
    beatPetAlive(t0);
    expect(petIsAlive(t0 + 1_000)).toBe(true);
    expect(petIsAlive(t0 + STALE_MS + 1)).toBe(false);
    clearPetAlive();
    expect(petIsAlive(t0 + 10)).toBe(false);
  });
});
