import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, MarkdownView, Spinner, UIcon } from '@equal-work/ui';
import { api, type Doc, type DocKind } from '../lib/api';
import { copyText } from '../lib/copyText';
import { PinPanel } from './PinPanel';
import { ImportView } from './ViewShare';

/**
 * Docs: documents an agent (or you) writes in a session, like Claude's artifacts (docs/PLAN-docs.md).
 *
 * An agent saves one with the doc_save tool and it appears here by itself. You can read it, edit it (every
 * save keeps the older text as a version), restore a version, copy it, download it, and switch on a link for
 * other people signed in to this Switchboard. Nothing leaves the app by itself.
 *
 * Markdown goes through the shared renderer. HTML is shown in a sandboxed frame with NO permissions (no
 * scripts, no forms, no top navigation, no same-origin), because an agent wrote it and a shared one comes from
 * somebody else.
 */

const ago = (iso: string): string => {
  const s = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
  if (!Number.isFinite(s) || s < 60) return 'just now';
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400) return `${Math.round(s / 3600)} h ago`;
  return new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
};

/** Where a shared doc opens: the address of this app plus the token. Shown to the owner, who copies it. */
export const shareUrl = (token: string): string => `${window.location.origin}/?doc=${token}`;

/** The text of a doc as a file, with a name that is safe on every system. */
export function docFile(doc: Pick<Doc, 'title' | 'kind' | 'content'>): { name: string; type: string; body: string } {
  const base = doc.title.replace(/[^\w\- ]+/g, '').trim().replace(/\s+/g, '-').slice(0, 60) || 'doc';
  return doc.kind === 'html'
    ? { name: `${base}.html`, type: 'text/html', body: doc.content ?? '' }
    : { name: `${base}.md`, type: 'text/markdown', body: doc.content ?? '' };
}

