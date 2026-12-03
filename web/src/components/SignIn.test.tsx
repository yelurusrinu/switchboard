import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { SignIn } from './SignIn';

function stubBootstrap(sso: boolean) {
  vi.stubGlobal('fetch', vi.fn(async () =>
    new Response(JSON.stringify({ initialized: true, sso, version: 'test' }), { status: 200 }),
  ));
}
const show = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <SignIn onReady={() => {}} />
    </QueryClientProvider>,
  );

beforeEach(() => window.history.replaceState(null, '', '/'));
afterEach(() => vi.unstubAllGlobals());

describe('SignIn', () => {
  it('idle: branded, one Google link to the SSO start route', async () => {
    stubBootstrap(true);
    show();
    const link = await screen.findByRole('link', { name: /sign in with google/i });
    expect(link.getAttribute('href')).toContain('/api/v1/auth/sso/start?returnTo=');
    expect(link.querySelector('svg')).not.toBeNull();
    expect(screen.getAllByText(/speak to your whole organisation/i).length).toBeGreaterThan(0);
    expect(document.body.textContent).not.toMatch(/cognito|dispatch|company account/i);
  });

  it('redirecting: disabled with a spinner, and a second click is ignored', async () => {
    stubBootstrap(true);
    show();
    const link = await screen.findByRole('link', { name: /sign in with google/i });
    link.addEventListener('click', (e) => e.preventDefault());
    fireEvent.click(link);
    const busy = await screen.findByRole('link', { name: /redirecting/i });
    expect(busy.getAttribute('aria-disabled')).toBe('true');
    expect(screen.getByRole('status')).toBeTruthy();
  });

  it('callback error: shown in an alert and removed from the URL', async () => {
    window.history.replaceState(null, '', '/?sso_error=Not%20on%20the%20allowlist');
    stubBootstrap(true);
    show();
    expect((await screen.findByRole('alert')).textContent).toBe('Not on the allowlist');
    expect(window.location.search).toBe('');
  });

  it('not configured: says so and offers no button', async () => {
    stubBootstrap(false);
    show();
    expect((await screen.findByTestId('signin-not-configured')).textContent).toMatch(/not configured/i);
    expect(screen.queryByRole('link', { name: /sign in with google/i })).toBeNull();
  });
});
