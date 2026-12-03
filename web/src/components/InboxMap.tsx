import { useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, MindMap, Spinner, type MindMapNode, type MindMapTone } from '@equal-work/ui';
import { maybeAskWhyMoved } from '../lib/petWhy';
import { api, type InboxItem, type InboxSource, type InboxSpace, type InboxSpaceItem } from '../lib/api';
import { spacesFromItems } from '../lib/inboxSpaces';
import { SourceIcon } from './SourceIcon';

/*
 * The Inbox as a map: you at the root, then the spaces your mail is about
 * (clients, partners, teams, projects: read from the content, no setup),
 * the issues in each, and the items waiting on you. Most pressing first and
 * coloured by urgency, so a glance says where the fire is. Click an item to
 * read it. Branches with nothing waiting start folded.
 */

/** Map ids: a node id says what it is. */
export const mapItemId = (id: string) => `item:${id}`;
const UNSORTED = 'Not sorted yet';

/** The space and issue a space or issue node stands for. */
export function where(nodeId: string): { space: string; issue: string } {
  if (nodeId.startsWith('space:')) return { space: nodeId.slice(6), issue: '' };
  const [space, issue = ''] = nodeId.slice(6).split('\u0000');
  return { space, issue };
}

function itemTone(it: InboxSpaceItem): MindMapTone {
  if (!it.waiting) return 'neutral';
  if (it.urgency === 'high') return 'danger';
  if (it.urgency === 'low') return 'neutral';
  return 'brand';
}

function groupTone(urgent: number, waiting: number): MindMapTone {
  return urgent > 0 ? 'danger' : waiting > 0 ? 'brand' : 'neutral';
}

const firstName = (s: string) => s.replace(/<.*>/, '').trim().split(/\s+/)[0] ?? '';

/** Space -> issue -> item nodes. Only waiting items unless showDone. */
export function spacesToTree(spaces: InboxSpace[], showDone = false, rootLabel = 'Waiting on you'): MindMapNode {
  const waiting = spaces.reduce((n, s) => n + s.waiting, 0);
  const total = spaces.reduce((n, s) => n + s.total, 0);
  return {
    id: 'root',
    label: rootLabel,
    badge: showDone ? total : waiting,
    children: spaces
      .filter((s) => showDone || s.waiting > 0)
      .map((s) => ({
        id: `space:${s.name}`,
        label: s.name,
        detail: s.urgent ? `${s.urgent} urgent · ${s.waiting} waiting` : s.waiting ? `${s.waiting} waiting` : `${s.total} done`,
        tone: groupTone(s.urgent, s.waiting),
        badge: s.waiting || undefined,
        dim: s.waiting === 0,
        children: s.issues
          .filter((is) => showDone || is.waiting > 0)
          .map((is) => {
            const shown = is.items.filter((it) => showDone || it.waiting);
            return {
              id: `issue:${s.name}\u0000${is.name}`,
              label: is.name,
              detail: shown.length === 1 ? undefined : `${shown.length} messages`,
              tone: groupTone(is.urgent, is.waiting),
              badge: is.waiting || undefined,
              dim: is.waiting === 0,
              children: shown.map((it) => ({
                id: mapItemId(it.id),
                label: it.ask || it.title,
                detail: `${firstName(it.sender)}${it.ask ? ` · ${it.title}` : ''}`,
                tone: itemTone(it),
                dim: !it.waiting,
                // Where it came from: Gmail, Outlook, Slack, Teams, GitHub.
                icon: <SourceIcon source={it.source as InboxSource} size={14} />,
              })),
            };
          }),
      })),
  };
}

/** The waiting messages in map order: group, sub-group, message (as drawn). */
export function mapOrder(spaces: InboxSpace[], all = false): { id: string; space: string; issue: string }[] {
  return spaces.flatMap((s) => s.issues.flatMap((is) => is.items.filter((it) => all || it.waiting).map((it) => ({ id: it.id, space: s.name, issue: is.name }))));
}

/**
 * After `id` is done: the next waiting message in the same sub-group, then
 * the same group, then the next group (map order); the one before when it
 * was the last.
 */
export function nextOnMap(order: { id: string; space: string; issue: string }[], id: string): string | null {
  const at = order.findIndex((o) => o.id === id);
  if (at < 0) return null;
  const me = order[at];
  const rest = order.filter((o) => o.id !== id);
  const after = (pred: (o: (typeof order)[number]) => boolean) => order.slice(at + 1).find(pred) ?? [...order.slice(0, at)].reverse().find(pred);
  return (after((o) => o.space === me.space && o.issue === me.issue) ?? after((o) => o.space === me.space) ?? order[at + 1] ?? rest[rest.length - 1])?.id ?? null;
}

