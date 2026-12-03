import { useMemo, useRef, useState } from 'react';
import { Button, Spinner, UIcon, cx } from '@equal-work/ui';

export interface DocRow {
  doc: { id: string; kind: string; title: string; lang: string; authority: number; source: string; updatedAt: string; body: string; unit: string; size: number };
  boost: number;
}

const LANG: Record<string, string> = { en: 'English', hi: 'Hindi', ta: 'Tamil', 'hi-en': 'Hinglish', 'ta-en': 'Tanglish' };
const KINDS = ['policy', 'circular', 'bulletin', 'sop', 'manual', 'runbook', 'prd', 'postmortem', 'chat', 'note'];
const AUTH = ['', 'Notes and chats', 'Manuals and SOPs', 'Policies and circulars'];
const KIND_LABEL: Record<string, string> = { sop: 'SOP', prd: 'PRD' };
const kindLabel = (k: string) => KIND_LABEL[k] ?? k[0].toUpperCase() + k.slice(1);

export function KnowledgeView({ docs, units, by, upload, remove }: { docs?: DocRow[] | null; units: { id: string; name: string }[]; by?: string; upload: (form: FormData) => Promise<string | null>; remove: (id: string) => Promise<void> }) {
  const [filter, setFilter] = useState('');
  const [open, setOpen] = useState(false);
  const list = useMemo(() => {
    const q = filter.trim().toLowerCase();
    return (docs ?? []).filter((d) => !q || `${d.doc.title} ${d.doc.kind} ${d.doc.source} ${d.doc.lang}`.toLowerCase().includes(q));
  }, [docs, filter]);
  if (!docs) return <div className="grid flex-1 place-items-center"><Spinner label="Loading knowledge" /></div>;
  const unitName = new Map(units.map((u) => [u.id, u.name]));
  const uploaded = docs.filter((d) => d.doc.id.startsWith('UP-')).length;
  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-4 lg:p-6" data-testid="knowledge-view">
      <div className="flex flex-wrap items-end gap-3">
        <div className="min-w-0 flex-1">
          <h2 className="text-[20px] font-semibold tracking-tight">Knowledge</h2>
          <p className="text-[12.5px] text-fg-muted">
            {docs.length} sources, {uploaded} uploaded. Add your own manuals, SOPs, circulars and notes in any language; Switchboard searches them across languages, and the newer, more authoritative one wins when they disagree.
          </p>
        </div>
        <Button onClick={() => setOpen((v) => !v)} data-testid="upload-toggle">
          <UIcon name="solar:document-add-linear" size={16} aria-hidden /> Add a document
        </Button>
      </div>
      {open && <UploadForm units={units} by={by} onDone={() => setOpen(false)} upload={upload} />}
      <input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Filter by title, type, language or source" aria-label="Filter" className="mt-4 h-9 w-full rounded-lg border border-border bg-bg-subtle/60 px-3 text-[13px]" />
      <ul className="mt-3 space-y-2">
        {list.map(({ doc: d, boost }) => (
          <li key={d.id} className="rounded-xl border border-border/60 bg-bg-subtle/50 px-3 py-2.5" data-testid="knowledge-row">
            <div className="flex flex-wrap items-center gap-2">
              <span className="min-w-0 basis-full text-[13.5px] font-semibold sm:basis-0 sm:flex-1 sm:truncate">{d.title}</span>
              <span className="rounded-full bg-bg-muted px-2 py-0.5 text-[11px] text-fg-muted">{kindLabel(d.kind)}</span>
              <span className="rounded-full bg-bg-muted px-2 py-0.5 text-[11px] text-fg-muted">{LANG[d.lang] ?? d.lang}</span>
              <span className={cx('rounded-full px-2 py-0.5 text-[11px]', d.authority >= 3 ? 'bg-brand-500/15 text-brand-600 dark:text-brand-300' : 'bg-bg-muted text-fg-muted')} title={AUTH[d.authority]}>
                authority {d.authority}
              </span>
              {boost > 1.01 && <span className="rounded-full bg-success/15 px-2 py-0.5 text-[11px] text-success">used in confirmed actions</span>}
              {boost < 0.99 && <span className="rounded-full bg-warning/15 px-2 py-0.5 text-[11px] text-warning">often cancelled</span>}
              {d.id.startsWith('UP-') && (
                <button type="button" aria-label={`Remove ${d.title}`} onClick={() => void remove(d.id)} className="grid h-7 w-7 place-items-center rounded-md text-fg-subtle hover:bg-danger/10 hover:text-danger">
                  <UIcon name="solar:trash-bin-minimalistic-linear" size={15} aria-hidden />
                </button>
              )}
            </div>
            <p className="mt-0.5 text-[11.5px] text-fg-subtle">
              {d.id} · {d.source} · {d.updatedAt.slice(0, 10)}
              {d.unit && ` · owned by ${unitName.get(d.unit) ?? d.unit}`} · {d.size.toLocaleString()} characters
            </p>
            <p className="mt-1 line-clamp-2 text-[12.5px] text-fg-muted">{d.body}</p>
          </li>
        ))}
      </ul>
    </div>
  );
}

