import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Onboarding } from './Onboarding';

function stub(pack: string) {
  const puts: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === 'PUT') { puts.push(String(init.body)); return new Response('{}', { status: 200 }); }
    if (url.includes('/voice/config')) return new Response(JSON.stringify({ pack }), { status: 200 });
    return new Response(JSON.stringify({ name: 'Asha Rao' }), { status: 200 });
  }));
  return puts;
}
const show = (onOpenTalk = () => {}) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Onboarding onOpenTalk={onOpenTalk} />
    </QueryClientProvider>,
  );

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

describe('Onboarding', () => {
  it('walks welcome, pick type, first question, then opens Talk', async () => {
    const puts = stub('');
    const open = vi.fn();
    show(open);
    fireEvent.click(await screen.findByText('Get started'));
    fireEvent.click(screen.getByText('Factory / plant'));
    await screen.findByText('Try your first question');
    expect(puts).toEqual([JSON.stringify({ pack: 'factory' })]);
    fireEvent.click(screen.getByText('Open Talk'));
    expect(open).toHaveBeenCalled();
    expect(screen.queryByTestId('onboarding')).toBeNull();
  });

  it('never shows once a type is chosen', async () => {
    stub('software');
    show();
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    expect(screen.queryByTestId('onboarding')).toBeNull();
  });

  it('skip hides it and is remembered', async () => {
    stub('');
    show();
    fireEvent.click(await screen.findByText('Skip for now'));
    expect(screen.queryByTestId('onboarding')).toBeNull();
    expect(localStorage.getItem('onboarding-skipped')).toBe('1');
  });
});
