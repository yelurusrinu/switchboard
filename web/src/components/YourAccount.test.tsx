import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { YourAccount } from './YourAccount';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

type World = { hub: Record<string, unknown>; ws: Record<string, unknown>; phones: { id: string; name: string; createdAt: string; lastSeenAt?: string }[] };
function mount(w: Partial<World> = {}) {
  const world: World = {
    hub: { available: true, status: { domain: 'hub.example.com', signedIn: true, email: 'asha@equal.in' } },
    ws: { configured: false, signedIn: false },
    phones: [],
    ...w,
  };
  const calls: { url: string; method: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/hub/mac')) return ok({ ...world.hub, defaultDomain: 'hub.example.com' });
    if (url.endsWith('/dispatch') && method === 'GET') return ok(world.ws);
    if (url.endsWith('/devices') && method === 'GET') return ok({ devices: world.phones, on: true });
    if (url.endsWith('/dispatch/signin')) return ok({ url: 'https://ws.example.com/login' });
    return ok({ ok: true });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><YourAccount /></QueryClientProvider>);
  return { calls };
}

describe('Preferences → Account: one identity', () => {
  it('signed out: one sign-in, and nothing about a workspace or phones to be confused by', async () => {
    mount({ hub: { available: true, status: { domain: 'hub.example.com', signedIn: false } }, ws: { configured: true, signedIn: false, label: 'stage' } });
    expect(await screen.findByTestId('hub-signin-button')).toBeTruthy();
    expect(screen.queryByTestId('account-workspace')).toBeNull();
    expect(screen.queryByTestId('account-devices')).toBeNull();
    expect(screen.queryByTestId('dispatch-signin')).toBeNull();
  });

  it('signed in: shows you once, and the devices, with this Mac first', async () => {
    mount();
    const you = await screen.findByTestId('account-you');
    expect(you.textContent).toContain('asha@equal.in');
    expect(you.textContent).toContain('hub.example.com');
    expect(within(await screen.findByTestId('account-devices')).getByTestId('device-this-mac').textContent).toContain('asha@equal.in');
  });

  it('with no workspace on this Mac, nothing about one is shown at all', async () => {
    mount({ ws: { configured: false, signedIn: false } });
    await screen.findByTestId('account-you');
    expect(screen.queryByTestId('account-workspace')).toBeNull();
  });

  it('with a workspace not yet joined, it is one more step under you, not a second login page', async () => {
    const { calls } = mount({ ws: { configured: true, signedIn: false, label: 'stage' } });
    const row = await screen.findByTestId('account-workspace');
    expect(row.textContent).toContain('One more step');
    expect(row.textContent).toContain('stage');
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    fireEvent.click(within(row).getByTestId('account-workspace-join'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('https://ws.example.com/login', '_blank', 'noopener'));
    expect(calls.some((c) => c.url.endsWith('/dispatch/signin'))).toBe(true);
  });

  it('a joined workspace is a line about the same person, with their role', async () => {
    mount({ ws: { configured: true, signedIn: true, label: 'stage', identity: { email: 'asha@equal.in', role: 'member' } } });
    const row = await screen.findByTestId('account-workspace');
    expect(row.textContent).toContain('stage');
    expect(row.textContent).toContain('member');
    expect(within(row).queryByTestId('account-workspace-join')).toBeNull();
  });

  it('one Sign out leaves both: the workspace first, then the hub', async () => {
    const { calls } = mount({ ws: { configured: true, signedIn: true, label: 'stage' } });
    fireEvent.click(await screen.findByTestId('account-signout'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/hub/mac/signout'))).toBe(true));
    const order = calls.filter((c) => c.method === 'POST').map((c) => c.url.split('/api/v1')[1]);
    expect(order).toEqual(['/dispatch/signout', '/hub/mac/signout']);
  });

  it('Sign out with no workspace only signs out of the hub', async () => {
    const { calls } = mount();
    fireEvent.click(await screen.findByTestId('account-signout'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/hub/mac/signout'))).toBe(true));
    expect(calls.some((c) => c.url.endsWith('/dispatch/signout'))).toBe(false);
  });

  it('phones are devices under you: listed, unpairable, and a way to pair another', async () => {
    const { calls } = mount({ phones: [{ id: 'p1', name: "Asha's iPhone", createdAt: '2026-11-01T10:00:00Z', lastSeenAt: '2026-11-14T10:00:00Z' }] });
    const list = await screen.findByTestId('account-devices');
    await waitFor(() => expect(within(list).getAllByTestId('device-phone')).toHaveLength(1));
    expect(within(list).getByTestId('device-phone').textContent).toContain("Asha's iPhone");
    fireEvent.click(within(list).getByTestId('device-unpair'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/devices/p1'))).toBe(true));
    const opened: string[] = [];
    window.addEventListener('wm-open-preferences', (e) => opened.push((e as CustomEvent<{ section: string }>).detail.section), { once: true });
    fireEvent.click(within(list).getByTestId('device-add-phone'));
    expect(opened).toEqual(['phone']);
  });

  it('says when the company has not published connection settings, and never prints a date for "never"', async () => {
    mount({ hub: { available: true, status: { domain: 'hub.example.com', signedIn: true, email: 'a@equal.in', configNone: true } } });
    expect((await screen.findByTestId('hub-config-none')).textContent).toContain('has not published');
    expect(screen.getByTestId('account-you').textContent).not.toMatch(/1\/1\/(1|0001)/);
  });

  it('shows the pull time when there was one, and what it applied', async () => {
    mount({ hub: { available: true, status: { domain: 'hub.example.com', signedIn: true, email: 'a@equal.in', configAt: '2026-11-14T10:00:00Z', configApplied: ['google', 'slack'] } } });
    const you = await screen.findByTestId('account-you');
    expect(you.textContent).toContain('Connection settings pulled');
    expect(you.textContent).toContain('google, slack');
  });
});