function UploadForm({ units, by, onDone, upload }: { units: { id: string; name: string }[]; by?: string; onDone: () => void; upload: (form: FormData) => Promise<string | null> }) {
  const file = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  return (
    <form
      className="mt-4 grid gap-3 rounded-2xl border border-brand-500/30 bg-bg-subtle/60 p-4 sm:grid-cols-2"
      data-testid="upload-form"
      onSubmit={async (e) => {
        e.preventDefault();
        const form = new FormData(e.currentTarget);
        if (by) form.set('by', by);
        if (!(file.current?.files?.length) && !String(form.get('text') ?? '').trim()) {
          setError('Choose a file or paste the text.');
          return;
        }
        setBusy(true);
        setError('');
        const err = await upload(form);
        setBusy(false);
        if (err) setError(err);
        else onDone();
      }}
    >
      <label className="text-[12px] text-fg-muted sm:col-span-2">
        File (PDF, Word, Markdown or text)
        <input ref={file} name="file" type="file" accept=".pdf,.doc,.docx,.rtf,.odt,.md,.markdown,.txt,.csv" className="mt-1 block w-full text-[12.5px]" />
      </label>
      <label className="text-[12px] text-fg-muted sm:col-span-2">
        Or paste the text
        <textarea name="text" rows={3} className="mt-1 block w-full rounded-lg border border-border bg-bg px-2 py-1.5 text-[13px]" placeholder="Any language: Hindi, Tamil, English or a mix" />
      </label>
      <label className="text-[12px] text-fg-muted">
        Title
        <input name="title" className="mt-1 block h-8 w-full rounded-lg border border-border bg-bg px-2 text-[13px]" placeholder="Taken from the file name if empty" />
      </label>
      <label className="text-[12px] text-fg-muted">
        Type
        <select name="kind" defaultValue="sop" className="mt-1 block h-8 w-full rounded-lg border border-border bg-bg px-2 text-[13px]">
          {KINDS.map((k) => (
            <option key={k} value={k}>
              {kindLabel(k)}
            </option>
          ))}
        </select>
      </label>
      <label className="text-[12px] text-fg-muted">
        Effective date
        <input name="date" type="date" className="mt-1 block h-8 w-full rounded-lg border border-border bg-bg px-2 text-[13px]" />
      </label>
      <label className="text-[12px] text-fg-muted">
        Owned by
        <select name="unit" defaultValue="" className="mt-1 block h-8 w-full rounded-lg border border-border bg-bg px-2 text-[13px]">
          <option value="">Whole organisation</option>
          {units.map((u) => (
            <option key={u.id} value={u.id}>
              {u.name}
            </option>
          ))}
        </select>
      </label>
      <label className="text-[12px] text-fg-muted sm:col-span-2">
        English keywords (helps English questions find Hindi or Tamil documents)
        <input name="keywords_en" className="mt-1 block h-8 w-full rounded-lg border border-border bg-bg px-2 text-[13px]" placeholder="e.g. compressor oil pressure trip 2.5 bar" />
      </label>
      {error && <p className="text-[12.5px] text-danger sm:col-span-2">{error}</p>}
      <div className="flex gap-2 sm:col-span-2">
        <Button type="submit" disabled={busy}>
          {busy ? 'Adding…' : 'Add to knowledge'}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
