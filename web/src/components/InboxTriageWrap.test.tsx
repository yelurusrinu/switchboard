import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import type { InboxItem } from '../lib/api';

/** The AI panel's main button: a long agent name wraps inside a narrow button, the same as the agent chip beside Reply and Done. */
afterEach(() => { cleanup(); vi.unstubAllGlobals(); localStorage.clear(); sessionStorage.clear(); });

const now = new Date().toISOString();
const long = 'You are a worker clearing HDFC onboarding pending requests one by one and reporting back';
const item = {
  id: 'gmail-1', source: 'gmail', conn: 'gmail', title: 'Onboarding Pending', summary: 's', sender: 'Priya', priority: 'high', status: 'pending', read: false,
  sourceTime: now, createdAt: now, updatedAt: now, fullContent: '--- d ---\nFrom: Priya <p@x.in>\n\nPlease clear these.',
  triage: { suggestion: 'handover', ask: 'Clear the pending list', urgency: 'high', forMe: true, reason: 'bank', sessionId: 's-long', decision: '', auto: false },
} as unknown as InboxItem;

describe('the AI panel button with a long agent name', () => {
  it('wraps the name in a narrow button, three lines at most, with the whole name as its tooltip', async () => {
    localStorage.setItem('dispatch.inbox-simple', 'off');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
      if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [item], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false }] });
      if (url.includes('/sessions?') || url.endsWith('/sessions')) return ok({ items: [{ sessionId: 's-long', title: long, state: 'IDLE', project: '/w/hdfc', attention: [] }], total: 1 });
      if (url.includes('/tasks')) return ok({ items: [] });
      return ok({});
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting', itemId: 'gmail-1' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    const btn = await screen.findByTestId('triage-accept');
    const label = screen.getByTestId('triage-accept-label');
    expect(label.textContent).toBe(`Hand to ${long}`);
    expect(label.className).toContain('line-clamp-3');
    expect(label.className).toContain('break-words');
    expect(btn.className).toContain('max-w-[14rem]');
    expect(btn.className).not.toContain('max-w-[20rem]');
    expect(btn.className).toContain('h-auto');
    expect(btn.getAttribute('title')).toBe(`Hand to ${long}`);
  });
});
