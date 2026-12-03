/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { PetNewsCard } from './PetNews';
import { petNewsOn } from '../lib/petNews';
import type { InboxItem } from '../lib/api';

afterEach(() => (vi.unstubAllGlobals(), localStorage.clear()));
const item = { id: 'slack-dm-D1', source: 'slack', title: 'invoice', summary: 'send it', sender: 'Asha', status: 'pending', read: false, sourceTime: '2026-10-14T10:00:00Z',
  triage: { ask: 'Asha wants the invoice', urgency: 'high', forMe: true, suggestion: 'done', updatedAt: '' } } as InboxItem;
const mount = (props: Partial<Parameters<typeof PetNewsCard>[0]> = {}) => {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
    return new Response('{}', { status: 200 });
  }));
  const onClose = vi.fn();
  const onOpen = vi.fn();
  const onReply = vi.fn();
  render(<QueryClientProvider client={new QueryClient()}><PetNewsCard news={{ item, count: 2, line: item.triage!.ask, read: true }} onClose={onClose} onOpen={onOpen} onReply={onReply} {...props} /></QueryClientProvider>);
  return { calls, onClose, onOpen, onReply };
};

describe('PetNewsCard', () => {
  it('scrolls a long message instead of cutting it off', () => {
    mount({ news: { item, count: 1, line: 'word '.repeat(300), read: true } });
    expect(screen.getByTestId('pet-news-line').className).not.toContain('line-clamp');
    // The whole card scrolls, not just the message (see PetCardShell).
    const scroll = screen.getByTestId('pet-card-scroll');
    expect(scroll.className).toContain('overflow-y-auto');
    expect(scroll.className).toContain('max-h-[calc(100vh-7rem)]');
  });

  it('the buttons under a long message scroll with it, and the close button does not', () => {
    mount({ news: { item, count: 1, line: 'word '.repeat(300), read: true } });
    const scroll = screen.getByTestId('pet-card-scroll');
    expect(scroll.contains(screen.getByTestId('pet-news-line'))).toBe(true);
    expect(scroll.contains(screen.getByTestId('pet-news-actions'))).toBe(true);
    expect(scroll.contains(screen.getByTestId('pet-news-off'))).toBe(true);
    // The message has no scroll box of its own inside the card.
    expect(screen.getByTestId('pet-news-line-open').className).not.toContain('overflow');
    expect(scroll.contains(screen.getByTestId('pet-news-close'))).toBe(false);
  });

  it('shows who, the read, urgency and the suggested action first', () => {
    mount();
    expect(screen.getByTestId('pet-news-line').textContent).toBe('Asha wants the invoice');
    expect(screen.getByText('Urgent')).toBeTruthy();
    expect(screen.getByText('+1 more')).toBeTruthy();
    const buttons = screen.getByTestId('pet-news-actions').querySelectorAll('button');
    expect(buttons[0].textContent).toBe('Done');
  });

  it('marks done here, with undo', async () => {
    const { calls } = mount();
    fireEvent.click(screen.getByTestId('pet-news-done'));
    await screen.findByText('Marked done');
    expect(calls.find((c) => c.method === 'PATCH')?.body).toBe(JSON.stringify({ status: 'done' }));
    fireEvent.click(screen.getByTestId('pet-news-undo'));
    await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH').at(-1)?.body).toBe(JSON.stringify({ status: 'pending' })));
  });

  it('sends Reply to the Inbox, and can be turned off', () => {
    const { onReply, onClose } = mount();
    fireEvent.click(screen.getByTestId('pet-news-reply'));
    expect(onReply).toHaveBeenCalledWith('slack-dm-D1');
    expect(onClose).toHaveBeenCalled();
    fireEvent.click(screen.getByTestId('pet-news-off'));
    expect(petNewsOn()).toBe(false);
  });

  it('opens the message when you click what the card says, not only the sender or the button', () => {
    const { onOpen, onClose } = mount();
    fireEvent.click(screen.getByTestId('pet-news-line-open'));
    expect(onOpen).toHaveBeenCalledWith('slack-dm-D1');
    expect(onClose).toHaveBeenCalled();
  });
});
