import { useCallback, useEffect, useRef, useState } from 'react';
import { TextWandButton, WandError, usePromptWand } from './TextWand';
import { Dropdown, GlowEdge, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, ApiError, type Group, type Project, type Runtime } from '../lib/api';
import { useDictation } from '../lib/useDictation';
import { useDraft } from '../lib/drafts';
import { RuntimeIcon } from './RuntimeIcon';
import { runtimeOptions } from '../runtime-options';
import { baseName } from '../lib/paths';

/**
 * Start a session by typing what you want, on the page you land on.
 *
 * Starting one used to mean pressing "New session", waiting for a dialog, and
 * filling four fields before the one that carries the task. The dialog is
 * right for the case where the details matter, and it stays. This is for the
 * common case, which is that you know what you want done and everything else
 * has a sane answer already.
 *
 * So the defaults are real defaults rather than empty fields: jcode, because
 * it is the runtime the Manager is built around, and a scratch directory,
 * because a question that needs no repository should not require choosing one.
 * Both sit inside the box, bottom-left, where they are visible before you
 * press anything and out of the way while you type.
 */

/**
 * Where a session runs when you have not said.
 *
 * A scratch directory rather than a repository: the sessions started this way
 * are the quick ones, and defaulting into a checkout would mean an agent with
 * write access to real work chosen by accident rather than on purpose.
 */
export const DEFAULT_WORKING_DIR = '/tmp';

/** The one folder every default agent works in. Named in the box so it is clear where a session will run. */
export const DEFAULT_AGENT_NAME = 'default-agent';
export const DEFAULT_AGENT_PATH = '~/.dispatch/workspaces/default-agent';

/**
 * The Mac app's own folder dialog, when this window is the Mac app: choosing a folder is then what it is everywhere else on the
 * Mac, not a list to click through. It answers with the chosen path, or "" when cancelled. In a browser there is no such thing,
 * and the in-app browser is used.
 */
type NativeFolder = { postMessage: (m: unknown) => void };
function nativeFolderBridge(): NativeFolder | undefined {
  return (window as unknown as { webkit?: { messageHandlers?: { chooseFolder?: NativeFolder } } }).webkit?.messageHandlers?.chooseFolder;
}

/** Held across reloads, like every other prompt box in the app. */
const HOME_PROMPT_DRAFT = 'draft:home-composer';

