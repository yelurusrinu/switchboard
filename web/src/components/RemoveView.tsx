import { useState } from 'react';
import { Button, Modal, UIcon } from '@equal-work/ui';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, type View } from '../lib/api';

/**
 * Removing a view, in one place used by the bar and by the view's own page.
 *
 * "Remove" takes the view off the bar. When the view made its own page (every view made from a brief does), the person is asked
 * whether that page goes too, with the answer already chosen: the page goes, because a view they made and no longer want is what
 * they are removing, and it can be kept with one press. A page pinned from Docs is theirs and is never offered for removal.
 * Every removal is written to the audit log by the server.
 */
export function useRemoveView(onRemoved?: (v: View) => void) {
  const qc = useQueryClient();
  const [asking, setAsking] = useState<View | null>(null);
  const remove = useMutation({
    mutationFn: (a: { v: View; withPage: boolean }) => api.viewDelete(a.v.id, a.withPage),
    onSuccess: (_r, a) => {
      void qc.invalidateQueries({ queryKey: ['views'] });
      if (a.withPage) void qc.invalidateQueries({ queryKey: ['docs'] });
      setAsking(null);
      onRemoved?.(a.v);
    },
  });
  return { asking, ask: (v: View) => setAsking(v), cancel: () => setAsking(null), remove, dialog: <RemoveDialog view={asking} remove={remove} onCancel={() => setAsking(null)} /> };
}

function RemoveDialog({ view, remove, onCancel }: { view: View | null; remove: ReturnType<typeof useMutation<{ deleted: boolean; docDeleted?: boolean }, Error, { v: View; withPage: boolean }>>; onCancel: () => void }) {
  const [keepPage, setKeepPage] = useState(false);
  if (!view) return null;
  return (
    <Modal open onClose={onCancel} title={`Remove \u201c${view.title}\u201d?`} size="sm">
      <div className="space-y-3" data-testid="remove-view">
        <p className="text-[13px] text-fg-muted">It comes off your bar and stops refreshing.{view.ownsDoc ? ' You can keep the page it wrote in Docs if you want it.' : ' The page stays in Docs, where it was.'}</p>
        {view.ownsDoc && (
          <label className="flex cursor-pointer items-start gap-2 text-[13px] text-fg">
            <input type="checkbox" checked={keepPage} onChange={(e) => setKeepPage(e.target.checked)} className="mt-0.5" data-testid="remove-keep-page" />
            <span>Keep the page in Docs</span>
          </label>
        )}
        {remove.error && <p className="text-[12px] text-danger" role="alert">{remove.error.message}</p>}
        <div className="flex justify-end gap-2">
          <Button size="sm" variant="ghost" type="button" onClick={onCancel} data-testid="remove-cancel">Cancel</Button>
          <Button size="sm" variant="danger" type="button" disabled={remove.isPending} onClick={() => remove.mutate({ v: view, withPage: !!view.ownsDoc && !keepPage })} data-testid="remove-confirm">
            <UIcon name="solar:trash-bin-minimalistic-linear" size={14} aria-hidden />
            Remove
          </Button>
        </div>
      </div>
    </Modal>
  );
}
