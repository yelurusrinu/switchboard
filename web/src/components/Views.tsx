import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Spinner, UIcon } from '@equal-work/ui';
import { api } from '../lib/api';
import { DocBody } from './Docs';
import { DashboardView } from './DashboardView';
import { useRemoveView } from './RemoveView';
import { ItemPeek } from './ItemPeek';
import { ViewRecipe, scheduleWords, statusLine } from './ViewRecipe';
import { ExportView } from './ViewShare';

/**
 * Views: a doc pinned to the Inbox, rebuilt by the pet when you press Refresh (docs/PLAN-custom-views.md).
 *
 * The page is the doc plus what makes it again: the brief (what it is for), the sources it may read, and an optional
 * schedule (daily, weekly or monthly at a time; off by default, so nothing refreshes unless you ask). Refresh runs in
 * the background: the page shows "Refreshing" and picks up the new version when it is done. It never sends or changes
 * a message: it reads, and writes a new version of this doc, which Versions can undo.
 */

/** dispatch:item/<id> -> #item:<id>, which a markdown renderer keeps as an ordinary same-page link. */
export function linkItems(text: string): string {
  return text.replace(/\(dispatch:item\/([^)\s]+)\)/g, (_m, id: string) => `(#item:${encodeURIComponent(id)})`);
}

/** A click on a #item:<id> link inside a view opens that message; anything else is left alone. */
export function openItemLink(e: React.MouseEvent, open?: (itemId: string) => void) {
  const a = (e.target as HTMLElement).closest?.('a');
  const href = a?.getAttribute('href') ?? '';
  if (!href.startsWith('#item:')) return;
  e.preventDefault();
  if (open) open(decodeURIComponent(href.slice('#item:'.length)));
}

