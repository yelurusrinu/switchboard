import { useRef, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api, type View } from '../lib/api';

/**
 * Sharing a view as a file (docs/PLAN-custom-views.md, section 4.3): the recipe, and a snapshot of the document, never
 * your messages. Whoever opens it gets a view of their own that starts manual, and runs it on THEIR mail and meetings.
 *
 * Saying what leaves is the point of the panel: the snapshot is your own text (an account name, what a client asked), so
 * it is offered as a choice with the words next to it, and "recipe only" sends none of it.
 */

/** The file's name: the title made safe, then .dispatch-view.json. */
export function viewFileName(title: string): string {
  const base = title.replace(/[^\w\- ]+/g, '').trim().replace(/\s+/g, '-').slice(0, 60) || 'view';
  return `${base}.dispatch-view.json`;
}

function saveAs(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'application/json' }));
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** On a view: save it as a file. */
export function ExportView({ view }: { view: Pick<View, 'id' | 'title'> }) {
  const [withSnapshot, setWithSnapshot] = useState(true);
  const [done, setDone] = useState('');
  const exp = useMutation({
    mutationFn: () => api.viewExport(view.id, withSnapshot),
    onSuccess: (file) => {
      const name = viewFileName(view.title ?? 'view');
      saveAs(name, JSON.stringify(file, null, 2));
      setDone(`Saved ${name}`);
    },
  });
  return (
    <div className="space-y-1.5 rounded-xl border border-border/70 p-3" data-testid="view-export">
      <p className="text-[12.5px] font-medium text-fg">Share as a file</p>
      <p className="text-[12px] text-fg-muted">
        The file holds what this view is for, what it may read and when it refreshes. Whoever opens it in Switchboard gets their own view and runs it on their own mail, chat and meetings. Your messages never go in it, and neither do links to them.
      </p>
      <label className="flex items-start gap-2 text-[12px] text-fg-muted">
        <input type="checkbox" checked={withSnapshot} onChange={(e) => setWithSnapshot(e.target.checked)} className="mt-0.5" data-testid="view-export-snapshot" />
        <span>
          Include the document as it is now, so they see something at once.{' '}
          <span className={withSnapshot ? 'text-warning' : 'text-fg-subtle'} data-testid="view-export-warning">
            {withSnapshot ? 'It is your own text: names of people and companies, and what they asked, will be in the file.' : 'Recipe only: none of your text is in the file.'}
          </span>
        </span>
      </label>
      <div className="flex items-center gap-2">
        <Button size="sm" variant="outline" disabled={exp.isPending} onClick={() => (setDone(''), exp.mutate())} data-testid="view-export-go">
          <UIcon name="solar:download-minimalistic-linear" size={13} aria-hidden /> {exp.isPending ? 'Making the file…' : 'Save the file'}
        </Button>
        {done && <span className="text-[12px] text-fg-muted" role="status" data-testid="view-export-done">{done}</span>}
      </div>
      {exp.error && <p className="text-[12px] text-danger" role="alert" data-testid="view-export-error">{(exp.error as Error).message}</p>}
    </div>
  );
}

/** Pick a view file someone sent, and make a view from it. */
export function ImportView({ onImported }: { onImported: (v: View) => void }) {
  const qc = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [note, setNote] = useState('');
  const imp = useMutation({
    mutationFn: async (file: File) => api.viewImport(await file.text()),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['views'] });
      void qc.invalidateQueries({ queryKey: ['docs'] });
      setNote(res.scheduleWas ? `It asked to refresh ${res.scheduleWas}. It starts manual: turn that on in its Recipe if you want it.` : '');
      onImported(res.view);
    },
  });
  return (
    <div data-testid="view-import">
      <input ref={input} type="file" accept=".json,application/json" className="hidden" data-testid="view-import-file" aria-label="A Switchboard view file" onChange={(e) => {
        const f = e.target.files?.[0];
        e.target.value = '';
        if (f) imp.mutate(f);
      }} />
      <Button size="sm" variant="outline" disabled={imp.isPending} onClick={() => input.current?.click()} data-testid="view-import-pick">
        <UIcon name="solar:upload-minimalistic-linear" size={13} aria-hidden /> {imp.isPending ? 'Opening…' : 'Open a view file'}
      </Button>
      {note && <p className="mt-1 text-[12px] text-fg-muted" role="status" data-testid="view-import-note">{note}</p>}
      {imp.error && <p className="mt-1 text-[12px] text-danger" role="alert" data-testid="view-import-error">{(imp.error as Error).message}</p>}
    </div>
  );
}
