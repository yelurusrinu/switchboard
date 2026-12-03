import { useMemo, useState } from 'react';
import { SearchInput, Spinner } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { api, type SessionSummary } from '../lib/api';
import { formatBytes, sessionLabel } from './StateBadge';
import { KIND_FOR_STATE, StateIndicator } from './StateIndicator';

/**
 * Pick an existing session to resume.
 *
 * The sidebar can already open any session, but only ones it happens to be
 * showing: it defaults to a recent window and caps at a page, and on this
 * machine that is 500 of 1,500. Finding an older session meant widening the
 * recency filter, scrolling, and hoping. Resuming is a deliberate act with a
 * session already in mind, so it belongs beside "new" as its own choice rather
 * than as a side effect of browsing.
 *
 * Deliberately unfiltered, unlike the sidebar. `onlyActive` and the recency
 * window exist to keep the sidebar readable; someone who came here to resume has
 * already decided which session they mean, and hiding it would be the same
 * failure the sidebar has.
 */

/** How many to show. Enough to scan, few enough not to stall on 1,500 rows. */
const LIMIT = 60;

export function ResumeSessionPicker({
  onResume,
}: {
  onResume: (sessionId: string) => void;
}) {
  const [query, setQuery] = useState('');

  const sessions = useQuery({
    // The query is part of the key so each search is its own cache entry, and
    // typing does not repeatedly invalidate one shared result.
    queryKey: ['resume-candidates', query],
    queryFn: () =>
      api.sessions({
        q: query.trim() || undefined,
        limit: LIMIT,
        // No recency window and no "only active": see the note above.
        onlyActive: false,
        sort: 'recent',
      }),
  });

  const items: SessionSummary[] = useMemo(
    // An archived session is deliberately absent: restoring it is a different
    // decision, offered on its own row in the sidebar.
    () => (sessions.data?.items ?? []).filter((s) => !s.archived),
    [sessions.data],
  );

  return (
    <div className="space-y-3">
      <div>
        <SearchInput
          autoFocus
          inputSize="sm"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          onClear={() => setQuery('')}
          placeholder="Search by name, project, or path…"
          aria-label="Search sessions to resume"
        />
        <p className="mt-1 text-xs text-fg-muted">
          Every session, including ones older than the sidebar's window.
        </p>
      </div>

      {sessions.isLoading ? (
        <div className="flex justify-center py-8">
          <Spinner size="sm" label="Loading sessions" />
        </div>
      ) : sessions.isError ? (
        <p className="py-6 text-center text-[13px] text-danger">
          {(sessions.error as Error).message}
        </p>
      ) : items.length === 0 ? (
        <p className="py-8 text-center text-[13px] text-fg-muted">
          {query.trim() ? 'No session matches that.' : 'No sessions yet.'}
        </p>
      ) : (
        <ul className="max-h-80 divide-y divide-border/50 overflow-y-auto rounded-lg border border-border">
          {items.map((session) => (
            <li key={session.sessionId}>
              <button
                type="button"
                onClick={() => onResume(session.sessionId)}
                className="flex w-full items-start gap-2 px-2.5 py-2 text-left transition-colors hover:bg-bg-subtle/60"
              >
                <span className="pt-0.5">
                  <StateIndicator kind={KIND_FOR_STATE[session.state]} size={12} />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] text-fg">
                    {sessionLabel(session)}
                  </span>
                  <span className="block truncate text-[12px] text-fg-subtle">
                    {session.workingDir || session.project || 'No project'}
                  </span>
                </span>
                {/* Size is the one cheap signal of how much work is in a session,
                    which is what tells two similarly-named ones apart. */}
                <span className="shrink-0 pt-0.5 text-[12px] tabular-nums text-fg-subtle">
                  {formatBytes(session.transcriptBytes)}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}

      {sessions.data?.hasMore && (
        <p className="text-center text-xs text-fg-subtle">
          Showing the {LIMIT} most recent. Search to narrow it down.
        </p>
      )}
    </div>
  );
}
