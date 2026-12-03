import { Button, Spinner } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { api, type SkillDraft, type SleepReport } from '../lib/api';

/**
 * Preferences → Your pet → Sleep: the nightly tidy-up. Shows what the last run
 * did, what the next one would do, and lets you run it now or undo the last.
 */
function mb(bytes: number) {
  return bytes >= 1e6 ? `${Math.round(bytes / 1e6)} MB` : `${Math.max(1, Math.round(bytes / 1e3))} KB`;
}

export function SleepSection() {
  const queryClient = useQueryClient();
  const status = useQuery({ queryKey: ['sleep'], queryFn: api.sleepStatus });
  const [preview, setPreview] = useState<SleepReport | null>(null);
  const [error, setError] = useState('');
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['sleep'] });
  const fail = (e: unknown) => setError(e instanceof Error ? e.message : 'That did not work.');
  const run = useMutation({
    mutationFn: () => api.sleepRun(false),
    onSuccess: () => (setPreview(null), setError(''), refresh(), void queryClient.invalidateQueries({ queryKey: ['tasks'] })),
    onError: fail,
  });
  const look = useMutation({ mutationFn: () => api.sleepRun(true), onSuccess: (r) => (setError(''), setPreview(r)), onError: fail });
  const undo = useMutation({
    mutationFn: api.sleepUndo,
    onSuccess: () => (setError(''), refresh(), void queryClient.invalidateQueries({ queryKey: ['tasks'] })),
    onError: fail,
  });
  const drafts = useQuery({ queryKey: ['sleep-skills'], queryFn: api.sleepSkills });
  const [open, setOpen] = useState('');
  const refreshSkills = () => void queryClient.invalidateQueries({ queryKey: ['sleep-skills'] });
  const mine = useMutation({ mutationFn: api.sleepSkillsMine, onSuccess: () => (setError(''), refreshSkills()), onError: fail });
  const approve = useMutation({ mutationFn: api.sleepSkillApprove, onSuccess: () => (setError(''), refreshSkills(), void queryClient.invalidateQueries({ queryKey: ['skills'] })), onError: fail });
  const reject = useMutation({ mutationFn: api.sleepSkillReject, onSuccess: refreshSkills, onError: fail });
  const last = status.data?.last;
  const next = preview ?? status.data?.next;
  const memCount = (m?: SleepReport['memory']) => (m ? m.junk + m.duplicates + m.refused + (m.superseded ?? 0) : 0);
  const archiveN = (r?: { archive?: unknown[] } | null) => r?.archive?.length ?? 0;
  const nothing = !!next && next.tasks.length === 0 && next.sessions.length === 0 && archiveN(next) === 0 && memCount(next.memory) === 0;

  return (
    <section className="space-y-3 rounded-xl border border-border/70 p-4" data-testid="sleep-section">
      <h3 className="text-[13px] font-semibold text-fg">Sleep: nightly tidy-up</h3>
      <p className="text-[12.5px] leading-relaxed text-fg-muted">
        Around 3:30 each night, Switchboard closes agent tasks nobody has touched for two weeks, moves the pet's old one-shot sessions out of the way, and hides sessions that have been quiet for a week and are in no group (up to 200 a run, oldest first; nothing that is running, asking you something or has open work). It also tidies jcode's memory: one-word entries, near-copies of a better memory, lines that read like standing orders, and (judged by the model, when sure) facts a newer note has replaced. After each tidy it re-reads every file and puts everything back if anything is off. Nothing is
        deleted: moved sessions are kept for 30 days, hidden ones come back with Undo, and every run is listed with its log under Toolkit, Activity. Your own tasks and anything you decided are never touched.
      </p>
      {status.isLoading ? (
        <Spinner />
      ) : (
        <>
          {last && last.run && (
            <p className="text-[12.5px] text-fg" data-testid="sleep-last">
              Last run {new Date(last.at).toLocaleString()}: {last.undone ? 'undone.' : `${last.taskCount} tasks closed, ${last.sessionCount} sessions moved (${mb(last.bytes)})${last.archiveCount ? `, ${last.archiveCount} idle sessions hidden` : ''}${memCount(last.memory) ? `, ${memCount(last.memory)} memories tidied` : ''}.`}
            </p>
          )}
          {next && (
            <p className="text-[12.5px] text-fg-muted" data-testid="sleep-next">
              {nothing
                ? 'Nothing to tidy right now.'
                : `${preview ? 'Would do' : 'Next run would do'}: close ${next.tasks.length} tasks, move ${next.sessions.length} sessions (${mb(next.bytes)})${archiveN(next) ? `, hide ${archiveN(next)} idle sessions` : ''}${next.memory ? `, tidy ${memCount(next.memory)} of ${next.memory.total} memories (${next.memory.junk} one-word, ${next.memory.duplicates} repeats${next.memory.refused ? `, ${next.memory.refused} standing orders` : ''})` : ''}.`}
            </p>
          )}
          {preview?.memory && preview.memory.examples.length > 0 && (
            <ul className="max-h-40 space-y-1 overflow-auto text-[12px] text-fg-muted" data-testid="sleep-memory-preview">
              {preview.memory.examples.map((e) => (
                <li key={e.id} className="truncate">
                  {e.reason === 'duplicate' ? 'repeat' : e.reason === 'junk' ? 'one word' : 'standing order'} · {e.content}
                </li>
              ))}
            </ul>
          )}
          {next?.memory && next.memory.flagged.length > 0 && (
            <p className="text-[12px] text-warning" data-testid="sleep-flagged">
              {next.memory.flagged.length} memories other programs saved look like secrets or standing orders. They are left alone: review them under Memory.
            </p>
          )}
          {preview && archiveN(preview) > 0 && (
            <ul className="max-h-40 space-y-1 overflow-auto text-[12px] text-fg-muted" data-testid="sleep-archive-preview">
              {(preview.archive ?? []).slice(0, 15).map((a) => (
                <li key={a.id} className="truncate">
                  hide · {a.idleDays} days quiet · {a.title}
                </li>
              ))}
              {archiveN(preview) > 15 && <li>and {archiveN(preview) - 15} more</li>}
            </ul>
          )}
          {preview && preview.tasks.length > 0 && (
            <ul className="max-h-40 space-y-1 overflow-auto text-[12px] text-fg-muted" data-testid="sleep-preview">
              {preview.tasks.slice(0, 15).map((t) => (
                <li key={t.id} className="truncate">
                  {t.idleDays} days idle · {t.title}
                </li>
              ))}
              {preview.tasks.length > 15 && <li>and {preview.tasks.length - 15} more</li>}
            </ul>
          )}
        </>
      )}
      <div className="space-y-2 border-t border-border/60 pt-3" data-testid="sleep-skills">
        <h4 className="text-[12.5px] font-semibold text-fg">Skills from work you repeat</h4>
        <p className="text-[12px] text-fg-muted">Weekly, Switchboard looks for jobs you keep asking agents to do and drafts a skill. Nothing is installed until you approve it.</p>
        {(drafts.data?.items ?? []).map((d: SkillDraft) => (
          <div key={d.id} className="rounded-lg border border-border/60 p-3" data-testid="skill-draft">
            <p className="text-[13px] font-medium text-fg">/{d.name}</p>
            <p className="text-[12px] text-fg-muted">{d.description}</p>
            <p className="text-[11.5px] text-fg-subtle">
              Seen in {d.sessions} sessions over {d.days} days. For example: {d.examples[0]}
            </p>
            {open === d.id && <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap rounded bg-bg-subtle/50 p-2 text-[11.5px] text-fg-muted">{d.body}</pre>}
            <div className="mt-2 flex gap-2">
              <Button size="sm" variant="ghost" onClick={() => setOpen(open === d.id ? '' : d.id)}>{open === d.id ? 'Hide' : 'Read it'}</Button>
              <Button size="sm" variant="primary" onClick={() => approve.mutate(d.id)} disabled={approve.isPending} data-testid="skill-approve">Add skill</Button>
              <Button size="sm" variant="ghost" onClick={() => reject.mutate(d.id)} disabled={reject.isPending} data-testid="skill-reject">Not useful</Button>
            </div>
          </div>
        ))}
        {drafts.data && drafts.data.items.length === 0 && <p className="text-[12px] text-fg-muted">No drafts waiting.</p>}
        <Button size="sm" variant="ghost" onClick={() => mine.mutate()} disabled={mine.isPending} data-testid="skill-mine">{mine.isPending ? 'Looking…' : 'Look for habits now'}</Button>
      </div>
      {error && <p className="text-[12px] text-warning">{error}</p>}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="ghost" onClick={() => look.mutate()} disabled={look.isPending} data-testid="sleep-preview-btn">
          Preview
        </Button>
        <Button size="sm" variant="primary" onClick={() => run.mutate()} disabled={run.isPending || nothing} data-testid="sleep-run">
          Run now
        </Button>
        {last && last.run && !last.undone && (
          <Button size="sm" variant="ghost" onClick={() => undo.mutate()} disabled={undo.isPending} data-testid="sleep-undo">
            Undo last run
          </Button>
        )}
      </div>
    </section>
  );
}
