import { useEffect, useMemo, useState } from 'react';
import { Spinner, UIcon } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { api, type BrowseEntry } from '../lib/api';
import { SessionSearch } from './SessionSearch';

/**
 * Files, in the session's right pane: the session's own folder, one level at a time.
 *
 * This was a search box inside an accordion: it answered "where is this text" and could not answer the plainer
 * question "what is in this folder". Opening it showed nothing until you typed. Now it opens on the folder the agent
 * works in, with a breadcrumb to go up, folders first, then files; a file opens in place, and a search box on top
 * finds text across the folder (the old search is kept, not removed).
 *
 * Read-only, like everything else in the pane. The list comes from the same /browse the file selector uses, which
 * keeps to the person's workspace, so this cannot show more than the rest of the app can.
 */
export function SessionFiles({ root, sessionId, runtime }: { root?: string; sessionId: string; runtime?: string }) {
  const [path, setPath] = useState(root ?? '');
  const [open, setOpen] = useState<BrowseEntry | null>(null);
  const [finding, setFinding] = useState(false);

  // The session's folder arrives with its snapshot; start there when it does.
  useEffect(() => {
    if (root) setPath((p) => p || root);
  }, [root]);

  const listing = useQuery({
    queryKey: ['session-files', path],
    queryFn: () => api.browseFiles(path || undefined),
    enabled: Boolean(path),
    staleTime: 5_000,
    retry: false,
  });

  const crumbs = useMemo(() => breadcrumbs(root ?? '', path), [root, path]);

  if (!root) return <p className="text-[12px] text-fg-muted">This session has no folder yet.</p>;

  return (
    <div className="space-y-2" data-testid="session-files">
      <div className="flex items-center gap-1">
        <nav aria-label="Folder" className="flex min-w-0 flex-1 flex-wrap items-center gap-x-0.5 text-[12px] text-fg-muted">
          {crumbs.map((c, i) => (
            <span key={c.path} className="flex items-center gap-0.5">
              {i > 0 && <span className="text-fg-subtle">/</span>}
              <button
                type="button"
                onClick={() => {
                  setPath(c.path);
                  setOpen(null);
                }}
                aria-current={i === crumbs.length - 1 ? 'location' : undefined}
                className={['rounded px-1 py-0.5 hover:bg-bg-muted hover:text-fg', i === crumbs.length - 1 ? 'font-medium text-fg' : ''].join(' ')}
              >
                {c.label}
              </button>
            </span>
          ))}
        </nav>
        <button
          type="button"
          onClick={() => setFinding((v) => !v)}
          aria-pressed={finding}
          aria-label="Find text in the files"
          title="Find text in the files"
          className={['grid h-6 w-6 shrink-0 place-items-center rounded transition-colors hover:bg-bg-muted hover:text-fg', finding ? 'bg-bg-muted text-fg' : 'text-fg-subtle'].join(' ')}
        >
          <UIcon name="solar:magnifer-linear" size={14} aria-hidden />
        </button>
      </div>

      {finding ? (
        <SessionSearch sessionId={sessionId} runtime={runtime} />
      ) : open ? (
        <FileViewer entry={open} onBack={() => setOpen(null)} />
      ) : listing.isLoading ? (
        <Spinner size="sm" label="Reading the folder" />
      ) : listing.isError ? (
        <p className="text-[12px] text-danger">That folder could not be read.</p>
      ) : (listing.data?.items ?? []).length === 0 ? (
        <p className="text-[12px] text-fg-muted">Nothing here yet. Files the agent makes will appear.</p>
      ) : (
        <ul className="space-y-0.5">
          {(listing.data?.items ?? []).map((entry) => (
            <li key={entry.path}>
              <button
                type="button"
                onClick={() => (entry.dir ? setPath(entry.path) : setOpen(entry))}
                className="flex w-full items-center gap-1.5 rounded-md px-1.5 py-1 text-left text-[12px] text-fg transition-colors hover:bg-bg-muted"
              >
                <UIcon name={entry.dir ? 'solar:folder-linear' : 'solar:document-linear'} size={14} className="shrink-0 text-fg-subtle" aria-hidden />
                <span className="min-w-0 flex-1 truncate">{entry.name}</span>
                {!entry.dir && entry.size != null && <span className="shrink-0 text-[11.5px] tabular-nums text-fg-subtle">{formatSize(entry.size)}</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function FileViewer({ entry, onBack }: { entry: BrowseEntry; onBack: () => void }) {
  const file = useQuery({ queryKey: ['session-file', entry.path], queryFn: () => api.browseFile(entry.path), retry: false, staleTime: 10_000 });
  return (
    <div className="space-y-1.5">
      <button type="button" onClick={onBack} className="flex items-center gap-1 text-[12px] text-fg-muted hover:text-fg">
        <UIcon name="solar:alt-arrow-left-linear" size={13} aria-hidden />
        <span className="truncate font-medium text-fg">{entry.name}</span>
      </button>
      {file.isLoading ? (
        <Spinner size="sm" label="Reading the file" />
      ) : file.isError ? (
        <p className="text-[12px] text-fg-muted">This file cannot be shown here (it may be too large, or not text).</p>
      ) : (
        <pre className="max-h-96 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-border bg-bg-subtle/40 p-2 font-mono text-[12px] leading-relaxed text-fg-muted">
          {file.data?.content}
        </pre>
      )}
    </div>
  );
}

/** The path from the session's folder down to where you are: "project / src / components". */
export function breadcrumbs(root: string, path: string): { label: string; path: string }[] {
  const base = root.replace(/\/+$/, '');
  const here = (path || root).replace(/\/+$/, '');
  const name = (p: string) => p.split('/').filter(Boolean).pop() || '/';
  const out = [{ label: name(base), path: base }];
  if (here !== base && here.startsWith(base + '/')) {
    let acc = base;
    for (const part of here.slice(base.length + 1).split('/')) {
      acc += '/' + part;
      out.push({ label: part, path: acc });
    }
  }
  return out;
}

function formatSize(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)} MB`;
  if (n >= 1_000) return `${Math.round(n / 1_000)} KB`;
  return `${n} B`;
}
