import { useMemo, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api, type View, type ViewSchedule, type ViewSource } from '../lib/api';
import { wholeInbox } from '../lib/inboxLoad';
import {
  GROUP_LABELS,
  LINE_LABELS,
  RANGE_LABELS,
  FORMAT_CHOICES,
  REFRESH_CHOICES,
  VIEW_IDEAS,
  composeBrief,
  suggestViews,
  type ViewFormat,
  type ViewIdea,
  type WizardGroup,
  type WizardLine,
  type WizardRange,
} from '../lib/viewWizard';
import { scheduleWords } from './ViewRecipe';
import { Suggestion, WriteButton, useWriteSuggest } from './WriteSuggest';

/**
 * Making a view, one question at a time.
 *
 *   1. What do you want to see?   Suggestions made from your own mail, ideas for anyone, or your own words.
 *   2. What should each line show?
 *   3. How far back, and how grouped?
 *   4. When should it refresh?
 *   5. Check it: the prompt the pet will write from, which you can change, and a name.
 *
 * Every step has an answer ready (the idea's own), so Next is always one press, and nothing is made until the last step.
 * What it reads is shown at the end and can be changed there. It never sends or changes a message.
 */
export const WIZARD_STEPS = ['What', 'Shows', 'Range', 'Refresh', 'Check'] as const;

const SOURCE_WORDS: Record<ViewSource, string> = { mail: 'Mail', chat: 'Chat', github: 'GitHub', tickets: 'Tickets', meetings: 'Meeting notes', calendar: 'Calendar', tasks: 'Tasks' };

const own: ViewIdea = {
  id: 'own',
  title: '',
  about: '',
  icon: 'solar:pen-new-square-linear',
  lines: ['last', 'next'],
  range: 'month',
  group: 'newest',
  sources: ['mail', 'meetings', 'calendar', 'tasks'],
  schedule: '',
};

