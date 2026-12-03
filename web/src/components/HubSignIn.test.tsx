import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { HubSignIn } from './HubSignIn';

afterEach(() => (vi.unstubAllGlobals(), vi.restoreAllMocks()));

type Status = { domain: string; signedIn: boolean; email?: string; waiting?: boolean; denied?: boolean; error?: string; configAt?: string; configApplied?: string[] };
function stub(get: () => { available: boolean; status?: Status }) {
  const calls: { url: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, body: init?.body as string | undefined });
    if (url.endsWith('/hub/mac')) return new Response(JSON.stringify({ ...get(), defaultDomain: 'manager.dev.equal.in' }), { status: 200 });
    if (url.endsWith('/hub/mac/domain')) return new Response(JSON.stringify({ status: get().status }), { status: 200 });
    if (url.endsWith('/hub/mac/signin')) return new Response(JSON.stringify({ url: 'https://manager.dev.equal.in/api/v1/hub/login?flow=f1' }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  return calls;
}
const wrap = (ui: React.ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

describe('Sign in to the hub', () => {
  it('first open: the domain is filled in, and Sign in opens the browser at the hub', async () => {
    const calls = stub(() => ({ available: true, status: { domain: 'manager.dev.equal.in', signedIn: false } }));
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    wrap(<HubSignIn />);
    const field = (await screen.findByTestId('hub-domain')) as HTMLInputElement;
    expect(field.value).toBe('manager.dev.equal.in');
    fireEvent.click(screen.getByTestId('hub-signin-button'));
    await waitFor(() => expect(open).toHaveBeenCalled());
    expect(String(open.mock.calls[0][0])).toContain('/api/v1/hub/login?flow=');
    // The domain was not changed, so it was not re-saved.
    expect(calls.some((c) => c.url.endsWith('/hub/mac/domain'))).toBe(false);
  });

  it('a changed domain is saved before signing in', async () => {
    const calls = stub(() => ({ available: true, status: { domain: 'manager.dev.equal.in', signedIn: false } }));
    vi.spyOn(window, 'open').mockReturnValue(null);
    wrap(<HubSignIn />);
    fireEvent.change(await screen.findByTestId('hub-domain'), { target: { value: 'hub.other.example' } });
    fireEvent.click(screen.getByTestId('hub-signin-button'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/hub/mac/signin'))).toBe(true));
    const dom = calls.find((c) => c.url.endsWith('/hub/mac/domain'));
    expect(JSON.parse(dom!.body!)).toEqual({ domain: 'hub.other.example' });
    expect(calls.findIndex((c) => c.url.endsWith('/hub/mac/domain'))).toBeLessThan(calls.findIndex((c) => c.url.endsWith('/hub/mac/signin')));
  });

  it('not on the list: says access was requested, with no sign-in button, and waits', async () => {
    stub(() => ({ available: true, status: { domain: 'manager.dev.equal.in', signedIn: false, waiting: true, email: 'new@equal.in' } }));
    wrap(<HubSignIn />);
    const w = await screen.findByTestId('hub-waiting');
    expect(w.textContent).toContain('new@equal.in');
    expect(w.textContent).toContain('by itself');
    expect(screen.queryByTestId('hub-signin-button')).toBeNull();
  });

  it('refused: says so and offers to sign in again', async () => {
    stub(() => ({ available: true, status: { domain: 'manager.dev.equal.in', signedIn: false, denied: true } }));
    wrap(<HubSignIn />);
    expect((await screen.findByTestId('hub-denied')).textContent).toContain('No access');
    expect(screen.getByTestId('hub-retry')).toBeTruthy();
  });

  it('moves on by itself once signed in', async () => {
    let signed = false;
    stub(() => ({ available: true, status: { domain: 'manager.dev.equal.in', signedIn: signed, email: 'a@equal.in' } }));
    const done = vi.fn();
    wrap(<HubSignIn onDone={done} />);
    await screen.findByTestId('hub-signin');
    expect(done).not.toHaveBeenCalled();
    signed = true;
    await waitFor(() => expect(done).toHaveBeenCalled(), { timeout: 20_000 });
  }, 30_000);

  it('renders nothing where there is no hub (a hosted Manager, the web)', async () => {
    stub(() => ({ available: false }));
    const { container } = wrap(<HubSignIn />);
    await waitFor(() => expect(container.textContent).toBe(''));
  });
});
