import { useQuery } from '@tanstack/react-query';
import { Tooltip, UIcon } from '@equal-work/ui';
import { api, type SessionCost } from '../lib/api';

/** $0.0035 → "<$0.01", $2.832 → "$2.83", $1234.5 → "$1,235". */
export function formatUSD(usd: number): string {
  if (usd > 0 && usd < 0.01) return '<$0.01';
  if (usd >= 1000) return `$${Math.round(usd).toLocaleString()}`;
  return `$${usd.toFixed(2)}`;
}

/** The one-line answer for a session's cost, or null when it has none. */
export function costLabel(cost: SessionCost | null | undefined): string | null {
  if (!cost) return null;
  if (cost.plan) return 'Included in plan';
  if (!cost.priced) return 'No price for this model';
  return formatUSD(cost.usd);
}

/**
 * A session's cost (ROADMAP S2), as a row in the side panel's Context
 * section. Absent when it cannot be known, rather than a guess.
 */
export function SessionCostRow({ sessionId, refreshKey = 0 }: { sessionId: string; refreshKey?: number }) {
  const query = useQuery({
    queryKey: ['cost', sessionId, refreshKey],
    queryFn: () => api.sessionCost(sessionId),
    staleTime: 60_000,
  });
  const cost = query.data?.cost ?? null;
  const label = costLabel(cost);
  if (!label) return null;
  const why = cost?.plan
    ? `Runs on your ${cost.planName ?? 'subscription'}, so there is no per-token cost.`
    : cost?.source === 'ccusage'
      ? 'Estimated by ccusage from the CLI’s logs at API list prices.'
      : 'Estimated from this session’s tokens at API list prices (LiteLLM table).';
  return (
    <div className="flex items-center justify-between gap-2 text-[12px]" data-testid="session-cost">
      <span className="flex items-center gap-1 text-fg-muted">
        <UIcon name="solar:wallet-money-linear" size={13} aria-hidden />
        Cost
      </span>
      <Tooltip content={why} side="left">
        <span className={cost?.plan ? 'text-fg-muted' : 'font-medium tabular-nums text-fg'}>{label}</span>
      </Tooltip>
    </div>
  );
}

/**
 * Today's and the last week's spend on Home, from ccusage (Claude Code and
 * Codex). jcode on a subscription has no spend to add, so the figure is
 * labelled as what it covers. Absent when ccusage is not available.
 */
export function SpendSummary() {
  const query = useQuery({ queryKey: ['costs', 'daily'], queryFn: api.dailyCosts, staleTime: 5 * 60_000 });
  const days = query.data?.days ?? [];
  if (!query.data?.available || days.length === 0) return null;
  const today = new Date().toISOString().slice(0, 10);
  const todayUSD = days.find((d) => d.date === today)?.usd ?? 0;
  const weekStart = new Date(Date.now() - 6 * 86_400_000).toISOString().slice(0, 10);
  const weekUSD = days.filter((d) => d.date >= weekStart).reduce((sum, d) => sum + d.usd, 0);
  const max = Math.max(...days.map((d) => d.usd), 0.0001);
  return (
    <div className="mt-2 flex items-center gap-4 text-[12px] text-fg-muted" data-testid="spend-summary">
      <Tooltip
        side="bottom"
        content="Claude Code and Codex spend at API list prices, from ccusage. jcode sessions on a subscription are included in your plan."
      >
        <span className="flex items-center gap-1.5">
          <UIcon name="solar:wallet-money-linear" size={14} aria-hidden />
          <span>
            Today <span className="font-medium tabular-nums text-fg">{formatUSD(todayUSD)}</span>
          </span>
          <span>
            · 7 days <span className="font-medium tabular-nums text-fg">{formatUSD(weekUSD)}</span>
          </span>
        </span>
      </Tooltip>
      <span className="flex h-4 items-end gap-0.5" aria-hidden>
        {days.slice(-14).map((d) => (
          <span
            key={d.date}
            title={`${d.date}: ${formatUSD(d.usd)}`}
            className="w-1.5 rounded-sm bg-brand-400/60"
            style={{ height: `${Math.max(8, (d.usd / max) * 100)}%` }}
          />
        ))}
      </span>
    </div>
  );
}
