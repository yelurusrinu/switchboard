import { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Modal, Spinner, UIcon } from '@equal-work/ui';
import { api, type BrowseEntry } from '../lib/api';

/**
 * The app's own file selector.
 *
 * Browses the machine the Manager runs on, the same in the desktop app, any
 * browser and any OS. In the desktop app that is any folder on the Mac; on a shared
 * server (or from a paired phone) it is your own workspace and nothing above it. The system picker only reaches the
 * machine the browser runs on (wrong for a shared server) and Finder only
 * exists on a Mac, so neither could be the answer everywhere.
 *
 * Two modes: `pick` returns a file (filtered by extension), `browse` just
 * looks around a folder, e.g. a session's working directory.
 */
export function FileSelector({
  open,
  onClose,
  title,
  startPath,
  mode = 'pick',
  extensions,
  onPick,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  startPath?: string;
  mode?: 'pick' | 'browse';
  /** Lower-case, with the dot: ['.md', '.json']. Others are shown dimmed. */
  extensions?: string[];
  onPick?: (entry: BrowseEntry) => void;
}) {
  const [path, setPath] = useState(startPath ?? '');
  const [filter, setFilter] = useState('');
  const [selected, setSelected] = useState<string | null>(null);
  const filterRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setPath(startPath ?? '');
      setFilter('');
      setSelected(null);
    }
  }, [open, startPath]);

  const listing = useQuery({
    queryKey: ['browse-files', path],
    queryFn: () => api.browseFiles(path || undefined),
    enabled: open,
    retry: false,
  });

  // A start path outside the workspace (an old export's folder) falls back to
  // the workspace root rather than an error page.
  useEffect(() => {
    if (listing.isError && path) setPath('');
  }, [listing.isError, path]);

  const allowed = (entry: BrowseEntry) =>
    entry.dir || !extensions || extensions.some((ext) => entry.name.toLowerCase().endsWith(ext));

  const items = useMemo(() => {
    const needle = filter.trim().toLowerCase();
    return (listing.data?.items ?? []).filter((e) => !needle || e.name.toLowerCase().includes(needle));
  }, [listing.data, filter]);

  const crumbs = useMemo(() => {
    const root = listing.data?.root ?? '';
    const here = listing.data?.path ?? '';
    return crumbsFor(root, here);
  }, [listing.data]);

  const choose = (entry: BrowseEntry) => {
    if (entry.dir) {
      setPath(entry.path);
      setSelected(null);
      setFilter('');
      return;
    }
    if (mode === 'pick' && allowed(entry)) {
      onPick?.(entry);
      onClose();
    }
  };

  const selectedEntry = items.find((e) => e.path === selected) ?? null;

  return (
    <Modal open={open} onClose={onClose} title={title} size="lg">
      <div
        className="flex h-[26rem] flex-col gap-2"
        data-testid="file-selector"
        onKeyDown={(event) => {
          if (event.key === 'Backspace' && document.activeElement !== filterRef.current && listing.data?.parent) {
            event.preventDefault();
            setPath(listing.data.parent);
          }
        }}
      >
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            aria-label="Up one folder"
            disabled={!listing.data?.parent}
            onClick={() => listing.data?.parent && setPath(listing.data.parent)}
            className="grid h-7 w-7 place-items-center rounded-md border border-border text-fg-muted hover:text-fg disabled:opacity-40"
          >
            <UIcon name="solar:arrow-up-linear" size={14} aria-hidden />
          </button>
          <nav aria-label="Folder path" className="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto text-[12px]">
            {crumbs.map((crumb, i) => (
              <span key={crumb.path} className="flex shrink-0 items-center gap-0.5">
                {i > 0 && <UIcon name="solar:alt-arrow-right-linear" size={11} className="text-fg-subtle" aria-hidden />}
                <button
                  type="button"
                  onClick={() => setPath(crumb.path)}
                  className={`rounded px-1 py-0.5 hover:bg-bg-muted ${i === crumbs.length - 1 ? 'font-medium text-fg' : 'text-fg-muted'}`}
                >
                  {crumb.name}
                </button>
              </span>
            ))}
          </nav>
          <input
            ref={filterRef}
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder="Filter"
            aria-label="Filter this folder"
            className="h-7 w-40 rounded-md border border-border bg-bg-subtle/60 px-2 text-[12px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          />
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto rounded-lg border border-border/60" role="listbox" aria-label="Files">
          {listing.isLoading ? (
            <div className="p-4">
              <Spinner size="sm" label="Reading folder" />
            </div>
          ) : items.length === 0 ? (
            <p className="p-6 text-center text-[13px] text-fg-muted">{filter ? 'Nothing matches.' : 'This folder is empty.'}</p>
          ) : (
            items.map((entry) => {
              const ok = allowed(entry);
              return (
                <button
                  key={entry.path}
                  type="button"
                  role="option"
                  aria-selected={selected === entry.path}
                  data-testid="file-entry"
                  onClick={() => (entry.dir ? choose(entry) : setSelected(entry.path))}
                  onDoubleClick={() => choose(entry)}
                  className={[
                    'flex w-full items-center gap-2 border-b border-border/40 px-3 py-1.5 text-left text-[13px] last:border-b-0',
                    selected === entry.path ? 'bg-brand-500/15 text-fg' : 'hover:bg-bg-subtle/50',
                    ok ? 'text-fg' : 'text-fg-subtle',
                  ].join(' ')}
                >
                  <UIcon
                    name={entry.dir ? (entry.isRepo ? 'solar:folder-with-files-bold-duotone' : 'solar:folder-bold-duotone') : iconFor(entry.name)}
                    size={16}
                    className={entry.dir ? 'text-brand-400' : 'text-fg-muted'}
                    aria-hidden
                  />
                  <span className="min-w-0 flex-1 truncate">{entry.name}</span>
                  {entry.isRepo && <span className="rounded border border-border/60 px-1 text-[10px] text-fg-subtle">git</span>}
                  {!entry.dir && <span className="w-16 shrink-0 text-right text-[11px] tabular-nums text-fg-subtle">{formatSize(entry.size ?? 0)}</span>}
                  {entry.modified && (
                    <span className="hidden w-28 shrink-0 text-right text-[11px] tabular-nums text-fg-subtle sm:inline">
                      {new Date(entry.modified).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' })}
                    </span>
                  )}
                </button>
              );
            })
          )}
        </div>

        <div className="flex items-center gap-2 text-[12px]">
          <span className="min-w-0 flex-1 truncate font-mono text-fg-subtle">
            {selectedEntry ? selectedEntry.path : listing.data?.path}
          </span>
          {extensions && mode === 'pick' && <span className="text-fg-subtle">{extensions.join(' ')}</span>}
          <button type="button" onClick={onClose} className="rounded-md border border-border px-3 py-1 text-fg-muted hover:text-fg">
            {mode === 'browse' ? 'Close' : 'Cancel'}
          </button>
          {mode === 'pick' && (
            <button
              type="button"
              disabled={!selectedEntry || !allowed(selectedEntry)}
              onClick={() => selectedEntry && choose(selectedEntry)}
              className="rounded-md bg-brand-500 px-3 py-1 font-medium text-white disabled:opacity-40"
            >
              Choose
            </button>
          )}
        </div>
      </div>
    </Modal>
  );
}

