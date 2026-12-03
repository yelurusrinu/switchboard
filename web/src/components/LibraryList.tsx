import { useEffect, useState, type ReactNode } from 'react';
import { Spinner, UIcon } from '@equal-work/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { LibraryGroup, LibraryGroups } from '../lib/api';

/**
 * A Library list grouped by folder, paginated per group (ROADMAP N3).
 *
 * The server returns every folder with its first page. Each folder is a
 * collapsible section with its total, and "Show more" fetches the next page of
 * that folder alone, so a 500-memory project costs one page until someone asks
 * for more. Filtering happens on the server, so a match on page 9 is found.
 */
export function GroupedLibraryList<T>({
  kind,
  fetchGroups,
  itemsOf,
  keyOf,
  renderItem,
  filterPlaceholder,
  emptyText,
  intro,
  groupHint,
}: {
  kind: string;
  fetchGroups: (params: { q?: string; group?: string; offset?: number }) => Promise<LibraryGroups<T>>;
  itemsOf: (group: LibraryGroup<T>) => T[];
  keyOf: (item: T) => string;
  renderItem: (item: T) => ReactNode;
  filterPlaceholder: string;
  emptyText: string;
  intro?: ReactNode;
  groupHint?: (group: LibraryGroup<T>) => ReactNode;
}) {
  const [filter, setFilter] = useState('');
  const [q, setQ] = useState('');
  // Debounced, because each keystroke is a server walk of every store.
  useEffect(() => {
    const t = window.setTimeout(() => setQ(filter.trim()), 250);
    return () => window.clearTimeout(t);
  }, [filter]);

  const groups = useQuery({
    queryKey: ['library', kind, q],
    queryFn: () => fetchGroups({ q: q || undefined }),
    staleTime: 60_000,
  });

  return (
    <div className="space-y-3" data-testid={`library-${kind}`}>
      {intro}
      <input
        value={filter}
        onChange={(e) => setFilter(e.target.value)}
        placeholder={filterPlaceholder}
        aria-label={filterPlaceholder}
        className="w-full rounded-lg border border-border bg-bg-subtle/60 px-3 py-2 text-[13px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
      />
      {groups.isLoading ? (
        <Spinner size="sm" label="Reading" />
      ) : !groups.data || groups.data.groups.length === 0 ? (
        <p className="py-6 text-center text-[13px] text-fg-muted">{emptyText}</p>
      ) : (
        <>
          <p className="text-[12px] text-fg-subtle">
            {groups.data.total.toLocaleString()} in {groups.data.groups.length} folder{groups.data.groups.length === 1 ? '' : 's'}
          </p>
          <div className="space-y-2">
            {groups.data.groups.map((group, index) => (
              <FolderGroup
                key={group.folder || group.label}
                kind={kind}
                q={q}
                group={group}
                // The first folder opens, and every folder while filtering:
                // a search is asking to see the matches.
                defaultOpen={index === 0 || q !== ''}
                pageSize={groups.data.pageSize}
                fetchGroups={fetchGroups}
                itemsOf={itemsOf}
                keyOf={keyOf}
                renderItem={renderItem}
                hint={groupHint?.(group)}
              />
            ))}
          </div>
        </>
      )}
    </div>
  );
}

function FolderGroup<T>({
  kind,
  q,
  group,
  defaultOpen,
  pageSize,
  fetchGroups,
  itemsOf,
  keyOf,
  renderItem,
  hint,
}: {
  kind: string;
  q: string;
  group: LibraryGroup<T>;
  defaultOpen: boolean;
  pageSize: number;
  fetchGroups: (params: { q?: string; group?: string; offset?: number }) => Promise<LibraryGroups<T>>;
  itemsOf: (group: LibraryGroup<T>) => T[];
  keyOf: (item: T) => string;
  renderItem: (item: T) => ReactNode;
  hint?: ReactNode;
}) {
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(defaultOpen);
  const [more, setMore] = useState<T[]>([]);
  const [loading, setLoading] = useState(false);
  // A new first page (a filter, an edit) starts the folder over.
  const first = itemsOf(group);
  useEffect(() => setMore([]), [group]);
  useEffect(() => setOpen(defaultOpen), [defaultOpen]);

  const shown = [...first, ...more];
  const key = group.folder || group.label;
  const loadMore = async () => {
    setLoading(true);
    try {
      const page = await queryClient.fetchQuery({
        queryKey: ['library', kind, q, 'page', key, shown.length],
        queryFn: () => fetchGroups({ q: q || undefined, group: key, offset: shown.length }),
      });
      const next = page.groups[0] ? itemsOf(page.groups[0]) : [];
      setMore((prev) => [...prev, ...next]);
    } finally {
      setLoading(false);
    }
  };

  return (
    <section className="rounded-lg border border-border/60" aria-label={group.label}>
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        className="flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-bg-subtle/50"
        title={group.folder || undefined}
      >
        <UIcon name={open ? 'solar:folder-open-bold-duotone' : 'solar:folder-bold-duotone'} size={16} className="text-fg-muted" aria-hidden />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13px] font-medium text-fg">{group.label}</span>
          {(hint || group.folder) && (
            <span className="block truncate font-mono text-[11px] text-fg-subtle">{hint ?? group.folder}</span>
          )}
        </span>
        <span className="shrink-0 text-[12px] tabular-nums text-fg-muted">{group.total.toLocaleString()}</span>
        <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={14} className="text-fg-muted" aria-hidden />
      </button>
      {open && (
        <div className="border-t border-border/50">
          <ul className="divide-y divide-border/40">
            {shown.map((item) => (
              <li key={keyOf(item)}>{renderItem(item)}</li>
            ))}
          </ul>
          {shown.length < group.total && (
            <div className="flex items-center gap-3 border-t border-border/40 px-3 py-2 text-[12px]">
              <button
                type="button"
                onClick={loadMore}
                disabled={loading}
                className="rounded-md border border-border px-2.5 py-1 text-fg-muted hover:text-fg disabled:opacity-50"
              >
                {loading ? 'Loading…' : `Show ${Math.min(pageSize, group.total - shown.length)} more`}
              </button>
              <span className="text-fg-subtle">
                {shown.length} of {group.total.toLocaleString()}
              </span>
            </div>
          )}
        </div>
      )}
    </section>
  );
}