function download(doc: Doc) {
  const f = docFile(doc);
  const url = URL.createObjectURL(new Blob([f.body], { type: f.type }));
  const a = document.createElement('a');
  a.href = url;
  a.download = f.name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** The body of a doc: sandboxed frame for HTML, the markdown renderer otherwise. */
export function DocBody({ doc }: { doc: Pick<Doc, 'kind' | 'content' | 'title'> }) {
  if (doc.kind === 'html') {
    return (
      <iframe
        title={doc.title}
        sandbox=""
        srcDoc={doc.content ?? ''}
        referrerPolicy="no-referrer"
        className="h-[60vh] w-full rounded-md border border-border bg-white"
        data-testid="doc-html"
      />
    );
  }
  return <MarkdownView source={doc.content ?? ''} className="md-transcript text-sm" />;
}

/** One session's docs, or every doc when no session is given (Toolkit → Docs). */
export function DocsSection({ sessionId, onOpenSession }: { sessionId?: string; onOpenSession?: (id: string) => void }) {
  const queryClient = useQueryClient();
  const [q, setQ] = useState('');
  const [openId, setOpenId] = useState<string | null>(null);
  const [making, setMaking] = useState(false);
  const key = sessionId ? ['docs', 'session', sessionId] : ['docs', 'all', q];
  const list = useQuery({
    queryKey: key,
    queryFn: () => (sessionId ? api.sessionDocs(sessionId) : api.allDocs(q)),
    refetchInterval: 8_000,
  });
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['docs'] });
  const docs = list.data?.items ?? [];

  if (openId) {
    return <DocPage id={openId} onBack={() => (setOpenId(null), refresh())} onOpenSession={onOpenSession} />;
  }
  return (
    <div className="space-y-3" data-testid="docs-section">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          {!sessionId && <h3 className="text-[13px] font-medium text-fg">Docs</h3>}
          <p className="mt-0.5 text-[12px] text-fg-muted">
            Documents an agent writes for you to keep, edit and share. Ask an agent to “write this up as a doc”.
          </p>
        </div>
        {sessionId && (
          <Button size="sm" variant="outline" onClick={() => setMaking((m) => !m)} data-testid="doc-new">
            {making ? 'Cancel' : 'New doc'}
          </Button>
        )}
        {/* A view someone sent as a file: it becomes a doc of yours, pinned to the Inbox, and starts manual. */}
        {!sessionId && <ImportView onImported={(v) => window.dispatchEvent(new CustomEvent('dispatch:open-view', { detail: v.id }))} />}
      </div>
      {!sessionId && (
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Search docs by title"
          aria-label="Search docs"
          className="h-8 w-full rounded-md border border-border bg-bg px-2 text-[13px]"
        />
      )}
      {making && sessionId && (
        <DocEditor
          sessionId={sessionId}
          onDone={(d) => {
            setMaking(false);
            refresh();
            if (d) setOpenId(d.id);
          }}
        />
      )}
      {list.isLoading ? (
        <Spinner />
      ) : docs.length === 0 ? (
        <p className="text-[12px] text-fg-subtle" data-testid="docs-empty">
          {q ? 'No doc has that in its title.' : 'No docs yet.'}
        </p>
      ) : (
        <ul className="divide-y divide-border/60 rounded-md border border-border/60">
          {docs.map((d) => (
            <li key={d.id}>
              <button
                type="button"
                onClick={() => setOpenId(d.id)}
                className="flex w-full items-center gap-2 px-2.5 py-2 text-left hover:bg-bg-muted"
                data-testid="doc-row"
              >
                <UIcon name={d.kind === 'html' ? 'solar:code-file-bold-duotone' : 'solar:document-text-bold-duotone'} size={15} className="shrink-0 text-fg-muted" aria-hidden />
                <span className="min-w-0 flex-1 truncate text-[13px] text-fg">{d.title}</span>
                {!d.sessionId && <span className="shrink-0 rounded bg-warning/10 px-1.5 text-[11px] text-warning" data-testid="doc-unfiled">Not filed</span>}
                {d.shared && <span className="shrink-0 rounded bg-brand-500/10 px-1.5 text-[11px] text-brand-300">Shared</span>}
                <span className="shrink-0 text-[11.5px] text-fg-subtle">
                  {d.by === 'agent' ? 'Agent' : 'You'} · v{d.version} · {ago(d.updatedAt)}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** A doc open: read, edit, versions, share. */
export function DocPage({ id, onBack, onOpenSession }: { id: string; onBack: () => void; onOpenSession?: (id: string) => void }) {
  const queryClient = useQueryClient();
  const doc = useQuery({ queryKey: ['docs', 'one', id], queryFn: () => api.doc(id), refetchInterval: 8_000 });
  const [editing, setEditing] = useState(false);
  const [showVersions, setShowVersions] = useState(false);
  const [copied, setCopied] = useState('');
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['docs'] });
  const share = useMutation({ mutationFn: (on: boolean) => api.docShare(id, on), onSuccess: refresh });
  const del = useMutation({ mutationFn: () => api.docDelete(id), onSuccess: () => (refresh(), onBack()) });
  const d = doc.data;
  if (doc.isLoading) return <Spinner />;
  if (!d) {
    return (
      <div className="space-y-2">
        <Button size="sm" variant="ghost" onClick={onBack}>Back</Button>
        <p className="text-[12px] text-fg-subtle">That doc is not there any more.</p>
      </div>
    );
  }
  const flash = (what: string) => (setCopied(what), setTimeout(() => setCopied(''), 1600));
  return (
    <div className="space-y-3" data-testid="doc-page">
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="ghost" onClick={onBack} data-testid="doc-back">← Docs</Button>
        <h3 className="min-w-0 flex-1 truncate text-[14px] font-medium text-fg">{d.title}</h3>
        <span className="text-[11.5px] text-fg-subtle">
          {d.by === 'agent' ? 'Written by an agent' : 'Edited by you'} · v{d.version} · {ago(d.updatedAt)}
        </span>
      </div>
      {editing ? (
        <DocEditor
          doc={d}
          onDone={() => {
            setEditing(false);
            refresh();
          }}
        />
      ) : (
        <>
          <div className="flex flex-wrap gap-1.5">
            <Button size="sm" variant="outline" onClick={() => setEditing(true)} data-testid="doc-edit">Edit</Button>
            <Button size="sm" variant="outline" onClick={async () => flash((await copyText(d.content ?? '')) ? 'Copied' : 'Could not copy')} data-testid="doc-copy">
              {copied || 'Copy'}
            </Button>
            <Button size="sm" variant="outline" onClick={() => download(d)} data-testid="doc-download">Download</Button>
            <Button size="sm" variant="outline" onClick={() => setShowVersions((v) => !v)} data-testid="doc-versions-toggle">
              {showVersions ? 'Hide versions' : `Versions (${d.version})`}
            </Button>
            {d.sessionId && onOpenSession && (
              <Button size="sm" variant="ghost" onClick={() => onOpenSession(d.sessionId as string)}>Open the session</Button>
            )}
          </div>
          <FilePanel doc={d} onFiled={refresh} />
          <SharePanel doc={d} busy={share.isPending} onToggle={(on) => share.mutate(on)} />
          <PinPanel doc={d} onOpenView={(vid) => window.dispatchEvent(new CustomEvent('dispatch:open-view', { detail: vid }))} />
          {showVersions && <Versions doc={d} onRestored={refresh} />}
          <DocBody doc={d} />
          <div className="pt-2">
            <button
              type="button"
              onClick={() => window.confirm('Delete this doc and every version of it?') && del.mutate()}
              className="text-[12px] text-fg-subtle underline decoration-dotted hover:text-danger"
              data-testid="doc-delete"
            >
              Delete this doc
            </button>
          </div>
        </>
      )}
    </div>
  );
}

/** Where a doc lives. An agent that did not know its session id leaves it unfiled; the owner files it here. */
function FilePanel({ doc, onFiled }: { doc: Doc; onFiled: () => void }) {
  const [open, setOpen] = useState(false);
  const sessions = useQuery({ queryKey: ['sessions', 'docs-file'], queryFn: () => api.sessions({ limit: 200 }), staleTime: 15_000, enabled: open });
  const file = useMutation({ mutationFn: (sid: string) => api.docFile(doc.id, sid), onSuccess: () => (setOpen(false), onFiled()) });
  const list = (sessions.data?.items ?? []).filter((x) => x.title || x.displayName);
  return (
    <div className="flex flex-wrap items-center gap-2 text-[12px]" data-testid="doc-filing">
      <span className="text-fg-muted">
        {doc.sessionId ? 'Filed with a session.' : 'Not filed under any session yet.'}
      </span>
      {!open ? (
        <button type="button" className="text-brand-300 underline decoration-dotted" onClick={() => setOpen(true)} data-testid="doc-file-open">
          {doc.sessionId ? 'Move' : 'File under a session'}
        </button>
      ) : (
        <>
          <select
            aria-label="Session"
            className="h-7 max-w-[16rem] rounded-md border border-border bg-bg px-1"
            defaultValue="__pick"
            onChange={(e) => file.mutate(e.target.value)}
            data-testid="doc-file-select"
          >
            <option value="__pick" disabled>Pick a session…</option>
            {doc.sessionId && <option value="">No session</option>}
            {list.map((x) => (
              <option key={x.sessionId} value={x.sessionId}>{x.title || x.displayName}</option>
            ))}
          </select>
          <button type="button" className="text-fg-subtle underline decoration-dotted" onClick={() => setOpen(false)}>Cancel</button>
        </>
      )}
    </div>
  );
}

function SharePanel({ doc, busy, onToggle }: { doc: Doc; busy: boolean; onToggle: (on: boolean) => void }) {
  const [copied, setCopied] = useState(false);
  // A reader who was given the session (not the owner) is told it is shared, but is not handed the link.
  const link = doc.shareToken ? shareUrl(doc.shareToken) : '';
  return (
    <div className="rounded-md border border-border/60 bg-bg-subtle/40 px-2.5 py-2 text-[12px]" data-testid="doc-share">
      {doc.shared ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-fg-muted">
            A link is on: anyone signed in to this Switchboard who has it can read this doc. They cannot change it.
          </span>
          {link && (
            <>
              <Button size="sm" variant="outline" onClick={async () => (await copyText(link), setCopied(true), setTimeout(() => setCopied(false), 1600))} data-testid="doc-copy-link">
                {copied ? 'Copied' : 'Copy link'}
              </Button>
              <Button size="sm" variant="ghost" disabled={busy} onClick={() => onToggle(false)} data-testid="doc-unshare">Turn the link off</Button>
            </>
          )}
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-fg-muted">Only people who can see this session can read it.</span>
          <Button size="sm" variant="outline" disabled={busy} onClick={() => onToggle(true)} data-testid="doc-share-on">Make a link</Button>
        </div>
      )}
    </div>
  );
}

function Versions({ doc, onRestored }: { doc: Doc; onRestored: () => void }) {
  const list = useQuery({ queryKey: ['docs', 'versions', doc.id, doc.version], queryFn: () => api.docVersions(doc.id) });
  const restore = useMutation({ mutationFn: (v: number) => api.docRestore(doc.id, v), onSuccess: onRestored });
  const [peek, setPeek] = useState<number | null>(null);
  const items = list.data?.items ?? [];
  return (
    <div className="rounded-md border border-border/60" data-testid="doc-versions">
      {list.isLoading ? (
        <Spinner />
      ) : (
        <ul className="divide-y divide-border/60">
          {items.map((v) => (
            <li key={v.version} className="px-2.5 py-1.5 text-[12px]">
              <div className="flex items-center gap-2">
                <span className="font-medium text-fg">v{v.version}</span>
                <span className="text-fg-subtle">{v.by === 'agent' ? 'Agent' : 'You'} · {ago(v.createdAt)}</span>
                {v.note && <span className="min-w-0 flex-1 truncate text-fg-muted">{v.note}</span>}
                <span className="flex-1" />
                <button type="button" className="text-fg-muted underline decoration-dotted" onClick={() => setPeek(peek === v.version ? null : v.version)}>
                  {peek === v.version ? 'Hide' : 'Look'}
                </button>
                {v.version !== doc.version && (
                  <button type="button" className="text-brand-300 underline decoration-dotted" onClick={() => restore.mutate(v.version)} data-testid="doc-restore">
                    Restore
                  </button>
                )}
              </div>
              {peek === v.version && (
                <pre className="mt-1 max-h-60 overflow-auto whitespace-pre-wrap break-words rounded bg-bg/60 p-2 font-mono text-[11.5px] text-fg-muted">{v.content}</pre>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** New doc (sessionId) or edit (doc). Saving an edit adds a version; nothing is overwritten. */
export function DocEditor({ sessionId, doc, onDone }: { sessionId?: string; doc?: Doc; onDone: (saved?: Doc) => void }) {
  const [title, setTitle] = useState(doc?.title ?? '');
  const [content, setContent] = useState(doc?.content ?? '');
  const [kind, setKind] = useState<DocKind>(doc?.kind ?? 'markdown');
  const [note, setNote] = useState('');
  const [err, setErr] = useState('');
  const save = useMutation({
    mutationFn: () =>
      doc ? api.docSave(doc.id, { title, content, kind, note: note || undefined }) : api.docCreate(sessionId as string, { title, content, kind }),
    onSuccess: (d) => onDone(d),
    onError: (e: unknown) => setErr(e instanceof Error ? e.message : 'Could not save'),
  });
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault();
        setErr('');
        save.mutate();
      }}
      data-testid="doc-editor"
    >
      <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Title" aria-label="Title" className="h-8 w-full rounded-md border border-border bg-bg px-2 text-[13px]" />
      <div className="flex items-center gap-2 text-[12px] text-fg-muted">
        <label>
          Format{' '}
          <select value={kind} onChange={(e) => setKind(e.target.value as DocKind)} className="h-7 rounded-md border border-border bg-bg px-1" aria-label="Format">
            <option value="markdown">Markdown</option>
            <option value="html">HTML</option>
          </select>
        </label>
        {doc && <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="What changed (optional)" aria-label="What changed" className="h-7 min-w-0 flex-1 rounded-md border border-border bg-bg px-2" />}
      </div>
      <textarea
        value={content}
        onChange={(e) => setContent(e.target.value)}
        aria-label="Content"
        placeholder={kind === 'html' ? '<h1>Title</h1>' : '# Title'}
        rows={16}
        className="w-full rounded-md border border-border bg-bg p-2 font-mono text-[12.5px]"
      />
      {err && <p className="text-[12px] text-danger">{err}</p>}
      <div className="flex gap-2">
        <Button size="sm" type="submit" disabled={save.isPending || !title.trim() || !content.trim()} data-testid="doc-save">
          {doc ? 'Save a new version' : 'Save doc'}
        </Button>
        <Button size="sm" variant="ghost" type="button" onClick={() => onDone()}>Cancel</Button>
      </div>
    </form>
  );
}

/** A doc opened from a share link (?doc=token): read only, for someone signed in. */
export function SharedDocView({ token, onClose }: { token: string; onClose: () => void }) {
  const doc = useQuery({ queryKey: ['docs', 'shared', token], queryFn: () => api.sharedDoc(token), retry: false });
  return (
    <div className="mx-auto max-w-3xl space-y-3 p-5" data-testid="shared-doc">
      <div className="flex items-center gap-2">
        <Button size="sm" variant="ghost" onClick={onClose}>Close</Button>
        <h2 className="min-w-0 flex-1 truncate text-[15px] font-medium text-fg">{doc.data?.title ?? 'Shared doc'}</h2>
        <span className="text-[11.5px] text-fg-subtle">Read only</span>
      </div>
      {doc.isLoading ? (
        <Spinner />
      ) : doc.data ? (
        <DocBody doc={doc.data} />
      ) : (
        <p className="text-[13px] text-fg-muted" data-testid="shared-doc-gone">This link is not on any more, or it was never a doc.</p>
      )}
    </div>
  );
}