export function InboxMap({
  selectedId,
  onOpen,
  showDone,
  onShowDone,
  picked,
  onPick,
  items,
  title,
  filtered,
  search,
}: {
  selectedId?: string;
  onOpen: (id: string) => void;
  showDone: boolean;
  onShowDone: (v: boolean) => void;
  /**
   * The messages the list shows in this view (a provider, a folder, Done, a
   * search...). Given: the map draws exactly those, all of them. Not given:
   * the whole Inbox by space (Waiting on you).
   */
  items?: InboxItem[];
  /** The view's name, at the map's root. */
  title?: string;
  /** A search narrows it: open every branch so each match shows. */
  filtered?: boolean;
  /** The search: a new one frames its results. */
  search?: string;
  /** Messages picked for a bulk action (⌘/shift-click). */
  picked?: Set<string>;
  /** Pick or unpick these (one message, or all of a sub-group or group). */
  onPick?: (ids: string[], range: boolean) => void;
}) {
  const spaces = useQuery({ queryKey: ['inbox', 'spaces'], queryFn: () => api.inboxSpaces(), refetchInterval: 60_000, enabled: !items });
  const queryClient = useQueryClient();
  // Moves and renames show in the map and in the list (the view's items).
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['inbox'] });
  // Where a message sits now, for the pet's "why did you move it?" (read before the move changes it).
  const placeOf = (id: string) => {
    for (const sp of fromView ?? spaces.data?.spaces ?? []) {
      for (const is of sp.issues) {
        const it = is.items.find((x) => x.id === id);
        // A message with no sub-group is listed under its own title: that is not a place.
        if (it) return { space: sp.name, issue: is.name === it.title ? '' : is.name, title: it.title, sender: it.sender };
      }
    }
    return null;
  };
  const move = useMutation({
    mutationFn: (v: { id: string; space: string; issue: string }) => api.inboxFile(v.id, v.space, v.issue),
    onSettled: refresh,
  });
  const moveAndAsk = (id: string, to: { space: string; issue: string }) => {
    const was = placeOf(id);
    move.mutate({ id, ...to }, { onSuccess: () => maybeAskWhyMoved({ itemId: id, title: was?.title ?? '', sender: was?.sender ?? '', space: to.space, issue: to.issue, was: was ? { space: was.space, issue: was.issue } : null }) });
  };
  const rename = useMutation({
    mutationFn: (v: { space: string; issue: string; name: string }) => api.inboxSpaceRename(v.space, v.name, v.issue),
    onSettled: refresh,
  });
  const failed = (move.error ?? rename.error) as Error | null;
  // A view's own messages (whatever its status), or the whole Inbox.
  const fromView = useMemo(() => (items ? spacesFromItems(items) : null), [items]);
  const tree = useMemo(
    () => (fromView ? spacesToTree(fromView, true, title) : spacesToTree(spaces.data?.spaces ?? [], showDone, title)),
    [fromView, spaces.data, showDone, title],
  );
  // The message ids under a node (itself, for a message).
  const idsUnder = (n: MindMapNode): string[] =>
    n.id.startsWith('item:') ? [n.id.slice(5)] : (n.children ?? []).flatMap(idsUnder);
  // Picked messages, and a branch shows picked when all of its messages are.
  const pickedNodes = useMemo(() => {
    const out = new Set<string>();
    if (!picked?.size) return out;
    const walk = (n: MindMapNode): boolean => {
      if (n.id.startsWith('item:')) {
        const on = picked.has(n.id.slice(5));
        if (on) out.add(n.id);
        return on;
      }
      const kids = n.children ?? [];
      const all = kids.length > 0 && kids.map(walk).every(Boolean);
      if (all && n.id !== 'root') out.add(n.id);
      return all;
    };
    walk(tree);
    return out;
  }, [tree, picked]);
  const unsorted = spaces.data?.spaces.find((s) => s.name === 'Not sorted yet');
  // Where you dragged nodes to, per map (its title), kept on this device.
  const offsetsKey = `dispatch.map-offsets:${title ?? 'waiting'}`;
  const [offsets, setOffsets] = useState<Record<string, { x: number; y: number }>>(() => readOffsets(offsetsKey));
  useEffect(() => setOffsets(readOffsets(offsetsKey)), [offsetsKey]);
  const saveOffsets = (next: Record<string, { x: number; y: number }>) => {
    setOffsets(next);
    try {
      if (Object.keys(next).length) localStorage.setItem(offsetsKey, JSON.stringify(next));
      else localStorage.removeItem(offsetsKey);
    } catch {
      /* not kept */
    }
  };

  if (!items && spaces.isLoading) return <div className="grid h-full place-items-center"><Spinner size="sm" label="Reading your spaces" /></div>;
  if (!items && spaces.isError) return <p className="p-6 text-[13px] text-fg-muted" role="alert">Could not read the map: {(spaces.error as Error).message}</p>;
  return (
    <div className="relative flex h-full min-h-0 flex-col" data-testid="inbox-map">
      <div className="absolute bottom-3 left-3 z-10 flex items-center gap-2 rounded-lg border border-border/70 bg-bg/90 px-2 py-1 text-[12px] text-fg-muted shadow-sm backdrop-blur">
        {!items && (
          <label className="flex cursor-pointer items-center gap-1.5">
            <input type="checkbox" checked={showDone} onChange={(e) => onShowDone(e.target.checked)} data-testid="map-show-done" />
            Include done (30 days)
          </label>
        )}
        {unsorted && unsorted.total > 0 && <SortNow count={unsorted.total} onDone={() => void spaces.refetch()} />}
        {failed && <span className="text-danger" role="alert">{failed.message}</span>}
      </div>
      {(tree.children?.length ?? 0) === 0 ? (
        <div className="grid h-full place-items-center text-[13px] text-fg-muted" data-testid="map-empty">{items ? 'Nothing here.' : 'Nothing waiting on you.'}</div>
      ) : (
        <MindMap
          // A new shape (new data or the done toggle) lays out afresh.
          key={`${showDone ? 'all' : 'waiting'}|${title ?? ''}|${filtered ? 'f' : ''}`}
          className="h-full"
          label="Inbox map"
          root={tree}
          selectedId={selectedId ? mapItemId(selectedId) : undefined}
          onSelect={(n) => n.id.startsWith('item:') && onOpen(n.id.slice(5))}
          // ⌘-click a message to pick it; ⌘-click a sub-group or group to
          // pick everything waiting in it; shift extends a range.
          onPick={onPick ? (n, range) => onPick(idsUnder(n), range) : undefined}
          pickedIds={pickedNodes}
          // Drag a message onto a space or issue to file it there; the
          // reads that follow keep your choice.
          canDrag={(n) => n.id.startsWith('item:')}
          canDrop={(_, t) => (t.id.startsWith('space:') || t.id.startsWith('issue:')) && !t.id.includes(UNSORTED)}
          onMove={(d, t) => moveAndAsk(d.id.slice(5), where(t.id))}
          // Double-click a space or issue to rename it everywhere.
          canRename={(n) => (n.id.startsWith('space:') || n.id.startsWith('issue:')) && !n.id.includes(UNSORTED)}
          onRename={(n, name) => void rename.mutate({ ...where(n.id), name })}
          // Opens on spaces and their issues (readable at a glance); an
          // issue unfolds to its messages. Quiet spaces start folded.
          // Searching: every group with a match opens; a sub-group opens to
          // its messages when it has a few (≤ 6), so results read at a
          // useful zoom instead of 100 tiny leaves.
          startCollapsed={filtered ? (n, d) => d >= 2 && (n.children?.length ?? 0) > 6 : (n, d) => (d === 1 && (n.dim === true || n.id === `space:${UNSORTED}`)) || d === 2}
          // Nodes you dragged stay where you put them (per map, this device).
          offsets={offsets}
          onOffsets={saveOffsets}
          fitKey={search?.trim() || undefined}
        />
      )}
    </div>
  );
}

function SortNow({ count, onDone }: { count: number; onDone: () => void }) {
  const sort = useMutation({ mutationFn: () => api.inboxSpacesSort(), onSettled: onDone });
  return (
    <Button
      size="sm"
      variant="ghost"
      disabled={sort.isPending}
      onClick={() => sort.mutate()}
      title={sort.isError ? `Could not sort: ${(sort.error as Error).message}` : 'Read what has not been sorted yet and file it'}
      data-testid="map-sort"
    >
      {sort.isPending ? 'Sorting…' : `Sort ${count} more`}
    </Button>
  );
}

function readOffsets(key: string): Record<string, { x: number; y: number }> {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? '{}');
    return v && typeof v === 'object' ? v : {};
  } catch {
    return {};
  }
}
