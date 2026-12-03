/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ApprovalsTray } from './ApprovalsTray';
import { AIAccessSection } from './AIAccess';
import { toolAction } from '../lib/tools';

afterEach(() => vi.unstubAllGlobals());

function wrap(node: React.ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}

describe('ApprovalsTray', () => {
  it('shows nothing until an app asks, then approves what it shows', async () => {
    const calls: { url: string; body?: string }[] = [];
    let items = [{ id: 'appr_1', clientId: 'c1', client: 'Claude Desktop', tool: 'slack_message', summary: 'Slack priya@acme.com: running late', status: 'pending', createdAt: '' }];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string });
      if (url.includes('/mcp/approvals/appr_1')) {
        items = [];
        return new Response(JSON.stringify({ status: 'done' }), { status: 200 });
      }
      return new Response(JSON.stringify({ items }), { status: 200 });
    }));
    wrap(<ApprovalsTray />);
    expect(await screen.findByText('Claude Desktop wants to slack message')).toBeTruthy();
    expect(screen.getByText(/running late/)).toBeTruthy();
    fireEvent.click(screen.getByTestId('approval-approve'));
    await waitFor(() => expect(calls.some((c) => c.url.includes('/mcp/approvals/appr_1') && c.body?.includes('approve'))).toBe(true));
    await waitFor(() => expect(screen.queryByTestId('approvals')).toBeNull());
  });
});

describe('AI access', () => {
  it('lists the assistant, adds an app and shows its token once', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST' && url.endsWith('/mcp/clients')) {
        return new Response(JSON.stringify({ client: { id: 'c2', name: 'Cursor', maxRisk: 'read', builtin: false, createdAt: '' }, token: 'dmcp_secret' }), { status: 201 });
      }
      return new Response(JSON.stringify({
        items: [{ id: 'c1', name: 'Switchboard assistant', maxRisk: 'send', builtin: true, createdAt: '' }],
        activity: [{ client: 'Switchboard assistant', tool: 'inbox_done', risk: 'change', outcome: 'ok', ms: 3, at: new Date().toISOString() }],
        endpoint: 'http://127.0.0.1:7788/mcp',
      }), { status: 200 });
    }));
    wrap(<AIAccessSection />);
    expect(await screen.findByText('Assistant (⌘J)')).toBeTruthy();
    expect(screen.getByText('inbox_done')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('App name'), { target: { value: 'Cursor' } });
    fireEvent.click(screen.getByTestId('mcp-add'));
    expect(await screen.findByText('dmcp_secret')).toBeTruthy();
    expect(screen.getByText(/shown once/)).toBeTruthy();
  });
});

describe('toolAction', () => {
  it('runs the server tool with mapped args and returns its text', async () => {
    let seen: { url: string; body: unknown } | null = null;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      seen = { url, body: JSON.parse(String(init?.body)) };
      return new Response(JSON.stringify({ text: 'Marked 2 done' }), { status: 200 });
    }));
    const after = vi.fn();
    const a = toolAction({ type: 'inbox.done', tool: 'inbox_done', description: 'Done', args: (p) => ({ ids: p.ids }), after });
    expect(await a.run({ ids: ['a', 'b'] })).toBe('Marked 2 done');
    expect(seen!.url).toContain('/tools/inbox_done');
    expect(seen!.body).toEqual({ args: { ids: ['a', 'b'] } });
    expect(after).toHaveBeenCalled();
  });
});
