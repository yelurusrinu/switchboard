import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FleetView } from './FleetView';
import type { SessionSummary } from '../lib/api';

afterEach(() => vi.unstubAllGlobals());

const s = (id: string, title: string) => ({ sessionId: id, title, state: 'RUNNING', serverId: 'local', rawStatus: '', transcriptBytes: 1, archived: false, watched: false }) as unknown as SessionSummary;

describe('FleetView', () => {
  it('shows each working agent: what it was asked, its last steps (failed ones marked), its last words', async () => {
    const now = new Date().toISOString();
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      expect(url).toContain('/fleet?ids=a,b');
      return new Response(JSON.stringify({ sessions: {
        a: { asked: 'Fix the flaky webhook test', steps: [{ tool: 'bash', what: 'Run payment tests', at: now, failed: true }, { tool: 'read', what: 'webhook_test.go', at: now }], lastText: 'Found it: the test races the retry timer.', lastAt: now },
      } }), { status: 200 });
    }));
    const open = vi.fn();
    render(<QueryClientProvider client={new QueryClient()}><FleetView sessions={[s('a', 'Payments'), s('b', 'Docs')]} onOpenSession={open} onClose={() => {}} /></QueryClientProvider>);
    const cards = await screen.findAllByTestId('fleet-card');
    expect(cards).toHaveLength(2);
    expect(await within(cards[0]).findByText('Run payment tests')).toBeTruthy();
    expect(cards[0].textContent).toContain('Fix the flaky webhook test');
    expect(cards[0].textContent).toContain('Found it: the test races the retry timer.');
    expect(within(cards[0]).getByLabelText('failed')).toBeTruthy();
    expect(cards[1].textContent).toContain('Nothing recorded yet.');
    fireEvent.click(cards[0]);
    expect(open).toHaveBeenCalledWith('a');
  });
});
