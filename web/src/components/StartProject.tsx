import { useCallback, useRef, useState } from 'react';
import { TextWandButton, WandError, usePromptWand } from './TextWand';
import { Dropdown, GlowEdge, UIcon } from '@equal-work/ui';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  api,
  ApiError,
  type InterviewQuestion,
  type Project,
  type Runtime,
} from '../lib/api';
import { useDraft } from '../lib/drafts';
import { useDictation } from '../lib/useDictation';
import { RuntimeIcon } from './RuntimeIcon';
import { runtimeOptions } from '../runtime-options';
import { baseName } from '../lib/paths';

/**
 * Starting something new, as a conversation rather than a form.
 *
 * The old composer treated every session the same: one box, a runtime, a
 * folder, go. That is right for "check why this test fails" and wrong for
 * "build me a CRM", and the second is the one this product is for. An agent
 * handed a single sentence about a CRM will invent the answers to a dozen
 * questions nobody asked it — how many users, whether the data is regulated,
 * where it deploys — and the cost of guessing wrong is not a bad first turn,
 * it is a week of building the wrong thing.
 *
 * So the new-project path asks. Four questions, written by the agent about
 * this specific idea, because the questions worth asking about a CRM are not
 * the ones worth asking about a data pipeline, and a fixed form broad enough
 * for both asks everyone something irrelevant.
 *
 * Three things keep it from becoming a toll gate:
 *
 *   - Every step can be skipped, and the skip is visible the whole time. The
 *     interview is help, not a tax on impatience.
 *   - The questions arrive while you are still reading the screen. It takes
 *     12–14 seconds, which is an eternity in a modal and fine underneath a
 *     name field you are already filling in.
 *   - The answers go somewhere permanent. They are folded into the first
 *     prompt *and* written to AGENTS.md, so the tenth session in this project
 *     knows what the first one was told.
 */

/** Where a half-written idea is kept, like every other prompt box here. */
const NEW_PROJECT_DRAFT = 'draft:new-project';

/** How a new project's folder comes into being. */
type Origin = 'scratch' | 'clone';

export interface NewProjectResult {
  prompt: string;
  runtime: Runtime;
  workingDir: string;
  groupId: string | null;
  /**
   * What the session should be called.
   *
   * A project is a session here, so this is the project's name. Both doors
   * supply the folder, because that is the name people already use for a
   * project and asking for a second one would be asking the same question
   * twice.
   */
  name?: string;
}

