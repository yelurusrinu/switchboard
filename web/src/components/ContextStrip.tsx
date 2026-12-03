import { useQuery } from '@tanstack/react-query';
import { Tooltip, UIcon } from '@equal-work/ui';
import { api } from '../lib/api';
import { useState } from 'react';
import { FileSelector } from './FileSelector';
import { baseName } from '../lib/paths';

/**
 * Where the next message will land (ROADMAP T7, decision D11): folder, branch
 * and pull request, in one slim line directly above the message box.
 *
 * Read just before sending, which is why it sits here and not in a header:
 * the box's own row is for things you act on while writing (attach, model,
 * send); this line is the context those actions happen in.
 *
 * Refreshes on focus, after each turn (the caller bumps `refreshKey`), and
 * every 60 seconds while visible (question 26). The PR comes from `gh` on the
 * host when it is installed and signed in, and is simply absent otherwise
 * (question 24); non-GitHub remotes show the branch only (question 25).
 */
export function SessionContextStrip({
  sessionId,
  workingDir,
  refreshKey = 0,
  onOpenChanges,
  middle,
  children,
}: {
  sessionId: string;
  workingDir: string;
  refreshKey?: number;
  /** Clicking the branch opens the Changes view. */
  onOpenChanges?: () => void;
  /** Right-hand controls (details toggle, the session menu). */
  children?: React.ReactNode;
  /**
   * Fills the gap between the chips and the right-hand controls: the
   * "agent is working" strip, so it takes no row of its own.
   */
  middle?: React.ReactNode;
}) {
  const git = useQuery({
    queryKey: ['git', sessionId, refreshKey],
    queryFn: () => api.gitStatus(sessionId),
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
    staleTime: 10_000,
    enabled: workingDir !== '',
  });
  const pr = useQuery({
    queryKey: ['pr', sessionId, git.data?.branch ?? null, refreshKey],
    queryFn: () => api.sessionPR(sessionId),
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
    staleTime: 30_000,
    enabled: Boolean(git.data?.repository && git.data.branch),
  });

  const folder = baseName(workingDir);
  const status = git.data;
  const dirty = (status?.total ?? 0) > 0;
  const request = pr.data?.pr ?? null;

  // The app's own browser, not Finder: it works the same in every OS and
  // browser, and on a shared server it shows the server's files, which is
  // where the session actually runs.
  const [browsing, setBrowsing] = useState(false);
  const openFolder = () => {
    if (workingDir) setBrowsing(true);
  };

  const chip =
    'inline-flex min-w-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[12px] text-fg-muted transition-colors hover:bg-bg-subtle hover:text-fg';

  return (
    <div
      data-testid="context-strip"
      className="mx-auto mb-1.5 flex max-w-4xl items-center gap-1 px-1 text-[12px]"
    >
      {workingDir ? (
        <Tooltip content={`${workingDir}  (click to browse)`} side="top">
          <button type="button" onClick={openFolder} className={chip} aria-label={`Folder ${workingDir}`}>
            <UIcon name="solar:folder-with-files-linear" size={14} aria-hidden />
            <span className="truncate">{folder}</span>
          </button>
        </Tooltip>
      ) : (
        <span className="px-1.5 text-fg-subtle">No folder reported</span>
      )}

      {status?.repository && status.branch && (
        <Tooltip
          content={[
            status.detached ? 'Detached HEAD' : `Branch ${status.branch}`,
            status.hasUpstream ? `${status.ahead} ahead, ${status.behind} behind` : 'No upstream',
            dirty ? `${status.total} changed file${status.total === 1 ? '' : 's'}` : 'Clean',
          ].join(' · ')}
          side="top"
        >
          <button type="button" onClick={onOpenChanges} className={chip} data-testid="context-branch">
            <UIcon name="solar:branching-paths-up-linear" size={14} aria-hidden />
            <span className="max-w-[16rem] truncate font-mono text-[11.5px]">{status.branch}</span>
            {status.hasUpstream && status.ahead > 0 && <span className="tabular-nums">↑{status.ahead}</span>}
            {status.hasUpstream && status.behind > 0 && <span className="tabular-nums">↓{status.behind}</span>}
            {dirty && <span aria-label="uncommitted changes" className="h-1.5 w-1.5 rounded-full bg-warning" />}
          </button>
        </Tooltip>
      )}

      {request && (
        <Tooltip content={`${request.title} · ${request.state}${request.checks ? ` · checks ${request.checks}` : ''}`} side="top">
          <a href={request.url} target="_blank" rel="noreferrer" className={chip} data-testid="context-pr">
            <UIcon
              name={request.state === 'merged' ? 'solar:check-circle-linear' : 'solar:code-scan-linear'}
              size={14}
              aria-hidden
              className={request.state === 'merged' ? 'text-brand-400' : undefined}
            />
            <span className="tabular-nums">PR #{request.number}</span>
            <span className="text-fg-subtle">{request.state}</span>
            {request.checks === 'passing' && <span className="text-success" aria-label="checks passing">✓</span>}
            {request.checks === 'failing' && <span className="text-danger" aria-label="checks failing">✗</span>}
            {request.checks === 'pending' && <span className="text-warning" aria-label="checks running">●</span>}
          </a>
        </Tooltip>
      )}

      <span className="flex min-w-0 flex-1 items-center justify-center overflow-hidden px-2">{middle}</span>
      {children}
      <FileSelector
        open={browsing}
        onClose={() => setBrowsing(false)}
        title={folder}
        startPath={workingDir}
        mode="browse"
      />
    </div>
  );
}
