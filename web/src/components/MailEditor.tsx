import { useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from 'react';
import { RichTextEditor, UIcon } from '@equal-work/ui';
import { fileToOut, fmtSize, type OutFile } from '../lib/compose';
import { api } from '../lib/api';
import { DropToAttach } from './DropToAttach';

/** A file on the message: new (with its bytes), or one already on a draft (kept by name). */
export type MailAttachment = (OutFile & { kept?: false }) | { name: string; mimetype: string; size: number; kept: true };

const MAX_BYTES = 18 * 1024 * 1024;

/**
 * The email body, formatted: the UI library's rich editor with its compact
 * toolbar (bold, italic, strike, code, lists, link, picture). Pictures pasted
 * or dropped in stay in the message, where they were put; files go in the
 * list under it. ⇧↵ / ⌘↵ sends, as in the plain box before.
 */
/**
 * The people "@" offers while you write: the same addresses the To field suggests (everyone in your mail), found by what is
 * typed after the "@". An empty query lists the people you write to most.
 */
async function searchPeople(query: string) {
  try {
    const r = await api.contacts(query, 8);
    return (r.items ?? []).map((c) => ({ name: c.name || undefined, email: c.email }));
  } catch {
    return [];
  }
}

export function MailEditor({
  html,
  onChange,
  files,
  onFiles,
  placeholder,
  autoFocus,
  onSend,
  label,
  wand,
  editorRef,
  footer,
}: {
  html: string;
  onChange: (html: string) => void;
  files: MailAttachment[];
  onFiles: (next: MailAttachment[]) => void;
  placeholder?: string;
  autoFocus?: boolean;
  onSend?: () => void;
  label: string;
  /** The AI write button. It sits at the right end of the formatting row, in line with the other buttons (icon and word). */
  wand?: ReactNode;
  /** The box around the editor, so the page can read what is selected in it. */
  editorRef?: RefObject<HTMLDivElement>;
  /** Shown under the editor, above the attach row: the mail provider's own signature, which the editor must not rewrite. */
  footer?: ReactNode;
}) {
  const pick = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string | null>(null);
  const total = files.reduce((n, f) => n + f.size, 0);
  const add = async (list: FileList | File[]) => {
    const next = [...files];
    let size = total;
    for (const f of Array.from(list)) {
      if (size + f.size > MAX_BYTES) {
        setError(`${f.name} is too large: a message can carry 18 MB of files.`);
        continue;
      }
      size += f.size;
      next.push(await fileToOut(f));
    }
    onFiles(next);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Enter' && (e.shiftKey || e.metaKey || e.ctrlKey) && !e.nativeEvent.isComposing && onSend) {
      e.preventDefault();
      e.stopPropagation();
      onSend();
    }
  };
  // A dropped picture stays where it is dropped in the text (what the editor does for a picture); anything else is a file for the
  // list under the message, never a blob inside it. A mixed drop is split, so a screenshot and a PDF dropped together do both.
  const onDropped = (dropped: File[]) => {
    setError(null);
    const pictures = dropped.filter((f) => f.type.startsWith('image/'));
    const others = dropped.filter((f) => !f.type.startsWith('image/'));
    if (others.length) void add(others);
    if (pictures.length) void add(pictures);
  };
  return (
    <DropToAttach onFiles={onDropped}>
    <div
      onKeyDownCapture={onKeyDown}
      aria-label={label}
      data-testid="mail-editor"
      className="[&_.card]:rounded-none [&_.card]:border-0 [&_.card]:bg-transparent [&_.card]:shadow-none [&_.tiptap]:text-[13.5px]"
    >
      <div ref={editorRef} className="relative">
      <RichTextEditor
        toolbarEnd={wand ? <span data-testid="mail-wand-slot" className="flex items-center">{wand}</span> : undefined}
        mention={{ search: searchPeople }}
        value={html}
        onChange={onChange}
        placeholder={placeholder}
        autoFocus={autoFocus}
        toolbar="compact"
        allowMedia={false}
        allowFiles={false}
        minHeight={120}
        maxHeight={420}
        maxFileSize={8 * 1024 * 1024}
      />
      </div>
      {footer}
      <div className="flex flex-wrap items-center gap-1.5 px-3 pb-2">
        {files.map((f, i) => (
          <span key={`${f.name}-${i}`} className="inline-flex max-w-[16rem] items-center gap-1.5 rounded-md border border-border/70 bg-bg-muted/40 py-0.5 pl-2 pr-1 text-[11.5px] text-fg" data-testid="mail-file">
            <UIcon name="solar:paperclip-linear" size={12} className="shrink-0 text-fg-subtle" aria-hidden />
            <span className="truncate">{f.name}</span>
            <span className="shrink-0 text-fg-subtle">{fmtSize(f.size)}</span>
            <button type="button" onClick={() => onFiles(files.filter((_, j) => j !== i))} aria-label={`Remove ${f.name}`} className="grid h-4 w-4 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
              <UIcon name="solar:close-circle-linear" size={12} aria-hidden />
            </button>
          </span>
        ))}
        <button type="button" onClick={() => pick.current?.click()} className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11.5px] text-fg-subtle hover:bg-bg-muted hover:text-fg" data-testid="mail-attach">
          <UIcon name="solar:paperclip-linear" size={13} aria-hidden />
          Attach files
        </button>
        {error && <span className="text-[11.5px] text-danger">{error}</span>}
        <input
          ref={pick}
          type="file"
          multiple
          className="sr-only"
          aria-label="Attach files"
          onChange={(e) => {
            setError(null);
            if (e.target.files?.length) void add(e.target.files);
            e.currentTarget.value = '';
          }}
        />
      </div>
    </div>
    </DropToAttach>
  );
}

/** The new files' bytes for the API (a draft's kept files go by name). */
export function outFiles(files: MailAttachment[]) {
  return files.filter((f): f is OutFile => !f.kept);
}
export function keptNames(files: MailAttachment[]) {
  return files.filter((f) => f.kept).map((f) => f.name);
}