export function NewProject({
  onStart,
  starting,
  error,
  onBack,
}: {
  onStart: (input: NewProjectResult) => void;
  starting: boolean;
  error?: string | null;
  onBack: () => void;
}) {
  const [idea, setIdea, clearIdea] = useDraft(NEW_PROJECT_DRAFT);
  const [runtime, setRuntime] = useState<Runtime>('jcode');
  const [origin, setOrigin] = useState<Origin>('scratch');
  const [repoUrl, setRepoUrl] = useState('');

  /*
   * Which half of the flow is showing.
   *
   * Two steps, not four. The idea is one screen and everything that follows
   * from it is the second; splitting the name, the questions and the runtime
   * into separate panes would be a wizard with a progress bar, which is the
   * thing that makes people look for the skip before they have read anything.
   */
  const [step, setStep] = useState<'idea' | 'details'>('idea');

  const [name, setName] = useState('');
  /*
   * Whether the person has taken over the name.
   *
   * The agent proposes one, and its proposal arrives 12 seconds after the
   * field appears. Overwriting what someone typed in the meantime is the
   * rudest possible moment to be helpful, so once they touch it, it is theirs.
   */
  const [nameTouched, setNameTouched] = useState(false);
  const [answers, setAnswers] = useState<Record<string, string>>({});

  const box = useRef<HTMLTextAreaElement>(null);
  const wand = usePromptWand({ boxRef: box, value: idea, setValue: setIdea, about: 'an idea for a new project, for a coding agent to build' });

  const claude = useQuery({
    queryKey: ['claude', 'status'],
    queryFn: api.claudeStatus,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  const codex = useQuery({
    queryKey: ['codex', 'status'],
    queryFn: api.codexStatus,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  const runtimes = runtimeOptions({
    claude: claude.data
      ? { available: claude.data.available, version: claude.data.version }
      : undefined,
    codex: codex.data
      ? { available: codex.data.available, loggedIn: codex.data.loggedIn }
      : undefined,
  });

  const promptRef = useRef(idea);
  promptRef.current = idea;
  const dictation = useDictation(
    useCallback(
      (text: string) => {
        const current = promptRef.current.trimEnd();
        setIdea(current ? `${current} ${text}` : text);
        box.current?.focus();
      },
      [setIdea],
    ),
  );

  /*
   * The interview, fired when the idea is submitted.
   *
   * A mutation rather than a query because it is an act with a cost, not a
   * fact to be cached: re-running it on a remount would spend another 14
   * seconds and produce different questions for the same idea, which reads as
   * the form changing under your hands.
   */
  const interview = useMutation({
    mutationFn: (text: string) => api.interview(text),
    onSuccess: (reply) => {
      // Only if they have not started typing their own. See `nameTouched`.
      if (!nameTouched) setName(reply.name);
    },
  });

  const questions: InterviewQuestion[] = interview.data?.questions ?? [];

  const begin = () => {
    const text = idea.trim();
    if (!text) return;
    setStep('details');
    interview.mutate(text);
  };

  /*
   * Creating the folder and starting the session.
   *
   * Three acts in a fixed order, each of which can fail on its own: make the
   * directory (or clone into it), write the brief, start the agent. The brief
   * is deliberately not awaited as a precondition — a project whose AGENTS.md
   * could not be written is still a project, and failing the whole start over
   * a documentation file would be losing the thing for the note about it.
   */
  const create = useMutation({
    mutationFn: async () => {
      const folder = name.trim() || interview.data?.name || 'new-project';
      const text = idea.trim();

      const made =
        origin === 'clone'
          ? await api.clone(repoUrl.trim(), folder)
          : await api.makeFolder(folder);

      const answered = questions
        .map((question) => ({ label: question.label, answer: answers[question.id] ?? '' }))
        .filter((entry) => entry.answer);

      try {
        await api.projectBrief({ path: made.path, idea: text, answers: answered });
      } catch {
        // See above: a missing brief is not a reason to refuse to start.
      }

      return { path: made.path, name: made.name, prompt: composePrompt(text, answered) };
    },
    onSuccess: ({ path, name: folder, prompt }) => {
      clearIdea();
      // Named for the folder rather than for the idea: the folder is what the
      // person will look for in the sidebar tomorrow, and it is the one label
      // that matches what is on disk.
      onStart({ prompt, runtime, workingDir: path, groupId: null, name: folder });
    },
  });

  const createError =
    create.error instanceof ApiError
      ? create.error.message
      : create.error
        ? 'That project could not be created.'
        : null;

  if (step === 'idea') {
    return (
      <div>
        <BackLink onClick={onBack} />

        <h2 className="mt-3 text-balance text-2xl font-semibold tracking-tight text-fg">
          What do you want to build?
        </h2>
        <p className="mt-1.5 text-[13px] text-fg-muted">
          A sentence is enough. The agent will ask you the rest.
        </p>

        <div className="mt-4">
          <GlowEdge>
            <div className="rounded-[15px] bg-bg p-1">
              <div className="relative">
              <div className="absolute right-1.5 top-1.5 z-10"><TextWandButton wand={wand} testId="project-wand" /></div>
              <textarea
                ref={box}
                autoFocus
                value={idea}
                onChange={(event) => setIdea(event.target.value)}
                onKeyDown={(event) => {
                  if (
                    event.key === 'Enter' &&
                    !event.shiftKey &&
                    !event.nativeEvent.isComposing
                  ) {
                    event.preventDefault();
                    begin();
                  }
                }}
                rows={4}
                aria-label="What do you want to build?"
                placeholder="A CRM for a small estate agency, with a lead pipeline and reminders…"
                className="w-full resize-none bg-transparent py-2.5 pl-3 pr-11 text-sm text-fg placeholder:text-fg-subtle focus:outline-none"
              />
              </div>
              <WandError error={wand.error} />

              <div className="flex flex-wrap items-center gap-1.5 px-1.5 pb-1.5">
                <Dropdown
                  className="w-auto shrink-0 [&>button]:w-auto"
                  triggerSize="sm"
                  align="start"
                  value={runtime}
                  onChange={(value) => setRuntime(value as Runtime)}
                  options={runtimes.map((option) => ({
                    value: option.value ?? option.runtime,
                    label: option.label,
                    icon: <RuntimeIcon runtime={option.runtime} size={13} />,
                    disabled: option.value === null,
                  }))}
                />

                <span className="ml-auto flex items-center gap-0.5">
                  {dictation.available && (
                    <button
                      type="button"
                      onClick={() => dictation.toggle()}
                      disabled={dictation.state === 'transcribing'}
                      aria-pressed={dictation.state === 'recording'}
                      aria-label={
                        dictation.state === 'recording' ? 'Stop recording' : 'Dictate this idea'
                      }
                      className={[
                        'rounded-md p-1.5 transition',
                        dictation.state === 'recording'
                          ? 'bg-danger/15 text-danger'
                          : 'text-fg-subtle hover:bg-bg-muted hover:text-fg',
                      ].join(' ')}
                    >
                      <UIcon
                        name={
                          dictation.state === 'recording'
                            ? 'solar:stop-circle-bold-duotone'
                            : 'solar:microphone-3-bold-duotone'
                        }
                        size={15}
                        aria-hidden
                      />
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={begin}
                    disabled={!idea.trim()}
                    className="flex h-8 items-center gap-1.5 rounded-lg bg-brand-500 px-3 text-[13px] font-medium text-white transition-colors hover:bg-brand-600 disabled:bg-brand-500/30 disabled:text-white/60"
                  >
                    Next
                    <UIcon name="solar:arrow-right-linear" size={14} aria-hidden />
                  </button>
                </span>
              </div>
            </div>
          </GlowEdge>
        </div>

        {/* Where the folder comes from, under the box rather than inside it.
            Starting empty is overwhelmingly the common case, and cloning is a
            different first move that deserves its own words instead of a tab
            buried in a folder picker. */}
        <div className="mt-3">
          <div className="flex flex-wrap gap-2">
            <OriginChip
              active={origin === 'scratch'}
              onClick={() => setOrigin('scratch')}
              icon="solar:add-folder-bold-duotone"
              label="Start empty"
              hint="A new folder"
            />
            <OriginChip
              active={origin === 'clone'}
              onClick={() => setOrigin('clone')}
              icon="solar:code-square-bold-duotone"
              label="From a git repo"
              hint="Clone it first"
            />
          </div>

          {origin === 'clone' && (
            <div className="mt-2">
              <input
                value={repoUrl}
                onChange={(event) => setRepoUrl(event.target.value)}
                placeholder="https://github.com/org/repo.git"
                aria-label="Repository URL"
                className="w-full rounded-lg border border-border bg-bg-subtle/60 px-2.5 py-1.5 text-[13px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
              />
              <p className="mt-1 text-[11px] text-fg-subtle">
                Cloned with the server's own git credentials.
              </p>
            </div>
          )}
        </div>
      </div>
    );
  }

  return (
    <div>
      <BackLink onClick={() => setStep('idea')} label="Back to the idea" />

      <h2 className="mt-3 text-balance text-2xl font-semibold tracking-tight text-fg">
        A few things worth deciding now
      </h2>
      <p className="mt-1.5 text-[13px] text-fg-muted">
        Answer what you know. Anything you skip, the agent decides for you.
      </p>

      {/* The name first, because it exists immediately and the questions do
          not: a screen that opens on a spinner reads as broken, and a screen
          that opens on a field you can fill in reads as ready. */}
      <div className="mt-5">
        <label htmlFor="project-name" className="text-[13px] font-medium text-fg">
          Project name
        </label>
        <p className="mt-0.5 text-[12px] text-fg-muted">
          This becomes the folder it lives in.
        </p>
        <input
          id="project-name"
          autoFocus
          value={name}
          onChange={(event) => {
            setName(event.target.value);
            setNameTouched(true);
          }}
          placeholder={interview.isPending ? 'Naming it…' : 'my-great-project'}
          className="mt-1.5 w-full rounded-lg border border-border bg-bg-subtle/60 px-2.5 py-1.5 text-[13px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
        />
      </div>

      <div className="mt-5">
        {interview.isPending ? (
          <Thinking />
        ) : questions.length === 0 ? (
          /* No questions is a normal outcome, not a failure: the agent may be
             missing, unauthenticated, or simply slow. Said plainly and without
             alarm, because nothing here is broken and the next button works. */
          <p className="rounded-xl border border-dashed border-border px-3 py-3 text-[13px] text-fg-muted">
            No questions this time. You can start straight away.
          </p>
        ) : (
          <div className="space-y-4">
            {questions.map((question) => (
              <fieldset key={question.id}>
                <legend className="text-[13px] font-medium text-fg">{question.label}</legend>
                <div className="mt-1.5 flex flex-wrap gap-1.5">
                  {question.options.map((option) => {
                    const chosen = answers[question.id] === option;
                    return (
                      <button
                        key={option}
                        type="button"
                        aria-pressed={chosen}
                        onClick={() =>
                          setAnswers((current) => {
                            // Clicking the chosen one again clears it, because
                            // "I would rather not say" is a real answer and
                            // there is otherwise no way back to unanswered.
                            const next = { ...current };
                            if (chosen) delete next[question.id];
                            else next[question.id] = option;
                            return next;
                          })
                        }
                        className={[
                          'rounded-full border px-2.5 py-1 text-[12px] transition-colors',
                          chosen
                            ? 'border-brand-500/50 bg-brand-500/15 text-brand-700 dark:text-brand-200'
                            : 'border-border bg-bg-subtle/60 text-fg-muted hover:bg-bg-muted hover:text-fg',
                        ].join(' ')}
                      >
                        {option}
                      </button>
                    );
                  })}
                </div>
              </fieldset>
            ))}
          </div>
        )}
      </div>

      {(createError || error) && (
        <p className="mt-4 text-[13px] text-danger" role="alert">
          {createError ?? error}
        </p>
      )}

      <div className="mt-6 flex flex-wrap items-center gap-3">
        <button
          type="button"
          onClick={() => create.mutate()}
          disabled={create.isPending || starting || (origin === 'clone' && !repoUrl.trim())}
          className="flex h-10 items-center gap-2 rounded-xl bg-brand-500 px-4 text-[14px] font-medium text-white transition-colors hover:bg-brand-600 disabled:bg-brand-500/30 disabled:text-white/60"
        >
          <UIcon
            name={
              create.isPending || starting
                ? 'solar:hourglass-line-duotone'
                : 'solar:play-circle-bold-duotone'
            }
            size={17}
            aria-hidden
          />
          {create.isPending || starting ? 'Starting…' : 'Start building'}
        </button>

        {/* Visible the whole time, including while the questions are still
            being written. Someone who knows what they want should never be
            made to wait for help they did not ask for. */}
        {interview.isPending && (
          <button
            type="button"
            onClick={() => create.mutate()}
            disabled={create.isPending}
            className="text-[13px] text-fg-muted underline-offset-2 transition-colors hover:text-fg hover:underline"
          >
            Skip the questions
          </button>
        )}
      </div>
    </div>
  );
}

/**
 * The 12–14 seconds the interview takes.
 *
 * Named rather than spun at. A bare spinner says "wait" and nothing about for
 * what, and this is long enough that the difference matters: the wait is
 * tolerable if you know an agent is reading your idea, and feels broken if you
 * do not.
 */
function Thinking() {
  return (
    <div className="flex items-center gap-2.5 rounded-xl border border-border bg-bg-subtle/40 px-3 py-3">
      <UIcon
        name="solar:magic-stick-3-bold-duotone"
        size={17}
        className="shrink-0 animate-pulse text-brand-400"
        aria-hidden
      />
      <p className="text-[13px] text-fg-muted">
        Reading your idea, working out what to ask…
      </p>
    </div>
  );
}

function BackLink({ onClick, label = 'Back' }: { onClick: () => void; label?: string }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="flex items-center gap-1 text-[13px] text-fg-muted transition-colors hover:text-fg"
    >
      <UIcon name="solar:alt-arrow-left-linear" size={14} aria-hidden />
      {label}
    </button>
  );
}

function OriginChip({
  active,
  onClick,
  icon,
  label,
  hint,
}: {
  active: boolean;
  onClick: () => void;
  icon: string;
  label: string;
  hint: string;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={[
        'flex items-center gap-2 rounded-xl border px-3 py-2 text-left transition-colors',
        active
          ? 'border-brand-500/50 bg-brand-500/10'
          : 'border-border bg-bg-subtle/50 hover:bg-bg-muted/60',
      ].join(' ')}
    >
      <UIcon
        name={icon}
        size={17}
        className={active ? 'shrink-0 text-brand-400' : 'shrink-0 text-fg-subtle'}
        aria-hidden
      />
      <span className="min-w-0">
        <span className="block text-[13px] font-medium text-fg">{label}</span>
        <span className="block text-[11px] text-fg-subtle">{hint}</span>
      </span>
    </button>
  );
}

/**
 * The first prompt, with the answers folded in.
 *
 * Written as a brief rather than as a form dump: the agent reads this as its
 * instruction, and "kind: Web app" is data where "This is a web app" is
 * language. The closing line matters more than it looks — without it the
 * agent treats four decisions as the whole specification and starts
 * scaffolding, when what a new project needs first is a plan its author can
 * disagree with.
 */
export function composePrompt(
  idea: string,
  answers: { label: string; answer: string }[],
): string {
  const lines = [idea.trim()];

  if (answers.length > 0) {
    lines.push('', 'Decisions I have already made:');
    for (const { label, answer } of answers) {
      lines.push(`- ${label.replace(/\?$/, '')}: ${answer}`);
    }
  }

  lines.push(
    '',
    'Start by laying out what you plan to build and how, so I can correct you before you write code. Then build it.',
  );

  return lines.join('\n');
}

/**
 * Continuing something that already exists.
 *
 * The asymmetry with the new-project path is the whole point: a folder with
 * code in it has already answered what kind of system it is and how it
 * deploys, by being that system. Asking again would be a form that reads the
 * answers off the screen behind it.
 *
 * So this is two clicks. Which project, and then new or resume — and resume
 * lists only the sessions from that project, which is the thing the sidebar's
 * global list could never do.
 */
export function ContinueProject({
  onStart,
  onOpenSession,
  onBack,
  starting,
  error,
}: {
  onStart: (input: NewProjectResult) => void;
  onOpenSession: (sessionId: string) => void;
  onBack: () => void;
  starting: boolean;
  error?: string | null;
}) {
  const [picked, setPicked] = useState<{ path: string; name: string } | null>(null);

  if (picked) {
    return (
      <ProjectActions
        project={picked}
        onBack={() => setPicked(null)}
        onStart={onStart}
        onOpenSession={onOpenSession}
        starting={starting}
        error={error}
      />
    );
  }

  return (
    <div>
      <BackLink onClick={onBack} />
      <h2 className="mt-3 text-balance text-2xl font-semibold tracking-tight text-fg">
        Which project?
      </h2>
      <p className="mt-1.5 text-[13px] text-fg-muted">
        Somewhere you have worked before, or any folder on this machine.
      </p>

      <div className="mt-4">
        <ProjectPicker onPick={setPicked} />
      </div>
    </div>
  );
}

/**
 * Known projects first, then the disk.
 *
 * A project the Manager knows about is one an agent has actually run in, which
 * is a much better guess than the alphabetical contents of a workspace. But a
 * repository cloned last week and never touched is not in that table and is
 * exactly the folder someone means, so browsing stays — underneath, where it
 * does not compete with the answer that is usually right.
 */
function ProjectPicker({
  onPick,
}: {
  onPick: (project: { path: string; name: string }) => void;
}) {
  const projects = useQuery({ queryKey: ['projects'], queryFn: api.projects });
  const [browsing, setBrowsing] = useState(false);

  const known: Project[] = (projects.data?.items ?? []).filter(isRealProject);

  return (
    <div className="space-y-3">
      {projects.isLoading ? (
        <p className="text-[13px] text-fg-muted">Looking for your projects…</p>
      ) : known.length === 0 ? (
        <p className="rounded-xl border border-dashed border-border px-3 py-4 text-[13px] text-fg-muted">
          No projects yet. Browse for a folder below, or start a new project.
        </p>
      ) : (
        <ul className="divide-y divide-border/50 overflow-hidden rounded-xl border border-border">
          {known.map((project) => (
            <li key={project.id}>
              <button
                type="button"
                onClick={() => onPick({ path: project.path, name: project.name })}
                className="flex w-full items-center gap-2.5 px-3 py-2.5 text-left transition-colors hover:bg-bg-muted/50"
              >
                <UIcon
                  name="solar:folder-with-files-bold-duotone"
                  size={17}
                  className="shrink-0 text-brand-400"
                  aria-hidden
                />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] font-medium text-fg">
                    {project.name}
                  </span>
                  <span className="block truncate text-[11px] text-fg-subtle" dir="rtl">
                    <bdi>{project.path}</bdi>
                  </span>
                </span>
                <UIcon
                  name="solar:alt-arrow-right-linear"
                  size={14}
                  className="shrink-0 text-fg-subtle"
                  aria-hidden
                />
              </button>
            </li>
          ))}
        </ul>
      )}

      {browsing ? (
        <div className="rounded-xl border border-border p-3">
          <FolderBrowser onChoose={(path) => onPick({ path, name: basename(path) })} />
        </div>
      ) : (
        <button
          type="button"
          onClick={() => setBrowsing(true)}
          className="flex items-center gap-1.5 text-[13px] text-fg-muted transition-colors hover:text-fg"
        >
          <UIcon name="solar:folder-open-bold-duotone" size={15} aria-hidden />
          Browse for another folder
        </button>
      )}
    </div>
  );
}

/**
 * What to do in a project you have chosen.
 *
 * Two acts, and no questions: the folder has already answered them. Resume is
 * scoped to this project, which is the thing that makes it different from the
 * sidebar — that list is global, sorted by recency and capped at a page, so
 * finding last month's session in one repository meant widening a filter and
 * scrolling past everything else.
 */
function ProjectActions({
  project,
  onBack,
  onStart,
  onOpenSession,
  starting,
  error,
}: {
  project: { path: string; name: string };
  onBack: () => void;
  onStart: (input: NewProjectResult) => void;
  onOpenSession: (sessionId: string) => void;
  starting: boolean;
  error?: string | null;
}) {
  const [mode, setMode] = useState<'new' | 'resume'>('new');
  const [prompt, setPrompt, clearPrompt] = useDraft(`draft:project:${project.path}`);
  const promptBox = useRef<HTMLTextAreaElement>(null);
  const promptWand = usePromptWand({ boxRef: promptBox, value: prompt, setValue: setPrompt, about: 'the first message of a new coding session in this project' });
  const [runtime, setRuntime] = useState<Runtime>('jcode');

  const claude = useQuery({
    queryKey: ['claude', 'status'],
    queryFn: api.claudeStatus,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  const codex = useQuery({
    queryKey: ['codex', 'status'],
    queryFn: api.codexStatus,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  const terminal = useQuery({
    queryKey: ['terminal', 'status'],
    queryFn: api.terminalStatus,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  const runtimes = runtimeOptions({
    claude: claude.data
      ? { available: claude.data.available, version: claude.data.version }
      : undefined,
    codex: codex.data
      ? { available: codex.data.available, loggedIn: codex.data.loggedIn }
      : undefined,
    terminal: terminal.data,
  });
  const isTerminal = runtime === 'terminal';

  /*
   * This project's sessions, and only this project's.
   *
   * `project` is the server-side filter, and it matches on the name the
   * Manager derives from the working directory rather than on the path.
   */
  const sessions = useQuery({
    queryKey: ['project-sessions', project.path],
    queryFn: () =>
      api.sessions({
        project: project.name,
        // No recency window and no "only active": someone resuming has a
        // session in mind, and hiding it would repeat the sidebar's failure.
        onlyActive: false,
        sort: 'recent',
        limit: 40,
      }),
    enabled: mode === 'resume',
  });

  const submit = () => {
    const text = prompt.trim();
    if ((!text && !isTerminal) || starting) return;
    onStart({
      prompt: text,
      runtime,
      workingDir: project.path,
      groupId: null,
      name: project.name,
    });
    clearPrompt();
  };

  return (
    <div>
      <BackLink onClick={onBack} label="Back to projects" />

      <h2 className="mt-3 flex items-center gap-2 text-balance text-2xl font-semibold tracking-tight text-fg">
        <UIcon
          name="solar:folder-with-files-bold-duotone"
          size={22}
          className="shrink-0 text-brand-400"
          aria-hidden
        />
        {project.name}
      </h2>
      {/* `dir="rtl"` truncates from the left, which is right for a path: the
          end identifies it. But it also right-*aligns* the text, which floated
          this to the far edge of a wide pane, so far from the name it looked
          like a different element. `text-left` puts it back under the title
          while keeping the ellipsis on the correct side. */}
      <p
        className="mt-1 max-w-full truncate text-left text-[12px] text-fg-subtle"
        dir="rtl"
        title={project.path}
      >
        <bdi>{project.path}</bdi>
      </p>

      <div className="mt-4 flex gap-1.5">
        {(['new', 'resume'] as const).map((value) => (
          <button
            key={value}
            type="button"
            onClick={() => setMode(value)}
            aria-pressed={mode === value}
            className={[
              'rounded-lg border px-3 py-1.5 text-[13px] transition-colors',
              mode === value
                ? 'border-brand-500/50 bg-brand-500/10 text-brand-700 dark:text-brand-200'
                : 'border-border bg-bg-subtle/50 text-fg-muted hover:bg-bg-muted hover:text-fg',
            ].join(' ')}
          >
            {value === 'new' ? 'New session' : 'Resume a session'}
          </button>
        ))}
      </div>

      {mode === 'new' ? (
        <div className="mt-4">
          <GlowEdge>
            <div className="rounded-[15px] bg-bg p-1">
              <div className="relative">
              <div className="absolute right-1.5 top-1.5 z-10"><TextWandButton wand={promptWand} testId="project-prompt-wand" /></div>
              <textarea
                ref={promptBox}
                autoFocus
                value={prompt}
                onChange={(event) => setPrompt(event.target.value)}
                onKeyDown={(event) => {
                  if (
                    event.key === 'Enter' &&
                    !event.shiftKey &&
                    !event.nativeEvent.isComposing
                  ) {
                    event.preventDefault();
                    submit();
                  }
                }}
                rows={4}
                aria-label="What should the agent do?"
                placeholder="What should the agent do?"
                className="w-full resize-none bg-transparent py-2.5 pl-3 pr-11 text-sm text-fg placeholder:text-fg-subtle focus:outline-none"
              />
              </div>
              <WandError error={promptWand.error} />
              <div className="flex flex-wrap items-center gap-1.5 px-1.5 pb-1.5">
                <Dropdown
                  className="w-auto shrink-0 [&>button]:w-auto"
                  triggerSize="sm"
                  align="start"
                  value={runtime}
                  onChange={(value) => setRuntime(value as Runtime)}
                  options={runtimes.map((option) => ({
                    value: option.value ?? option.runtime,
                    label: option.label,
                    icon: <RuntimeIcon runtime={option.runtime} size={13} />,
                    disabled: option.value === null,
                  }))}
                />
                <button
                  type="button"
                  onClick={submit}
                  disabled={(!prompt.trim() && !isTerminal) || starting}
                  aria-label="Start this session"
                  className="ml-auto grid h-8 w-8 place-items-center rounded-lg bg-brand-500 text-white transition-colors hover:bg-brand-600 disabled:bg-brand-500/30 disabled:text-white/60"
                >
                  <UIcon
                    name={starting ? 'solar:hourglass-line-duotone' : 'solar:arrow-up-linear'}
                    size={16}
                    aria-hidden
                  />
                </button>
              </div>
            </div>
          </GlowEdge>
          {error && (
            <p className="mt-2 text-[13px] text-danger" role="alert">
              {error}
            </p>
          )}
        </div>
      ) : (
        <div className="mt-4">
          {sessions.isLoading ? (
            <p className="text-[13px] text-fg-muted">Looking for sessions here…</p>
          ) : (sessions.data?.items.length ?? 0) === 0 ? (
            <p className="rounded-xl border border-dashed border-border px-3 py-4 text-[13px] text-fg-muted">
              No sessions in this project yet.
            </p>
          ) : (
            <ul className="divide-y divide-border/50 overflow-hidden rounded-xl border border-border">
              {sessions.data?.items.map((session) => (
                <li key={session.sessionId}>
                  <button
                    type="button"
                    onClick={() => onOpenSession(session.sessionId)}
                    className="flex w-full items-center gap-2.5 px-3 py-2.5 text-left transition-colors hover:bg-bg-muted/50"
                  >
                    <span className="min-w-0 flex-1 truncate text-[13px] text-fg">
                      {session.displayName || session.title || session.sessionId}
                    </span>
                    <UIcon
                      name="solar:alt-arrow-right-linear"
                      size={14}
                      className="shrink-0 text-fg-subtle"
                      aria-hidden
                    />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * Walking the Manager's disk.
 *
 * Kept deliberately smaller than the composer's old picker: no clone tab, no
 * project chips, no "back to /tmp". Cloning moved to where it belongs, under
 * New project, and the rest was furniture around a list of folders.
 */
export function FolderBrowser({ onChoose }: { onChoose: (path: string) => void }) {
  const [path, setPath] = useState('');
  const listing = useQuery({
    queryKey: ['browse', path],
    queryFn: () => api.browse(path || undefined),
    staleTime: 5_000,
  });

  if (listing.isLoading) return <p className="text-[12px] text-fg-subtle">Reading the folder…</p>;
  if (listing.isError) {
    return (
      <p className="text-[12px] text-danger">
        {listing.error instanceof ApiError
          ? listing.error.message
          : 'That folder could not be read.'}
      </p>
    );
  }

  const data = listing.data;
  const items = data?.items ?? [];

  return (
    <div className="space-y-1.5">
      <div className="flex items-center gap-1.5 text-[12px] text-fg-muted">
        {data?.parent !== '' && (
          <button
            type="button"
            onClick={() => setPath(data?.parent ?? '')}
            aria-label="Up one folder"
            className="rounded px-1 py-0.5 transition-colors hover:bg-bg-muted hover:text-fg"
          >
            <UIcon name="solar:alt-arrow-up-linear" size={13} aria-hidden />
          </button>
        )}
        <span className="min-w-0 flex-1 truncate text-left" dir="rtl" title={data?.path}>
          <bdi>{data?.path}</bdi>
        </span>
        <button
          type="button"
          onClick={() => data?.path && onChoose(data.path)}
          className="shrink-0 rounded-lg border border-border px-2 py-0.5 transition-colors hover:bg-bg-muted hover:text-fg"
        >
          Use this
        </button>
      </div>

      {items.length === 0 ? (
        <p className="text-[12px] text-fg-subtle">Nothing here.</p>
      ) : (
        <ul className="max-h-56 space-y-0.5 overflow-y-auto">
          {items.map((entry) => (
            <li key={entry.path}>
              <button
                type="button"
                onClick={() => setPath(entry.path)}
                onDoubleClick={() => onChoose(entry.path)}
                className="flex w-full items-center gap-1.5 rounded-md px-1.5 py-1 text-left text-[12px] text-fg transition-colors hover:bg-bg-muted"
              >
                <UIcon
                  name={
                    entry.isRepo
                      ? 'solar:folder-with-files-bold-duotone'
                      : 'solar:folder-linear'
                  }
                  size={14}
                  className={entry.isRepo ? 'shrink-0 text-brand-400' : 'shrink-0 text-fg-subtle'}
                  aria-hidden
                />
                <span className="min-w-0 flex-1 truncate">{entry.name}</span>
                {entry.isRepo && <span className="shrink-0 text-[11px] text-fg-subtle">repo</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function basename(path: string): string {
  return baseName(path);
}

/**
 * Whether a remembered path is somewhere a person would call a project.
 *
 * The projects table records every directory an agent has ever run in, which
 * includes a great deal that nobody chose: `~/.jcode/scratch/jcm-ev-ZGnfKr` and
 * its forty siblings are temporary directories the Manager's own tests and
 * event probes created. On this machine they outnumbered the real projects six
 * to one and pushed them off the screen.
 *
 * Filtered in the client rather than the server because the table is not wrong
 * — those sessions really did run there, and the sidebar's project grouping is
 * entitled to say so. It is this list, the one that asks "which of your
 * projects", where they are noise.
 *
 * Dot directories are excluded wholesale: `~/.jcode`, `~/.config` and friends
 * are configuration, and a project kept inside one is rare enough to be worth
 * the browse button underneath.
 */
function isRealProject(project: Project): boolean {
  return !project.path.split('/').some((segment) => segment.startsWith('.') && segment.length > 1);
}