function shortRoot(root: string): string {
  // The machine's own root has no name: say what it is.
  if (root === '/') return 'This Mac';
  return root.split('/').filter(Boolean).pop() || 'Workspace';
}

/**
 * The path above the listing, one clickable step per folder, from the root down to here.
 *
 * The root may be the whole machine ("/"), where joining with "/" would make "//Users": a root that already ends
 * in a slash is joined without another.
 */
export function crumbsFor(root: string, here: string): { name: string; path: string }[] {
  const out: { name: string; path: string }[] = [{ name: shortRoot(root), path: root }];
  const rootSlash = root.endsWith('/') ? root : `${root}/`;
  if (here !== root && (here === root || here.startsWith(rootSlash))) {
    let acc = root;
    for (const part of here.slice(rootSlash.length).split('/').filter(Boolean)) {
      acc = acc.endsWith('/') ? `${acc}${part}` : `${acc}/${part}`;
      out.push({ name: part, path: acc });
    }
  }
  return out;
}

export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

function iconFor(name: string): string {
  const ext = name.toLowerCase().split('.').pop() ?? '';
  if (['md', 'markdown', 'txt'].includes(ext)) return 'solar:document-text-linear';
  if (['json', 'yaml', 'yml', 'toml'].includes(ext)) return 'solar:code-file-linear';
  if (['png', 'jpg', 'jpeg', 'gif', 'svg', 'webp'].includes(ext)) return 'solar:gallery-linear';
  if (['go', 'ts', 'tsx', 'js', 'py', 'rs', 'java', 'swift'].includes(ext)) return 'solar:code-square-linear';
  return 'solar:file-linear';
}
