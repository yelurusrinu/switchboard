import { useEffect, useRef } from 'react';
import { UIcon } from '@equal-work/ui';
import type { ProjectFile } from '../lib/api';

interface Props {
  files: ProjectFile[];
  /** Index of the highlighted row, owned by the composer so the keyboard can move it. */
  activeIndex: number;
  onActiveIndexChange: (index: number) => void;
  onChoose: (file: ProjectFile) => void;
  onDismiss: () => void;
  /** What was typed after the at-sign, so the empty state can name it. */
  query?: string;
  loading?: boolean;
}

/**
 * The list of project files, shown above the composer.
 *
 * Deliberately the same shape as SkillPicker, and for the same reason: the
 * keyboard must stay in the textarea while this is open, because the user is
 * mid-sentence. A library Dropdown would take focus and break typing to
 * filter, so the composer owns the selection state and this renders it.
 */
export function FilePicker({
  files,
  activeIndex,
  onActiveIndexChange,
  onChoose,
  onDismiss,
  query,
  loading,
}: Props) {
  const listRef = useRef<HTMLDivElement>(null);

  // Keep the highlighted row in view when the keyboard walks past the edge of
  // the scroll area, which is the point of arrow navigation in a long list.
  useEffect(() => {
    const list = listRef.current;
    if (!list) return;
    list.querySelector<HTMLElement>('[data-active="true"]')?.scrollIntoView({ block: 'nearest' });
  }, [activeIndex]);

  useEffect(() => {
    const onPointerDown = (event: MouseEvent) => {
      if (!listRef.current?.contains(event.target as Node)) onDismiss();
    };
    // Capture, so a click on another control dismisses before that control acts.
    window.addEventListener('mousedown', onPointerDown, true);
    return () => window.removeEventListener('mousedown', onPointerDown, true);
  }, [onDismiss]);

  return (
    <div
      ref={listRef}
      role="listbox"
      aria-label="Project files"
      data-file-picker
      className="mb-2 max-h-64 overflow-y-auto rounded-xl border border-border bg-bg-elevated shadow-lg"
    >
      {loading && files.length === 0 && (
        <p className="px-3 py-2 text-xs text-fg-muted">Looking for files…</p>
      )}

      {!loading && files.length === 0 && (
        <p className="px-3 py-2 text-xs text-fg-muted">
          {query
            ? `No file matches "${query}".`
            : 'No files found in this session’s working directory.'}
        </p>
      )}

      {files.map((file, index) => (
        <button
          key={file.path}
          type="button"
          role="option"
          aria-selected={index === activeIndex}
          data-active={index === activeIndex}
          // The composer keeps focus while this is open, so the row must not
          // steal it on the way down or the textarea loses its caret.
          onMouseDown={(event) => event.preventDefault()}
          onMouseEnter={() => onActiveIndexChange(index)}
          onClick={() => onChoose(file)}
          className={[
            'flex w-full items-center gap-2 px-3 py-2 text-left transition-colors',
            index === activeIndex ? 'bg-bg-subtle' : 'hover:bg-bg-subtle/60',
          ].join(' ')}
        >
          <UIcon
            name="solar:document-text-bold-duotone"
            size={15}
            className="shrink-0 text-brand-400"
            aria-hidden
          />
          <span className="flex min-w-0 flex-1 items-baseline gap-2">
            <span className="truncate text-[13px] font-medium text-fg">{file.name}</span>
            {/* The directory, because two files can share a name and only the
                path says which one will actually be read. */}
            {file.dir && (
              <span className="min-w-0 flex-1 truncate text-right text-[11px] text-fg-subtle">
                {file.dir}
              </span>
            )}
          </span>
        </button>
      ))}
    </div>
  );
}
