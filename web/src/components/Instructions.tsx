import { useState } from 'react';
import { MarkdownView, Spinner, UIcon } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { api, type Instruction } from '../lib/api';

/**
 * The AGENTS.md / CLAUDE.md files this session is working under.
 *
 * The agent follows these and the Manager never showed them, so behaviour that
 * came from a line in one of them looked arbitrary. Nearest first, the same
 * order the agent weighs them: the project's own file, then any above it in
 * the repository, then the user-wide ones that apply to every session.
 *
 * Collapsed to one row per file, because the contents can run to pages and
 * the question is usually "which rules apply" before "what do they say".
 */
const SCOPE_LABEL: Record<string, string> = {
  project: 'This project',
  parent: 'Repository',
  user: 'All sessions',
};

export function Instructions({ sessionId }: { sessionId: string }) {
  const query = useQuery({
    queryKey: ['instructions', sessionId],
    queryFn: () => api.instructions(sessionId),
    // Files on disk that change rarely; re-read when the panel is reopened.
    staleTime: 30_000,
  });

  if (query.isLoading) {
    return (
      <div className="flex items-center gap-2 px-1 py-2 text-[12px] text-fg-muted">
        <Spinner size="sm" /> Looking for instruction files…
      </div>
    );
  }
  const items = query.data?.items ?? [];
  if (items.length === 0) {
    return (
      <p className="px-1 py-2 text-[12px] leading-relaxed text-fg-muted">
        No AGENTS.md or CLAUDE.md applies to this session, so the agent is working from its defaults.
      </p>
    );
  }
  return (
    <ul className="space-y-1">
      {items.map((item) => (
        <InstructionFile key={item.path} item={item} />
      ))}
    </ul>
  );
}

function InstructionFile({ item }: { item: Instruction }) {
  const [open, setOpen] = useState(false);
  return (
    <li className="rounded-md border border-border/40">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        title={item.path}
        className="flex w-full items-center gap-2 px-2 py-1.5 text-left text-[12px] hover:bg-bg-subtle/50"
      >
        <UIcon name="solar:document-text-bold-duotone" size={14} className="shrink-0 text-fg-muted" aria-hidden />
        <span className="font-mono text-fg">{item.name}</span>
        <span className="min-w-0 flex-1 truncate text-fg-subtle">{SCOPE_LABEL[item.scope] ?? item.scope}</span>
        <UIcon
          name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'}
          size={12}
          className="shrink-0 text-fg-muted"
          aria-hidden
        />
      </button>
      {open && (
        <div className="max-h-96 overflow-y-auto border-t border-border/40 px-2 py-1.5">
          <p className="mb-1 truncate font-mono text-[11px] text-fg-subtle" title={item.path}>
            {item.path}
          </p>
          <MarkdownView source={item.content} className="md-compact md-panel-page" />
          {item.truncated && (
            <p className="mt-1 text-[11px] text-fg-subtle">Shortened here; open the file to read all of it.</p>
          )}
        </div>
      )}
    </li>
  );
}
