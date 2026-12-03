import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';
import { PetCardShell, tailClass } from './PetCardShell';

/**
 * The little point of a pet card aims at the pet. The shell opens cards toward the middle of the screen, so with the pet
 * on the left the card is to its right and the point must be on the card's LEFT corner. It used to be on the right always.
 */
beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

const draft = { itemId: 'gmail-2', subject: 'Re: Friday', to: 'asha@x.in', at: '2026-11-12T04:00:00Z' };

function mount() {
  vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: () => undefined }, petAsk: { postMessage: async () => 'ok' } } });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/pet/drafts')) return ok({ items: [draft] });
    if (url.includes('/pet/briefing')) return ok({ today: null, unseen: null, settings: {} });
    if (url.includes('/speech/status')) return ok({ available: false });
    if (url.endsWith('/inbox')) return ok({ available: false });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><FloatingPet /></QueryClientProvider>);
}
const side = (s: 'left' | 'right') => act(() => (window as unknown as { __petState: (x: unknown) => void }).__petState({ side: s }));
const tail = () => screen.getByTestId('pet-card-tail');

describe('the pointer of a pet card', () => {
  it('is on the right corner when the pet is on the right, and on the left corner when it is on the left', async () => {
    mount();
    await screen.findByTestId('pet-draft');
    expect(tail().className).toContain('right-6');
    expect(tail().className).not.toContain('left-');
    side('left');
    expect(tail().className).toContain('left-[22px]');
    expect(tail().className).not.toContain('right-6');
    // And it follows the pet back when it is carried across the screen.
    side('right');
    expect(tail().className).toContain('right-6');
    expect(tail().className).not.toContain('left-');
  });

  it('every kind of card uses it: the card itself says which side it points to', async () => {
    mount();
    const card = await screen.findByTestId('pet-draft');
    expect(card.getAttribute('data-tail')).toBe('right');
    side('left');
    expect(screen.getByTestId('pet-draft').getAttribute('data-tail')).toBe('left');
  });

  it('a card shown on its own (no pet around it) points right, as before', () => {
    render(<PetCardShell>hello</PetCardShell>);
    expect(tail().className).toContain('right-6');
    expect(tailClass('left')).not.toBe(tailClass('right'));
  });

  it('a left-side pet with a chat open still lays the card out to its right', async () => {
    mount();
    await screen.findByTestId('pet-draft');
    side('left');
    fireEvent(screen.getByTestId('pet-button'), new MouseEvent('pointerdown', { bubbles: true, screenX: 5, screenY: 5 }));
    fireEvent(screen.getByTestId('pet-button'), new MouseEvent('pointerup', { bubbles: true, screenX: 5, screenY: 5 }));
    await screen.findByTestId('pet-chat');
    expect(screen.getByTestId('floating-pet').getAttribute('data-side')).toBe('left');
  });
});