export function ViewWizard({ onDone, onCancel }: { onDone: (v: View) => void; onCancel: () => void }) {
  const qc = useQueryClient();
  const [step, setStep] = useState(0);
  const [idea, setIdea] = useState<ViewIdea>(own);
  const [about, setAbout] = useState('');
  const [lines, setLines] = useState<WizardLine[]>(own.lines);
  const [range, setRange] = useState<WizardRange>(own.range);
  const [group, setGroup] = useState<WizardGroup>(own.group);
  const [schedule, setSchedule] = useState<ViewSchedule>('');
  const [sources, setSources] = useState<ViewSource[]>(own.sources);
  const [title, setTitle] = useState('');
  // Dashboard first: it is what most people mean by a view. A plan is one press away.
  const [format, setFormat] = useState<ViewFormat>('dashboard');
  // The prompt as composed from the answers, until the person edits it by hand (then their words are kept).
  const [edited, setEdited] = useState<string | null>(null);
  const composed = composeBrief({ about, lines, range, group, format });
  const aboutWrite = useWriteSuggest(about, format);
  const brief = edited ?? composed;
  const briefWrite = useWriteSuggest(brief, format);

  const viewsQ = useQuery({ queryKey: ['views'], queryFn: api.views, staleTime: 30_000 });
  const allSources = viewsQ.data?.sources ?? [];
  const haveTitles = (viewsQ.data?.views ?? []).map((v) => v.title ?? '');
  // The person's own mail, read once, to suggest what is worth a view. Nothing leaves this Mac for it.
  const inboxQ = useQuery({ queryKey: ['inbox', 'whole-for-views'], queryFn: wholeInbox, staleTime: 120_000, retry: 0 });
  const suggestions = useMemo(() => suggestViews(inboxQ.data?.items ?? [], haveTitles), [inboxQ.data, haveTitles.join('|')]); // eslint-disable-line react-hooks/exhaustive-deps

  const choose = (i: ViewIdea) => {
    setIdea(i);
    setAbout(i.about);
    setLines(i.lines);
    setRange(i.range);
    setGroup(i.group);
    setSchedule(i.schedule);
    setSources(i.sources);
    setTitle(i.title);
    setEdited(null);
    setStep(1);
  };

  const save = useMutation({
    mutationFn: () => api.viewCreate({ title: title.trim(), brief: brief.trim(), format, sources, schedule, atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1 }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['views'] });
      onDone(res.view);
    },
  });
  // One press makes one view: set at once (state would not change between a click and the Enter it causes).
  const sending = useRef(false);
  const create = () => {
    if (!brief.trim() || sending.current) return;
    sending.current = true;
    save.mutate(undefined, { onSettled: () => (sending.current = false) });
  };

  const canNext = step === 0 ? about.trim().length > 0 : step === 1 ? lines.length > 0 : true;
  const toggleLine = (l: WizardLine) => setLines((cur) => (cur.includes(l) ? cur.filter((x) => x !== l) : [...cur, l]));
  const toggleSource = (s: ViewSource) => setSources((cur) => (cur.includes(s) ? cur.filter((x) => x !== s) : [...cur, s]));

  const chip = (on: boolean) => `inline-flex items-center gap-1.5 rounded-full border px-3 py-1.5 text-[12.5px] transition-colors ${on ? 'border-brand-500/50 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted hover:bg-bg-muted'}`;
  const card = (on = false) => `flex w-full items-start gap-2.5 rounded-xl border p-3 text-left transition-colors ${on ? 'border-brand-500/50 bg-brand-500/10' : 'border-border/70 hover:bg-bg-muted'}`;

  return (
    <form
      className="space-y-4"
      data-testid="view-wizard"
      data-step={WIZARD_STEPS[step]}
      onSubmit={(e) => {
        e.preventDefault();
        if (step === WIZARD_STEPS.length - 1) create();
        else if (canNext) setStep((s) => s + 1);
      }}
    >
      <ol className="flex items-center gap-1.5" aria-label="Steps" data-testid="wizard-steps">
        {WIZARD_STEPS.map((name, i) => (
          <li key={name} className="flex min-w-0 flex-1 items-center gap-1.5" aria-current={i === step ? 'step' : undefined}>
            <span className={`h-1 flex-1 rounded-full ${i <= step ? 'bg-brand-500' : 'bg-bg-muted'}`} />
          </li>
        ))}
      </ol>
      <p className="text-[11.5px] text-fg-subtle" data-testid="wizard-count">
        Step {step + 1} of {WIZARD_STEPS.length}
      </p>

      {step === 0 && (
        <section className="space-y-3" data-testid="wizard-what">
          <h3 className="text-[15px] font-semibold text-fg">What do you want to see?</h3>
          <p className="text-[12.5px] text-fg-muted">A view is a page the pet writes for you from your mail, chats and calendar, and keeps up to date. Start from one of these, or say it in your own words.</p>
          <fieldset className="space-y-1.5" data-testid="wizard-format">
            <legend className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Make it as a</legend>
            <div className="grid gap-1.5 sm:grid-cols-2" role="radiogroup" aria-label="What kind of view">
              {FORMAT_CHOICES.map((f) => (
                <button key={f.id} type="button" role="radio" aria-checked={format === f.id} onClick={() => (setFormat(f.id), setEdited(null))} className={card(format === f.id)} data-testid={`wizard-format-${f.id}`}>
                  <UIcon name={f.icon} size={20} className={`mt-0.5 shrink-0 ${format === f.id ? 'text-brand-400' : 'text-fg-subtle'}`} aria-hidden />
                  <span className="min-w-0 flex-1">
                    <span className="block text-[13px] font-medium text-fg">{f.label}</span>
                    <span className="block text-[12px] text-fg-muted">{f.hint}</span>
                  </span>
                </button>
              ))}
            </div>
          </fieldset>
          {suggestions.length > 0 && (
            <div className="space-y-1.5" data-testid="wizard-suggestions">
              <p className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Made from your inbox</p>
              {suggestions.map((s) => (
                <button key={s.id} type="button" onClick={() => choose(s)} className={card()} data-testid="wizard-suggestion" data-id={s.id}>
                  <UIcon name={s.icon} size={18} className="mt-0.5 shrink-0 text-brand-400" aria-hidden />
                  <span className="min-w-0 flex-1">
                    <span className="block text-[13px] font-medium text-fg">{s.title}</span>
                    <span className="block text-[12px] text-fg-muted">{s.reason}</span>
                  </span>
                </button>
              ))}
            </div>
          )}
          <div className="space-y-1.5" data-testid="wizard-ideas">
            <p className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">{suggestions.length ? 'Or start from an idea' : 'Start from an idea'}</p>
            <div className="grid gap-1.5 sm:grid-cols-2">
              {VIEW_IDEAS.map((i) => (
                <button key={i.id} type="button" onClick={() => choose(i)} className={card()} data-testid="wizard-idea" data-id={i.id}>
                  <UIcon name={i.icon} size={18} className="mt-0.5 shrink-0 text-fg-subtle" aria-hidden />
                  <span className="min-w-0 flex-1">
                    <span className="block text-[13px] font-medium text-fg">{i.title}</span>
                    <span className="block text-[12px] text-fg-muted">{i.about}</span>
                  </span>
                </button>
              ))}
            </div>
          </div>
          <div className="space-y-1.5">
          <div className="flex items-center justify-between gap-2">
            <label htmlFor="wizard-about" className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Or say it yourself</label>
            <WriteButton disabled={idea.id !== 'own' || !about.trim()} pending={aboutWrite.pending} onClick={aboutWrite.write} />
          </div>
            <textarea
              value={idea.id === 'own' ? about : ''}
              onChange={(e) => (setIdea(own), setAbout(e.target.value), setTitle(''), setEdited(null))}
              rows={2}
              maxLength={600}
              placeholder="e.g. Every account I am selling to, and what I owe each of them"
              className="w-full rounded-lg border border-border/70 bg-bg px-2.5 py-1.5 text-[12.5px] focus:border-brand-500/50 focus:outline-none"
              aria-label="What you want to see"
              id="wizard-about"
              data-testid="wizard-about"
            />
            {aboutWrite.error && <p className="text-[12px] text-danger" role="alert">{aboutWrite.error}</p>}
            {aboutWrite.suggestion && idea.id === 'own' && (
              <Suggestion text={aboutWrite.suggestion} onUse={() => (setAbout(aboutWrite.suggestion!), aboutWrite.dismiss())} onKeep={aboutWrite.dismiss} />
            )}
          </div>
        </section>
      )}

      {step === 1 && (
        <section className="space-y-3" data-testid="wizard-shows">
          <h3 className="text-[15px] font-semibold text-fg">What should each line show?</h3>
          <p className="text-[12.5px] text-fg-muted">Each thing in the view gets one line. Pick what that line tells you.</p>
          <div className="flex flex-wrap gap-1.5" role="group" aria-label="What each line shows">
            {(Object.keys(LINE_LABELS) as WizardLine[]).map((l) => (
              <button key={l} type="button" role="checkbox" aria-checked={lines.includes(l)} onClick={() => toggleLine(l)} className={chip(lines.includes(l))} data-testid={`wizard-line-${l}`}>
                {lines.includes(l) && <UIcon name="solar:check-read-linear" size={13} aria-hidden />}
                {LINE_LABELS[l]}
              </button>
            ))}
          </div>
          {lines.length === 0 && <p className="text-[12px] text-warning" role="alert">Pick at least one.</p>}
        </section>
      )}

      {step === 2 && (
        <section className="space-y-4" data-testid="wizard-range">
          <h3 className="text-[15px] font-semibold text-fg">How far back, and how grouped?</h3>
          <fieldset className="space-y-1.5">
            <legend className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Look at</legend>
            <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label="How far back">
              {(Object.keys(RANGE_LABELS) as WizardRange[]).map((r) => (
                <button key={r} type="button" role="radio" aria-checked={range === r} onClick={() => setRange(r)} className={chip(range === r)} data-testid={`wizard-range-${r}`}>
                  {RANGE_LABELS[r]}
                </button>
              ))}
            </div>
          </fieldset>
          <fieldset className="space-y-1.5">
            <legend className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Order them</legend>
            <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label="How grouped">
              {(Object.keys(GROUP_LABELS) as WizardGroup[]).map((g) => (
                <button key={g} type="button" role="radio" aria-checked={group === g} onClick={() => setGroup(g)} className={chip(group === g)} data-testid={`wizard-group-${g}`}>
                  {GROUP_LABELS[g]}
                </button>
              ))}
            </div>
          </fieldset>
        </section>
      )}

      {step === 3 && (
        <section className="space-y-3" data-testid="wizard-refresh">
          <h3 className="text-[15px] font-semibold text-fg">When should it refresh?</h3>
          <p className="text-[12.5px] text-fg-muted">You can always press Refresh. A schedule only runs while Switchboard is open, and skips when nothing is new, so it costs nothing then.</p>
          <div className="space-y-1.5" role="radiogroup" aria-label="When to refresh">
            {REFRESH_CHOICES.map((c) => (
              <button key={c.id || 'manual'} type="button" role="radio" aria-checked={schedule === c.id} onClick={() => setSchedule(c.id)} className={card(schedule === c.id)} data-testid={`wizard-refresh-${c.id || 'manual'}`}>
                <span className="min-w-0 flex-1">
                  <span className="block text-[13px] font-medium text-fg">{c.label}</span>
                  <span className="block text-[12px] text-fg-muted">{c.hint}</span>
                </span>
              </button>
            ))}
          </div>
        </section>
      )}

      {step === 4 && (
        <section className="space-y-3" data-testid="wizard-check">
          <h3 className="text-[15px] font-semibold text-fg">Check it, then create it</h3>
          <label className="block space-y-1.5">
            <span className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Name</span>
            <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={60} placeholder="Name the view" className="h-8 w-full rounded-lg border border-border/70 bg-bg px-2.5 text-[12.5px] focus:border-brand-500/50 focus:outline-none" aria-label="Name of the view" data-testid="view-title" />
          </label>
          <div className="space-y-1.5">
          <div className="flex items-center justify-between gap-2">
            <label htmlFor="wizard-prompt" className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">What the pet is asked</label>
            <WriteButton disabled={!brief.trim()} pending={briefWrite.pending} onClick={briefWrite.write} />
          </div>
            <textarea value={brief} onChange={(e) => setEdited(e.target.value)} id="wizard-prompt" rows={7} maxLength={4000} className="w-full rounded-lg border border-border/70 bg-bg px-2.5 py-1.5 text-[12.5px] focus:border-brand-500/50 focus:outline-none" aria-label="What this view is for" data-testid="view-brief" />
            {edited !== null && edited !== composed && (
              <button type="button" onClick={() => setEdited(null)} className="text-[12px] text-fg-subtle underline decoration-dotted hover:text-fg" data-testid="wizard-reset-prompt">
                Write it again from my answers
              </button>
            )}
            {briefWrite.error && <p className="text-[12px] text-danger" role="alert">{briefWrite.error}</p>}
            {briefWrite.suggestion && (
              <Suggestion text={briefWrite.suggestion} onUse={() => (setEdited(briefWrite.suggestion!), briefWrite.dismiss())} onKeep={briefWrite.dismiss} />
            )}
            <p className="text-[11.5px] text-fg-subtle" data-testid="wizard-format-note">
              {format === 'dashboard'
                ? 'It will be laid out as a dashboard: a widget for each category, with icons and colors, and a row of totals. You do not need to ask for that.'
                : 'It will be written as a plan: text, grouped and in order.'}
            </p>
          </div>
          <fieldset className="space-y-1.5">
            <legend className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">It may read</legend>
            <div className="flex flex-wrap gap-1" data-testid="view-sources">
              {/* The server says which sources there are and what to call them; the built-in names are only for when it has not answered. */}
              {(allSources.length ? allSources : (Object.keys(SOURCE_WORDS) as ViewSource[]).map((id) => ({ id, label: SOURCE_WORDS[id] }))).map(({ id, label }) => (
                <button key={id} type="button" role="checkbox" aria-checked={sources.includes(id)} onClick={() => toggleSource(id)} className={`rounded-full border px-2.5 py-1 text-[12px] ${sources.includes(id) ? 'border-brand-500/50 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted hover:bg-bg-muted'}`} data-testid={`view-source-${id}`}>
                  {label}
                </button>
              ))}
            </div>
            <p className="text-[11.5px] text-fg-subtle">It only reads these, and never sends, replies or changes a message. A message from an account where AI is off is never read.</p>
          </fieldset>
          <p className="text-[12px] text-fg-muted" data-testid="view-schedule-words">{scheduleWords({ schedule, atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1 })}.</p>
          {save.error && <p className="text-[12px] text-danger" role="alert" data-testid="view-error">{(save.error as Error).message}</p>}
        </section>
      )}

      {/* Stuck to the bottom of the popup's scrolling body: Back and Create are always in reach, however long the prompt or the suggestion is. */}
      <div className="sticky -bottom-3 z-10 -mx-4 flex items-center justify-between gap-2 border-t border-border/60 bg-bg-elevated px-4 py-3" data-testid="wizard-actions">
        <Button size="sm" variant="ghost" type="button" onClick={onCancel} data-testid="view-cancel">Cancel</Button>
        <span className="flex items-center gap-2">
          {step > 0 && <Button size="sm" variant="outline" type="button" onClick={() => setStep((s) => s - 1)} data-testid="wizard-back">Back</Button>}
          {step < WIZARD_STEPS.length - 1 ? (
            <Button size="sm" variant="primary" type="submit" disabled={!canNext} data-testid="wizard-next">Next</Button>
          ) : (
            <Button size="sm" variant="primary" type="submit" disabled={!brief.trim() || save.isPending} data-testid="view-save">Create view</Button>
          )}
        </span>
      </div>
    </form>
  );
}
