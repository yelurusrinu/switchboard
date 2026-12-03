import { useState } from 'react';
import { Button, MarkdownView, UIcon } from '@equal-work/ui';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, ApiError, type Memory } from '../lib/api';

/**
 * One stored memory, which can now be corrected or removed.
 *
 * The panel listed these for a long time and could do nothing about them. That
 * is a worse position than it sounds: a memory is not a note, it is something
 * the agent retrieves and acts on, so a wrong one keeps steering every session
 * in the project until somebody finds jcode's own file and edits it by hand.
 *
 * The controls stay hidden until the row is hovered or focused, the same as
 * the session rows in the sidebar. A store of two hundred memories with two
 * buttons on every line is a wall of buttons, and the thing being read is the
 * text.
 */
export function MemoryRow({ memory }: { memory: Memory }) {
  const queryClient = useQueryClient();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(memory.content);
  const [confirming, setConfirming] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const done = () => {
    setEditing(false);
    setConfirming(false);
    setError(null);
    // Every session in this project shows the same store, so the whole panel
    // is refetched rather than this one row patched.
    void queryClient.invalidateQueries({ queryKey: ['insights'] });
    void queryClient.invalidateQueries({ queryKey: ['library'] });
  };
  const failed = (err: unknown) =>
    setError(err instanceof ApiError ? err.message : 'That did not work.');

  const save = useMutation({
    mutationFn: () => api.updateMemory(memory.id, draft.trim()),
    onSuccess: done,
    onError: failed,
  });
  const remove = useMutation({
    mutationFn: () => api.deleteMemory(memory.id),
    onSuccess: done,
    onError: failed,
  });

  if (editing) {
    return (
      <li className="rounded border border-brand-500/40 bg-bg-subtle/40 p-1.5">
        <textarea
          value={draft}
          autoFocus
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={(event) => {
            // Escape abandons, which is the one thing a keyboard user needs
            // here that a button cannot offer.
            if (event.key === 'Escape') setEditing(false);
          }}
          rows={3}
          aria-label="Memory text"
          className="w-full resize-y rounded bg-transparent p-1 text-[12px] leading-snug text-fg focus:outline-none"
        />
        <div className="flex items-center gap-1.5">
          <Button
            size="sm"
            onClick={() => save.mutate()}
            // An empty memory is not a deleted one: it would still be
            // retrieved, and would say nothing when it was.
            disabled={!draft.trim() || save.isPending}
          >
            {save.isPending ? 'Saving…' : 'Save'}
          </Button>
          {/* Abandoning does not clear the draft: opening the editor does.
              Resetting in both places looked more careful and was not, since
              nothing can read the draft while the editor is closed. */}
          <Button size="sm" variant="ghost" onClick={() => setEditing(false)}>
            Cancel
          </Button>
        </div>
        {error && <p className="mt-1 text-[12px] text-danger">{error}</p>}
      </li>
    );
  }

  return (
    <li className="group/mem relative rounded text-[12px] leading-snug text-fg">
      {/* Memories are written by an agent, so they carry backticks, lists,
          and paths. Rendering them flat showed the punctuation instead of
          the meaning. */}
      <MarkdownView source={memory.content} className="md-compact" />

      {confirming ? (
        /*
         * Confirmed in place rather than in a dialog.
         *
         * The thing you need to see while deciding is the memory itself, and a
         * modal covers it with a paraphrase. Deleting is also irreversible
         * here: jcode's store keeps no history, so the text is gone.
         */
        <div className="mt-1 flex items-center gap-1.5 rounded bg-danger/10 px-1.5 py-1">
          <span className="flex-1 text-[12px] text-fg-muted">Forget this permanently?</span>
          <button
            type="button"
            onClick={() => remove.mutate()}
            disabled={remove.isPending}
            className="rounded px-1.5 py-0.5 text-[12px] font-medium text-danger hover:bg-danger/15"
          >
            {remove.isPending ? 'Forgetting…' : 'Forget'}
          </button>
          <button
            type="button"
            onClick={() => setConfirming(false)}
            className="rounded px-1.5 py-0.5 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg"
          >
            Keep
          </button>
        </div>
      ) : (
        <span className="absolute right-0 top-0 flex items-center gap-0.5 rounded bg-bg/90 opacity-0 transition-opacity group-hover/mem:opacity-100 focus-within:opacity-100">
          <button
            type="button"
            onClick={() => {
              // The single place the draft is seeded, so an abandoned edit
              // cannot come back the next time this is opened.
              setDraft(memory.content);
              setEditing(true);
            }}
            aria-label="Edit this memory"
            title="Edit"
            className="rounded p-0.5 text-fg-subtle transition-colors hover:bg-bg-muted hover:text-fg"
          >
            <UIcon name="solar:pen-bold-duotone" size={13} aria-hidden />
          </button>
          <button
            type="button"
            onClick={() => setConfirming(true)}
            aria-label="Forget this memory"
            title="Forget"
            className="rounded p-0.5 text-fg-subtle transition-colors hover:bg-bg-muted hover:text-danger"
          >
            <UIcon name="solar:trash-bin-trash-bold-duotone" size={13} aria-hidden />
          </button>
        </span>
      )}

      {error && <p className="mt-1 text-[12px] text-danger">{error}</p>}
    </li>
  );
}
