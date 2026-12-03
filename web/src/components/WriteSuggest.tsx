import { useRef, useState } from 'react';
import { Button, Spinner, UIcon } from '@equal-work/ui';
import { useMutation } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { ViewFormat } from '../lib/viewWizard';

/**
 * Write, beside a view's prompt: says what the person typed better, for the format they chose.
 *
 * What they typed is theirs and stays where it is. The suggestion appears under it, with "Use this" and "Keep mine", and nothing is
 * replaced until they press. The words are only a suggestion: when the view is made, the design brief for the chosen format is
 * added by the app itself, so a dashboard looks like one whatever the person wrote.
 */
export function useWriteSuggest(text: string, format: ViewFormat) {
  const [suggestion, setSuggestion] = useState<string | null>(null);
  // The words the suggestion was made from, so one made for older words is not offered for newer ones.
  const madeFrom = useRef('');
  const m = useMutation({
    mutationFn: () => api.viewWrite(text, format),
    onSuccess: (r) => {
      madeFrom.current = text;
      setSuggestion(r.text);
    },
  });
  return {
    suggestion: suggestion !== null && madeFrom.current === text ? suggestion : null,
    pending: m.isPending,
    error: m.error ? (m.error as Error).message : '',
    write: () => (setSuggestion(null), m.mutate()),
    dismiss: () => setSuggestion(null),
  };
}

export function WriteButton({ disabled, pending, onClick }: { disabled?: boolean; pending: boolean; onClick: () => void }) {
  return (
    <Button size="sm" variant="outline" type="button" disabled={disabled || pending} onClick={onClick} data-testid="write-button" title="Write it out properly: clearer, with what to show for each category">
      {pending ? <Spinner size="sm" /> : <UIcon name="solar:magic-stick-3-linear" size={14} aria-hidden />}
      {pending ? 'Writing…' : 'Write'}
    </Button>
  );
}

export function Suggestion({ text, onUse, onKeep }: { text: string; onUse: () => void; onKeep: () => void }) {
  return (
    <div className="space-y-2 rounded-xl border border-brand-500/40 bg-brand-500/5 p-3" role="status" data-testid="write-suggestion">
      <p className="flex items-center gap-1.5 text-[11px] font-medium uppercase tracking-wider text-brand-400">
        <UIcon name="solar:magic-stick-3-bold-duotone" size={13} aria-hidden /> Suggested
      </p>
      <p className="whitespace-pre-wrap text-[12.5px] text-fg" data-testid="write-suggestion-text">{text}</p>
      <div className="flex gap-2">
        <Button size="sm" variant="primary" type="button" onClick={onUse} data-testid="write-use">Use this</Button>
        <Button size="sm" variant="ghost" type="button" onClick={onKeep} data-testid="write-keep">Keep mine</Button>
      </div>
    </div>
  );
}
