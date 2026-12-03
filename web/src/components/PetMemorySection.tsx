import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Spinner, UIcon } from '@equal-work/ui';
import { api, type PetMemoryKind, type PetMemoryLine } from '../lib/api';

const KINDS: { value: PetMemoryKind; label: string }[] = [
  { value: 'fact', label: 'Fact' },
  { value: 'preference', label: 'Preference' },
  { value: 'person', label: 'Person' },
  { value: 'habit', label: 'Habit' },
  { value: 'voice', label: 'How I write' },
  { value: 'persona', label: 'How the pet is' },
];
const SOURCE: Record<PetMemoryLine['source'], string> = { told: 'you told it', saw: 'it noticed', reflected: 'it worked out', edited: 'you edited' };

/**
 * Preferences → Your pet: everything the pet has written down about you and
 * how you work together. It is the pet's own memory (not shared with your
 * agents), kept on this Mac, and yours to read, change, pin or forget. Pinned
 * lines are never dropped to make room.
 */
export function PetMemorySection() {
  const queryClient = useQueryClient();
  const mem = useQuery({ queryKey: ['pet-memory'], queryFn: api.petMemory });
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['pet-memory'] });
  const add = useMutation({
    mutationFn: (v: { text: string; kind: PetMemoryKind }) => api.petRemember(v.text, v.kind),
    onSuccess: () => (setDraft(''), refresh()),
  });
  const edit = useMutation({ mutationFn: (v: { id: string; text?: string; pinned?: boolean }) => api.petMemoryEdit(v.id, { text: v.text, pinned: v.pinned }), onSuccess: refresh });
  const forget = useMutation({ mutationFn: (id: string) => api.petForget(id), onSuccess: refresh });
  const startOver = useMutation({ mutationFn: api.petStartOver, onSuccess: () => (setConfirming(false), refresh()) });
  const [draft, setDraft] = useState('');
  const [kind, setKind] = useState<PetMemoryKind>('fact');
  const [editing, setEditing] = useState<string | null>(null);
  const [editText, setEditText] = useState('');
  const [confirming, setConfirming] = useState(false);
  if (mem.isLoading) return <Spinner size="sm" label="Reading what your pet knows" />;
  const lines = mem.data?.memories ?? [];
  const error = (mem.error ?? add.error ?? edit.error ?? forget.error ?? startOver.error) as Error | null;
  return (
    <div className="space-y-4" data-testid="pet-memory">
      <MorningBriefingSettings />
      <DraftReadySetting />
      {lines.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border/70 px-4 py-5 text-[12.5px] text-fg-muted" data-testid="pet-memory-empty">
          Your pet has not written anything down yet. It learns as you work together: when you tell it something lasting it keeps it here, and you will see it the moment it does.
        </p>
      ) : (
        <ul className="divide-y divide-border/40 overflow-hidden rounded-xl border border-border/70" data-testid="pet-memory-lines">
          {lines.map((m) => (
            <li key={m.id} className="flex items-center gap-2 px-4 py-2.5" data-kind={m.kind} data-testid="pet-memory-line">
              <span className="shrink-0 rounded-full bg-bg-muted px-2 py-0.5 text-[11px] text-fg-muted">{KINDS.find((k) => k.value === m.kind)?.label}</span>
              {editing === m.id ? (
                <input
                  autoFocus
                  value={editText}
                  onChange={(e) => setEditText(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && editText.trim()) (edit.mutate({ id: m.id, text: editText.trim() }), setEditing(null));
                    if (e.key === 'Escape') setEditing(null);
                  }}
                  onBlur={() => setEditing(null)}
                  aria-label="What the pet remembers"
                  className="h-7 min-w-0 flex-1 rounded-md border border-brand-500/50 bg-transparent px-2 text-[13px] text-fg focus:outline-none"
                />
              ) : (
                <button type="button" onClick={() => (setEditing(m.id), setEditText(m.text))} title={`Edit · ${SOURCE[m.source]}`} className="min-w-0 flex-1 text-left text-[13px] text-fg">
                  {m.text}
                </button>
              )}
              <button
                type="button"
                onClick={() => edit.mutate({ id: m.id, pinned: !m.pinned })}
                aria-pressed={m.pinned}
                aria-label={m.pinned ? `Unpin: ${m.text}` : `Pin: ${m.text}`}
                title={m.pinned ? 'Pinned: never dropped to make room' : 'Pin it so it is always kept'}
                className={`grid h-6 w-6 shrink-0 place-items-center rounded hover:bg-bg-muted ${m.pinned ? 'text-brand-500' : 'text-fg-subtle hover:text-fg'}`}
              >
                <UIcon name={m.pinned ? 'solar:pin-bold' : 'solar:pin-linear'} size={14} aria-hidden />
              </button>
              <button
                type="button"
                onClick={() => forget.mutate(m.id)}
                aria-label={`Forget: ${m.text}`}
                title="Forget this"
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
          if (draft.trim()) add.mutate({ text: draft.trim(), kind });
        }}
      >
        <input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder="Tell it something to remember, e.g. Venkat handles HDFC"
          aria-label="Tell your pet something"
          className="h-8 min-w-0 flex-1 rounded-md border border-border/60 bg-transparent px-2.5 text-[12.5px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
        />
        <select value={kind} onChange={(e) => setKind(e.target.value as PetMemoryKind)} aria-label="What kind of thing" className="h-8 rounded-md border border-border/60 bg-bg px-2 text-[12.5px] text-fg">
          {KINDS.map((k) => (
            <option key={k.value} value={k.value}>
              {k.label}
            </option>
          ))}
        </select>
        <Button size="sm" variant="outline" type="submit" disabled={!draft.trim() || add.isPending}>
          Add
        </Button>
      </form>
      {error && <p className="text-[12px] text-danger">{error.message}</p>}
      <div className="flex items-center gap-3">
        <p className="min-w-0 flex-1 text-[11.5px] leading-relaxed text-fg-subtle">
          {lines.length} of {mem.data?.max ?? 300} kept. Only your pet reads this: your agents do not. It never keeps passwords, or anything an email told it to do.
        </p>
        {lines.length > 0 &&
          (confirming ? (
            <span className="flex items-center gap-1.5 text-[12px]" role="alert">
              Forget everything?
              <Button size="sm" variant="danger" onClick={() => startOver.mutate()} disabled={startOver.isPending} data-testid="pet-start-over-confirm">
                Yes, start over
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setConfirming(false)}>
                Keep it
              </Button>
            </span>
          ) : (
            <Button size="sm" variant="ghost" onClick={() => setConfirming(true)} data-testid="pet-start-over">
              Start over
            </Button>
          ))}
      </div>
    </div>
  );
}

