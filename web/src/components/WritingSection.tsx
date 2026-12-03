import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Spinner, UIcon } from '@equal-work/ui';
import { api, type StyleRule } from '../lib/api';

const WHERE: { value: string; label: string }[] = [
  { value: '', label: 'Everywhere' },
  { value: 'gmail', label: 'Gmail' },
  { value: 'slack', label: 'Slack' },
  { value: 'outlook', label: 'Outlook' },
  { value: 'teams', label: 'Teams' },
];

/**
 * Toolkit → Writing: the rules every generated reply and forward note
 * follows. Most come from your answers after you edit a draft; you can write
 * your own, change one, or remove one. Removing a rule here stops drafts
 * using it; the note saved to the assistant's memory stays until you forget
 * it there.
 */
export function WritingSection() {
  const queryClient = useQueryClient();
  const style = useQuery({ queryKey: ['inbox-style'], queryFn: api.inboxStyle });
  const rules = style.data?.rules ?? [];
  const put = useMutation({
    mutationFn: (next: StyleRule[]) => api.inboxStyleSet(next),
    onSuccess: (d) => queryClient.setQueryData(['inbox-style'], d),
  });
  const add = useMutation({
    mutationFn: (r: { text: string; source?: string }) => api.inboxStyleAdd([r]),
    onSuccess: (d) => {
      queryClient.setQueryData(['inbox-style'], { rules: d.rules });
      setDraft('');
    },
  });
  const [draft, setDraft] = useState('');
  // Habits found in your sent mail: proposals, each saved only when you accept it.
  const [proposed, setProposed] = useState<StyleRule[] | null>(null);
  const fromSent = useMutation({ mutationFn: () => api.writingStyleFromSent('gmail'), onSuccess: (d) => setProposed(d.rules) });
  const [where, setWhere] = useState('');
  const [editing, setEditing] = useState<number | null>(null);
  const [editText, setEditText] = useState('');
  if (style.isLoading) return <Spinner size="sm" label="Reading your rules" />;
  const error = (style.error ?? put.error ?? add.error) as Error | null;
  return (
    <div className="space-y-4" data-testid="writing">
      {rules.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border/70 px-4 py-5 text-[12.5px] text-fg-muted">
          No rules yet. When you change a generated reply before sending it, you are asked whether later drafts should do the same, and your answers show up here.
        </p>
      ) : (
        <ul className="divide-y divide-border/40 overflow-hidden rounded-xl border border-border/70" data-testid="style-rules">
          {rules.map((r, i) => (
            <li key={`${r.at}-${i}`} className="flex items-center gap-3 px-4 py-2.5">
              {editing === i ? (
                <input
                  autoFocus
                  value={editText}
                  onChange={(e) => setEditText(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && editText.trim()) {
                      put.mutate(rules.map((x, j) => (j === i ? { ...x, text: editText.trim() } : x)));
                      setEditing(null);
                    }
                    if (e.key === 'Escape') setEditing(null);
                  }}
                  onBlur={() => setEditing(null)}
                  aria-label="Rule"
                  className="h-7 min-w-0 flex-1 rounded-md border border-brand-500/50 bg-transparent px-2 text-[13px] text-fg focus:outline-none"
                />
              ) : (
                <button type="button" onClick={() => (setEditing(i), setEditText(r.text))} title="Edit" className="min-w-0 flex-1 text-left text-[13px] text-fg">
                  {r.text}
                </button>
              )}
              <span className="shrink-0 rounded-full bg-bg-muted px-2 py-0.5 text-[11px] text-fg-muted">{WHERE.find((w) => w.value === (r.source ?? ''))?.label ?? r.source}</span>
              <button
                type="button"
                onClick={() => put.mutate(rules.filter((_, j) => j !== i))}
                aria-label={`Remove: ${r.text}`}
                title="Remove"
                className="grid h-6 w-6 shrink-0 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-danger"
              >
                <UIcon name="solar:trash-bin-minimalistic-linear" size={14} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
      <form
        className="flex items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (draft.trim()) add.mutate({ text: draft.trim(), source: where || undefined });
        }}
      >
        <input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder="Add a rule, e.g. Sign off with just my first name"
          aria-label="New rule"
          className="h-8 min-w-0 flex-1 rounded-md border border-border/60 bg-transparent px-2.5 text-[12.5px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
        />
        <select value={where} onChange={(e) => setWhere(e.target.value)} aria-label="Where it applies" className="h-8 rounded-md border border-border/60 bg-bg px-2 text-[12.5px] text-fg">
          {WHERE.map((w) => (
            <option key={w.value} value={w.value}>
              {w.label}
            </option>
          ))}
        </select>
        <Button size="sm" variant="outline" type="submit" disabled={!draft.trim() || add.isPending}>
          Add
        </Button>
      </form>
      <div className="rounded-xl border border-border/70 p-3" data-testid="style-from-sent">
        <div className="flex items-start gap-3">
          <p className="min-w-0 flex-1 text-[12px] text-fg-muted">
            Learn from what you send: the pet reads a sample of your recent sent Gmail (only your own words, never the people you wrote to or the quoted trail) and suggests habits. Nothing is saved until you accept one.
          </p>
          <Button size="sm" variant="outline" onClick={() => fromSent.mutate()} disabled={fromSent.isPending} data-testid="style-from-sent-run">
            {fromSent.isPending ? 'Reading…' : 'Find my habits'}
          </Button>
        </div>
        {fromSent.error && <p className="mt-2 text-[12px] text-danger" role="alert" data-testid="style-from-sent-error">{(fromSent.error as Error).message}</p>}
        {proposed && proposed.length === 0 && <p className="mt-2 text-[12px] text-fg-muted" data-testid="style-from-sent-none">Nothing new to suggest from your recent mail.</p>}
        {proposed && proposed.length > 0 && (
          <ul className="mt-2 divide-y divide-border/40" data-testid="style-proposals">
            {proposed.map((r) => (
              <li key={r.text} className="flex items-center gap-2 py-1.5">
                <span className="min-w-0 flex-1 text-[13px] text-fg">{r.text}</span>
                <Button size="sm" variant="primary" onClick={() => add.mutate({ text: r.text }, { onSuccess: () => setProposed((p) => (p ?? []).filter((x) => x.text !== r.text)) })} data-testid="style-accept">
                  Keep
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setProposed((p) => (p ?? []).filter((x) => x.text !== r.text))} data-testid="style-dismiss">
                  Not me
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>
      {error && <p className="text-[12px] text-danger">{error.message}</p>}
      <p className="text-[11.5px] leading-relaxed text-fg-subtle">Every generated reply and forward note follows these. They are also saved to the assistant&apos;s memory, so your agents write the same way.</p>
    </div>
  );
}