export function HomeComposer({
  onCreate,
  creating,
  error,
  draftKey = HOME_PROMPT_DRAFT,
  initialGroupId = null,
  autoFocus = false,
  seed = null,
  allowEmptyPrompt = false,
  placeholder,
  hideTerminal = false,
  initialWorkingDir,
  onTextChange,
  hideGroup = false,
  focusRequest = 0,
}: {
  onCreate: (input: {
    prompt: string;
    runtime: Runtime;
    workingDir: string;
    /** Null when the session should not be filed anywhere. */
    groupId: string | null;
  }) => void;
  creating: boolean;
  /**
   * Where the half-written prompt is kept.
   *
   * Separate keys for separate places, so a paragraph typed on the home page
   * does not reappear inside the dialog as text the user already sent
   * somewhere else. Both survive a reload, which is the point of a draft.
   */
  draftKey?: string;
  /** Pre-selected destination, when opened from a group's row. */
  initialGroupId?: string | null;
  /** Focus the box on mount. True in a dialog, where it is the only subject. */
  autoFocus?: boolean;
  /** Send with an empty box (import: the history is the content). */
  allowEmptyPrompt?: boolean;
  placeholder?: string;
  /** Leave Terminal out of the runtimes (a shell cannot take a transcript). */
  hideTerminal?: boolean;
  /** Folder to start in, e.g. the one an imported conversation came from. */
  initialWorkingDir?: string;
  /** Told the box's text as it changes (a hand-over shows what will be sent, which includes it). */
  onTextChange?: (text: string) => void;
  /** No group chip: the first page starts a session without asking where to file it. */
  hideGroup?: boolean;
  /** Bumped from outside to put the cursor in the box (New session pressed while this page is already open). */
  focusRequest?: number;
  /**
   * Text dropped into the box from outside it.
   *
   * The starter cards on the home page write here. Carried with a stamp
   * rather than as a bare string so that picking the same starter twice, or
   * picking one after editing the text, still lands: an effect keyed on the
   * text alone would do nothing the second time.
   *
   * It fills the box rather than sending, because a starter is the first
   * sentence of a task, not the task.
   */
  seed?: { text: string; at: number } | null;
  error?: string | null;
}) {
  const [prompt, setPrompt, clearPrompt] = useDraft(draftKey);
  useEffect(() => onTextChange?.(prompt), [prompt, onTextChange]);
  const [runtime, setRuntime] = useState<Runtime>('jcode');
  const [workingDir, setWorkingDir] = useState(initialWorkingDir || DEFAULT_WORKING_DIR);
  const [pickingDir, setPickingDir] = useState(false);
  /*
   * Where the session gets filed.
   *
   * Optional, and unset by default. The composer is for the quick case, and
   * demanding a destination before a one-line question would be the dialog
   * again; but a session started here was previously unfileable without
   * finding it in the sidebar afterwards and dragging it.
   */
  const [groupId, setGroupId] = useState<string | null>(initialGroupId);
  const [pickingGroup, setPickingGroup] = useState(false);
  const queryClient = useQueryClient();
  // The Mac app answers on window.__dispatchFolderChosen with the path (or "" if cancelled).
  const chooseFolder = () => {
    const native = nativeFolderBridge();
    if (native) {
      (window as unknown as { __dispatchFolderChosen?: (p: string) => void }).__dispatchFolderChosen = (path: string) => {
        if (path) setWorkingDir(path);
      };
      native.postMessage({ start: workingDir === DEFAULT_WORKING_DIR ? '' : workingDir });
      return;
    }
    setPickingDir((open) => !open);
    setPickingGroup(false);
  };
  const box = useRef<HTMLTextAreaElement>(null);
  const wand = usePromptWand({ boxRef: box, value: prompt, setValue: setPrompt, about: 'the first message of a new coding session' });

  useEffect(() => {
    if (focusRequest > 0) box.current?.focus();
  }, [focusRequest]);

  const seededAt = useRef(0);
  useEffect(() => {
    if (!seed || seed.at === seededAt.current) return;
    seededAt.current = seed.at;
    setPrompt(seed.text);
    box.current?.focus();
    // The caret belongs at the end: a starter is meant to be continued.
    const end = seed.text.length;
    box.current?.setSelectionRange(end, end);
  }, [seed, setPrompt]);

  /*
   * Both asked, neither assumed.
   *
   * A runtime whose CLI is missing produces a session that fails on its first
   * turn, so the list is built from what actually answered rather than from
   * what the Manager knows how to drive.
   */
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
  const projects = useQuery({ queryKey: ['projects'], queryFn: api.projects });
  const groups = useQuery({ queryKey: ['groups'], queryFn: api.groups });

  /*
   * Making a group without leaving the composer.
   *
   * The new group is selected on success rather than merely created, because
   * nobody names a group here for its own sake: they name it to put this
   * session in it.
   */
  const createGroup = useMutation({
    mutationFn: (name: string) => api.createGroup(name, null),
    onSuccess: (group) => {
      setGroupId(group.id);
      setPickingGroup(false);
      void queryClient.invalidateQueries({ queryKey: ['groups'] });
    },
  });

  const flatGroups = flattenGroups(groups.data?.items ?? []);
  const groupName = flatGroups.find((g) => g.id === groupId)?.name ?? null;

  const terminal = useQuery({
    queryKey: ['terminal', 'status'],
    queryFn: api.terminalStatus,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  const allRuntimes = runtimeOptions({
    claude: claude.data ? { available: claude.data.available, version: claude.data.version } : undefined,
    codex: codex.data
      ? { available: codex.data.available, loggedIn: codex.data.loggedIn }
      : undefined,
    terminal: terminal.data,
  });
  const runtimes = hideTerminal ? allRuntimes.filter((option) => option.value !== 'terminal') : allRuntimes;
  // A shell needs no instruction to start, so Terminal sends with an empty box.
  const isTerminal = runtime === 'terminal';
  const canSendEmpty = isTerminal || allowEmptyPrompt;

  // Held in a ref because the recorder captures this callback when recording
  // starts; appending to the value as it was then would discard anything typed
  // while speaking.
  const promptRef = useRef(prompt);
  promptRef.current = prompt;
  const dictation = useDictation(
    useCallback(
      (text: string) => {
        const current = promptRef.current.trimEnd();
        setPrompt(current ? `${current} ${text}` : text);
        box.current?.focus();
      },
      [setPrompt],
    ),
  );

  const submit = () => {
    const text = prompt.trim();
    if ((!text && !canSendEmpty) || creating) return;
    onCreate({
      prompt: text,
      runtime,
      workingDir: workingDir.trim() || DEFAULT_WORKING_DIR,
      groupId,
    });
    clearPrompt();
  };

  return (
    /*
     * The glow is a wrapper, not a border on the box itself: a border cannot
     * hold a gradient, so the moving light is a rotating layer behind an
     * opaque surface.
     *
     * `GlowEdge` lives in @equal-work/ui because nothing about it is specific
     * to a prompt box — it is "this is the live control on this screen", which
     * a search field or a call to action wants just as much.
     *
     * The old focus ring went with it. Two rings around one control is one too
     * many, and the glow already quickens on focus.
     */
    <GlowEdge>
      {/* Opaque, which is the whole trick: the glow is a gradient painted
          behind this, so a translucent surface lets it flood the middle of the
          box instead of tracing its edge. This was `bg-bg-subtle/40` and the
          composer looked like it had a teal cloud inside it. */}
      <div className="rounded-[15px] bg-bg p-1">
      <div className="relative">
      <div className="absolute right-1.5 top-1.5 z-10"><TextWandButton wand={wand} testId="home-wand" /></div>
      <textarea
        ref={box}
        autoFocus={autoFocus}
        value={prompt}
        onChange={(event) => setPrompt(event.target.value)}
        onKeyDown={(event) => {
          // Enter sends, Shift+Enter breaks the line: the same contract as
          // every other prompt box here, so the habit carries over.
          if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
            event.preventDefault();
            submit();
          }
        }}
        rows={4}
        aria-label="What should the agent do?"
        placeholder={placeholder ?? (isTerminal ? 'Press Enter to open a terminal in this folder' : 'What should the agent do?')}
        // No visible border of its own: the container carries it, so the
        // controls below read as being inside the same box rather than under it.
        className="w-full resize-none bg-transparent py-2.5 pl-3 pr-11 text-sm text-fg placeholder:text-fg-subtle focus:outline-none"
      />
      </div>
      <WandError error={wand.error} />

      {/* Bottom-left: what runs it and where. Bottom-right: send.

          Inside the box on purpose. These are properties of the message being
          written, not of the page, and a row of controls outside would read as
          page furniture and be ignored. */}
      <div className="flex flex-wrap items-center gap-1.5 px-1.5 pb-1.5">
        {/* Width capped here because `Dropdown`'s trigger is `w-full` by
            design; left alone it takes the whole row and pushes the folder
            button onto a second line, which is the opposite of "both sit in
            the bottom-left corner". */}
        <Dropdown
          className="w-auto shrink-0 [&>button]:w-auto"
          triggerSize="sm"
          align="start"
          value={runtime}
          onChange={(value) => setRuntime(value as Runtime)}
          options={runtimes
            // A runtime that cannot be chosen is still shown, so someone who
            // installed the CLI is not left wondering why it is absent.
            .map((option) => ({
              value: option.value ?? option.runtime,
              label: option.label,
              icon: <RuntimeIcon runtime={option.runtime} size={13} />,
              disabled: option.value === null,
            }))}
        />

        {/*
          The folder and the group: icon and text, not a bare glyph.

          These were icon-only, on the reasoning that the row should stay
          quiet. That was wrong for controls nobody has met before: a lone plus
          beside a runtime dropdown says "add something" and nothing about
          what. The sidebar's two create buttons can be icon-only because they
          are the controls a returning user reaches for constantly; these are
          met once, while deciding.

          Each shows its current answer when it has one, and its name when it
          does not, so the row says "Folder / Group" until it can say
          "jcode-manager / IHub".
        */}
        <ComposerChip
          onClick={chooseFolder}
          expanded={pickingDir}
          icon={
            workingDir === DEFAULT_WORKING_DIR
              ? 'solar:folder-open-bold-duotone'
              : 'solar:folder-with-files-bold-duotone'
          }
          // The default is named, so the box says where this will run before anything is pressed: "default-agent", the one folder
          // every default agent uses. A chosen folder shows its last segment, because the end of a path identifies it.
          label={workingDir === DEFAULT_WORKING_DIR ? DEFAULT_AGENT_NAME : basename(workingDir)}
          title={workingDir === DEFAULT_WORKING_DIR ? `Runs in the default agent folder (${DEFAULT_AGENT_PATH}). Click to choose another folder.` : workingDir}
          ariaLabel={
            workingDir === DEFAULT_WORKING_DIR
              ? 'Choose a folder to run in'
              : `Running in ${workingDir}. Change it.`
          }
          active={workingDir !== DEFAULT_WORKING_DIR}
        />

        {/* A tag, not a folder. Both controls were drawn as folders and the
            pair read as one thing twice; a folder is where the agent runs and
            a tag is how the session is filed, which is the actual difference
            between these two questions. */}
        {!hideGroup && (
        <ComposerChip
          onClick={() => {
            setPickingGroup((open) => !open);
            setPickingDir(false);
          }}
          expanded={pickingGroup}
          icon="solar:tag-bold-duotone"
          label={groupName ?? 'Group'}
          title={groupName ? `Filed into ${groupName}` : 'File this session into a group'}
          ariaLabel={
            groupName ? `Filed into ${groupName}. Change it.` : 'Choose a group for this session'
          }
          active={Boolean(groupName)}
        />
        )}

        <span className="ml-auto flex items-center gap-0.5">
          {dictation.available && (
            <button
              type="button"
              onClick={() => dictation.toggle()}
              disabled={dictation.state === 'transcribing'}
              aria-pressed={dictation.state === 'recording'}
              aria-label={dictation.state === 'recording' ? 'Stop recording' : 'Dictate this prompt'}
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
            onClick={submit}
            disabled={(!prompt.trim() && !canSendEmpty) || creating}
            aria-label="Start this session"
            className="grid h-8 w-8 place-items-center rounded-lg bg-brand-500 text-white transition-colors hover:bg-brand-600 disabled:bg-brand-500/30 disabled:text-white/60"
          >
            <UIcon
              name={creating ? 'solar:hourglass-line-duotone' : 'solar:arrow-up-linear'}
              size={16}
              aria-hidden
            />
          </button>
        </span>
      </div>

      {!hideGroup && pickingGroup && (
        <GroupChooser
          groups={flatGroups}
          value={groupId}
          onChange={(next) => {
            setGroupId(next);
            setPickingGroup(false);
          }}
          onCreate={(name) => createGroup.mutate(name)}
          creating={createGroup.isPending}
          onClose={() => setPickingGroup(false)}
        />
      )}

      {pickingDir && (
        <DirectoryPicker
          value={workingDir}
          projects={projects.data?.items ?? []}
          onChange={(next) => {
            setWorkingDir(next);
            setPickingDir(false);
          }}
          onClose={() => setPickingDir(false)}
        />
      )}

      {error && <p className="px-3 pb-2 text-xs text-danger">{error}</p>}
      {dictation.error && (
        <p className="px-3 pb-2 text-xs text-danger" role="alert" data-testid="dictation-error">
          {dictation.error}
        </p>
      )}
      </div>
    </GlowEdge>
  );
}

/**
 * Which folder to run in.
 *
 * A native folder dialog would be wrong here, and that reasoning still holds:
 * this runs in a browser as often as in the desktop shell, and the file system
 * it needs is the Manager's, not the viewer's. So the browsing is served by the
 * Manager instead — `api.browse` walks its disk, rooted at the user's home —
 * alongside the projects it already knows about and a field for typing a path.
 *
 * Cloning used to live here as a second tab, and does not any more. A
 * repository is how a *project* begins, not a detail of choosing where an
 * errand runs, and burying it three levels inside this picker meant you had to
 * already be choosing a folder to discover you could make one. It moved to the
 * new-project flow, where "start from a repo" is one of the first things
 * offered. See StartProject.
 */
function DirectoryPicker({
  value,
  projects,
  onChange,
  onClose,
}: {
  value: string;
  projects: Project[];
  onChange: (path: string) => void;
  onClose: () => void;
}) {
  return (
    <div className="border-t border-border/60 px-3 py-2.5">
      <div className="flex items-center justify-between">
        <p className="text-[12px] font-medium text-fg-muted">Run in</p>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close the folder chooser"
          className="rounded p-0.5 text-fg-subtle transition-colors hover:text-fg"
        >
          <UIcon name="solar:close-circle-linear" size={14} aria-hidden />
        </button>
      </div>

      <FolderBrowser current={value} onChange={onChange} />

      {projects.length > 0 && (
        <div className="mt-2 flex flex-wrap gap-1">
          {projects.slice(0, 6).map((project) => (
            <button
              key={project.id}
              type="button"
              onClick={() => onChange(project.path)}
              title={project.path}
              className="rounded-full border border-border bg-bg-subtle/60 px-2 py-0.5 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg"
            >
              {project.name}
            </button>
          ))}
        </div>
      )}

      {value !== DEFAULT_WORKING_DIR && (
        <button
          type="button"
          onClick={() => onChange(DEFAULT_WORKING_DIR)}
          className="mt-2 text-[12px] text-fg-subtle underline-offset-2 transition-colors hover:text-fg hover:underline"
        >
          Back to the default agent folder
        </button>
      )}
    </div>
  );
}

/** The last segment of a path, which is the part that identifies it. */
function basename(path: string): string {
  return baseName(path);
}

/** Every group in the tree, flattened, with nesting kept for the indent. */
function flattenGroups(groups: Group[], depth = 0): { id: string; name: string; depth: number }[] {
  return groups.flatMap((group) => [
    { id: group.id, name: group.name, depth },
    ...flattenGroups(group.children ?? [], depth + 1),
  ]);
}

/**
 * One control in the composer's bottom row.
 *
 * Icon and text rather than a bare glyph. These are met once, while deciding
 * what to run, so a lone plus beside a runtime dropdown says "add something"
 * and nothing about what. The sidebar's create buttons can be icon-only
 * because they are reached for constantly; these are not.
 *
 * When set, the chip shows the answer instead of the field name and takes the
 * brand tint, so a glance at the row says where this will run and where it
 * will land.
 */
function ComposerChip({
  onClick,
  expanded,
  icon,
  label,
  title,
  ariaLabel,
  active,
}: {
  onClick: () => void;
  expanded: boolean;
  icon: string;
  label: string;
  title: string;
  ariaLabel: string;
  active: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-expanded={expanded}
      aria-label={ariaLabel}
      title={title}
      className={[
        'btn-elevated flex h-8 min-w-0 shrink items-center gap-1.5 rounded-lg border px-2 text-[12px] transition-colors',
        active
          ? 'border-brand-500/40 bg-brand-500/10 text-brand-700 dark:text-brand-200'
          : 'border-border bg-bg-subtle/60 text-fg-muted hover:bg-bg-muted hover:text-fg',
      ].join(' ')}
    >
      <UIcon name={icon} size={14} className="shrink-0" aria-hidden />
      <span className="truncate">{label}</span>
    </button>
  );
}

/**
 * Which group a new session gets filed into, or a new one.
 *
 * Creating a group was left out at first, on the reasoning that naming one is
 * a second decision stacked on the one being made. That was wrong for the
 * case it actually leaves stranded: a machine with no groups yet, where the
 * chooser could only say "no groups, go make one elsewhere". The moment you
 * want a group is the moment you have opened this list and found nothing that
 * fits, which is exactly here.
 *
 * It is one row rather than a mode: the field appears under the chips and the
 * chips stay usable, so changing your mind costs nothing.
 */
function GroupChooser({
  groups,
  value,
  onChange,
  onCreate,
  creating,
  onClose,
}: {
  groups: { id: string; name: string; depth: number }[];
  value: string | null;
  onChange: (id: string | null) => void;
  /** Create a group and file the session into it. */
  onCreate: (name: string) => void;
  creating: boolean;
  onClose: () => void;
}) {
  const [naming, setNaming] = useState(false);
  const [name, setName] = useState('');
  return (
    <div className="border-t border-border/60 px-3 py-2.5">
      <div className="flex items-center justify-between">
        <p className="text-[12px] font-medium text-fg-muted">File into</p>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close the group chooser"
          className="rounded p-0.5 text-fg-subtle transition-colors hover:text-fg"
        >
          <UIcon name="solar:close-circle-linear" size={14} aria-hidden />
        </button>
      </div>

      {groups.length === 0 && !naming ? (
        <p className="mt-1.5 text-[12px] text-fg-subtle">
          No groups yet.{' '}
          <button
            type="button"
            onClick={() => setNaming(true)}
            className="text-fg-muted underline underline-offset-2 transition-colors hover:text-fg"
          >
            Make one
          </button>
          .
        </p>
      ) : (
        <div className="mt-1.5 flex flex-wrap gap-1">
          {/* Unfiled first, and always present: it is a destination, not the
              absence of one, and it is how a chosen group is undone. */}
          <button
            type="button"
            onClick={() => onChange(null)}
            className={[
              'rounded-full border px-2 py-0.5 text-[12px] transition-colors',
              value === null
                ? 'border-brand-500/40 bg-brand-500/10 text-brand-700 dark:text-brand-200'
                : 'border-border bg-bg-subtle/60 text-fg-muted hover:bg-bg-muted hover:text-fg',
            ].join(' ')}
          >
            No group
          </button>
          {groups.map((group) => (
            <button
              key={group.id}
              type="button"
              onClick={() => onChange(group.id)}
              className={[
                'rounded-full border px-2 py-0.5 text-[12px] transition-colors',
                value === group.id
                  ? 'border-brand-500/40 bg-brand-500/10 text-brand-700 dark:text-brand-200'
                  : 'border-border bg-bg-subtle/60 text-fg-muted hover:bg-bg-muted hover:text-fg',
              ].join(' ')}
            >
              {/* Nesting shown by a prefix rather than indent: these wrap as
                  chips, so there is no left edge to indent from. */}
              {group.depth > 0 && <span className="text-fg-subtle">{'· '.repeat(group.depth)}</span>}
              {group.name}
            </button>
          ))}

          {/* Last, and only when not already naming one. In the list rather
              than beside it, because making a group is one more answer to
              "where does this go". */}
          {!naming && (
            <button
              type="button"
              onClick={() => setNaming(true)}
              className="flex items-center gap-1 rounded-full border border-dashed border-border px-2 py-0.5 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg"
            >
              <UIcon name="solar:add-circle-bold-duotone" size={12} aria-hidden />
              New group
            </button>
          )}
        </div>
      )}

      {naming && (
        <form
          className="mt-2 flex gap-1.5"
          onSubmit={(event) => {
            event.preventDefault();
            const trimmed = name.trim();
            if (!trimmed || creating) return;
            onCreate(trimmed);
            setName('');
            setNaming(false);
          }}
        >
          <input
            autoFocus
            value={name}
            onChange={(event) => setName(event.target.value)}
            onKeyDown={(event) => {
              // A way back out that costs nothing, for anyone who opened this
              // by accident.
              if (event.key === 'Escape') {
                setName('');
                setNaming(false);
              }
            }}
            placeholder="Group name"
            aria-label="New group name"
            className="min-w-0 flex-1 rounded-lg border border-border bg-bg-subtle/60 px-2 py-1 text-[12px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          />
          <button
            type="submit"
            // A group called "" cannot be found again or told apart.
            disabled={!name.trim() || creating}
            className="rounded-lg border border-border px-2 py-1 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg disabled:opacity-40"
          >
            {creating ? 'Creating…' : 'Create'}
          </button>
          <button
            type="button"
            onClick={() => {
              setName('');
              setNaming(false);
            }}
            className="rounded-lg px-2 py-1 text-[12px] text-fg-subtle transition-colors hover:text-fg"
          >
            Cancel
          </button>
        </form>
      )}
    </div>
  );
}

/**
 * Walk the Manager's disk, rooted at the user's home.
 *
 * The server decides what is reachable; this only renders it. An out-of-root
 * path is refused there with the same message as one that does not exist, so
 * there is nothing here that needs to know about the boundary.
 */
function FolderBrowser({
  current,
  onChange,
}: {
  current: string;
  onChange: (path: string) => void;
}) {
  /**
   * Start where the session would run, not always at the root.
   *
   * Reopening the picker on a chosen folder and being thrown back to the home
   * directory is the kind of small wrongness that makes a control feel broken.
   */
  const [path, setPath] = useState(current === DEFAULT_WORKING_DIR ? '' : current);
  /**
   * Creating a folder, from where you are standing.
   *
   * A fresh account's workspace is empty, so browsing showed "No folders here"
   * and the only way to begin was to clone something. The field is hidden
   * until asked for, because the common case is picking a folder that exists.
   */
  const [naming, setNaming] = useState(false);
  const [newName, setNewName] = useState('');
  const [error, setError] = useState<string | null>(null);
  const queryClient = useQueryClient();

  const listing = useQuery({
    queryKey: ['browse', path],
    queryFn: () => api.browse(path || undefined),
    // The disk changes underneath this; a stale listing offers folders that
    // have been renamed.
    staleTime: 5_000,
  });

  const create = useMutation({
    mutationFn: (name: string) => api.makeFolder(name, path || undefined),
    onSuccess: (folder) => {
      setError(null);
      setNaming(false);
      setNewName('');
      // The listing is cached; without this the folder exists on disk and not
      // on screen, which reads as the button having done nothing.
      void queryClient.invalidateQueries({ queryKey: ['browse'] });
      // Straight into it: someone who names a folder means to work in it.
      onChange(folder.path);
    },
    onError: (err) =>
      setError(err instanceof ApiError ? err.message : 'That folder could not be created.'),
  });

  if (listing.isLoading) {
    return <p className="mt-2 text-[12px] text-fg-subtle">Reading the folder…</p>;
  }
  if (listing.isError) {
    return (
      <p className="mt-2 text-[12px] text-danger">
        {listing.error instanceof ApiError ? listing.error.message : 'That folder could not be read.'}
      </p>
    );
  }

  /**
   * Defaulted, not asserted.
   *
   * A reply without `items` crashed this on `.length`, which in a browser is a
   * blank composer and in a test is an unhelpful React error. A server that
   * answers oddly, or an older one that does not know this route, should
   * degrade to an empty list rather than take the page down.
   */
  const data = listing.data;
  const items = data?.items ?? [];

  return (
    <div className="mt-2 space-y-1.5">
      <div className="flex items-center gap-1.5 text-[12px] text-fg-muted">
        {data?.parent !== '' && (
          <button
            type="button"
            onClick={() => setPath(data?.parent ?? '')}
            className="rounded px-1 py-0.5 transition-colors hover:bg-bg-muted hover:text-fg"
            aria-label="Up one folder"
          >
            <UIcon name="solar:alt-arrow-up-linear" size={13} aria-hidden />
          </button>
        )}
        {/* The full path, so it is obvious which folder this is. Truncated from
            the left, because the end is the part that identifies it.
            `dir="rtl"` alone put the ellipsis on the correct side but also
            moved the leading slash to the end: /Users/bhargava read as
            "Users/bhargava/". The inner `bdi` isolates the path so it is laid
            out left-to-right inside a right-to-left box. */}
        <span className="min-w-0 flex-1 truncate text-left" dir="rtl" title={data?.path}>
          <bdi>{data?.path}</bdi>
        </span>
        <button
          type="button"
          onClick={() => data?.path && onChange(data.path)}
          className="shrink-0 rounded-lg border border-border px-2 py-0.5 transition-colors hover:bg-bg-muted hover:text-fg"
        >
          Use this
        </button>
      </div>

      {/* Creating a folder, below the path and above the list, because it acts
          on the folder named above and adds to the list below. */}
      {naming ? (
        <form
          className="flex gap-1.5"
          onSubmit={(event) => {
            event.preventDefault();
            const name = newName.trim();
            if (name && !create.isPending) create.mutate(name);
          }}
        >
          <input
            autoFocus
            value={newName}
            onChange={(event) => setNewName(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Escape') {
                setNaming(false);
                setError(null);
              }
            }}
            placeholder="Folder name"
            aria-label="New folder name"
            className="min-w-0 flex-1 rounded-lg border border-border bg-bg-subtle/60 px-2 py-1 text-[12px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          />
          <button
            type="submit"
            disabled={!newName.trim() || create.isPending}
            className="rounded-lg border border-border px-2 py-1 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg disabled:opacity-40"
          >
            {create.isPending ? 'Creating…' : 'Create'}
          </button>
        </form>
      ) : (
        <button
          type="button"
          onClick={() => setNaming(true)}
          className="flex items-center gap-1 text-[12px] text-fg-muted transition-colors hover:text-fg"
        >
          <UIcon name="solar:add-folder-bold-duotone" size={13} aria-hidden />
          New folder here
        </button>
      )}

      {error && (
        <p className="text-[12px] text-danger" role="alert">
          {error}
        </p>
      )}

      {items.length === 0 ? (
        <p className="text-[12px] text-fg-subtle">
          {/* Named as an invitation rather than a dead end: on a fresh account
              this is the first thing anyone sees. */}
          No folders here yet. Create one, or clone a repository.
        </p>
      ) : (
        // Bounded height: a home directory with eighty folders would otherwise
        // push the composer off the screen.
        <ul className="max-h-44 space-y-0.5 overflow-y-auto">
          {items.map((entry) => (
            <li key={entry.path}>
              <button
                type="button"
                onClick={() => setPath(entry.path)}
                onDoubleClick={() => onChange(entry.path)}
                className="flex w-full items-center gap-1.5 rounded-md px-1.5 py-1 text-left text-[12px] text-fg transition-colors hover:bg-bg-muted"
              >
                <UIcon
                  name={entry.isRepo ? 'solar:folder-with-files-bold-duotone' : 'solar:folder-linear'}
                  size={14}
                  className={entry.isRepo ? 'shrink-0 text-brand-400' : 'shrink-0 text-fg-subtle'}
                  aria-hidden
                />
                <span className="min-w-0 flex-1 truncate">{entry.name}</span>
                {/* Said in words as well as by the icon: a colour alone is not
                    a label, and "this one is a repository" is the fact people
                    are actually scanning for. */}
                {entry.isRepo && <span className="shrink-0 text-[11px] text-fg-subtle">repo</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
