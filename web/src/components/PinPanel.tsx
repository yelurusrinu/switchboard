import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api, type Doc } from '../lib/api';
import { ViewRecipe } from './ViewRecipe';

/** On any Doc: pin it to the Inbox as a view, or open its recipe. */
export function PinPanel({ doc, onOpenView }: { doc: Doc; onOpenView?: (id: string) => void }) {
  const views = useQuery({ queryKey: ['views'], queryFn: api.views, staleTime: 10_000 });
  // A panel on a doc page must never take the page down: an unreadable answer is the same as no views.
  const list = Array.isArray(views.data?.views) ? views.data!.views : [];
  const pinned = list.find((v) => v.docId === doc.id);
  const [open, setOpen] = useState(false);
  if (views.isLoading || views.isError) return null;
  return (
    <div data-testid="pin-panel">
      {pinned ? (
        <p className="flex flex-wrap items-center gap-2 text-[12px] text-fg-muted">
          <UIcon name="solar:pin-bold" size={13} className="text-brand-400" aria-hidden />
          Pinned to the Inbox.
          <button type="button" onClick={() => onOpenView?.(pinned.id)} className="text-brand-400 underline-offset-2 hover:underline" data-testid="pin-open">Open it there</button>
        </p>
      ) : (
        <>
          <Button size="sm" variant="outline" onClick={() => setOpen((o) => !o)} data-testid="pin-start">
            <UIcon name="solar:pin-linear" size={13} aria-hidden /> {open ? 'Close' : 'Pin to Inbox'}
          </Button>
          {open && (
            <div className="mt-2">
              <ViewRecipe doc={doc} onDone={(v) => (setOpen(false), onOpenView?.(v.id))} onCancel={() => setOpen(false)} />
            </div>
          )}
        </>
      )}
    </div>
  );
}