/** A view open in the Inbox's center: the doc, Refresh, the recipe, and Unpin. */
export function ViewPage({ id, onClose, onOpenItem }: { id: string; onClose: () => void; onOpenItem?: (itemId: string) => void }) {
  const qc = useQueryClient();
  // Polls while refreshing so the new version appears by itself; otherwise a slow read of the list.
  const views = useQuery({
    queryKey: ['views'],
    queryFn: api.views,
    refetchInterval: (q) => ((Array.isArray(q.state.data?.views) ? q.state.data!.views : []).some((v) => v.refreshing) ? 2_000 : 30_000),
  });
  const v = (Array.isArray(views.data?.views) ? views.data!.views : []).find((x) => x.id === id);
  const doc = useQuery({ queryKey: ['docs', 'one', v?.docId], queryFn: () => api.doc(v!.docId), enabled: !!v, refetchInterval: v?.refreshing ? 2_000 : false });
  const [editing, setEditing] = useState(false);
  const refresh = useMutation({
    mutationFn: () => api.viewRefresh(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['views'] }),
  });
  const removal = useRemoveView(() => onClose());
  // A row of the view opens its message beside the page, not in place of it. "Open in Inbox" is in the drawer.
  const [peek, setPeek] = useState<string | null>(null);
  // When a refresh ends, read the doc again once.
  const was = useRef(false);
  useEffect(() => {
    if (was.current && v && !v.refreshing) void qc.invalidateQueries({ queryKey: ['docs'] });
    was.current = !!v?.refreshing;
  }, [v?.refreshing, v, qc]);
  if (views.isLoading) return <div className="grid h-full place-items-center"><Spinner size="md" label="Opening the view" /></div>;
  if (!v) {
    return (
      <div className="space-y-2 p-6" data-testid="view-missing">
        <p className="text-[13px] text-fg-muted">That view is not here any more.</p>
        <Button size="sm" variant="ghost" onClick={onClose}>Back to the Inbox</Button>
      </div>
    );
  }
  const busy = v.refreshing || refresh.isPending;
  return (
    <div className="flex h-full min-h-0 flex-col" data-testid="view-page" data-view={v.id}>
      {/* One row, and the panel's own X floats over the right corner (28px wide, 8px in), so the buttons stop short of it: nothing
          sits under or beside it. The toggle is never called "Close" (the X is the one Close): it opens and hides the settings. */}
      <header className="flex min-h-[44px] flex-wrap items-center gap-2 border-b border-border/60 py-2 pl-6 pr-14" data-testid="view-header">
        <UIcon name={v.format === 'dashboard' ? 'solar:widget-5-bold-duotone' : 'solar:pin-bold'} size={16} className="shrink-0 text-brand-400" aria-hidden />
        <h2 className="min-w-0 flex-1 truncate text-[15px] font-medium text-fg">{v.title}</h2>
        <Button size="sm" variant="primary" disabled={busy} onClick={() => refresh.mutate()} data-testid="view-refresh">
          {busy ? <><Spinner size="sm" /> Refreshing…</> : <><UIcon name="solar:refresh-linear" size={14} aria-hidden />Refresh</>}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => setEditing((e) => !e)} aria-expanded={editing} data-testid="view-edit" title={editing ? 'Hide the settings' : 'Change what it shows, what it reads and when it refreshes'}>
          <UIcon name={editing ? 'solar:alt-arrow-up-linear' : 'solar:settings-linear'} size={14} aria-hidden />
          {editing ? 'Hide settings' : 'Settings'}
        </Button>
        {/* Removing is a thing a person does to a view they just made, so it is here, in the header, not inside Settings. */}
        <Button size="sm" variant="ghost" onClick={() => removal.ask(v)} aria-label={`Remove ${v.title}`} title="Remove this view" data-testid="view-remove" className="text-fg-muted hover:text-danger">
          <UIcon name="solar:trash-bin-minimalistic-linear" size={15} aria-hidden />
          <span className="max-md:sr-only">Remove</span>
        </Button>
      </header>
      {removal.dialog}
      <ItemPeek id={peek} onClose={() => setPeek(null)} onOpenInInbox={(item) => onOpenItem?.(item.id)} />
      <p className="px-6 pt-2 text-[12px] text-fg-subtle" data-testid="view-status" data-state={v.refreshing ? 'refreshing' : v.lastStatus ?? 'never'}>
        {statusLine(v)} · {scheduleWords(v)}
        {v.nextRunAt && v.schedule ? ` · next ${new Date(v.nextRunAt).toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' })}` : ''}
      </p>
      {refresh.error && <p className="px-6 pt-1 text-[12px] text-danger" role="alert" data-testid="view-refresh-error">{(refresh.error as Error).message}</p>}
      <div className="min-h-0 flex-1 overflow-y-auto px-6 py-3">
        {editing && doc.data && (
          <div className="mb-3">
            <ViewRecipe doc={doc.data} view={v} onDone={() => setEditing(false)} onCancel={() => setEditing(false)} />
            <div className="mt-2"><ExportView view={v} /></div>
          </div>
        )}
        {doc.isLoading ? (
          <Spinner size="sm" label="Reading the view" />
        ) : doc.data ? (
          // The pet links each line to its message as [title](dispatch:item/<id>). The markdown renderer drops a link
          // with a scheme it does not know, so those are made into "#item:<id>" and opened here on click.
          v.format === 'dashboard' && doc.data.kind === 'html' ? (
            <div data-testid="view-body">
              <DashboardView html={doc.data.content ?? ''} title={v.title ?? 'Dashboard'} dark={document.documentElement.classList.contains('dark')} onOpenItem={setPeek} />
            </div>
          ) : (
            <div onClick={(e) => openItemLink(e, setPeek)} data-testid="view-body">
              <DocBody doc={doc.data.kind === 'html' ? doc.data : { ...doc.data, content: linkItems(doc.data.content ?? '') }} />
            </div>
          )
        ) : null}
      </div>
    </div>
  );
}
