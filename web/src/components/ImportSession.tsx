import { useRef, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api, ApiError, type ImportPreview, type Runtime } from '../lib/api';
import { HomeComposer } from './HomeComposer';
import { FileSelector } from './FileSelector';

/**
 * Import a session from a transcript exported by this app (Markdown or JSON).
 *
 * Pick the file, see what it holds, then choose where to continue it with the
 * same composer as New session. The prompt is optional: with jcode the
 * history is saved as context and the session simply opens with it; with
 * Claude Code or Codex it leads the first prompt.
 */
export function ImportSession({
  onImported,
  draftKey,
  initialGroupId,
}: {
  onImported: (sessionId: string, groupId: string | null) => void;
  draftKey: string;
  initialGroupId?: string | null;
}) {
  const fileInput = useRef<HTMLInputElement>(null);
  const [preview, setPreview] = useState<(ImportPreview & { fileName: string }) | null>(null);
  const [dragging, setDragging] = useState(false);
  const [selecting, setSelecting] = useState(false);

  // A file chosen in the app's own selector is read on the Manager's machine,
  // so this works the same in the desktop app, a browser and any OS.
  const parseServerFile = useMutation({
    mutationFn: async (path: string) => {
      const file = await api.browseFile(path);
      return { ...(await api.parseImport(file.content)), fileName: file.name };
    },
    onSuccess: setPreview,
  });

  const parse = useMutation({
    mutationFn: async (file: File) => {
      if (file.size > 8 * 1024 * 1024) throw new Error('That file is over 8 MB, too large to import.');
      const content = await readText(file);
      return { ...(await api.parseImport(content)), fileName: file.name };
    },
    onSuccess: setPreview,
  });

  const create = useMutation({
    mutationFn: (input: { prompt: string; runtime: Runtime; workingDir: string; groupId: string | null }) =>
      api.importSession(preview!.context, input.workingDir, input.runtime, input.prompt),
    onSuccess: (session, input) => onImported(session.sessionId, input.groupId),
  });

  const choose = (files: FileList | null) => {
    const file = files?.[0];
    if (file) parse.mutate(file);
  };
  const failed = parse.isError ? parse.error : parseServerFile.isError ? parseServerFile.error : null;
  const parseError = failed ? (failed instanceof ApiError ? failed.message : (failed as Error).message) : null;
  const reading = parse.isPending || parseServerFile.isPending;

  if (!preview) {
    return (
      <div className="space-y-2" data-testid="import-session">
        <button
          type="button"
          onClick={() => setSelecting(true)}
          onDragOver={(event) => {
            event.preventDefault();
            setDragging(true);
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={(event) => {
            event.preventDefault();
            setDragging(false);
            choose(event.dataTransfer.files);
          }}
          className={[
            'flex w-full flex-col items-center gap-2 rounded-xl border border-dashed px-6 py-10 text-center transition-colors',
            dragging ? 'border-brand-400 bg-brand-500/10' : 'border-border hover:border-brand-500/50 hover:bg-bg-subtle/40',
          ].join(' ')}
        >
          <UIcon name="solar:import-bold-duotone" size={28} className="text-fg-muted" aria-hidden />
          <span className="text-[14px] text-fg">{reading ? 'Reading…' : 'Choose an exported transcript'}</span>
          <span className="text-[12px] text-fg-muted">
            A <code>.md</code> or <code>.json</code> file from a session’s Export menu. Click to browse, or drop one here.
          </span>
        </button>
        <p className="text-center text-[12px] text-fg-muted">
          Exported file on this computer instead?{' '}
          <button type="button" onClick={() => fileInput.current?.click()} className="underline decoration-dotted hover:text-fg">
            Upload it
          </button>
        </p>
        <FileSelector
          open={selecting}
          onClose={() => setSelecting(false)}
          title="Choose an exported transcript"
          extensions={['.md', '.markdown', '.json']}
          onPick={(entry) => parseServerFile.mutate(entry.path)}
        />
        <input
          ref={fileInput}
          type="file"
          accept=".md,.markdown,.json,text/markdown,application/json"
          className="hidden"
          aria-label="Transcript file"
          onChange={(event) => {
            choose(event.target.files);
            event.target.value = '';
          }}
        />
        {parseError && <p className="text-[12px] text-danger">{parseError}</p>}
        <ImportLimits />
      </div>
    );
  }

  return (
    <div className="space-y-3" data-testid="import-session">
      <div className="flex items-start gap-3 rounded-lg border border-border/70 bg-bg-subtle/40 px-3 py-2.5" data-testid="import-preview">
        <UIcon name="solar:document-text-bold-duotone" size={20} className="mt-0.5 text-brand-400" aria-hidden />
        <div className="min-w-0 flex-1">
          <p className="truncate text-[13px] font-medium text-fg">{preview.title}</p>
          <p className="text-[12px] text-fg-muted">
            {preview.messages} message{preview.messages === 1 ? '' : 's'}
            {preview.tools > 0 && `, ${preview.tools} tool call${preview.tools === 1 ? '' : 's'}`}
            {preview.model && ` · ${preview.model}`}
            {preview.workingDir && ` · from ${preview.workingDir}`}
          </p>
          <p className="truncate font-mono text-[11px] text-fg-subtle">{preview.fileName}</p>
        </div>
        <button
          type="button"
          onClick={() => {
            setPreview(null);
            parse.reset();
            parseServerFile.reset();
          }}
          className="text-[12px] text-fg-muted underline decoration-dotted hover:text-fg"
        >
          Choose another
        </button>
      </div>
      <p className="text-[12px] text-fg-muted">
        The conversation carries over as context. With jcode it is saved without running a turn; with Claude Code or
        Codex it leads the first message. Add what to do next, or leave it empty to just open it.
      </p>
      <ImportLimits />
      <HomeComposer
        onCreate={(input) => create.mutate(input)}
        creating={create.isPending}
        error={create.isError ? (create.error as Error).message : null}
        draftKey={draftKey}
        initialGroupId={initialGroupId}
        initialWorkingDir={preview.workingDir}
        allowEmptyPrompt
        hideTerminal
        placeholder="What next? (optional)"
        autoFocus
      />
    </div>
  );
}

// File.text() where available; FileReader otherwise (older WebKit, jsdom).
function readText(file: File): Promise<string> {
  if (typeof file.text === 'function') return file.text();
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result ?? ''));
    reader.onerror = () => reject(reader.error ?? new Error('Could not read the file.'));
    reader.readAsText(file);
  });
}

/**
 * What an import does not carry over, stated where the choice is made rather
 * than discovered afterwards. Collapsed by default: read once, then it only
 * costs a line.
 */
export const IMPORT_LIMITS = [
  'Only transcripts exported from Switchboard (Export as Markdown or JSON) can be imported.',
  'The earlier conversation arrives as one block of history, not as separate past turns.',
  "The old agent's reasoning is not carried over.",
  'Tool outputs longer than 2,000 characters are trimmed.',
  'With Claude Code or Codex, the history runs as part of the first message, which starts a turn and uses tokens.',
  'If the original folder is outside your workspace, the import is refused; choose another folder.',
];

function ImportLimits() {
  return (
    <details className="rounded-lg border border-border/60 bg-bg-subtle/30 px-3 py-2 text-[12px] text-fg-muted" data-testid="import-limits">
      <summary className="cursor-pointer select-none text-fg">What does not carry over</summary>
      <ul className="mt-1.5 list-disc space-y-0.5 pl-4">
        {IMPORT_LIMITS.map((line) => (
          <li key={line}>{line}</li>
        ))}
      </ul>
    </details>
  );
}
