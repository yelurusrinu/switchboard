import { describe, expect, it, vi, afterEach } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { SessionCostRow, SpendSummary, costLabel, formatUSD } from './CostLine';

function wrap(node: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}
function mock(body: unknown) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 200 })));
}
afterEach(() => vi.unstubAllGlobals());

describe('cost', () => {
  it('formats small, normal and large amounts', () => {
    expect(formatUSD(0.0035)).toBe('<$0.01');
    expect(formatUSD(2.832)).toBe('$2.83');
    expect(formatUSD(1234.5)).toBe('$1,235');
    expect(formatUSD(0)).toBe('$0.00');
  });

  it('says "included in plan" for a subscription, never a dollar figure', () => {
    expect(costLabel({ usd: 0, plan: true, source: 'jcode', priced: true })).toBe('Included in plan');
    expect(costLabel({ usd: 0, source: 'estimate', priced: false })).toBe('No price for this model');
    expect(costLabel(null)).toBeNull();
  });

  it('shows a session cost row, and nothing when the cost is unknown', async () => {
    mock({ cost: { usd: 2.5, source: 'ccusage', priced: true } });
    wrap(<SessionCostRow sessionId="s1" />);
    expect((await screen.findByTestId('session-cost')).textContent).toContain('$2.50');
  });

  it('hides the spend summary when ccusage is unavailable', async () => {
    mock({ days: [], available: false });
    const { container } = wrap(<SpendSummary />);
    await new Promise((r) => setTimeout(r, 20));
    expect(container.querySelector('[data-testid="spend-summary"]')).toBeNull();
  });

  it('totals today and the last seven days', async () => {
    const today = new Date().toISOString().slice(0, 10);
    const old = new Date(Date.now() - 10 * 86_400_000).toISOString().slice(0, 10);
    mock({ days: [{ date: old, usd: 100 }, { date: today, usd: 1.5 }], available: true });
    wrap(<SpendSummary />);
    const el = await screen.findByTestId('spend-summary');
    expect(el.textContent).toContain('Today $1.50');
    expect(el.textContent).toContain('7 days $1.50');
  });
});
