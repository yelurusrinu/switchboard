import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';

// The reader's buttons follow the width of the panel they are in, not only the window: a drawer or a squeezed middle panel shows icons.
let panelWidth = 900;
beforeEach(() => {
  localStorage.setItem('dispatch.inbox-simple', 'off');
  vi.stubGlobal('ResizeObserver', class { constructor(private cb: () => void) {} observe() { this.cb(); } disconnect() {} unobserve() {} });
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
    const w = this.getAttribute('data-testid') === 'inbox-reader' ? panelWidth : 300;
    return { width: w, height: 40, top: 0, left: 0, right: w, bottom: 40, x: 0, y: 0, toJSON: () => ({}) } as DOMRect;
  });
});
afterEach(() => (vi.unstubAllGlobals(), vi.restoreAllMocks(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const items = [{ id: 'slack-1', source: 'slack', conn: 'slack', title: 'Question', summary: 's', sender: 'Asha', priority: 'high', status: 'pending', read: false, sourceTime: now, createdAt: now, updatedAt: now, fullContent: '[x] Asha: Question' }] as unknown as InboxItem[];

function open() {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/tasks')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items, sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting', itemId: 'slack-1' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
}

describe('Reader in a narrow panel', () => {
  it('shows the words on the buttons when the panel is wide enough', async () => {
    panelWidth = 900;
    open();
    const reader = await screen.findByTestId('inbox-reader');
    expect(reader.getAttribute('data-panel-narrow')).toBeNull();
    expect(within(screen.getByTestId('act-snooze')).getByText('Snooze')).toBeTruthy();
  });

  it('turns them into icons, labelled for screen readers, when it is not', async () => {
    panelWidth = 500;
    open();
    const reader = await screen.findByTestId('inbox-reader');
    expect(reader.getAttribute('data-panel-narrow')).toBe('true');
    const snooze = screen.getByTestId('act-snooze');
    expect(snooze.textContent).toBe('');
    expect(snooze.getAttribute('aria-label')).toBe('Snooze');
    expect(snooze.getAttribute('title')).toBe('Snooze (s)');
  });

  it('keeps one Close at the top right corner', async () => {
    panelWidth = 500;
    open();
    await screen.findByTestId('inbox-reader');
    const close = screen.getByTestId('reader-close');
    expect(close.className).toContain('right-2');
    expect(close.className).toContain('top-2');
    fireEvent.click(close);
  });
});
