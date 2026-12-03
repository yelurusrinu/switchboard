import { useState, type ReactNode } from 'react';
import { ProgressBar, Spinner } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { SessionCostRow } from './CostLine';
import { api, type ProviderUsage, type SessionContext, type SessionSnapshot, type UsageReport } from '../lib/api';

/**
 * The Info tab of the session pane: how full the context is (and what the session has cost), how much of each provider's allowance
 * is left, and the facts about the session (provider, folder, link, id). Reference, not action: it sits in its own tab so the
 * Tasks tab stays about what the agent is doing. Moved back from the old stack of folding sections; the code is theirs.
 */

function Empty({ children }: { children: ReactNode }) {
  return <p className="py-1 text-[12px] text-fg-muted">{children}</p>;
}

function Block({ title, badge, children }: { title: string; badge?: string; children: ReactNode }) {
  return (
    <section className="rounded-lg border border-border/50 bg-bg/40" data-testid={`info-${title.toLowerCase()}`}>
      <div className="flex items-center gap-2 px-2.5 py-2 text-xs font-medium text-fg">
        <span className="flex-1">{title}</span>
        {badge && <span className="font-mono text-[12px] text-fg-muted">{badge}</span>}
      </div>
      <div className="border-t border-border/40 px-2.5 py-2">{children}</div>
    </section>
  );
}

function ContextSection({ context, loading }: { context?: SessionContext; loading: boolean }) {
  if (loading) return <Spinner size="sm" label="Loading context" />;
  if (!context || !context.usedTokens) {
    return <Empty>This session has not recorded any token usage.</Empty>;
  }

  const { usedTokens, outputTokens, cacheReadTokens, windowTokens, totalOutputTokens, turns } =
    context;

  /**
   * The bar is filled against the session's own peak, which is a measured lower
   * bound on the model's window rather than a published limit.
   *
   * That means it reads as "how close is this to the most context this session
   * has ever held", which is a true statement, instead of a percentage of a
   * number nobody verified. An earlier version used per-model constants and
   * would have shown 402% for a real session, so the figure is deliberately not
   * called a percentage of the limit.
   */
  const ratio = windowTokens > 0 ? Math.min(usedTokens / windowTokens, 1) : 0;
  const atPeak = windowTokens > 0 && usedTokens >= windowTokens;
  // A window from the model price table (S3) is the model's limit, so the bar
  // is a real percentage; an observed one is only this session's peak.
  const published = context.windowSource === 'published';
  const percent = Math.round(ratio * 100);

  return (
    <div className="space-y-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="font-mono text-sm text-fg">{formatTokens(usedTokens)}</span>
        <span className="text-[12px] text-fg-muted">in context</span>
      </div>
      {windowTokens > 0 && (
        <>
          <ProgressBar
            value={ratio * 100}
            max={100}
            size="md"
            tone={published ? (percent >= 90 ? 'danger' : percent >= 80 ? 'warning' : 'brand') : atPeak ? 'warning' : 'brand'}
          />
          <p className="text-[12px] text-fg-muted" data-testid="context-window">
            {published
              ? `${percent}% of ${formatTokens(windowTokens)} window.`
              : atPeak
                ? 'The largest context this session has held.'
                : `Peak so far ${formatTokens(windowTokens)}.`}
          </p>
        </>
      )}
      <dl className="grid grid-cols-2 gap-x-2 gap-y-0.5 text-[12px] text-fg-muted">
        {cacheReadTokens > 0 && <Fact label="Cached" value={formatTokens(cacheReadTokens)} />}
        <Fact label="Last reply" value={formatTokens(outputTokens)} />
        {totalOutputTokens > 0 && <Fact label="Written" value={formatTokens(totalOutputTokens)} />}
        {turns > 0 && <Fact label="Turns" value={String(turns)} />}
        {context.model && <Fact label="Model" value={context.model} />}
      </dl>
      {/* The harness reports no context limit, so the absence is stated rather
          than left as a gap the reader has to interpret. */}
      <p className="text-[12px] text-fg-subtle">
        {published
          ? "The window is the model's published limit (LiteLLM price table)."
          : "This model's limit is not known, so this is measured, not a percentage of its window."}
      </p>
    </div>
  );
}

/** Compact token counts: 476,589 reads as 477K at a glance. */
function formatTokens(value: number): string {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 10_000) return `${Math.round(value / 1000)}K`;
  if (value >= 1_000) return `${(value / 1000).toFixed(1)}K`;
  return String(value);
}

/**
 * Whether a provider's failure is a rate limit rather than a real problem.
 *
 * Anthropic's usage API answers 429 to a second call within a couple of
 * minutes, so this is the overwhelmingly common failure and it resolves without
 * anyone doing anything. Matched on the provider's own words rather than a
 * status code, because that is all jcode passes through.
 */
function isRateLimited(error: string): boolean {
  return /429|rate.?limit/i.test(error);
}

/** How old a carried-over reading is, in words. */
function describeAge(iso?: string): string {
  if (!iso) return 'a moment ago';
  const seconds = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (seconds < 90) return 'a moment ago';
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.round(minutes / 60);
  return hours === 1 ? 'an hour ago' : `${hours} hours ago`;
}

