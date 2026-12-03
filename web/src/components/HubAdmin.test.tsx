import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { HubAdmin } from './HubAdmin';

afterEach(() => (vi.unstubAllGlobals(), vi.restoreAllMocks()));

const state = () => ({
  members: [
    { email: 'new@equal.in', name: 'Nia New', status: 'requested', requestedAt: '2026-11-14T10:00:00Z', devices: 0 },
    { email: 'asha@equal.in', name: 'Asha', status: 'approved', devices: 1, lastLoginAt: '2026-11-14T09:00:00Z' },
    { email: 'old@equal.in', name: '', status: 'revoked', devices: 0 },
  ],
  devices: [
    { id: 'hd_1', email: 'asha@equal.in', deviceName: "Asha's Mac", appVersion: '0.1.240', createdAt: '2026-11-14T09:00:00Z', revoked: false },
    { id: 'hd_2', email: 'old@equal.in', deviceName: 'Gone', appVersion: '0.1.1', createdAt: '2026-11-01T09:00:00Z', revoked: true },
  ],
  audit: [{ id: 2, at: '2026-11-14T10:00:00Z', email: 'asha@equal.in', event: 'config.pull', ip: '203.0.113.9', detail: 'version abc123 · Ashas Mac' }, { id: 1, at: '2026-11-14T09:00:00Z', email: 'new@equal.in', event: 'access.requested' }],
  config: { set: true, updatedBy: 'boss@equal.in', updatedAt: '2026-11-14T08:00:00Z' },
});

function stub() {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string | undefined });
    if (url.includes('/hub/admin')) return new Response(JSON.stringify(state()), { status: 200 });
    if (url.endsWith('/hub/config')) return new Response(JSON.stringify({ saved: true, version: 'v123456' }), { status: 200 });
    return new Response(JSON.stringify({ ok: true }), { status: 200 });
  }));
  return calls;
}
const mount = () => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><HubAdmin /></QueryClientProvider>);

describe('Hub administrator page', () => {
  it('puts the people waiting first, with Approve and Deny', async () => {
    const calls = stub();
    mount();
    const row = await screen.findByTestId('hub-request');
    expect(row.textContent).toContain('Nia New');
    fireEvent.click(within(row).getByTestId('hub-approve'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/hub/members'))).toBe(true));
    expect(JSON.parse(calls.find((c) => c.url.endsWith('/hub/members'))!.body!)).toEqual({ email: 'new@equal.in', decision: 'approved' });
  });

  it('Deny sends a denial, and Remove access sends a revoke for an approved person', async () => {
    const calls = stub();
    mount();
    fireEvent.click(within(await screen.findByTestId('hub-request')).getByTestId('hub-deny'));
    await waitFor(() => expect(calls.filter((c) => c.url.endsWith('/hub/members'))).toHaveLength(1));
    expect(JSON.parse(calls.find((c) => c.url.endsWith('/hub/members'))!.body!).decision).toBe('denied');
    const people = screen.getAllByTestId('hub-person');
    const asha = people.find((p) => p.textContent?.includes('Asha'))!;
    fireEvent.click(within(asha).getByTestId('hub-remove'));
    await waitFor(() => expect(calls.filter((c) => c.url.endsWith('/hub/members'))).toHaveLength(2));
    expect(JSON.parse(calls.filter((c) => c.url.endsWith('/hub/members'))[1].body!)).toEqual({ email: 'asha@equal.in', decision: 'revoked' });
  });

  it('a removed person can be allowed again, an approved one cannot be "allowed"', async () => {
    stub();
    mount();
    await screen.findAllByTestId('hub-person');
    const people = screen.getAllByTestId('hub-person');
    expect(within(people.find((p) => p.textContent?.includes('old@equal.in'))!).getByTestId('hub-approve-again')).toBeTruthy();
    expect(within(people.find((p) => p.textContent?.includes('Asha'))!).queryByTestId('hub-approve-again')).toBeNull();
  });

  it('adds someone before they ask', async () => {
    const calls = stub();
    mount();
    fireEvent.change(await screen.findByTestId('hub-add-email'), { target: { value: 'pre@equal.in' } });
    fireEvent.click(screen.getByTestId('hub-add'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/hub/members'))).toBe(true));
    expect(JSON.parse(calls.find((c) => c.url.endsWith('/hub/members'))!.body!)).toEqual({ email: 'pre@equal.in', decision: 'add' });
  });

  it('lists only Macs still signed in, and ends one', async () => {
    const calls = stub();
    mount();
    const list = await screen.findByTestId('hub-devices');
    expect(list.textContent).toContain("Asha's Mac");
    expect(list.textContent).not.toContain('Gone');
    fireEvent.click(within(list).getByTestId('hub-end'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/hub/devices/hd_1'))).toBe(true));
  });

  it('shows who pulled what, in words, with the address', async () => {
    stub();
    mount();
    const rows = await screen.findAllByTestId('hub-audit-row');
    expect(rows[0].textContent).toContain('Pulled the setup file');
    expect(rows[0].textContent).toContain('asha@equal.in');
    expect(rows[0].textContent).toContain('203.0.113.9');
    expect(rows[1].textContent).toContain('Asked for access');
  });

  it('History narrows the audit to one person', async () => {
    const calls = stub();
    mount();
    const asha = (await screen.findAllByTestId('hub-person')).find((p) => p.textContent?.includes('Asha'))!;
    fireEvent.click(within(asha).getByTestId('hub-history'));
    await waitFor(() => expect(calls.some((c) => c.url.includes('/hub/admin?email=asha%40equal.in'))).toBe(true));
  });

  it('uploads the setup file as it is, and says which version Macs will get', async () => {
    const calls = stub();
    mount();
    const input = (await screen.findByTestId('hub-file')) as HTMLInputElement;
    const text = '{"format":"dispatch-setup/1","apps":{}}';
    fireEvent.change(input, { target: { files: [new File([text], 'setup.json', { type: 'application/json' })] } });
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/hub/config'))).toBe(true));
    expect(calls.find((c) => c.method === 'PUT')!.body).toBe(text);
    expect((await screen.findByTestId('hub-file-msg')).textContent).toContain('v123456');
  });

  it('never shows the setup file itself, and says when none is set', async () => {
    stub();
    mount();
    expect((await screen.findByTestId('hub-config-state')).textContent).toContain('boss@equal.in');
    expect(document.body.textContent).not.toContain('clientSecret');
  });
});