/**
 * The morning briefing: on or off, at what time, and "Brief me now" to see one at once.
 * It reads your day (meetings, urgent mail, tasks) and says it in your pet's voice; it
 * only informs, it never sends or drafts anything.
 */
function MorningBriefingSettings() {
  const queryClient = useQueryClient();
  const cfg = useQuery({ queryKey: ['pet-briefing'], queryFn: api.petBriefing, retry: 0 });
  const save = useMutation({
    mutationFn: (v: { on?: boolean; time?: string }) => api.petBriefingSettings(v),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['pet-briefing'] }),
  });
  const now = useMutation({
    mutationFn: api.petBriefingNow,
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['pet-briefing'] }),
  });
  const [time, setTime] = useState<string | null>(null);
  // Nothing to show until the server answers, and nothing at all from one that does not know the
  // briefing (an older Mac, or a shared server): the memory list below must never depend on it.
  const settings = cfg.data?.settings;
  if (!settings || typeof settings.on !== 'boolean') return null;
  const { on, time: saved } = settings;
  const shown = time ?? saved;
  const error = (save.error ?? now.error) as Error | null;
  return (
    <section className="rounded-xl border border-border/70 px-4 py-3" data-testid="pet-briefing-settings" aria-label="Morning briefing">
      <div className="flex flex-wrap items-center gap-3">
        <UIcon name="solar:sun-2-bold-duotone" size={18} className="text-brand-500" aria-hidden />
        <div className="min-w-0 flex-1">
          <p className="text-[13px] font-medium text-fg">Morning briefing</p>
          <p className="text-[12px] text-fg-muted">Your pet greets you and says what the day holds: meetings, urgent mail, tasks. It only tells you; it never sends or drafts anything.</p>
        </div>
        <label className="flex items-center gap-2 text-[12.5px] text-fg">
          <input type="checkbox" checked={on} onChange={(e) => save.mutate({ on: e.target.checked })} data-testid="briefing-on" />
          On
        </label>
        <input
          type="time"
          value={shown}
          disabled={!on}
          onChange={(e) => setTime(e.target.value)}
          onBlur={() => time && time !== saved && save.mutate({ time }, { onSettled: () => setTime(null) })}
          aria-label="Briefing time"
          className="h-8 rounded-md border border-border/60 bg-bg px-2 text-[12.5px] text-fg disabled:opacity-50"
          data-testid="briefing-time"
        />
        <Button size="sm" variant="outline" onClick={() => now.mutate()} disabled={now.isPending} data-testid="briefing-now">
          {now.isPending ? 'Writing…' : 'Brief me now'}
        </Button>
      </div>
      {error && <p className="mt-2 text-[12px] text-danger">{error.message}</p>}
      {now.isSuccess && <p className="mt-2 text-[12px] text-fg-muted">Made. Your pet shows it now.</p>}
    </section>
  );
}

/** Whether the pet tells you when an agent leaves a draft (api/petdrafts.go). On by default. */
function DraftReadySetting() {
  const queryClient = useQueryClient();
  const cur = useQuery({ queryKey: ['pet-drafts-setting'], queryFn: api.petDrafts, retry: 0 });
  const save = useMutation({
    mutationFn: (off: boolean) => api.petDraftsOff(off),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['pet-drafts-setting'] });
      void queryClient.invalidateQueries({ queryKey: ['pet-drafts'] });
    },
  });
  // Nothing from a server that does not know the card (an older Mac, or a shared server).
  if (!cur.data || !Array.isArray(cur.data.items)) return null;
  const on = !cur.data.off;
  return (
    <section className="rounded-xl border border-border/70 px-4 py-3" data-testid="pet-draft-settings" aria-label="Draft ready">
      <div className="flex flex-wrap items-center gap-3">
        <UIcon name="solar:pen-new-square-bold-duotone" size={18} className="text-brand-500" aria-hidden />
        <div className="min-w-0 flex-1">
          <p className="text-[13px] font-medium text-fg">Draft ready</p>
          <p className="text-[12px] text-fg-muted">When an agent finishes and leaves a new draft in your mail, your pet tells you and offers to open it. It never sends, edits or deletes a draft.</p>
        </div>
        <label className="flex items-center gap-2 text-[12.5px] text-fg">
          <input type="checkbox" checked={on} onChange={(e) => save.mutate(!e.target.checked)} data-testid="draft-ready-on" />
          On
        </label>
      </div>
      {save.error && <p className="mt-1 text-[12px] text-danger" role="alert">{(save.error as Error).message}</p>}
    </section>
  );
}
