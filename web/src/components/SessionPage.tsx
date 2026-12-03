import { useQuery } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api, type SessionSummary } from '../lib/api';
import type { PageKind } from '../lib/tabs';
import { Instructions } from './Instructions';
import { GitChanges } from './GitChanges';
import { SessionSearch } from './SessionSearch';
import { MemorySection } from './SessionPanel';
import { DocsSection } from './Docs';
import { sessionLabel } from './StateBadge';

/**
 * One of a session's long side-panel sections at full width, in its own tab
 * (ROADMAP T3).
 *
 * The side panel is 19rem, which suits a glance and cramps a diff, a page of
 * AGENTS.md or a file search. The same components render here with the
 * room they need; the panel stays the at-a-glance summary.
 *
 * Tied to one session (question 9): the tab shows this session's page even
 * while another session is active elsewhere.
 */
export const PAGE_META: Record<PageKind, { title: string; icon: string }> = {
  instructions: { title: 'Instructions', icon: 'solar:document-text-bold-duotone' },
  changes: { title: 'Changes', icon: 'solar:code-file-bold-duotone' },
  files: { title: 'Files', icon: 'solar:magnifer-bold-duotone' },
  docs: { title: 'Docs', icon: 'solar:document-text-bold-duotone' },
  memory: { title: 'Memory', icon: 'solar:notebook-bold-duotone' },
};

export function SessionPage({
  sessionId,
  page,
  session,
  onOpenSession,
}: {
  sessionId: string;
  page: PageKind;
  session?: SessionSummary;
  /** Back to the conversation this page belongs to. */
  onOpenSession: () => void;
}) {
  const meta = PAGE_META[page];
  // Memory comes with the insights the panel already reads; the other pages
  // fetch their own data.
  const insights = useQuery({
    queryKey: ['insights', sessionId, 'page'],
    queryFn: () => api.insights(sessionId),
    enabled: page === 'memory',
    refetchInterval: 15_000,
  });
  const memory = insights.data?.memory;

  return (
    <div className="flex h-full min-h-0 flex-col" data-testid="session-page" data-page={page}>
      <div className="flex items-center gap-2 border-b border-border/60 px-5 py-2.5">
        <UIcon name={meta.icon} size={16} className="text-fg-muted" aria-hidden />
        <h1 className="text-[14px] font-medium text-fg">{meta.title}</h1>
        <span className="text-fg-subtle">·</span>
        <button
          type="button"
          onClick={onOpenSession}
          className="min-w-0 truncate text-[13px] text-fg-muted underline decoration-dotted underline-offset-2 hover:text-fg"
          title="Open the conversation"
        >
          {session ? sessionLabel(session) : sessionId}
        </button>
        {session?.workingDir && (
          <span className="ml-auto truncate font-mono text-[11.5px] text-fg-subtle" title={session.workingDir}>
            {session.workingDir}
          </span>
        )}
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-5xl px-5 py-4 text-[13px]">
          {page === 'instructions' && <Instructions sessionId={sessionId} />}
          {page === 'changes' && <GitChanges sessionId={sessionId} />}
          {page === 'files' && <SessionSearch sessionId={sessionId} runtime={session?.runtime} />}
          {page === 'docs' && <DocsSection sessionId={sessionId} />}
          {page === 'memory' && (
            <MemorySection memories={memory?.items ?? []} total={memory?.total ?? 0} loading={insights.isLoading} />
          )}
        </div>
      </div>
    </div>
  );
}
