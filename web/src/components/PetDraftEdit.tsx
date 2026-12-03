import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api, type PetEditQuestion } from '../lib/api';
import { PetCardShell } from './PetCardShell';
import { useInterrupt } from '../lib/interrupts';

/**
 * The pet's question after you changed a draft it announced (api/petdraftedits.go): what your edits say about how
 * you write, and one to three short questions to confirm it. Tapping an answer picks it; "Teach it" saves the
 * rules you picked (Toolkit → Writing, later drafts, your agents' memory) and a line in the pet's own memory.
 * "Not now" learns nothing. The same question is kept in the pet's chat, where it can be answered too.
 */

/** How often the pet looks for a question. */
const LOOK_MS = 20_000;

export function usePetDraftEdit(active = true) {
  const queryClient = useQueryClient();
  // Asking why you changed a draft belongs to the draft switch.
  const wanted = useInterrupt('drafts');
  active = active && wanted;
  const q = useQuery({
    queryKey: ['pet-draft-edits'],
    queryFn: () => api.petDraftEdits().then((r) => (Array.isArray(r?.items) ? r.items : [])),
    refetchInterval: LOOK_MS,
    enabled: active,
    retry: 0,
  });
  const [closed, setClosed] = useState<string[]>([]);
  // A question being answered is held here: the server forgets it the moment it is answered, and the card must
  // stay up long enough to say "Got it".
  const [held, setHeld] = useState<PetEditQuestion | null>(null);
  const key = (e: PetEditQuestion) => `${e.itemId}:${e.at}`;
  const open = (wanted ? (q.data ?? []) : []).filter((e) => !closed.includes(key(e)));
  const done = (e: PetEditQuestion) => {
    setClosed((c) => [...c, key(e)]);
    setHeld((h) => (h && key(h) === key(e) ? null : h));
  };
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['pet-draft-edits'] });
  return {
    edit: wanted ? (held ?? open[0] ?? null) : null,
    more: Math.max(0, open.length - (held ? 0 : 1)),
    dismiss: (e: PetEditQuestion) => {
      done(e);
      void api.petDraftEditDismiss(e.itemId).finally(refresh);
    },
    // Sent to the server at once, and kept on screen until the card has said "Got it" (then `finish`).
    answer: async (e: PetEditQuestion, rules: { text: string; source?: string }[]) => {
      setHeld(e);
      try {
        await api.petDraftEditAnswer(e.itemId, rules);
      } finally {
        refresh();
      }
    },
    /** The card has said its piece: stop showing this one. */
    finish: done,
    /** "Close all": every question about an edit, put away. Each is only hidden; nothing is taught or changed. */
    dismissAll: () => {
      for (const e of open) {
        done(e);
        void api.petDraftEditDismiss(e.itemId).finally(refresh);
      }
    },
  };
}

/** The rules the picked options carry (an option with no rule is "just this once"). */
export function pickedRules(e: PetEditQuestion, picked: Record<number, number>): { text: string; source?: string }[] {
  return e.questions
    .map((q, i) => q.options[picked[i] ?? -1])
    .filter((o): o is NonNullable<typeof o> => !!o && !!o.rule.trim())
    .map((o) => ({ text: o.rule.trim(), source: o.source || undefined }));
}

/** The chat's text for the question, kept so it can be read (and answered) again from the chat. */
export function petEditNote(e: PetEditQuestion): string {
  const what = e.observations.length ? ` ${e.observations.join(' · ')}.` : '';
  return `You changed my draft${e.subject ? ` “${e.subject}”` : ''}.${what} ${e.questions.map((q) => q.q).join(' ')}`.trim();
}

export function PetEditCard({
  edit,
  more = 0,
  onClose,
  onAnswer,
  onFinished,
  onCloseAll,
  closeAllCount,
  className = '',
}: {
  edit: PetEditQuestion;
  more?: number;
  onCloseAll?: () => void;
  closeAllCount?: number;
  /** Not now: closes it and tells the server to forget the question. */
  onClose: () => void;
  onAnswer: (rules: { text: string; source?: string }[]) => void | Promise<void>;
  /** After "Got it" has been shown: the card goes. Defaults to onClose-less quiet removal by the parent. */
  onFinished?: () => void;
  className?: string;
}) {
  const [picked, setPicked] = useState<Record<number, number>>({});
  const [thanks, setThanks] = useState<number | null>(null);
  const all = edit.questions.length > 0 && edit.questions.every((_, i) => picked[i] !== undefined);
  const rules = pickedRules(edit, picked);
  const save = async () => {
    setThanks(rules.length);
    await onAnswer(rules);
    window.setTimeout(() => onFinished?.(), 1600);
  };
  return (
    <PetCardShell
      className={className}
      border="border-brand-500/40"
      onClose={onClose}
      closeTestId="pet-draft-edit-close"
      onCloseAll={onCloseAll}
      closeAllCount={closeAllCount}
      role="dialog"
      aria-label="You changed a draft"
      data-testid="pet-draft-edit"
      data-item={edit.itemId}
    >
      <div className="flex items-center gap-1.5 pr-5">
        <UIcon name="solar:pen-new-square-bold-duotone" size={14} className="shrink-0 text-brand-400" aria-hidden />
        <span className="font-medium">You changed my draft</span>
        {more > 0 && <span className="text-[11px] text-fg-subtle">· +{more} more</span>}
      </div>
      {thanks !== null ? (
        <p className="mt-2 text-fg" data-testid="pet-draft-edit-thanks">
          {thanks ? `Got it. I'll write like that from now on.` : 'Okay, just this once.'}
        </p>
      ) : (
        <>
          <p className="mt-1 truncate text-fg-muted" title={edit.subject}>{edit.subject || '(no subject)'}</p>
          {edit.observations.length > 0 && <p className="mt-1 text-[12px] text-fg-muted" data-testid="pet-draft-edit-saw">{edit.observations.join(' · ')}</p>}
          <div className="mt-2 space-y-2">
            {edit.questions.map((q, i) => (
              <div key={i}>
                <p className="text-[12.5px] text-fg">{q.q}</p>
                <div className="mt-1 flex flex-wrap gap-1.5" role="radiogroup" aria-label={q.q}>
                  {q.options.map((o, j) => (
                    <button
                      key={j}
                      type="button"
                      role="radio"
                      aria-checked={picked[i] === j}
                      onClick={() => setPicked((p) => ({ ...p, [i]: j }))}
                      className={['rounded-full border px-2.5 py-0.5 text-[12px] transition-colors', picked[i] === j ? 'border-brand-500 bg-brand-500/20 text-fg' : 'border-border/70 text-fg-muted hover:border-brand-500/50 hover:text-fg'].join(' ')}
                    >
                      {o.label}
                    </button>
                  ))}
                </div>
              </div>
            ))}
          </div>
          <div className="mt-2.5 flex items-center gap-2">
            <button type="button" onClick={() => void save()} disabled={!all} className="rounded-lg bg-brand-500 px-2.5 py-1 text-[12px] font-medium text-white disabled:opacity-40" data-testid="pet-draft-edit-save">
              Teach it
            </button>
            <button type="button" onClick={onClose} className="text-[11px] text-fg-subtle hover:text-fg" data-testid="pet-draft-edit-dismiss">Not now</button>
          </div>
          <p className="mt-1.5 text-[11px] text-fg-subtle">Nothing is sent or changed. Edit what it learns in Toolkit → Writing.</p>
        </>
      )}
    </PetCardShell>
  );
}