function UsageSection({
  providers,
  loading,
  failed,
  stale,
}: {
  providers: ProviderUsage[];
  loading: boolean;
  failed: boolean;
  stale?: boolean;
}) {
  if (loading) return <Spinner size="sm" label="Loading limits" />;
  if (failed && providers.length === 0) return <Empty>Usage limits are not available.</Empty>;
  // A provider with no windows and no error has nothing to report; hiding it
  // keeps the section about allowances rather than listing every credential.
  const withLimits = providers.filter((p) => p.limits.length > 0 || p.error);
  if (withLimits.length === 0) return <Empty>No provider reports usage limits.</Empty>;

  return (
    <div className="space-y-2.5">
      {stale && <p className="text-[12px] text-warning">Showing the last known values.</p>}
      {withLimits.map((p) => (
        <div key={p.provider} className="space-y-1">
          <p className="truncate text-[12px] font-medium text-fg" title={p.provider}>
            {p.provider}
          </p>
          {/* Numbers first, when there are any.

              The error used to replace them entirely, so a momentary 429 from
              Anthropic emptied the section and it read as "no allowance left"
              rather than "ask again shortly". The backend now keeps the last
              good reading, so the usual case is real numbers with a note about
              their age. */}
          {p.limits.map((l) => (
            <div key={l.name}>
              <div className="flex items-baseline justify-between gap-2 text-[12px] text-fg-muted">
                <span className="truncate">{l.name}</span>
                <span className="font-mono">{Math.round(l.usagePercent)}%</span>
              </div>
              <ProgressBar
                value={l.usagePercent}
                max={100}
                size="sm"
                tone={l.usagePercent > 90 ? 'danger' : l.usagePercent > 70 ? 'warning' : 'success'}
              />
              {l.resetIn && <p className="text-[12px] text-fg-muted">resets in {l.resetIn}</p>}
            </div>
          ))}
          {p.error && (
            // Rate limited is not the same as no allowance left, so the failure
            // is stated rather than rendered as an empty bar. "Provider did not
            // report usage" was technically true and useless: it read as a fault
            // to investigate, when in practice it is Anthropic answering 429 to
            // a second call inside a couple of minutes and clearing itself.
            <p className="text-[12px] text-fg-subtle">
              {p.limits.length > 0
                ? `Last checked ${describeAge(p.staleSince)}; the provider is rate limiting usage checks.`
                : isRateLimited(p.error)
                  ? 'The provider is rate limiting usage checks. This clears on its own.'
                  : 'Provider did not report usage.'}
            </p>
          )}
        </div>
      ))}
    </div>
  );
}

function SessionFacts({
  sessionId,
  snapshot,
}: {
  sessionId: string;
  snapshot?: SessionSnapshot;
}) {
  const [copied, setCopied] = useState(false);
  return (
    <dl className="grid grid-cols-[auto,1fr] gap-x-2 gap-y-1 text-[12px]">
      {snapshot?.provider && <Fact label="Provider" value={snapshot.provider} />}
      {snapshot?.workingDir && <Fact label="Directory" value={snapshot.workingDir} mono />}
      {snapshot?.connectionState && <Fact label="Link" value={snapshot.connectionState} />}
      <dt className="text-fg-muted">ID</dt>
      <dd className="min-w-0">
        <button
          type="button"
          // The id is what you need to reach this session from a terminal, and
          // it is too long to retype from a screen.
          onClick={() => {
            void navigator.clipboard?.writeText(sessionId);
            setCopied(true);
            window.setTimeout(() => setCopied(false), 1500);
          }}
          className="block w-full truncate text-left font-mono text-[12px] text-fg-muted hover:text-fg"
          title="Copy session id"
        >
          {copied ? 'Copied' : sessionId}
        </button>
      </dd>
    </dl>
  );
}

function Fact({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <>
      <dt className="text-fg-muted">{label}</dt>
      <dd className={`min-w-0 truncate text-fg ${mono ? 'font-mono text-[12px]' : ''}`} title={value}>
        {value}
      </dd>
    </>
  );
}

/**
 * The highest provider usage, for the collapsed Limits header.
 *
 * A section that is closed by default still has to answer the question people
 * open it for, which is "am I close to a limit". The worst window is that
 * answer; the detail behind it is what the section is for.
 */
function peakLimit(report?: UsageReport): string | undefined {
  if (!report?.providers?.length) return undefined;
  let peak = -1;
  for (const provider of report.providers) {
    for (const limit of provider.limits) {
      if (limit.usagePercent > peak) peak = limit.usagePercent;
    }
  }
  return peak < 0 ? undefined : `${Math.round(peak)}%`;
}

/** The pane's Info tab. */
export function SessionInfo({
  sessionId,
  snapshot,
  context,
  contextLoading,
  refreshKey = 0,
}: {
  sessionId: string;
  snapshot?: SessionSnapshot;
  context?: SessionContext;
  contextLoading: boolean;
  refreshKey?: number;
}) {
  const usage = useQuery({
    queryKey: ['usage'],
    queryFn: () => api.usage(),
    // The provider rate limits this hard enough to return 429 on a second call, so the client asks rarely and the server caches.
    refetchInterval: 120_000,
    staleTime: 60_000,
    retry: false,
  });
  return (
    <div className="space-y-2" data-testid="session-info">
      <Block title="Context" badge={context?.usedTokens ? formatTokens(context.usedTokens) : undefined}>
        <ContextSection context={context} loading={contextLoading} />
        <div className="mt-2 border-t border-border/40 pt-2">
          <SessionCostRow sessionId={sessionId} refreshKey={refreshKey} />
        </div>
      </Block>
      <Block title="Limits" badge={peakLimit(usage.data)}>
        <UsageSection
          providers={usage.data?.providers ?? []}
          loading={usage.isLoading}
          failed={usage.isError || Boolean(usage.data?.error)}
          stale={usage.data?.stale}
        />
      </Block>
      <Block title="Session">
        <SessionFacts sessionId={sessionId} snapshot={snapshot} />
      </Block>
    </div>
  );
}
