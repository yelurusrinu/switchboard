import { useState } from 'react';
import { Spinner, UIcon } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { api, type GitFileChange } from '../lib/api';

/**
 * What the session changed on disk.
 *
 * The transcript says what the agent did. This says what it left behind, which
 * is the question you ask before trusting the first: a session that reports
 * success while leaving forty modified files is a different situation from one
 * that touched three, and nothing in the transcript distinguishes them.
 *
 * Read-only. There is no stage, commit or discard here, because a panel that
 * can quietly alter a repository is a far larger promise than one that reports
 * on it, and there would be no undo for a mis-click.
 */

/**
 * git's letters, in words.
 *
 * The letters are git's own vocabulary and mean nothing to someone who has not
 * memorised them, so each carries a word. Colour is never the only signal:
 * every state has a letter and a name as well.
 */
const STATE: Record<string, { label: string; tone: string }> = {
  M: { label: 'modified', tone: 'text-warning' },
  A: { label: 'added', tone: 'text-success' },
  D: { label: 'deleted', tone: 'text-danger' },
  R: { label: 'renamed', tone: 'text-info' },
  C: { label: 'copied', tone: 'text-info' },
  U: { label: 'conflicted', tone: 'text-danger' },
};

function describe(file: GitFileChange): { label: string; tone: string } {
  if (file.untracked) return { label: 'new', tone: 'text-success' };
  /*
   * The staged side wins when both are set.
   *
   * A file staged as added and then edited again is, in the sentence a reader
   * is composing, "added": the later edit is a detail of the same act.
   */
  const letter = file.staged || file.unstaged || '';
  return STATE[letter] ?? { label: letter.toLowerCase() || 'changed', tone: 'text-fg-muted' };
}

export function GitChanges({ sessionId }: { sessionId: string }) {
  const git = useQuery({
    queryKey: ['git', sessionId],
    queryFn: () => api.gitStatus(sessionId),
    /*
     * Refetched, but not eagerly. A working tree changes while an agent runs,
     * so a figure from five minutes ago is worse than none; a shorter interval
     * would mean shelling out to git constantly for a panel that may be shut.
     */
    staleTime: 15_000,
    refetchInterval: 30_000,
    retry: false,
  });

  if (git.isLoading) return <Spinner size="sm" label="Reading the repository" />;

  const status = git.data;

  /*
   * Not a repository is a normal answer, not an empty state to apologise for.
   * Plenty of sessions run in /tmp.
   */
  if (!status?.repository) {
    return (
      <p className="text-[12px] text-fg-subtle">
        This session is not running inside a git repository.
      </p>
    );
  }

  return (
    <div className="space-y-2">
      <p className="flex flex-wrap items-center gap-1.5 text-[12px] text-fg-muted">
        <UIcon name="solar:branching-paths-up-bold-duotone" size={13} className="text-fg-subtle" aria-hidden />
        {status.detached ? (
          // Not a blank where a branch belongs, which looks broken rather than
          // informative.
          <span className="font-medium text-warning">detached HEAD</span>
        ) : (
          <span className="font-medium text-fg">{status.branch}</span>
        )}
        {/* Only when there is an upstream: zero ahead and zero behind means
            both "in step" and "no remote", which are different facts. */}
        {status.hasUpstream && (status.ahead > 0 || status.behind > 0) && (
          <span>
            {status.ahead > 0 && `${status.ahead} ahead`}
            {status.ahead > 0 && status.behind > 0 && ', '}
            {status.behind > 0 && `${status.behind} behind`}
          </span>
        )}
      </p>

      {status.files.length === 0 ? (
        <p className="text-[12px] text-fg-subtle">Nothing changed. The working tree is clean.</p>
      ) : (
        <>
          <ul className="space-y-0.5">
            {status.files.map((file) => (
              <ChangedFile key={file.path} sessionId={sessionId} file={file} />
            ))}
          </ul>
          {/* The real figure, when the list is capped. A repository mid-rebase
              can report thousands and the panel does not need them all to say
              "a lot". */}
          {status.total > status.files.length && (
            <p className="text-[12px] text-fg-subtle">
              Showing {status.files.length} of {status.total} changed files.
            </p>
          )}
        </>
      )}
    </div>
  );
}

/**
 * One file, with its diff a click away.
 *
 * Collapsed by default and fetched only when opened, because a status is small
 * and a diff is not: loading every diff to render the list would send megabytes
 * to describe rows nobody has looked at.
 */
function ChangedFile({ sessionId, file }: { sessionId: string; file: GitFileChange }) {
  const [open, setOpen] = useState(false);
  const state = describe(file);

  const diff = useQuery({
    queryKey: ['git', sessionId, 'diff', file.path, Boolean(file.staged)],
    queryFn: () => api.gitDiff(sessionId, file.path, Boolean(file.staged) && !file.unstaged),
    enabled: open,
    staleTime: 15_000,
    retry: false,
  });

  return (
    <li>
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        // Untracked files have no diff to show against the index.
        disabled={file.untracked}
        className="flex w-full items-start gap-1.5 rounded px-1 py-0.5 text-left transition-colors enabled:hover:bg-bg-subtle/60 disabled:cursor-default"
      >
        <span className={`mt-px w-11 shrink-0 text-[12px] ${state.tone}`}>{state.label}</span>
        {/* Truncated from the left: the end of a path identifies it, and
            "backend/internal/api/..." identifies nothing. */}
        <span className="min-w-0 flex-1 truncate text-[12px] text-fg" dir="rtl" title={file.path}>
          {file.path}
        </span>
      </button>

      {file.renamedFrom && (
        <p className="px-1 text-[12px] text-fg-subtle" dir="rtl">
          from {file.renamedFrom}
        </p>
      )}

      {open && (
        <div className="mt-1 px-1">
          {diff.isLoading ? (
            <Spinner size="sm" label="Loading the diff" />
          ) : diff.isError ? (
            <p className="text-[12px] text-danger">That diff could not be read.</p>
          ) : (
            /*
             * Wrapped, not scrolled sideways.
             *
             * A 284px panel and unwrapped code means every line runs off the
             * right edge, so reading a diff would mean scrolling horizontally
             * for each one. `whitespace-pre-wrap` keeps the indentation that
             * makes a diff readable while letting long lines fold; the same
             * fault the plan paragraph had, and the same fix.
             */
            <pre className="max-h-64 overflow-y-auto whitespace-pre-wrap break-all rounded bg-bg-subtle/60 p-2 text-[11px] leading-snug text-fg">
              {diff.data?.diff?.trim() || 'No textual diff. The file may be binary.'}
            </pre>
          )}
        </div>
      )}
    </li>
  );
}
