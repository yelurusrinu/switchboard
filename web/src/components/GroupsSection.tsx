import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api, type GroupNote } from '../lib/api';
import { RoutineForm } from './RoutinesSection';
import { GroupRulesBlock } from './GroupRules';

/**
 * Toolkit → Groups: what belongs in each group and sub-group of your Inbox, in your words.
 *
 * Write a line for a group ("candidates HDFC HR chases about their pre-offer or onboarding kit") and
 * new mail is filed by it. When you move a message to another group and tell the pet why, the reason
 * is kept here as a lesson. Both are read before mail is filed; you can change or forget any of them.
 */
const NO_GROUP = 'No group';
const UNSORTED = 'Not sorted yet';

export function GroupsSection() {
  const queryClient = useQueryClient();
  const spaces = useQuery({ queryKey: ['inbox', 'spaces'], queryFn: () => api.inboxSpaces(), staleTime: 30_000 });
  const notes = useQuery({ queryKey: ['group-notes'], queryFn: api.groupNotes });
  const all = notes.data?.notes ?? [];
  const save = useMutation({
    mutationFn: (v: { space: string; issue: string; body: string }) => api.groupDefinitionSet(v.space, v.issue, v.body),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['group-notes'] }),
  });
  const forget = useMutation({
    mutationFn: (id: string) => api.groupNoteForget(id),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['group-notes'] }),
  });
  const groups = (spaces.data?.spaces ?? []).filter((g) => g.name !== NO_GROUP && g.name !== UNSORTED && g.name !== 'Other');
  const definition = (space: string, issue: string) => all.find((n) => n.kind === 'definition' && n.space === space && (n.issue ?? '') === issue);
  const lessonsFor = (space: string, issue: string) => all.filter((n) => n.kind === 'lesson' && n.space === space && (n.issue ?? '') === issue);

  return (
    <div className="space-y-4" data-testid="groups-section">
      <div>
        <h3 className="text-[13px] font-medium text-fg">What belongs in each group</h3>
        <p className="mt-0.5 text-[12px] text-fg-muted">
          Say in a line what goes in a group or sub-group. New mail that fits it is filed there (one group or none, decided once, and a filter of yours always comes first), and the line also guides the sorting of the rest. When you move a message and tell your pet why, it is kept here as a lesson.
        </p>
      </div>
      {spaces.isLoading || notes.isLoading ? (
        <p className="text-[12px] text-fg-muted">Loading…</p>
      ) : groups.length === 0 ? (
        <p className="text-[12px] text-fg-muted" data-testid="groups-empty">No groups yet. They appear as your mail is sorted.</p>
      ) : (
        groups.map((g) => (
          <div key={g.name} className="rounded-xl border border-border/70 p-3" data-testid="group-block">
            <NoteRow space={g.name} issue="" label={g.name} bold def={definition(g.name, '')} lessons={lessonsFor(g.name, '')} onSave={(b) => save.mutate({ space: g.name, issue: '', body: b })} onForget={(id) => forget.mutate(id)} />
            <div className="mt-2 space-y-2 border-l border-border/60 pl-3">
              {g.issues.slice(0, 12).map((is) => (
                <NoteRow key={is.name} space={g.name} issue={is.name} label={is.name} def={definition(g.name, is.name)} lessons={lessonsFor(g.name, is.name)} onSave={(b) => save.mutate({ space: g.name, issue: is.name, body: b })} onForget={(id) => forget.mutate(id)} />
              ))}
            </div>
          </div>
        ))
      )}
      {(save.error || forget.error) && <p className="text-[12px] text-danger" role="alert">{((save.error ?? forget.error) as Error).message}</p>}
    </div>
  );
}

function NoteRow({ space, issue, label, bold, def, lessons, onSave, onForget }: { space: string; issue: string; label: string; bold?: boolean; def?: GroupNote; lessons: GroupNote[]; onSave: (body: string) => void; onForget: (id: string) => void }) {
  const [text, setText] = useState<string | null>(null);
  const [routine, setRoutine] = useState(false);
  const shown = text ?? def?.body ?? '';
  const dirty = text !== null && text.trim() !== (def?.body ?? '');
  return (
    <div data-testid={issue ? 'sub-note' : 'group-note'} data-group={`${space}${issue ? ' > ' + issue : ''}`}>
      <p className={`text-[12.5px] ${bold ? 'font-medium text-fg' : 'text-fg-muted'}`}>{label}</p>
      <form
        className="mt-1 flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (dirty) {
            onSave(text!.trim());
            setText(null);
          }
        }}
      >
        <input
          value={shown}
          onChange={(e) => setText(e.target.value)}
          maxLength={600}
          placeholder={issue ? 'What goes in this sub-group…' : 'What goes in this group…'}
          aria-label={`What belongs in ${label}`}
          className="h-8 min-w-0 flex-1 rounded-lg border border-border/70 bg-bg px-2.5 text-[12.5px] placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          data-testid="definition-input"
        />
        <Button size="sm" variant="outline" type="submit" disabled={!dirty} data-testid="definition-save">
          {shown.trim() === '' && def ? 'Remove' : 'Save'}
        </Button>
      </form>
      <GroupRulesBlock space={space} issue={issue} />
      <button type="button" onClick={() => setRoutine((r) => !r)} className="mt-1 inline-flex items-center gap-1 text-[11.5px] text-fg-subtle hover:text-fg" data-testid="group-routine">
        <UIcon name="solar:play-circle-linear" size={12} aria-hidden />
        {routine ? 'Cancel' : 'Add a routine: an agent drafts replies to new mail here'}
      </button>
      {routine && <div className="mt-1.5"><RoutineForm space={space} issue={issue} onDone={() => setRoutine(false)} /></div>}
      {lessons.length > 0 && (
        <ul className="mt-1 space-y-0.5" data-testid="lessons">
          {lessons.map((l) => (
            <li key={l.id} className="flex items-start gap-1.5 text-[12px] text-fg-muted">
              <UIcon name="solar:lightbulb-minimalistic-linear" size={12} className="mt-0.5 shrink-0 text-brand-400" aria-hidden />
              <span className="min-w-0 flex-1">
                {l.body}
                {l.context && <span className="text-fg-subtle"> · {l.context}</span>}
              </span>
              <button type="button" onClick={() => onForget(l.id)} aria-label={`Forget: ${l.body}`} className="shrink-0 text-fg-subtle hover:text-danger" data-testid="lesson-forget">
                <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
