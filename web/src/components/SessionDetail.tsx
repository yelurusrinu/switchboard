import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  ConfirmDialog,
  EmptyState,
  IconDropdown,
  Input,
  MarkdownView,
  Modal,
  Spinner,
  Textarea,
  Tooltip,
  UIcon,
} from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  api,
  ApiError,
  type ProjectFile,
  type RuntimeCapabilities,
  type SessionSnapshot,
  type SessionState,
  type SessionSummary,
  type Skill,
} from '../lib/api';
import { memoryText, useComposerDraft } from '../lib/drafts';
import { describePaste, isLongPaste, pasteFileName } from '../lib/longPaste';
import { downloadText, exportFileName, transcriptToJson, transcriptToMarkdown } from '../lib/exportTranscript';
import { readHistory, usePromptHistory } from '../lib/promptHistory';
import { useDictation } from '../lib/useDictation';
import { useWorkingLabel } from '../lib/useWorkingLabel';
import { buildSpeechVocabulary, withVoiceNote } from '../lib/voicePrompt';
import { applySkill, filterSkills, findSlashToken, insertSkill } from '../lib/slashCommands';
import { fillTemplate, templateAsSkill, templateIdOf } from '../lib/templates';
import { TemplateFill } from './Templates';
import { applyMention, filterFiles, findMentionToken, insertMention } from '../lib/mentions';
import { FilePicker } from './FilePicker';
import { PromptEditor } from './PromptEditor';
import { TextWandButton, WandError, useTextWand } from './TextWand';
import { TerminalView } from './TerminalView';
import { SkillPicker } from './SkillPicker';
import { applyEvent, appendUserMessage, entriesFromHistory, str, type Entry } from '../lib/transcript';
import { SessionPanel } from './SessionPanel';
import type { PageKind } from '../lib/tabs';
import { useAssistantProvider } from '../lib/assistant';
import { toolAction } from '../lib/tools';
import type { ManagerEvent } from '../lib/useEventSocket';
import { StateBadge } from './StateBadge';
import { ToolEntry } from './ToolEntry';
import { VirtualTranscript } from './VirtualTranscript';
import { matchesCompact } from '../lib/useIsCompact';
import { suggestReply } from '../lib/suggestReply';
import { RunningPet } from './PetSprite';
import { usePet } from '../lib/pet';
import { QueuePanel } from './QueuePanel';
import { ShareDialog } from './ShareDialog';
import { RuntimeMark } from './StateBadge';
import { SessionContextStrip } from './ContextStrip';
import { OPEN_IN_ICONS, OPEN_IN_LABELS, openFolderIn, useOpenInApps } from '../lib/openIn';

/**
 * A composer height the user dragged to, in pixels.
 *
 * Kept in localStorage rather than on the session: wanting a taller box is a
 * fact about how someone writes, not about the conversation they are in, and
 * re-dragging it on every session would make the feature not worth having.
 */
const COMPOSER_HEIGHT_KEY = 'jcode.composerHeight';

/** Two rows, which is what the box is without a stored preference. */
const COMPOSER_MIN_HEIGHT = 56;

/**
 * Bounds for a dragged height.
 *
 * The maximum is a share of the viewport rather than a constant: 600px is
 * half a laptop screen and a quarter of a desktop one, and a composer that
 * has eaten the transcript is a worse outcome than one that stops growing.
 */
function clampComposerHeight(height: number): number {
  const viewport = typeof window === 'undefined' ? 900 : window.innerHeight;
  const max = Math.max(COMPOSER_MIN_HEIGHT, Math.round(viewport * 0.6));
  return Math.min(Math.max(Math.round(height), COMPOSER_MIN_HEIGHT), max);
}

interface Props {
  sessionId: string;
  /** Live events for this session, newest last. */
  events: ManagerEvent[];
  /** Bumped when a gap or reconnect means history must be refetched. */
  rehydrateKey: number;
  /** Called after archiving, so the parent can stop showing this session. */
  onArchived?: (sessionId: string) => void;
  /** Incremented by the parent when opening this session should put typing focus in the composer. */
  focusRequest?: number;
  /**
   * Return to the session list.
   *
   * Only provided on a phone, where the list is not on screen to click. On a
   * desktop the sidebar is right there, so a Back control would be a second way
   * to do something already visible.
   */
  onBack?: () => void;
  /**
   * Called when you engage with this session (send a message, steer, type
   * into a terminal), so its preview tab is kept open (ROADMAP T1, D3).
   */
  onEngaged?: () => void;
  /** A fork was made: the parent opens it in a pinned tab (ROADMAP S1). */
  onForked?: (sessionId: string) => void;
  /** Open a side-panel section as a full-width tab (ROADMAP T3). */
  onOpenPage?: (page: PageKind) => void;
  /** Leave out the side panel and its toggle: the session is in a narrow pane beside others (a loop's split view). */
  noPanel?: boolean;
}

export function SessionDetail({ sessionId, events, rehydrateKey, onArchived, onBack, onEngaged, onForked, onOpenPage, focusRequest = 0, noPanel = false }: Props) {
  const openInApps = useOpenInApps();
  const queryClient = useQueryClient();
  // Persisted per session, so switching away or reloading does not discard it.
  const composerRef = useRef<HTMLTextAreaElement>(null);
  /**
   * The draft lives in the textarea, not in React state, so typing does not
   * re-render this screen. `draftRef.current` is the text; `draftShape` is the
   * one fact about it the screen renders differently for. See useComposerDraft.
   */
  const composerDraft = useComposerDraft(sessionId, composerRef);
  const draftRef = composerDraft.text;
  const draftShape = composerDraft.shape;
  const setDraft = composerDraft.set;
  // The wand in the message box: writes the next message from what this session has been doing,
  // rewrites what is typed, or only the selected part. It fills the box; nothing is sent.
  const wand = useTextWand({
    boxRef: composerRef,
    read: () => composerRef.current?.value ?? composerDraft.text.current,
    setValue: (v: string) => setDraft(v),
    ask: async ({ current, selection, signal }) => (await api.sessionCompose(sessionId, { current: current.trim() || undefined, selection }, signal)).text,
  });
  const clearDraft = composerDraft.clear;
  // Shell-style recall of previously sent prompts, on the up arrow.
  const prompts = usePromptHistory(sessionId);
  // The text the last recall wrote into the composer, so the change handler can
  // tell a recall apart from the user typing.
  const recalledRef = useRef<string | null>(null);
  /**
   * A recall that still needs its caret moved to the end.
   *
   * Doing this in a `requestAnimationFrame` after `setDraft` was a race: the
   * frame can run before React commits the new value, and `setSelectionRange`
   * then clamps to the length of the *old* text. The next arrow press finds the
   * caret somewhere unexpected, its boundary check fails, and the step is
   * silently swallowed. It showed up as an intermittent test failure, which is
   * the same bug a user hits as "sometimes up-arrow does nothing".
   *
   * A layout effect runs after the DOM holds the new value, so there is nothing
   * left to race with.
   */
  const pendingCaretRef = useRef<string | null>(null);
  /**
   * Where the caret should land, when the end is not the right place.
   *
   * A history recall wants the end, so it leaves this null. Choosing a skill
   * wants the position just after the inserted command, because the argument is
   * typed there and the rest of the draft follows it.
   */
  const caretTargetRef = useRef<number | null>(null);
  useLayoutEffect(() => {
    const pending = pendingCaretRef.current;
    if (pending === null) return;
    pendingCaretRef.current = null;
    const target = caretTargetRef.current;
    caretTargetRef.current = null;
    const box = composerRef.current;
    if (box && box.value === pending) {
      const at = target ?? pending.length;
      box.setSelectionRange(at, at);
    }
  }, [composerDraft.version]);
  const [renaming, setRenaming] = useState(false);
  const [sharing, setSharing] = useState(false);
  const [titleDraft, setTitleDraft] = useState('');
  const [confirmingArchive, setConfirmingArchive] = useState(false);
  // Clearing throws the transcript away and cannot be undone, so it asks first.
  const [confirmingClear, setConfirmingClear] = useState(false);
  // The queue popup and the button that anchors it. Ids mid-request are
  // tracked separately from `queuePanelOpen` so a force-push or delete can
  // disable just its own row rather than the whole panel while in flight.
  const [queuePanelOpen, setQueuePanelOpen] = useState(false);
  const [queuePendingIds, setQueuePendingIds] = useState<Set<string>>(new Set());
  const queueButtonRef = useRef<HTMLButtonElement>(null);
  /**
   * Messages typed while a turn is already running, held here rather than
   * sent to jcode at all.
   *
   * A send used to always go straight to `/message`, every time, and rely on
   * jcode's own refusal ("Already processing a message") to catch a prompt
   * that arrived mid-turn: an accepted-then-silently-dropped round trip on
   * every single message typed ahead. This client already knows, from its
   * own event stream, when a turn is running, so a message typed then never
   * needs to leave the browser until the turn that would have collided with
   * it is actually over.
   *
   * Client-generated ids (`local_...`), distinct from the backend's
   * `queued_...` ids for a prompt jcode itself refused: nothing on the wire
   * knows about an entry here, because it has not been sent yet. The queue
   * panel shows both lists merged (see `queued` below), and delete/force-push
   * on a local entry never touches the queue API, only this state, since
   * there is nothing on the server to delete or send early other than what
   * this component does itself.
   */
  const [localQueue, setLocalQueue] = useState<{ id: string; content: string; queuedAt: string }[]>(
    [],
  );
  const localQueueIdRef = useRef(0);
  /**
   * Whether the skill list is open, and how it was opened.
   *
   * `slash` came from typing `/` and tracks the token under the caret, so
   * choosing replaces what was typed. `button` came from the toolbar and has no
   * token, so choosing inserts at the caret. Null is closed.
   */
  const [skillMenu, setSkillMenu] = useState<'slash' | 'button' | null>(null);
  const [skillQuery, setSkillQuery] = useState('');
  const [skillIndex, setSkillIndex] = useState(0);
  /**
   * Whether the `@` file list is open, and what has been typed after the sigil.
   *
   * Mirrors the skill menu deliberately: both are modal moments inside the
   * textarea, and giving them different shapes would mean two different sets of
   * keyboard rules for the same gesture.
   */
  const [mentionOpen, setMentionOpen] = useState(false);
  const [mentionQuery, setMentionQuery] = useState('');
  const [mentionIndex, setMentionIndex] = useState(0);
  /**
   * Interrupting throws away work in progress, so it asks first.
   *
   * One piece of state for both entry points, the menu item and Escape in the
   * composer, because they stop the same turn and a second confirmation dialog
   * would be a second thing to keep in agreement.
   */
  const [confirmingInterrupt, setConfirmingInterrupt] = useState(false);
  /**
   * Whether the editor for the running prompt is open.
   *
   * Only a flag: the text is read from the transcript when the modal opens, so
   * clicking cannot capture a stale or empty value. Holding the text here
   * instead made `''` mean two different things, "no prompt found yet" and
   * "editing empty text", and a click a moment before the transcript settled
   * opened an empty editor.
   */
  const [editingPrompt, setEditingPrompt] = useState(false);
  /**
   * The held prompt being corrected, or null.
   *
   * Holds the text as well as the id, so the dialog opens on what was on screen
   * when Edit was clicked. Reading it live from `queued` instead would mean the
   * box could change under the user if the turn ended mid-edit and the entry
   * left the queue.
   */
  const [editingQueued, setEditingQueued] = useState<{ id: string; content: string } | null>(null);
  /** Whether the roomy modal editor is open. */
  const [expanded, setExpanded] = useState(false);
  /**
   * Put the keyboard on Interrupt as soon as the dialog opens.
   *
   * Escape is a keyboard gesture, so the hand is already off the mouse: asking
   * the user to reach for it to confirm undoes the point of the shortcut.
   * Focusing the confirm button makes the whole action Escape then Enter.
   *
   * Done here rather than in the shared ConfirmDialog because focusing the
   * destructive button by default is right for *this* dialog and wrong for the
   * library's others: Archive and Clear are reached by deliberate clicks, where
   * a primed Enter would be a trap. The button is found by its accessible name,
   * which is the same thing a screen reader and a test would use.
   */
  useEffect(() => {
    if (!confirmingInterrupt) return;
    // After paint: the dialog is portalled, so the button does not exist yet on
    // the tick the state changes.
    const frame = requestAnimationFrame(() => {
      const buttons = Array.from(document.querySelectorAll<HTMLButtonElement>('button'));
      buttons.find((button) => /^interrupt$/i.test(button.textContent?.trim() ?? ''))?.focus();
    });
    return () => cancelAnimationFrame(frame);
  }, [confirmingInterrupt]);
  // The side panel is a per-user preference, not per session: someone who wants
  // context and limits visible wants them visible for the next session too.
  const [panelPref, setPanelOpen] = usePanelPreference();
  const panelOpen = panelPref && !noPanel;
  // Open only when the user asks: the model list is 500 entries on this machine,
  // so it is fetched lazily rather than on every session open.
  const [choosingModel, setChoosingModel] = useState(false);
  const [modelFilter, setModelFilter] = useState('');
  // Pasted images being written to disk, and anything that went wrong doing it.
  const [uploading, setUploading] = useState(0);
  const [attachMenuOpen, setAttachMenuOpen] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const folderInputRef = useRef<HTMLInputElement>(null);

  /**
   * How tall the composer is, in pixels, when the user has set it themselves.
   *
   * Null means "however tall two rows are", which is the default and what
   * most messages need. Remembered per browser rather than per session: a
   * preference for a taller box is about how someone writes, not about which
   * conversation they are in.
   */
  const [composerHeight, setComposerHeight] = useState<number | null>(() => {
    if (typeof window === 'undefined') return null;
    const saved = window.localStorage.getItem(COMPOSER_HEIGHT_KEY);
    if (saved === null) return null;
    const parsed = Number.parseInt(saved, 10);
    return Number.isFinite(parsed) ? clampComposerHeight(parsed) : null;
  });
  /**
   * Images attached to the current draft, for a visible preview.
   *
   * The path alone in the textarea was easy to mistake for stray text, and gave
   * no confirmation that the right screenshot had landed. `url` is an object URL
   * for the local blob: the file lives outside the web root, so the browser
   * cannot fetch it back by path.
   */
  const [attachments, setAttachments] = useState<Array<{ path: string; url: string }>>([]);
  // The upload finishes asynchronously, so without a ref the handler would append
  // to whatever the draft was when the paste began, discarding anything typed since.

  const [pasteError, setPasteError] = useState<string | null>(null);
  /**
   * The last long paste that was attached as a file instead of typed in, kept
   * so it can be undone: "insert as text" puts it back in the box and drops the
   * attachment. Cleared when anything else happens to the attachments.
   */
  const [longPaste, setLongPaste] = useState<{ text: string; path: string; caret: number } | null>(null);
  // Prompts the user has sent that jcode has not yet echoed into a turn.
  const [optimistic, setOptimistic] = useState<Entry[]>([]);
  const optimisticSince = useRef(0);

  // Opening attaches a harness connection, which is what makes history and
  // streaming possible at all.
  const snapshot = useQuery({
    queryKey: ['session', sessionId, 'open'],
    queryFn: () => api.openSession(sessionId),
    staleTime: 30_000,
  });

  /**
   * History is authoritative. Protocol v1 cannot replay events, so this is
   * refetched rather than reconstructed whenever continuity is in doubt.
   *
   * `settledThrough` is the sequence of the last turn this history was fetched
   * for, and it is part of the key, so setting it both triggers the refetch and
   * records exactly what the result covers.
   *
   * Without it, a turn that ended was in *both* the refetched history and the
   * live event window, so every answer rendered twice. It starts at 0, because
   * the initial fetch races the events already in flight and can prove nothing
   * about them: under-claiming coverage is safe, over-claiming loses output.
   */
  const [settledThrough, setSettledThrough] = useState(0);
  const history = useQuery({
    queryKey: ['session', sessionId, 'history', rehydrateKey, settledThrough],
    queryFn: () => api.history(sessionId),
    enabled: snapshot.isSuccess,
  });

  // The transcript is derived, not accumulated.
  //
  // An earlier version kept a mutable entry list and tracked which sequence
  // numbers had been folded in. That bookkeeping was subtly wrong in both
  // directions: it either re-applied history over live events, or skipped events
  // that arrived while history was in flight. Deriving the transcript from
  // (history + every live event) on each render is idempotent, so neither
  // mistake is expressible.
  //
  // Cost: re-folding the event window per render. The window is bounded at 400
  // events and the reducer returns its input unchanged for anything that does
  // not affect the transcript, so this is cheap.
  const entries = useMemo(() => {
    const base = history.data ? entriesFromHistory(history.data.messages) : [];
    /**
     * Anything the fetched history already accounts for must not be folded in
     * again, or the turn it covers is rendered a second time.
     *
     * Errors are the exception, because no history contains them. A failure is
     * a live event and nothing else: jcode's history holds the conversation,
     * and Claude Code's transcript on disk holds only what the model wrote. An
     * error also *causes* the refetch, by settling the turn, so excluding it
     * here meant the card appeared for an instant and was then replaced by a
     * history that had never heard of it. A failed turn therefore left the
     * plain text on screen and no error at all: observed with a Claude Code
     * session on an unknown model.
     */
    const fresh = events.filter(
      (event) =>
        event.seq > settledThrough ||
        event.type === 'session.error' ||
        /*
         * Reasoning is kept for the same reason as errors: no history
         * contains it. jcode's history holds the conversation, and Codex's
         * rollout records a reasoning item whose content is encrypted and
         * whose text is empty -- so a refetch cannot restore what the model
         * summarised out loud during the turn.
         *
         * Without this the block appeared while the turn ran and vanished the
         * moment it completed, because completing is what triggers the
         * refetch. Observed against the real CLI at high reasoning effort:
         * session.reasoning_delta arrived on the socket, rendered, and was
         * then overwritten by a history that had never heard of it.
         */
        event.type === 'session.reasoning_delta' ||
        event.type === 'session.reasoning_done',
    );

    if (!optimistic.length) return orderReasoningBeforeAnswers(fresh.reduce(applyEvent, base));

    // The prompt goes where it was actually sent, not on the end.
    //
    // Appending it after every live event put the user's message *below* the
    // reply it triggered, so a streaming answer pushed the question underneath
    // itself. `optimisticSince` records the event sequence at the moment of
    // sending, which is exactly the seam to insert at.
    const before = fresh.filter((event) => event.seq <= optimisticSince.current);
    const after = fresh.filter((event) => event.seq > optimisticSince.current);
    const withPrompt = [...before.reduce(applyEvent, base), ...optimistic];
    return orderReasoningBeforeAnswers(after.reduce(applyEvent, withPrompt));
  }, [history.data, events, optimistic, settledThrough]);

  /**
   * Retire an optimistic prompt only once history really carries it.
   *
   * This used to drop it on `session.turn_started`, on the theory that "the real
   * transcript carries it" from then on. It does not. The transcript is
   * (history + live events): history was fetched when the session opened, before
   * the prompt existed, and the live event stream carries assistant output but
   * never echoes the user's own message. So the prompt appeared for the ~30ms
   * until jcode accepted it and then vanished for the whole turn, which is
   * exactly the "my prompt is not showing up" report.
   *
   * Matching on content rather than on an id, because the optimistic entry is
   * client-invented and jcode assigns it nothing to match against.
   */
  useEffect(() => {
    if (!optimistic.length || !history.data) return;
    const persisted = new Set(
      history.data.messages
        .filter((message) => message.role === 'user')
        .map((message) => message.content.trim()),
    );
    const pending = optimistic.filter((entry) => !persisted.has(entry.text.trim()));
    if (pending.length !== optimistic.length) setOptimistic(pending);
  }, [history.data, optimistic]);

  /**
   * Refetch history when a turn ends, so the prompt above can be retired.
   *
   * Protocol v1 cannot replay events, and the user's own message is not in the
   * event stream at all, so a refetch is the only way the transcript ever learns
   * what was sent. Advancing the watermark is what performs the refetch, and it
   * simultaneously marks those events as now covered by history, so the turn is
   * not rendered twice. Once per completed turn, not per event.
   *
   * A compaction counts as a settling event for the same reason: jcode has just
   * rewritten the transcript into a summary, so what is on screen is now a
   * description of messages the server no longer holds.
   */
  // A brief confirmation after Compact finishes, and the trigger for
  // refreshing state that lives outside the transcript. Declared ahead of
  // the effect below, which sets it: a compaction changes the session's own
  // token/context numbers, which live in the "open" snapshot query rather
  // than in history, so without also invalidating that query Compact
  // silently updated the transcript but left the DETAILS rail's Context
  // figure and the sidebar's byte count showing the pre-compaction values
  // until something else happened to touch this session. The button itself
  // read "Compact" again the instant the request was accepted, well before
  // the summary had arrived, so there was no visible difference between
  // "still summarising" and "nothing happened" either; this fades after a
  // few seconds rather than staying up as a permanent state, since by then
  // the shorter transcript is its own evidence.
  const [compactSucceeded, setCompactSucceeded] = useState(false);
  useEffect(() => {
    if (!compactSucceeded) return;
    const timer = window.setTimeout(() => setCompactSucceeded(false), 4000);
    return () => window.clearTimeout(timer);
  }, [compactSucceeded]);

  // Whether a compaction is in progress, from the moment the request is
  // accepted until `session.compacted` (or `session.error`, if it fails)
  // actually arrives. Declared alongside `compactSucceeded` and ahead of the
  // effect that clears both, since that effect and the mutation below both
  // need it in scope.
  const [compactInFlight, setCompactInFlight] = useState(false);
  // Set when jcode refuses the request outright (a 409, most often: too
  // little context yet to be worth compacting), which the request-scoped
  // mutation's own onError sees directly, unlike a request that was
  // accepted and then failed mid-turn.
  const [compactError, setCompactError] = useState<string | null>(null);
  // "Compact when this turn is done": asked for while the session is working (jcode refuses to compact mid-turn),
  // and sent the moment it stops. The button stays clickable meanwhile instead of going dead.
  const [compactWhenDone, setCompactWhenDone] = useState(false);
  // A compaction whose "done" event never arrived (a dropped event, a restart) must not leave the button on
  // "Compacting…" for ever. After two minutes it lets go and says so.
  useEffect(() => {
    if (!compactInFlight) return;
    const timer = window.setTimeout(() => {
      setCompactInFlight(false);
      setCompactError('Compact did not report back. If the context is still high, try again.');
    }, 120_000);
    return () => window.clearTimeout(timer);
  }, [compactInFlight]);
  useEffect(() => {
    if (!compactError) return;
    // Long enough to read in the banner, where the reason is the whole message.
    const timer = window.setTimeout(() => setCompactError(null), 20000);
    return () => window.clearTimeout(timer);
  }, [compactError]);

  useEffect(() => {
    const settled = events.filter(
      (event) =>
        (event.type === 'session.turn_completed' ||
          event.type === 'session.error' ||
          event.type === 'session.compacted') &&
        event.seq > settledThrough,
    );
    if (settled.length === 0) return;
    setSettledThrough(settled[settled.length - 1].seq);
    if (settled.some((event) => event.type === 'session.compacted')) {
      queryClient.invalidateQueries({ queryKey: ['session', sessionId, 'open'] });
      queryClient.invalidateQueries({ queryKey: ['sessions'] });
      setCompactSucceeded(true);
      setCompactInFlight(false);
    } else if (settled.some((event) => event.type === 'session.error')) {
      // A compaction that failed still needs the button to stop reading
      // "Compacting…" forever. `session.error` already fires for other
      // failures too, but a false clear here just means the button becomes
      // clickable a beat early on an unrelated error, not a stuck spinner.
      setCompactInFlight(false);
    }
  }, [events, settledThrough, queryClient, sessionId]);

  // Clear per-session state when the session changes or history is rehydrated.
  // The watermark resets too: sequences are per stream, so one carried across a
  // rehydrate would silently discard events belonging to the new history.
  useEffect(() => {
    setOptimistic([]);
    setSettledThrough(0);
    setAttachments((current) => {
      for (const item of current) releasePreview(item.url);
      return [];
    });
  }, [sessionId, rehydrateKey]);

  /**
   * Refetch the snapshot on the same trigger that rehydrates history.
   *
   * `live.state` (below) is seeded from `snap.state` and then only ever moves
   * forward from events this connection actually sees. A dropped WebSocket
   * frame, or a socket that reconnects mid-turn, means the one event that
   * would have moved it never arrives, and nothing here ever asks jcode
   * again: `snapshot`'s query has a 30s staleTime and nothing else
   * invalidates it. The result was exactly what was reported: the header and
   * composer stuck on a stale IDLE/COMPLETED reading while the sidebar (which
   * polls `list_sessions` independently) correctly showed RUNNING, and the
   * working animation never appeared because `workingNow` never saw a
   * RUNNING state to begin with.
   *
   * `rehydrateKey` already exists for exactly this class of problem
   * ("something was missed, get the truth again"); the omission was that it
   * only refetched history and not the state that drives the header.
   * Skipped on the very first render (rehydrateKey unchanged from mount)
   * since `snapshot`'s own initial fetch already covers that case.
   */
  const mountedRehydrateKey = useRef(rehydrateKey);
  useEffect(() => {
    if (rehydrateKey === mountedRehydrateKey.current) return;
    mountedRehydrateKey.current = rehydrateKey;
    void snapshot.refetch();
    // snapshot.refetch is stable per react-query's own contract, and
    // including the whole snapshot object here would refetch on every one of
    // its own updates rather than only on a real rehydrate signal.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rehydrateKey]);

  const send = useMutation({
    mutationFn: (content: string) => api.sendMessage(sessionId, content),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['sessions'] });
    },
  });

  const interrupt = useMutation({
    mutationFn: () => api.interrupt(sessionId),
  });

  /*
   * The assistant here knows the session: its name, folder, state, and the
   * tail of the conversation (the newest turns are what "what is it doing"
   * and "summarise" are about). It can put a message in the box for you to
   * send, or send one after you approve it.
   */
  const snapForAssistant = useRef<typeof snapshot.data | undefined>(undefined);
  snapForAssistant.current = snapshot.data;
  useAssistantProvider({
    id: `session:${sessionId}`,
    focus: () => snapForAssistant.current?.title || undefined,
    page: `Session: ${snapshot.data?.title || sessionId}`,
    suggestions: ['What is this agent doing right now?', 'Summarise this session so far', 'What should I ask it next?'],
    context: () => ({
      sessionId,
      title: snapForAssistant.current?.title,
      folder: snapForAssistant.current?.workingDir,
      runtime: snapForAssistant.current?.runtime,
      model: snapForAssistant.current?.model,
      state: snapForAssistant.current?.state,
      recent: entries
        .filter((e) => e.kind === 'user' || e.kind === 'assistant' || e.kind === 'error')
        .slice(-14)
        .map((e) => ({ who: e.kind, text: e.text.slice(0, 1500) })),
    }),
    actions: [
      {
        type: 'session.draft',
        description: 'Put a message in this session\'s message box, for the user to edit and send',
        params: { text: 'the message' },
        confirm: false,
        run: async (p) => {
          setDraft(String(p.text ?? ''));
          return 'Put in the message box';
        },
      },
      // The server tool (MCP Phase 0); the same one an agent would call.
      toolAction({
        type: 'session.send',
        tool: 'session_send',
        description: 'Send a message to this agent now (after the user approves the text)',
        params: { text: 'the message' },
        args: (p) => {
          const text = String(p.text ?? '').trim();
          if (!text) throw new Error('The message is empty.');
          return { session_id: sessionId, text };
        },
        after: () => void queryClient.invalidateQueries({ queryKey: ['sessions'] }),
      }),
    ],
  });

  /**
   * Delete or force-push one queued message.
   *
   * `session.message_dequeued` is the authoritative removal signal, but a
   * mutation's own success is often the first thing to arrive: the request
   * already round-tripped by the time this resolves, while the event still
   * has to travel over the WebSocket. Removing here too, rather than waiting
   * on the event, is what keeps a click from looking like it did nothing for
   * however long that second hop takes. `queued`'s memo already treats a
   * dequeue event as authoritative, so if it does arrive this is simply
   * redundant, not in conflict with it.
   */
  const [locallyDequeuedIds, setLocallyDequeuedIds] = useState<Set<string>>(new Set());
  const deleteQueued = useMutation({
    mutationFn: (id: string) => api.deleteQueuedMessage(sessionId, id),
    onMutate: (id) => {
      setQueuePendingIds((current) => new Set(current).add(id));
    },
    onSuccess: (_result, id) => {
      setLocallyDequeuedIds((current) => new Set(current).add(id));
    },
    onSettled: (_result, _error, id) => {
      setQueuePendingIds((current) => {
        const next = new Set(current);
        next.delete(id);
        return next;
      });
    },
  });
  const forcePushQueued = useMutation({
    mutationFn: (id: string) => api.forcePushQueuedMessage(sessionId, id),
    onMutate: (id) => {
      setQueuePendingIds((current) => new Set(current).add(id));
    },
    onSuccess: (_result, id) => {
      setLocallyDequeuedIds((current) => new Set(current).add(id));
    },
    onSettled: (_result, _error, id) => {
      setQueuePendingIds((current) => {
        const next = new Set(current);
        next.delete(id);
        return next;
      });
    },
  });

  /**
   * Correct a held prompt before it sends.
   *
   * The new text is applied locally on success for the same reason the two
   * mutations above remove locally: the request has already round-tripped by
   * the time this resolves, while `session.message_edited` still has to come
   * back over the WebSocket, and a correction that visibly lags the dialog
   * closing looks like it failed. The memo treats the event as authoritative,
   * so this is redundant once it arrives rather than in conflict with it.
   */
  const [locallyEdited, setLocallyEdited] = useState<Map<string, string>>(new Map());
  const editQueued = useMutation({
    mutationFn: ({ id, content }: { id: string; content: string }) =>
      api.editQueuedMessage(sessionId, id, content),
    onMutate: ({ id }) => {
      setQueuePendingIds((current) => new Set(current).add(id));
    },
    onSuccess: (_result, { id, content }) => {
      setLocallyEdited((current) => new Map(current).set(id, content));
    },
    onSettled: (_result, _error, { id }) => {
      setQueuePendingIds((current) => {
        const next = new Set(current);
        next.delete(id);
        return next;
      });
    },
  });

  /**
   * Steer: redirect a running agent without throwing away the turn.
   *
   * Interrupt stops the work; steering keeps it going with new instructions,
   * which is what a developer usually wants when they see the agent heading the
   * wrong way. Both are offered because they are genuinely different actions.
   */
  const steer = useMutation({
    mutationFn: (content: string) => api.steer(sessionId, content),
    onSuccess: () => clearDraft(),
  });

  /**
   * Replace the prompt the agent is working on right now.
   *
   * The common mistake is not a wrong instruction but an incomplete one:
   * you press Enter, read it back, and see the missing detail while the agent
   * is already off. Until now the only recourse was interrupt, then retype the
   * whole thing from memory, because interrupting clears what you sent.
   *
   * So this is one action: stop the turn, put the original text in the
   * composer already edited, and send it. Interrupt has to land before the
   * send, or jcode refuses the message as "already processing", which is why
   * these are sequenced rather than fired together.
   *
   * Deliberately not Steer. Steering *adds* a correction to a turn that keeps
   * its original instruction and its work so far; this discards both and starts
   * again from a better prompt. Offering one as the other would quietly do the
   * wrong thing to the conversation.
   */
  const resend = useMutation({
    mutationFn: async (content: string) => {
      await api.interrupt(sessionId);
      // The turn is cancelled, but jcode reports its own state through events,
      // so a send immediately afterwards can still race the cancellation. A
      // short settle is cheaper than a refused message the user has to retry.
      await new Promise((resolve) => setTimeout(resolve, 400));
      return api.sendMessage(sessionId, content);
    },
    onSuccess: (_data, content) => {
      optimisticSince.current = events.length ? events[events.length - 1].seq : 0;
      setOptimistic((current) => appendUserMessage(current, content));
      queryClient.invalidateQueries({ queryKey: ['session', sessionId, 'history'] });
    },
  });

  /**
   * The skills this session can run.
   *
   * Fetched once the picker is first opened rather than on every session open,
   * and then kept: the list comes from files that rarely change within a
   * sitting, and re-reading it on every `/` would put a network round trip in
   * front of a keystroke.
   */
  const skills = useQuery({
    queryKey: ['session', sessionId, 'skills'],
    queryFn: () => api.skills(sessionId),
    enabled: skillMenu !== null,
    staleTime: 5 * 60_000,
  });
  // Your prompt templates (S4), in the same / list, first.
  const templates = useQuery({ queryKey: ['templates'], queryFn: api.templates, enabled: skillMenu !== null, staleTime: 60_000 });
  const [filling, setFilling] = useState<{ template: import('../lib/api').Template; values: Record<string, string> } | null>(null);

  const models = useQuery({
    queryKey: ['session', sessionId, 'models'],
    queryFn: () => api.models(sessionId),
    enabled: choosingModel,
    staleTime: 5 * 60_000,
  });

  const setModel = useMutation({
    mutationFn: (model: string) => api.setModel(sessionId, model),
    onSuccess: (snap) => {
      setChoosingModel(false);
      setModelFilter('');
      queryClient.setQueryData(['session', sessionId, 'open'], snap);
      queryClient.invalidateQueries({ queryKey: ['sessions'] });
    },
  });

  // Renaming and archiving both change what the sidebar should show, so the
  // session list is invalidated as well as this session's snapshot.
  const refreshSessionViews = () => {
    queryClient.invalidateQueries({ queryKey: ['sessions'] });
    queryClient.invalidateQueries({ queryKey: ['session', sessionId, 'open'] });
    // Archived sessions' tasks leave the Tasks lists and badge.
    queryClient.invalidateQueries({ queryKey: ['tasks'] });
  };

  /**
   * Fork: copy the session and open the copy in a pinned tab (S1). jcode
   * copies the whole session as last saved, so this works mid-turn too.
   */
  const fork = useMutation({
    mutationFn: () => api.fork(sessionId),
    onSuccess: async (result) => {
      // Refetched before the tab opens, so the tab shows "<name> (fork)"
      // straight away rather than the new session's bare id.
      await queryClient.refetchQueries({ queryKey: ['sessions'], type: 'active' });
      onForked?.(result.sessionId);
    },
  });

  const rename = useMutation({
    mutationFn: (title: string) => api.rename(sessionId, title),
    onSuccess: () => {
      setRenaming(false);
      refreshSessionViews();
    },
  });

  /**
   * Compact: ask jcode to summarise the transcript so far.
   *
   * Acceptance only. The summary arrives as a `session.compacted` event and the
   * transcript is refetched when it does, so nothing is invalidated here: doing
   * so would refetch a history that has not changed yet.
   *
   * `compact.isPending` alone undersold how long this takes: it covers only
   * the request being accepted, which is near-instant, while the actual
   * summarisation runs as a background turn that can take a while on a long
   * transcript. The button read "Compact" again seconds into a summary that
   * was still running, with no way to tell "done" from "did nothing".
   * `compactInFlight` (declared above, alongside `compactSucceeded`) stays
   * true across that whole span, set here on request and cleared by the
   * event-watching effect only when `session.compacted` or `session.error`
   * actually arrives for this session.
   */
  const compact = useMutation({
    mutationFn: () => api.compact(sessionId),
    onMutate: () => {
      setCompactError(null);
      setCompactInFlight(true);
    },
    onError: (error) => {
      setCompactInFlight(false);
      // jcode itself refuses to compact for reasons the button gives no way
      // to predict (too little context yet, mid-turn, etc.), and the request
      // was rejected outright rather than settling as a session.compacted or
      // session.error event, so the usual event-watching effect never runs.
      // Without this the button just silently reverted to "Compact" with no
      // sign anything had been tried, which read as the click doing nothing.
      setCompactError(
        error instanceof ApiError ? error.message : 'Compact failed. Try again in a moment.',
      );
    },
  });

  /**
   * Clear: discard the transcript, keep the session.
   *
   * The history query is the source of truth for what is on screen, so it is
   * invalidated rather than the entries being cleared locally: showing an empty
   * pane before jcode has confirmed would be a claim we cannot back.
   */
  const clear = useMutation({
    mutationFn: () => api.clear(sessionId),
    onSuccess: () => {
      setConfirmingClear(false);
      setOptimistic([]);
      queryClient.invalidateQueries({ queryKey: ['session', sessionId, 'history'] });
      // `refreshSessionViews`, not just the sidebar list: clearing empties the
      // transcript, which changes this session's own Context/token figures in
      // the DETAILS rail too. That query was left stale here the same way
      // Compact's was, showing pre-clear numbers until something else
      // happened to touch the session.
      refreshSessionViews();
    },
  });

  const archive = useMutation({
    mutationFn: () => api.archive(sessionId),
    onSuccess: () => {
      setConfirmingArchive(false);
      refreshSessionViews();
      onArchived?.(sessionId);
    },
  });

  const restore = useMutation({
    mutationFn: () => api.restore(sessionId),
    onSuccess: refreshSessionViews,
  });

  const forceOpen = useMutation({
    mutationFn: () => api.forceOpenSession(sessionId),
    onSuccess: (snap) => {
      queryClient.setQueryData(['session', sessionId, 'open'], snap);
      queryClient.invalidateQueries({ queryKey: ['session', sessionId, 'history'] });
      queryClient.invalidateQueries({ queryKey: ['sessions'] });
    },
  });

  /**
   * The session exists but has not run a turn yet.
   *
   * jcode does not persist or attach a session until it holds content, so one
   * created without a first prompt cannot be opened: the backend reports
   * SESSION_NOT_STARTED rather than "not found", because the two need different
   * answers. This is not an error state to report; it is a session waiting for
   * its first message.
   *
   * Deliberately not a separate screen. An earlier attempt rendered its own
   * minimal composer, which quietly lost everything the real one carries: image
   * paste, drag-and-drop, prompt history. The pane stays whole and only the
   * transcript changes.
   */
  const notStarted =
    snapshot.isError && (snapshot.error as ApiError | undefined)?.code === 'SESSION_NOT_STARTED';

  const snap: SessionSnapshot | undefined = snapshot.data;

  /**
   * Prompts jcode refused mid-turn and the Manager is holding, oldest first.
   *
   * Seeded from the snapshot (what was already queued when this pane opened
   * or last refetched) and then kept current by the same two live events the
   * backend emits for every change: `session.message_queued` adds one,
   * `session.message_dequeued` removes one, whether it left because it was
   * sent, force-pushed, or deleted. Deriving from the event log rather than
   * only trusting `snap.queued` is what keeps this right between snapshot
   * refetches: a snapshot fetched a second ago is already stale the instant
   * the next queue event arrives.
   */
  const queued = useMemo(() => {
    const seed = snap?.queued ?? [];
    const byId = new Map(seed.map((message) => [message.id, message]));
    for (const evt of events) {
      if (evt.type === 'session.message_queued') {
        const id = str(evt.payload, 'id');
        const content = str(evt.payload, 'content');
        // Older events (or a jcode version that predates the richer
        // payload) may carry no id: nothing here can target that entry for
        // delete or force-push, so it is not added to a list whose whole
        // point is per-row actions. It still shows in the transcript as the
        // notice it always was.
        if (id) byId.set(id, { id, content, queuedAt: evt.timestamp });
      } else if (evt.type === 'session.message_dequeued') {
        const id = str(evt.payload, 'id');
        if (id) byId.delete(id);
      } else if (evt.type === 'session.message_edited') {
        // A rewrite in place: the entry keeps its id and its position, only the
        // text changes. Ignored if the entry is already gone, so a correction
        // that raced the turn ending cannot resurrect a prompt that was sent.
        const id = str(evt.payload, 'id');
        const content = str(evt.payload, 'content');
        const existing = id ? byId.get(id) : undefined;
        if (existing && content) byId.set(id, { ...existing, content });
      }
    }
    // A mutation's own success can arrive before the dequeue event does; see
    // the comment on `locallyDequeuedIds` above deleteQueued/forcePushQueued.
    for (const id of locallyDequeuedIds) byId.delete(id);
    // Same for an edit that has not been echoed back yet.
    for (const [id, content] of locallyEdited) {
      const existing = byId.get(id);
      if (existing) byId.set(id, { ...existing, content });
    }
    // Messages this client is holding back itself come after anything jcode
    // has already refused: those were sent and bounced before this one was
    // even typed, so they are further along and should still send first.
    return [...byId.values(), ...localQueue];
  }, [snap?.queued, events, locallyDequeuedIds, locallyEdited, localQueue]);

  /**
   * A session held open in another jcode window resolves the moment that
   * window closes it, not because of anything the user does here. Making
   * them click Retry over and over for that is busywork the app can do
   * itself.
   *
   * Deliberately not react-query's built-in `retry`: that option retries
   * every failure, including ones a retry can never fix (a missing session,
   * a dead server), and gives no way to show *why* it is retrying. This is
   * scoped to the one error code where "try again shortly" is actually
   * true, with a visible attempt count so the wait is not silent.
   *
   * The backoff grows (3s, 4s, 5s, capped at 10s) rather than hammering the
   * harness once a second: the other window usually stays open for minutes,
   * not seconds, so early attempts are cheap to space out and late ones stay
   * bounded.
   */
  const inUse =
    snapshot.isError && (snapshot.error as ApiError | undefined)?.code === 'SESSION_IN_USE';
  const [inUseRetryCount, setInUseRetryCount] = useState(0);
  useEffect(() => {
    if (!inUse) {
      setInUseRetryCount(0);
      return;
    }
    const delayMs = Math.min(3000 + inUseRetryCount * 1000, 10000);
    const timer = window.setTimeout(() => {
      setInUseRetryCount((count) => count + 1);
      void snapshot.refetch();
    }, delayMs);
    return () => window.clearTimeout(timer);
    // snapshot.refetch is stable per react-query's own contract; including
    // the whole snapshot object here would reset the timer on every poll.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [inUse, inUseRetryCount]);

  useEffect(() => {
    if (focusRequest <= 0 || snapshot.isLoading || (snapshot.isError && !notStarted)) return;
    composerRef.current?.focus();
  }, [focusRequest, snapshot.isLoading, snapshot.isError, notStarted]);

  /**
   * Terms from this session, used to bias speech recognition.
   *
   * Recomputed only when the session's own identity changes: it is prior
   * context for the engine, not something that should churn per keystroke.
   */
  const speechVocabulary = useMemo(
    () =>
      buildSpeechVocabulary({
        title: snap?.title,
        project: snap?.workingDir,
        // Read from storage rather than the history hook, whose entries are a
        // ref and would not trigger a recompute anyway.
        recentPrompts: readHistory(sessionId),
      }),
    [snap?.title, snap?.workingDir, sessionId],
  );

  // True once anything in the current draft came from speech, so the message
  // can be framed for the agent when it is sent. Cleared with the draft.
  const dictatedRef = useRef(false);

  /**
   * The double-space dictation gesture.
   *
   * Two quick spaces on an empty composer start recording; one space stops it
   * and leaves the transcript in the composer to review and send. Reaching for
   * the mouse to say something out loud defeats the point of talking instead
   * of typing.
   *
   * Only on an empty composer, which is the whole safety of it. Plenty of
   * people type two spaces after a full stop, and stealing that keystroke
   * mid-sentence would corrupt prose as it was being written. Empty means
   * there is no sentence to corrupt, and the mic button still covers speaking
   * after typing.
   */
  const lastSpaceAtRef = useRef(0);
  const DOUBLE_SPACE_MS = 400;

  const dictation = useDictation(
    useCallback(
      (text: string) => {
        // draftRef, not draft: this callback is captured by the recorder and
        // would otherwise append to whatever the draft was when recording began.
        const current = draftRef.current.trimEnd();
        setDraft(current ? `${current} ${text}` : text);
        dictatedRef.current = true;
        composerRef.current?.focus();
      },
      [setDraft],
    ),
    speechVocabulary,
  );

  /**
   * Dictation appends to the draft rather than replacing it, so speaking after
   * typing extends the sentence instead of destroying it, and the caret is left
   * in the composer ready to keep editing.
   */

  // The harness leaves working_dir empty in the attach reply, and a session
  // often has no title, so the header falls back to what the list already knows.
  // The list also carries write-recency state that can be fresher than the attach
  // snapshot when the socket missed the turn start.
  const listed = queryClient
    .getQueriesData<{ items?: SessionSummary[] }>({ queryKey: ['sessions'] })
    .flatMap(([, data]) => data?.items ?? [])
    .find((item) => item.sessionId === sessionId);

  // The snapshot is a point-in-time answer from the attach reply. Live state
  // arrives as events, so reading state straight off the snapshot left the header
  // showing "Idle" for the entire time a turn was streaming: the user sent a
  // prompt and saw no sign anything was happening.
  //
  // Only the state is tracked. The tool the agent is currently running used to
  // be shown as a strip under the header, but it is already visible in the
  // transcript as it happens, so the strip repeated it a line above itself and
  // flickered on every tool call.
  const live = useMemo(() => {
    let state = snap?.state;
    let stateSource = snap?.stateSource;
    if (listed?.state === 'RUNNING' && state !== 'RUNNING') {
      state = 'RUNNING';
      stateSource = listed.stateSource;
    } else if (!state && listed?.state) {
      state = listed.state;
      stateSource = listed.stateSource;
    }
    // Whether a turn was *observed* to start, rather than deduced. The list
    // marks a session RUNNING when jcode wrote to it in the last ninety
    // seconds, which is the only evidence available there but is still a guess.
    let turnObserved = false;
    for (const event of events) {
      switch (event.type) {
        case 'session.turn_started':
          state = 'RUNNING';
          turnObserved = true;
          break;
        case 'session.turn_completed':
          state = 'IDLE';
          turnObserved = false;
          break;
        case 'session.status_changed': {
          const next = (event.payload as { state?: SessionState } | undefined)?.state;
          if (next) {
            state = next;
            if (next !== 'RUNNING') turnObserved = false;
          }
          break;
        }
        default:
          break;
      }
    }

    /*
     * The list can also end a turn, not only start one.
     *
     * Everything above builds the state up from events, which works while
     * frames keep arriving and fails completely when they stop. The reported
     * session sat RUNNING for twelve hours because its last frame was a failed
     * tool call and `turn_done` never came; the server now retires that state
     * once the connection has gone quiet, but the correction had nowhere to
     * land here. The list could raise this page to RUNNING and never lower it.
     *
     * The asymmetry is the bug. The absence of an event is not itself an event,
     * so nothing will ever arrive on this socket to say a turn ended; only the
     * side watching for silence can know, and that is the server. When it says
     * a session is not running, that is a later and better-informed answer than
     * any frame in this buffer, so it wins.
     *
     * Scoped to the case where the list has actually looked: `watched` means a
     * watcher is attached and its snapshot fed the listing. An unwatched row
     * carries the write-recency guess, which is exactly the weaker evidence the
     * raise above exists to promote, and letting it lower the state would put
     * the old "running session shows as idle" bug back.
     */
    if (state === 'RUNNING' && listed?.watched && listed.state !== 'RUNNING') {
      state = listed.state;
      stateSource = listed.stateSource;
      turnObserved = false;
    }

    return { state: state ?? 'UNKNOWN', stateSource, turnObserved };
  }, [events, listed?.state, listed?.stateSource, listed?.watched, snap?.state, snap?.stateSource]);

  const running = live.state === 'RUNNING';
  // The turn has ended and a compact was waiting for it: send it now.
  useEffect(() => {
    if (compactWhenDone && !running && !compactInFlight) {
      setCompactWhenDone(false);
      compact.mutate();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [compactWhenDone, running, compactInFlight]);

  /**
   * Whether this session is working *now*, as opposed to recently.
   *
   * The progress line has to be stricter than the state badge. A badge that
   * says "Running (inferred)" is honest, because it is labelled as a deduction;
   * a line that says "Thinking… 240s" is not, because it claims to be watching
   * something happen. An inferred RUNNING only means jcode touched the session
   * within the last ninety seconds, which is also true just after a turn ends,
   * so on opening a recently-used session the counter ran with nothing behind
   * it.
   *
   * So: either we saw the turn start on this connection, the server observed
   * the state itself, or the sidebar list still says this session is the active
   * running one. The last case stays labelled as inferred in the header, but the
   * detail pane must not contradict the row that selected it.
   */
  const petKind = usePet();
  const workingNow =
    running &&
    (live.turnObserved || live.stateSource === 'OBSERVED' || listed?.state === 'RUNNING');

  // A changing word plus elapsed seconds, so the wait before the first token
  // reads as "still going" rather than "nothing happened".
  const working = useWorkingLabel(workingNow);

  // Archived state comes from the list, since the attach reply does not carry it.
  const archived = Boolean(listed?.archived);

  const workingDir = snap?.workingDir || listed?.workingDir || '';
  // A name given in the Manager wins, as in the sidebar (sessionLabel): for
  // Terminal, Claude Code and Codex it is the only rename there is (T5).
  const displayTitle =
    listed?.displayName || snap?.title || listed?.title || listed?.project || sessionId;

  /**
   * Take files into the draft, from a paste or a drop.
   *
   * Returns true when it consumed the event, so plain text still pastes normally.
   * Each file is written beside the session and its path is appended to the
   * draft, because the harness has no way to receive the bytes themselves.
   *
   * Not filtered to images. Paste is filtered by its caller, where a screenshot
   * is the whole point; a drop is how someone hands the agent a log or a source
   * file, and dropping `main.go` used to do nothing whatsoever.
   */
  const handlePastedFiles = (files: File[], onSaved?: (path: string) => void): boolean => {
    if (files.length === 0) return false;

    for (const file of files) {
      setUploading((count) => count + 1);
      const reader = new FileReader();
      reader.onerror = () => {
        setUploading((count) => count - 1);
        setPasteError(`${file.name || 'That file'} could not be read.`);
      };
      reader.onload = async () => {
        try {
          const result = String(reader.result ?? '');
          // FileReader produces a data: URL; sending only the payload keeps the
          // request smaller, and the server tolerates either form.
          const comma = result.indexOf(',');
          const data = comma >= 0 ? result.slice(comma + 1) : result;
          const saved = await api.uploadImage(sessionId, data, file.type, file.name);
          /**
           * The path is held beside the draft, not typed into it.
           *
           * It used to be appended as a line of text, which put a 60-character
           * absolute path into a box meant for a sentence: two screenshots and
           * the message itself had scrolled out of view. It is appended to the
           * message at submit instead, so the agent receives exactly what it
           * did before while the composer stays legible.
           *
           * The preview is optional and always has been: the upload has already
           * succeeded here, so failing to make a blob URL must not turn a
           * working paste into an error. It is absent in jsdom and in some
           * embedded browsers, and only images get one at all.
           */
          const url = file.type.startsWith('image/') ? previewUrl(file) : null;
          setAttachments((current) => [...current, { path: saved.path, url: url ?? '' }]);
          setPasteError(null);
          onSaved?.(saved.path);
        } catch (error) {
          setPasteError((error as Error).message);
        } finally {
          setUploading((count) => count - 1);
        }
      };
    reader.readAsDataURL(file);
    }
    return true;
  };

  /**
   * Pull images out of a clipboard payload.
   *
   * `clipboardData.files` is not the whole story. Browsers also expose clipboard
   * contents through `items`, and for a screenshot copied from an application
   * (rather than a file copied in a file manager) some paths populate only
   * `items`. Reading both is what makes ⌘V work regardless of where the image
   * came from.
   *
   * Exported-shaped as a plain function so the logic is testable without a
   * synthetic React event.
   */
  const imagesFromClipboard = (clipboard: DataTransfer | null | undefined): File[] => {
    if (!clipboard) return [];
    const found = new Map<string, File>();
    for (const file of Array.from(clipboard.files ?? [])) {
      if (file.type.startsWith('image/')) found.set(`${file.name}:${file.size}`, file);
    }
    for (const item of Array.from(clipboard.items ?? [])) {
      if (item.kind !== 'file' || !item.type.startsWith('image/')) continue;
      const file = item.getAsFile();
      // Keyed by name and size so the same image reachable through both `files`
      // and `items` is uploaded once, not twice.
      if (file) found.set(`${file.name}:${file.size}`, file);
    }
    return Array.from(found.values());
  };

  /**
   * Every file in a drop, whatever its type.
   *
   * Separate from `imagesFromClipboard` rather than a flag on it, because the
   * two answer different questions. A paste has to be filtered: intercepting a
   * copied text file would break ⌘V. A drop has already said what it means, and
   * filtering it to images is what made dragging `main.go` onto the composer do
   * nothing at all.
   *
   * `items` is read as well as `files` for the same de-duplicating reason as
   * above, and a directory (`webkitGetAsEntry().isDirectory`) yields a null or
   * empty file, which the size guard drops rather than uploading as garbage.
   */
  const filesFromDrop = (transfer: DataTransfer | null | undefined): File[] => {
    if (!transfer) return [];
    const found = new Map<string, File>();
    for (const file of Array.from(transfer.files ?? [])) {
      if (file.size > 0) found.set(`${file.name}:${file.size}`, file);
    }
    for (const item of Array.from(transfer.items ?? [])) {
      if (item.kind !== 'file') continue;
      const file = item.getAsFile();
      if (file && file.size > 0) found.set(`${file.name}:${file.size}`, file);
    }
    return Array.from(found.values());
  };

  /**
   * Catch ⌘V anywhere on the page, not only inside the composer.
   *
   * The composer's own onPaste only fires when it already has focus, so taking a
   * screenshot and pressing ⌘V did nothing unless you first remembered to click
   * the text box. That is the whole reported problem: the feature worked, but
   * only along a path nobody takes.
   *
   * A text paste is left entirely alone, so typing and pasting code into any
   * other field still behaves normally. Images are the only thing intercepted,
   * and only when a session is open to attach them to.
   */
  const handlePasteRef = useRef<(files: File[]) => boolean>(() => false);
  const clipboardImagesRef = useRef(imagesFromClipboard);
  handlePasteRef.current = handlePastedFiles;
  clipboardImagesRef.current = imagesFromClipboard;

  useEffect(() => {
    const onPaste = (event: ClipboardEvent) => {
      const target = event.target as HTMLElement | null;
      // Another editable field owns this paste; do not steal it.
      if (
        target &&
        target.isContentEditable === false &&
        /^(INPUT)$/.test(target.tagName) &&
        (target as HTMLInputElement).type !== 'file'
      ) {
        return;
      }
      const images = clipboardImagesRef.current(event.clipboardData);
      if (images.length === 0) return;
      if (handlePasteRef.current(images)) event.preventDefault();
    };
    window.addEventListener('paste', onPaste);
    return () => window.removeEventListener('paste', onPaste);
  }, []);

  /**
   * Drag the top edge of the composer to make it taller.
   *
   * Pointer events rather than mouse events, so a trackpad, a touchscreen and
   * a stylus all work from one path. `setPointerCapture` is what keeps the
   * drag alive when the pointer outruns the 6px handle, which it always does.
   *
   * The height is written to state during the drag so the box follows the
   * pointer, and persisted only on release: writing to localStorage on every
   * pointermove would be dozens of synchronous writes per second for a value
   * nobody reads until the next page load.
   */
  const startComposerResize = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault();
    const startY = event.clientY;
    const startHeight = composerRef.current?.getBoundingClientRect().height ?? COMPOSER_MIN_HEIGHT;
    const handle = event.currentTarget;
    handle.setPointerCapture(event.pointerId);

    let latest = clampComposerHeight(startHeight);

    const onMove = (move: PointerEvent) => {
      // Upwards is taller: the composer is anchored to the bottom of the
      // window, so its top edge is the one that moves.
      latest = clampComposerHeight(startHeight + (startY - move.clientY));
      setComposerHeight(latest);
    };
    const onUp = () => {
      handle.releasePointerCapture(event.pointerId);
      handle.removeEventListener('pointermove', onMove);
      handle.removeEventListener('pointerup', onUp);
      handle.removeEventListener('pointercancel', onUp);
      try {
        window.localStorage.setItem(COMPOSER_HEIGHT_KEY, String(latest));
      } catch {
        // A full or blocked storage quota must not break resizing. The height
        // still applies for this page; it simply will not be remembered.
      }
    };

    handle.addEventListener('pointermove', onMove);
    handle.addEventListener('pointerup', onUp);
    handle.addEventListener('pointercancel', onUp);
  };

  /**
   * The skills to show, ranked against whatever has been typed after the slash.
   *
   * The button entry point ranks against nothing, because there is no token to
   * filter by: it is a browse, not a search.
   */
  const visibleSkills = useMemo(() => {
    const all = [...(templates.data?.items ?? []).map(templateAsSkill), ...(skills.data?.items ?? [])];
    return skillMenu === 'slash' ? filterSkills(all, skillQuery) : all;
  }, [skills.data, templates.data, skillMenu, skillQuery]);

  /**
   * The files to show for an `@` mention.
   *
   * Fetched per query rather than once, because a project holds far more files
   * than a picker should keep in memory, and the walk that ranks them lives on
   * the server. `keepPreviousData` is what stops the list flashing empty
   * between keystrokes, and the local filter re-ranks the previous answer while
   * the next one is still in flight.
   */
  const files = useQuery({
    queryKey: ['session', sessionId, 'files', mentionQuery],
    queryFn: () => api.files(sessionId, mentionQuery),
    enabled: mentionOpen,
    placeholderData: (previous) => previous,
    staleTime: 15_000,
  });

  const visibleFiles = useMemo(
    () => filterFiles(files.data?.items ?? [], mentionQuery),
    [files.data, mentionQuery],
  );

  const closeMentionMenu = () => {
    setMentionOpen(false);
    setMentionQuery('');
    setMentionIndex(0);
  };

  /**
   * Escape stops the running turn, the way Ctrl-C does in a terminal.
   *
   * On the window rather than on the textarea, because the key is pressed by
   * reflex from wherever the eye happens to be: reading the transcript, having
   * just clicked a tool call, anywhere. Bound to the composer alone it worked
   * only while the caret was in the box, which is precisely when the user is
   * typing rather than watching the agent run away with something.
   *
   * Everything nearer gets Escape first. An open picker, dialog, popover, or
   * rename field is the thing in front of the user, and stopping the agent
   * because someone dismissed a menu would be a startling amount of damage from
   * one key. Those handlers either close on their own Escape or are checked
   * here before this acts.
   *
   * It asks rather than acts. An interrupt throws away work in progress, and a
   * reflex keypress must not be able to do that on its own.
   */
  const escapeStateRef = useRef({ running, pending: false, blocked: false });
  escapeStateRef.current = {
    running,
    pending: interrupt.isPending,
    // Anything modal owns Escape while it is showing.
    blocked:
      confirmingInterrupt ||
      confirmingArchive ||
      confirmingClear ||
      renaming ||
      choosingModel ||
      queuePanelOpen ||
      skillMenu !== null ||
      mentionOpen,
  };

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return;
      const { running: isRunning, pending, blocked } = escapeStateRef.current;
      if (!isRunning || pending || blocked) return;
      /**
       * A dialog closing on this very keypress still counts as blocking.
       *
       * The confirm dialog answers Escape by closing itself, and it does so
       * without marking the event handled. This listener then saw a plain
       * Escape with `blocked` already false and immediately re-offered the
       * question, so dismissing it with the keyboard looked like it did
       * nothing. Observed in a real browser; jsdom clicked the button instead
       * and never hit it.
       */
      if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return;
      // Another editable field is mid-edit; Escape there means "abandon this
      // input", not "stop the agent".
      const target = event.target as HTMLElement | null;
      if (target && target !== composerRef.current) {
        if (target.isContentEditable) return;
        if (/^(INPUT|SELECT)$/.test(target.tagName)) return;
      }
      event.preventDefault();
      setConfirmingInterrupt(true);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  /**
   * Put the chosen path into the draft and return the caret to the composer.
   *
   * The same two-step caret handling as choosing a skill: the position can only
   * be set once React has committed the new value.
   */
  const chooseFile = (file: ProjectFile) => {
    const box = composerRef.current;
    const caret = box?.selectionStart ?? draftRef.current.length;
    const token = findMentionToken(draftRef.current, caret);

    const result = token
      ? applyMention(draftRef.current, token, file)
      : insertMention(draftRef.current, caret, file);

    setDraft(result.text);
    pendingCaretRef.current = result.text;
    caretTargetRef.current = result.caret;
    closeMentionMenu();
    box?.focus();
  };

  const closeSkillMenu = () => {
    setSkillMenu(null);
    setSkillQuery('');
    setSkillIndex(0);
  };

  /**
   * Put the chosen skill into the draft and return the caret to the composer.
   *
   * Which rewrite applies depends on how the menu was opened: a slash token is
   * replaced in place, a button insertion goes wherever the caret was. Both
   * leave the caret after the command so an argument can be typed immediately,
   * which is the point of choosing a skill rather than sending it blind.
   */
  const chooseSkill = (skill: Skill) => {
    const box = composerRef.current;
    const caret = box?.selectionStart ?? draftRef.current.length;
    const token = skillMenu === 'slash' ? findSlashToken(draftRef.current, caret) : null;
    const templateId = templateIdOf(skill);
    const template = templateId ? templates.data?.items.find((t) => t.id === templateId) : undefined;
    if (template) {
      // The /token goes; the text goes in now, or after its blanks are filled.
      const base = token ? draftRef.current.slice(0, token.start) + draftRef.current.slice(token.end) : draftRef.current;
      const at = token ? token.start : caret;
      closeSkillMenu();
      void api.templateUsed(template.id);
      if (template.vars.length) {
        templateInsertRef.current = { base, at };
        setFilling({ template, values: {} });
        return;
      }
      insertTemplateText(base, at, template.body);
      return;
    }

    const result = token
      ? applySkill(draftRef.current, token, skill)
      : insertSkill(draftRef.current, caret, skill);

    setDraft(result.text);
    // Same mechanism the prompt-history recall uses: the caret can only be
    // placed once React has committed the new value.
    pendingCaretRef.current = result.text;
    caretTargetRef.current = result.caret;
    closeSkillMenu();
    box?.focus();
  };

  // Where a template with blanks goes once they are filled.
  const templateInsertRef = useRef<{ base: string; at: number } | null>(null);
  const insertTemplateText = (base: string, at: number, text: string) => {
    const before = base.slice(0, at);
    const after = base.slice(at);
    const sep = before && !/\s$/.test(before) ? ' ' : '';
    const next = `${before}${sep}${text}${after}`;
    setDraft(next);
    pendingCaretRef.current = next;
    caretTargetRef.current = before.length + sep.length + text.length;
    composerRef.current?.focus();
  };

  /**
   * What actually goes to the agent: the typed message plus every attached path.
   *
   * The paths used to live in the draft itself, which is why this is now
   * assembled here. Each on its own line, and bare rather than markdown: the
   * agent opens them with its own file tools, and jcode's `read_file` is
   * text-only (it answers "file is not UTF-8 text" for an image), so decoration
   * would only get in the way.
   */
  const composeMessage = (text: string): string => {
    const paths = attachments.map((item) => item.path);
    if (paths.length === 0) return text.trim();
    return [text.trim(), ...paths].filter(Boolean).join('\n');
  };

  // Sendable with attachments and no words: dropping a file and pressing send
  // is a complete instruction on its own.
  const canSend = draftShape === 'text' || draftShape === 'memory' || attachments.length > 0;
  /**
   * `# something` saves a memory instead of sending (S5). Project scope by
   * default (question 17), global when toggled; the toggle is remembered.
   */
  const remembering = draftShape === 'memory';
  const [memoryScope, setMemoryScope] = useState<'project' | 'global'>(() =>
    window.localStorage.getItem('jcode-manager.memory-scope') === 'global' ? 'global' : 'project',
  );
  const [remembered, setRemembered] = useState<{ content: string; scope: string } | null>(null);
  const remember = useMutation({
    mutationFn: (content: string) => api.remember(sessionId, content, memoryScope),
    onSuccess: (result) => {
      setRemembered({ content: result.content, scope: result.scope });
      clearDraft();
      void queryClient.invalidateQueries({ queryKey: ['insights', sessionId] });
      void queryClient.invalidateQueries({ queryKey: ['library'] });
    },
  });

  /**
   * What this session's runtime can actually do.
   *
   * A missing value means jcode, which supports everything, so an older server
   * that says nothing keeps its current behaviour and this stays additive.
   *
   * Used to *hide* controls rather than disable them. A disabled Compact with
   * no explanation reads as a bug in the app; absent, next to a header naming
   * the agent, reads as a difference between agents, which is what it is.
   */
  const can = useMemo<RuntimeCapabilities>(
    () =>
      snap?.capabilities ?? {
        steer: true,
        queue: true,
        compact: true,
        clear: true,
        insights: true,
        interrupt: true,
        resume: true,
      },
    [snap?.capabilities],
  );

  /**
   * The prompt the agent is currently working on.
   *
   * The last thing the user said, which while a turn is running is by
   * definition the instruction being carried out. Taken from the rendered
   * transcript rather than tracked separately, so it is the same text the user
   * can see above the composer, including a prompt this client only holds
   * optimistically.
   *
   * Null when nothing is running, because there is then nothing to replace.
   */
  const inFlightPrompt = useMemo(() => {
    if (!running) return null;
    for (let index = entries.length - 1; index >= 0; index -= 1) {
      const entry = entries[index];
      if (entry.kind === 'user') return entry.text;
    }
    return null;
  }, [running, entries]);

  /**
   * Which transcript entry the running turn is working on.
   *
   * The id, not just the text, because the affordance to correct a prompt now
   * lives on the message itself rather than in the composer. Editing acts on a
   * specific thing that is on screen, so the control belongs next to that
   * thing; in the composer row it sat beside a different, empty text box and
   * read as though it would edit the draft.
   */
  const inFlightEntryId = useMemo(() => {
    if (!running) return null;
    for (let index = entries.length - 1; index >= 0; index -= 1) {
      if (entries[index].kind === 'user') return entries[index].id;
    }
    return null;
  }, [running, entries]);

  /**
   * The transcript's row renderer, stable across keystrokes.
   *
   * VirtualTranscript is memoised so typing does not re-run it, and a fresh
   * arrow here every render would defeat that. It changes only when the row
   * it offers "edit" on, or that row's progress, does.
   */
  const openPromptEditor = useCallback(() => setEditingPrompt(true), []);
  const resendPending = resend.isPending;
  const renderEntry = useCallback(
    (entry: Entry) => (
      <TranscriptEntry
        entry={entry}
        // Only the message the running turn is working on can be
        // corrected. Every earlier prompt has already been answered, and
        // offering to "edit" one would imply the transcript can be
        // rewritten, which it cannot.
        // Still passed while the resend is in flight, so the control
        // reports its own progress in place instead of disappearing at
        // the moment the user is waiting to see whether it worked.
        onEdit={entry.id === inFlightEntryId ? openPromptEditor : undefined}
        editPending={entry.id === inFlightEntryId && resendPending}
      />
    ),
    [inFlightEntryId, openPromptEditor, resendPending],
  );
  const closePanel = useCallback(() => setPanelOpen(false), [setPanelOpen]);

  /**
   * Actually hand a message to jcode: optimistic echo, then the API call.
   *
   * Split out from `submit` so a message released from `localQueue` once a
   * turn ends goes through exactly the same path as one typed while idle,
   * rather than a second, easily-diverging copy of the same steps.
   */
  const deliver = (content: string) => {
    onEngaged?.();
    // Record where the optimistic copy began so a turn that started earlier does
    // not immediately clear it.
    optimisticSince.current = events.length ? events[events.length - 1].seq : 0;
    setOptimistic((current) => appendUserMessage(current, content));
    send.mutate(content);
  };

  const submit = () => {
    const note = memoryText(draftRef.current);
    if (note !== null) {
      if (!remember.isPending) remember.mutate(note);
      return;
    }
    // Dictated text is framed for the agent, which is the only participant that
    // knows what the words were meant to be. Whisper hears "RH" as "Or H" and
    // returns fluent English either way, so nothing downstream could tell.
    const composed = composeMessage(draftRef.current);
    const content = dictatedRef.current ? withVoiceNote(composed) : composed;
    if (!content || send.isPending) return;
    prompts.remember(content);
    clearDraft();
    dictatedRef.current = false;
    setLongPaste(null);
    // The paths went with the message, so the previews have done their job.
    // Revoking releases the blobs rather than leaking one per screenshot.
    setAttachments((current) => {
      for (const item of current) releasePreview(item.url);
      return [];
    });
    // A turn already running would refuse this the moment it reached jcode
    // ("Already processing a message"), a round trip this client can skip
    // entirely: it already knows, from its own event stream, that sending
    // now cannot succeed. Held here instead, and released once the turn
    // this connection is watching actually ends; see the effect below.
    // `running` alone, not `workingNow`: the stricter signal exists so the
    // *progress line* does not overclaim what it is watching, but a
    // deduced RUNNING is still real enough that a send right now would
    // still be refused, and going out anyway would just recreate the
    // round trip this is meant to remove.
    if (running) {
      localQueueIdRef.current += 1;
      setLocalQueue((current) => [
        ...current,
        {
          id: `local_${localQueueIdRef.current}`,
          content,
          queuedAt: new Date().toISOString(),
        },
      ]);
      return;
    }
    deliver(content);
  };

  /**
   * Redirect the running agent with the draft, instead of queuing behind it.
   *
   * The housekeeping is `submit`'s, deliberately: history, the cleared draft,
   * the released attachment previews. The steer button used to skip all of it
   * and call `steer.mutate` on the composed text alone, which was survivable
   * while it was a secondary button clicked on purpose. It is not survivable
   * now that Enter comes here, because then the ordinary way to send a message
   * mid-turn would stop recording prompts in history and leak a preview blob
   * per screenshot.
   *
   * The optimistic echo is shared too, and that is the part I got wrong first
   * time. I left it out on the theory that a steer comes back on the agent's
   * own stream and echoing here would show it twice. It does not: the note
   * above `optimistic` says plainly that the live stream carries assistant
   * output and never the user's own message. Without the echo a processed
   * message simply did not appear until the next history refetch at the end of
   * the turn, which is the same "my prompt is not showing up" this file has
   * already been fixed for once.
   */
  const processNow = () => {
    const composed = composeMessage(draftRef.current);
    const content = dictatedRef.current ? withVoiceNote(composed) : composed;
    if (!content || steer.isPending) return;
    onEngaged?.();
    prompts.remember(content);
    clearDraft();
    dictatedRef.current = false;
    setLongPaste(null);
    setAttachments((current) => {
      for (const item of current) releasePreview(item.url);
      return [];
    });
    // Same seam as `deliver`: record where the message belongs before the
    // agent's reply to it arrives, so a streaming answer does not push the
    // instruction underneath itself.
    optimisticSince.current = events.length ? events[events.length - 1].seq : 0;
    setOptimistic((current) => appendUserMessage(current, content));
    steer.mutate(content);
  };

  /**
   * What Enter does, which depends on whether a turn is running.
   *
   * Mid-turn on a runtime that can be steered, Enter processes: the message
   * redirects the agent now. Otherwise it sends, or queues if the runtime
   * cannot steer. This is the pairing the buttons show — Process is the
   * primary — and Enter has to agree with the primary button, or the two most
   * common ways to send the same text do two different things.
   *
   * `can.steer` is what keeps this honest: Claude Code runs a turn as a
   * subprocess with nothing to redirect, so there Enter still queues, matching
   * the single button that session shows.
   */
  const submitPrimary = () => {
    const note = memoryText(draftRef.current);
    if (note !== null) {
      // Never sent to the agent: saved, and the draft cleared on success.
      if (!remember.isPending) remember.mutate(note);
      return;
    }
    if (running && can.steer) {
      processNow();
      return;
    }
    submit();
  };

  /**
   * The current primary submit, callable from a frame later.
   *
   * The expanded editor sets the draft and then sends it, but the submit
   * closures capture the draft from this render, so calling one directly would
   * send the text as it was *before* the modal wrote it. Reading through a ref
   * after the commit is what makes the modal send what the user actually typed.
   */
  const submitRef = useRef(submitPrimary);
  submitRef.current = submitPrimary;

  /**
   * Releases the oldest locally held message once the turn it was held
   * behind ends.
   *
   * Fires on `running` going false rather than on `session.turn_completed`
   * directly: a session can also settle to idle from other paths (an error,
   * a stop), and the point is "sending would work now", which `running`
   * already answers regardless of how it got there. One at a time, same as
   * the backend's own flushQueued: sending the next one immediately would
   * only be racing jcode's own turn-start bookkeeping.
   */
  useEffect(() => {
    if (running || localQueue.length === 0) return;
    const [next, ...rest] = localQueue;
    setLocalQueue(rest);
    deliver(next.content);
    // deliver is recreated every render (it closes over `events`), and
    // including it here would refire this effect on every event this
    // session receives, not just on the running -> idle edge this exists
    // to catch.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [running, localQueue]);

  /**
   * How many turns have finished.
   *
   * The panel reads files jcode writes as it works, so the moment they are worth
   * re-reading is when a turn ends. Counting is enough: any change to the number
   * invalidates the query, and a count cannot drift the way a timestamp can.
   */
  const turnsCompleted = useMemo(
    // A compaction changes the context too (jcode also compacts by itself,
    // in the background), so it re-reads the size like a finished turn.
    () => events.filter((event) => event.type === 'session.turn_completed' || event.type === 'session.compacted').length,
    [events],
  );

  /**
   * Context warning (ROADMAP S3). The same query as the side panel's, so it
   * costs nothing extra when the panel is open, and it only warns against a
   * published window: an observed peak is not a limit. Warn only, never
   * auto-compact (question 14).
   */
  const contextQuery = useQuery({
    queryKey: ['insights', sessionId, turnsCompleted],
    queryFn: () => api.insights(sessionId),
    staleTime: 30_000,
    enabled: snap?.runtime === undefined || snap.runtime === 'jcode',
  });
  const contextInfo = contextQuery.data?.context;
  const contextPercent =
    contextInfo && contextInfo.windowSource === 'published' && contextInfo.windowTokens > 0
      ? Math.round((contextInfo.usedTokens / contextInfo.windowTokens) * 100)
      : 0;
  const [contextWarningDismissedAt, setContextWarningDismissedAt] = useState<number | null>(null);
  // Dismissed until it grows another 5 points, so a hidden warning comes back
  // when it becomes more urgent rather than never.
  const showContextWarning =
    contextPercent >= 80 &&
    (contextWarningDismissedAt === null || contextPercent >= contextWarningDismissedAt + 5);

  /**
   * A suggested reply, when the agent's last message invites one.
   *
   * Shown as the placeholder rather than filled into the draft: a placeholder
   * costs nothing to ignore, while pre-filled text has to be deleted before you
   * can type, which is worse than no suggestion at all. Tab accepts it.
   *
   * Only when the composer is empty and the agent is idle. A suggestion under
   * half-typed text would be unreadable, and one offered mid-turn is answering
   * a message that has not finished arriving.
   */
  const suggestion = useMemo(() => {
    if (running || draftShape !== 'empty') return null;
    for (let index = entries.length - 1; index >= 0; index--) {
      const entry = entries[index];
      // The first thing found walking back must be the agent speaking. If the
      // user has spoken since, the offer has already been answered.
      if (entry.kind === 'user') return null;
      if (entry.kind === 'assistant' && !entry.streaming) return suggestReply(entry.text);
    }
    return null;
  }, [entries, running, draftShape]);


  if (snapshot.isLoading) {
    return (
      <div className="flex h-full items-center justify-center">
        <Spinner size="md" label="Opening session" />
      </div>
    );
  }

  // A terminal is a screen, not a conversation: its own view, none of the
  // composer, transcript or agent controls below.
  if (snap?.runtime === 'terminal') {
    const raw = snap as unknown as { confined?: boolean; confinement?: string };
    return (
      <TerminalView
        sessionId={sessionId}
        title={displayTitle}
        workingDir={snap.workingDir}
        confined={raw.confined}
        mechanism={raw.confinement}
        onBack={onBack}
        onInput={onEngaged}
        onClosed={() => {
          void queryClient.invalidateQueries({ queryKey: ['sessions'] });
          onArchived?.(sessionId);
        }}
      />
    );
  }

  if (snapshot.isError && !notStarted) {
    // A session open in a jcode terminal window is refused by the harness. That
    // is not a broken session, and calling it one sent people looking for a
    // fault that does not exist. It is stated as a condition with the action
    // that clears it.
    return (
      <EmptyState
        title={inUse ? 'This session is open elsewhere' : 'Could not open this session'}
        description={
          inUse
            ? // The count is the honest part: it says the app is actually
              // trying, not stuck, without promising a fix it cannot make.
              // The manual button stays for the moment it matters: right
              // after the user has just closed the other window and does
              // not want to wait for the next scheduled attempt.
              `jcode is showing it in a terminal window. Close it there to open it here, or force this view to take over — retrying automatically${
                inUseRetryCount > 0 ? ` (attempt ${inUseRetryCount + 1})` : ''
              }.${forceOpen.isError ? ` ${(forceOpen.error as Error).message}` : ''}`
            : (snapshot.error as Error).message
        }
        action={
          <div className="flex flex-wrap justify-center gap-2">
            <Button onClick={() => snapshot.refetch()}>
              {inUse ? 'Retry now' : 'Retry'}
            </Button>
            {inUse && (
              <Button onClick={() => forceOpen.mutate()} disabled={forceOpen.isPending}>
                {forceOpen.isPending ? 'Forcing…' : 'Force open here'}
              </Button>
            )}
          </div>
        }
      />
    );
  }

  return (
    /* Transparent, so the page backdrop runs behind the transcript the way it
       does behind the dashboard.

       This used to paint `bg-bg` on the argument that a transcript is the
       densest reading matter in the app and texture behind code costs
       legibility. That was the right instinct for the wrong layer: the scrim in
       index.css already pulls the artwork back to a wash, and every element
       that actually holds text here — code blocks, tool footnotes, the user's
       own bubbles — paints its own surface. What the opaque slab bought was a
       hard rectangle in the middle of the window, which is what made the pane
       read as a second card beside the sidebar. */
    <div className="relative flex h-full" data-session-id={sessionId} data-state={live.state}>
      <div className="flex h-full min-w-0 flex-1 flex-col">
      {/* The session header is gone (ROADMAP T7, D8): the tab names the
          session and shows its state and runtime, the model is a chip beside
          Send, and the actions live at the right of the context strip above
          the message box. What remains here is what a phone needs, because a
          phone has no tab strip: a way back, and which session this is. */}
      {onBack && (
        <header
          className="relative z-10 flex items-center gap-2 border-b border-border/70 pb-2 pl-3 pr-4 pt-[calc(0.5rem+var(--inset-top))] backdrop-blur-sm"
          data-testid="session-mobile-header"
        >
          <button
            type="button"
            onClick={onBack}
            aria-label="Back to sessions"
            // 40px stated in pixels: the library's 15px root makes h-10 38px.
            className="grid h-[40px] w-[40px] shrink-0 place-items-center rounded-lg text-fg-muted transition-colors hover:bg-bg-subtle hover:text-fg"
          >
            <UIcon name="solar:alt-arrow-left-linear" size={20} aria-hidden />
          </button>
          <StateBadge state={live.state} stateSource={snap?.stateSource} />
          <span className="min-w-0 flex-1 truncate text-sm font-medium text-fg">{displayTitle}</span>
          <RuntimeMark runtime={snap?.runtime} />
        </header>
      )}
      {snap?.connectionState && snap.connectionState !== 'CONNECTED' && (
        // Honesty rule: stale data is labelled, never presented as live. With
        // no header to carry it, a thin bar above the transcript does.
        <div className="flex items-center justify-center gap-2 border-b border-warning/30 bg-warning/10 px-4 py-1 text-[12px] text-warning">
          <UIcon name="solar:danger-triangle-linear" size={14} aria-hidden />
          {snap.connectionState}: showing what was last received
        </div>
      )}

      <ShareDialog sessionId={sessionId} open={sharing} onClose={() => setSharing(false)} />

      <ConfirmDialog
        open={confirmingArchive}
        onClose={() => setConfirmingArchive(false)}
        onConfirm={() => archive.mutate()}
        pending={archive.isPending}
        tone="warning"
        title={`Archive "${displayTitle}"?`}
        description={
          running
            ? 'This session is running. Archiving hides it from the list without stopping it, and the transcript is kept. jcode has no way to delete a session, so nothing is erased.'
            : 'Archiving hides the session from the list. The transcript is kept, and you can restore it later. jcode has no way to delete a session, so nothing is erased.'
        }
        confirmLabel="Archive"
      />

      {/* One dialog for both ways of interrupting: the menu item and Escape in
          the composer. They stop the same turn, so they ask the same question. */}
      <ConfirmDialog
        open={confirmingInterrupt}
        onClose={() => setConfirmingInterrupt(false)}
        onConfirm={() =>
          interrupt.mutate(undefined, { onSettled: () => setConfirmingInterrupt(false) })
        }
        pending={interrupt.isPending}
        tone="danger"
        title="Stop this turn?"
        description="The agent stops where it is. Anything it has already done stays, and unfinished work is lost. The session and its transcript are kept."
        confirmLabel="Interrupt"
      />

      {/* Correcting the running prompt. Seeded with what the agent is working
          on, so the user edits rather than retypes. */}
      <PromptEditor
        open={editingPrompt}
        onClose={() => setEditingPrompt(false)}
        // Read live, so the editor shows whatever the agent is working on at
        // the moment it opens rather than a value captured on click.
        value={inFlightPrompt ?? ''}
        pending={resend.isPending}
        title="Edit the prompt being processed"
        description="The current turn stops and the agent starts again from this text."
        // "Replace", not "Interrupt and send": there is already a Send in the
        // composer, and two controls whose names both read as "send" are one
        // ambiguity too many in a row you reach for under time pressure. It
        // also says the thing that matters, which is that this discards the
        // current turn rather than adding to it.
        submitLabel="Replace prompt"
        label="Prompt being processed"
        speechVocabulary={speechVocabulary}
        note="Interrupting discards this turn's unfinished work. Anything already done stays. ⌘↵ to send."
        onSubmit={(text) => {
          resend.mutate(text, { onSettled: () => setEditingPrompt(false) });
        }}
      />

      {/* Correcting a prompt that is still waiting its turn. Distinct from the
          editor above: nothing is interrupted and no turn is discarded, because
          this text has not reached the agent at all. It keeps its place in the
          queue, so the order the user chose survives the correction. */}
      <PromptEditor
        open={editingQueued !== null}
        onClose={() => setEditingQueued(null)}
        value={editingQueued?.content ?? ''}
        pending={editQueued.isPending}
        title="Edit a queued prompt"
        description="This message has not been sent yet. It keeps its place in the queue."
        submitLabel="Save"
        label="Queued prompt"
        speechVocabulary={speechVocabulary}
        note="⌘↵ to save."
        onSubmit={(text) => {
          const target = editingQueued;
          if (!target) return;
          // A locally held message has never reached the server, so there is
          // nothing to PATCH: it is this client's own state and is rewritten
          // here, the same way force-push and delete special-case it.
          if (target.id.startsWith('local_')) {
            setLocalQueue((current) =>
              current.map((m) => (m.id === target.id ? { ...m, content: text } : m)),
            );
            setEditingQueued(null);
            return;
          }
          editQueued.mutate(
            { id: target.id, content: text },
            { onSuccess: () => setEditingQueued(null) },
          );
        }}
      />

      {/* The composer, with room to read. Shares the draft, so expanding and
          collapsing never loses what was typed. */}
      <PromptEditor
        open={expanded}
        onClose={() => setExpanded(false)}
        value={draftRef.current}
        title="Compose a prompt"
        submitLabel={running ? 'Queue' : 'Send'}
        label="Prompt"
        speechVocabulary={speechVocabulary}
        // Same flag the inline mic sets, so a prompt dictated in the expanded
        // editor is framed for the agent exactly as one dictated inline is.
        onDictated={() => {
          dictatedRef.current = true;
        }}
        note={
          running
            ? 'The agent is working, so this will queue until the turn ends. Markdown is supported. ⌘↵ to send.'
            : 'Markdown is supported. ⌘↵ to send.'
        }
        onSubmit={(text) => {
          // Through the draft and the normal submit path, so queueing,
          // attachments, and prompt history all behave as they do inline.
          setDraft(text);
          setExpanded(false);
          // After the draft commits, or submit would read the old value.
          requestAnimationFrame(() => submitRef.current());
        }}
      />

      <ConfirmDialog
        open={confirmingClear}
        onClose={() => setConfirmingClear(false)}
        onConfirm={() => clear.mutate()}
        pending={clear.isPending}
        tone="danger"
        title={`Clear the transcript of "${displayTitle}"?`}
        description={
          running
            ? 'This session is running. Clearing discards every message in it, which cannot be undone. The session itself stays, and the current turn is not stopped. Compact context is the non-destructive way to free space.'
            : 'Every message in this session is discarded and cannot be recovered. The session itself stays and you can keep using it. To free up context without losing the conversation, use Compact context instead.'
        }
        confirmLabel="Clear transcript"
      />

      {/* Model picker. A filtered list rather than a select: 500 options in a
          native dropdown is unusable, and typing is how anyone finds one. */}
      <Modal open={choosingModel} onClose={() => setChoosingModel(false)} title="Change model">
        <div className="space-y-3">
          <Input
            autoFocus
            aria-label="Filter models"
            value={modelFilter}
            onChange={(event) => setModelFilter(event.target.value)}
            placeholder="Filter models…"
          />
          {models.isLoading && <Spinner size="sm" label="Loading models" />}
          {models.isError && (
            <p className="text-xs text-danger">{(models.error as Error).message}</p>
          )}
          {setModel.isError && (
            <p className="text-xs text-danger">{(setModel.error as Error).message}</p>
          )}
          {models.data && (
            <div className="max-h-72 overflow-y-auto rounded-lg border border-border">
              {filterModels(models.data.models, modelFilter).map((model) => (
                <button
                  key={model}
                  type="button"
                  onClick={() => setModel.mutate(model)}
                  disabled={setModel.isPending}
                  className={[
                    'block w-full truncate px-3 py-1.5 text-left text-xs hover:bg-bg-subtle/60',
                    model === (models.data.current ?? snap?.model)
                      ? 'text-brand-300'
                      : 'text-fg-muted',
                  ].join(' ')}
                >
                  {model}
                </button>
              ))}
              {filterModels(models.data.models, modelFilter).length === 0 && (
                <p className="px-3 py-2 text-xs text-fg-muted">No model matches that.</p>
              )}
            </div>
          )}
          <p className="text-xs text-fg-muted">
            {modelChangeNote(snap?.runtime)}
          </p>
        </div>
      </Modal>

      {/* Plain `danger`, with no numeric shade after it: this theme defines the
          colour as a single value, so a numbered variant compiles to nothing.
          This banner used to carry two of them and announced a failed rename in
          default grey on no tint at all. */}
      {(rename.isError || archive.isError || restore.isError || compact.isError || clear.isError) && (
        <div className="flex items-center gap-1.5 border-b border-danger/30 bg-danger/10 px-4 py-1.5 text-xs font-medium text-danger">
          <UIcon name="solar:danger-triangle-bold" size={13} aria-hidden />
          {
            (
              (rename.error ??
                archive.error ??
                restore.error ??
                // "Nothing to compact yet" arrives here rather than being
                // swallowed: a button that silently does nothing is worse than
                // one that says why.
                compact.error ??
                clear.error) as Error
            ).message
          }
        </div>
      )}

      {notStarted && entries.length === 0 ? (
        // Nothing to show yet, and saying so beats an empty scroll area that
        // looks like something failed to load.
        //
        // Only while the transcript really is empty. The moment a prompt is sent
        // it appears optimistically, and replacing that with "not started" would
        // swallow the message the user just typed: they would see their prompt
        // vanish and the pane insist nothing had happened.
        <div className="flex flex-1 items-center justify-center p-6">
          <div className="max-w-sm text-center">
            <p className="text-sm font-medium text-fg">This session has not started yet</p>
            <p className="mt-1 text-[13px] text-fg-muted">
              jcode creates it with your first message. Send one to begin.
            </p>
          </div>
        </div>
      ) : (
        <VirtualTranscript
          conversationId={sessionId}
          entries={entries}
          loading={history.isLoading}
          renderEntry={renderEntry}
        />
      )}

      {/* The composer reads as a control surface rather than flush page, so the
          transcript above it is content and this is the thing you type into.
          `.field-chrome` is the library's input elevation (--input-shadow: two
          layers plus an inset highlight, tuned per theme). The comment here used
          to claim a "raised card" while the element carried no shadow at all
          until focus, which is exactly the flatness the rest of the app had. */}
      {/* Same as the header: the composer's own field draws the surface you
          type into, so a second fill behind it only boxed the pane in. */}
      <footer className="safe-bottom safe-x relative border-t border-border/70 px-5 pb-4 pt-3 backdrop-blur-sm">
        {queuePanelOpen && (
          <QueuePanel
            messages={queued}
            anchorRef={queueButtonRef}
            pendingIds={queuePendingIds}
            onForcePush={(id) => {
              // A locally held message has never reached jcode, so there is
              // nothing on the server to force through: interrupting the
              // turn and delivering it is the whole operation, done here
              // rather than round-tripping to an endpoint that would have
              // nothing to act on.
              const local = localQueue.find((m) => m.id === id);
              if (local) {
                setLocalQueue((current) => current.filter((m) => m.id !== id));
                interrupt.mutate(undefined, {
                  onSuccess: () => deliver(local.content),
                });
                return;
              }
              forcePushQueued.mutate(id);
            }}
            onDelete={(id) => {
              const local = localQueue.find((m) => m.id === id);
              if (local) {
                setLocalQueue((current) => current.filter((m) => m.id !== id));
                return;
              }
              deleteQueued.mutate(id);
            }}
            /* Opens the same editor the composer's Expand uses, seeded with the
               held text. The panel closes behind it: the dialog is modal, and a
               popover still hanging under a dialog reads as a stuck menu. */
            onEdit={(id) => {
              const message = queued.find((m) => m.id === id);
              if (!message) return;
              setEditingQueued({ id, content: message.content });
              setQueuePanelOpen(false);
            }}
            onClose={() => setQueuePanelOpen(false)}
          />
        )}
        {showContextWarning && (
          <div
            role="status"
            data-testid="context-warning"
            className={`mx-auto mb-1.5 flex max-w-4xl items-center gap-2 rounded-lg border px-3 py-1.5 text-[12px] ${
              contextPercent >= 90 ? 'border-danger/40 bg-danger/10 text-danger' : 'border-warning/40 bg-warning/10 text-warning'
            }`}
          >
            <UIcon name="solar:danger-triangle-linear" size={14} aria-hidden />
            <span className="min-w-0 flex-1 text-fg" data-testid="context-warning-text">
              {compactError && /too low/i.test(compactError) ? (
                // Seen live: jcode had compacted this session by itself a
                // minute earlier, in the background; the warning still showed
                // the last turn's size (sent before the summary applied), so
                // a click was refused as "nothing to compact". Say so.
                <>
                  Already compacted: jcode summarised this session by itself and now counts {/\(([\d.]+%)\)/.exec(compactError)?.[1] ?? 'little'}.
                  The next turn will be much smaller.
                </>
              ) : compactError ? (
                <>Compact was refused: {compactError.replace(/^jcode cannot compact this session yet:\s*/, '')}</>
              ) : compactWhenDone ? (
                <>Context is {contextPercent}% full. It will compact as soon as this turn finishes.</>
              ) : running ? (
                <>Context is {contextPercent}% full. This session is working, and jcode cannot compact in the middle of a turn.</>
              ) : (
                <>Context is {contextPercent}% full. Compact to summarise the conversation so far and keep going.</>
              )}
            </span>
            <button
              type="button"
              data-testid="context-compact"
              onClick={() => (running && !compactInFlight ? setCompactWhenDone((v) => !v) : compact.mutate())}
              disabled={compactInFlight}
              className="rounded-md border border-current/40 px-2 py-0.5 font-medium disabled:opacity-50"
              title={running ? (compactWhenDone ? 'Click to cancel' : 'Compact as soon as this turn finishes') : undefined}
            >
              {compactInFlight ? 'Compacting…' : running ? (compactWhenDone ? 'Waiting for the turn · cancel' : 'Compact when done') : 'Compact'}
            </button>
            <button
              type="button"
              aria-label="Dismiss"
              onClick={() => setContextWarningDismissedAt(contextPercent)}
              className="text-fg-subtle hover:text-fg"
            >
              <UIcon name="solar:close-circle-linear" size={16} aria-hidden />
            </button>
          </div>
        )}
        {renaming ? (
          <div className="mx-auto mb-1.5 max-w-4xl px-1">
              <form
                className="flex items-center gap-2"
                onSubmit={(event) => {
                  event.preventDefault();
                  const next = titleDraft.trim();
                  // An empty title would blank the only human-readable label the
                  // session has, so it cancels instead.
                  if (!next || next === displayTitle) {
                    setRenaming(false);
                    return;
                  }
                  rename.mutate(next);
                }}
              >
                <Input
                  autoFocus
                  value={titleDraft}
                  aria-label="Session name"
                  onChange={(event) => setTitleDraft(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === 'Escape') setRenaming(false);
                  }}
                  className="h-7 text-sm"
                />
                <Button type="submit" size="sm" disabled={rename.isPending}>
                  {rename.isPending ? 'Saving' : 'Save'}
                </Button>
                <Button type="button" size="sm" variant="ghost" onClick={() => setRenaming(false)}>
                  Cancel
                </Button>
              </form>
          </div>
        ) : (
          <SessionContextStrip
            sessionId={sessionId}
            workingDir={workingDir}
            refreshKey={turnsCompleted}
            onOpenChanges={() => setPanelOpen(true)}
            middle={
              /* The working strip, in the context row's empty middle rather
                 than a row of its own above it: same signal, where the eye
                 already is, and no extra height pushing the transcript up. */
              workingNow && working.word ? (
                <span role="status" aria-live="polite" className="flex w-full min-w-0 items-center">
                  <span aria-hidden="true" data-testid="working-animation" className="block h-6 w-full max-w-[36rem]">
                    <RunningPet size={24} kind={petKind} />
                  </span>
                  <span className="sr-only">
                    {working.word}… {working.seconds}s
                  </span>
                </span>
              ) : null
            }
          >
            {!panelOpen && !noPanel && (
              <button
                type="button"
                onClick={() => setPanelOpen(true)}
                aria-label="Show details"
                title="Show context, plan, memory, and limits"
                className="rounded p-1 text-fg-muted hover:bg-bg-subtle hover:text-fg"
              >
                <UIcon name="solar:siderbar-bold-duotone" size={16} aria-hidden />
              </button>
            )}
            {archived ? (
              // An archived session is hidden from jcode's default list, so the only
              // useful action left is putting it back.
              <button
                type="button"
                onClick={() => restore.mutate()}
                disabled={restore.isPending}
                aria-label="Restore"
                title="Restore this session to the list"
                className="btn-elevated grid h-8 w-8 place-items-center rounded-lg border border-border bg-bg-subtle/60 text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg disabled:opacity-50"
              >
                <UIcon name="solar:inbox-in-bold-duotone" size={16} aria-hidden />
              </button>
            ) : (
              // IconDropdown, not Dropdown: this is a menu of actions, and Dropdown is
              // a value selector that stays showing the "chosen" option afterwards.
              <IconDropdown
                align="end"
                ariaLabel="Session actions"
                items={[
                  // Interrupt lives here rather than as its own header button.
                  //
                  // It only ever applied to a running session, so the header gained
                  // and lost a control as the agent started and stopped, which moved
                  // everything beside it. A menu that is always in the same place,
                  // holding an item that is present but disabled when there is
                  // nothing to stop, says the same thing without the shuffle.
                  //
                  // Still marked destructive, so it keeps the danger colouring the
                  // standalone button had: this throws away work in progress.
                  {
                    label: running ? 'Interrupt this turn' : 'Nothing to interrupt',
                    icon: <UIcon name="solar:stop-circle-bold" size={15} aria-hidden />,
                    destructive: running,
                    disabled: !running || interrupt.isPending,
                    // Asks first: this throws away whatever the agent has in flight,
                    // and a menu click is easy to make by accident.
                    onClick: () => setConfirmingInterrupt(true),
                  },
                  'separator',
                  {
                    // Summarise and carry on. The most common reason to want this
                    // is a long session getting slow or expensive, so it is named
                    // for the effect rather than for jcode's verb.
                    label: compactInFlight
                      ? 'Compacting…'
                      : compactError
                        ? 'Compact failed'
                        : compactSucceeded
                          ? 'Compacted'
                          : 'Compact context',
                    icon: <UIcon name="solar:archive-minimalistic-bold-duotone" size={15} aria-hidden />,
                    disabled: compactInFlight,
                    onClick: () => compact.mutate(),
                  },
                  {
                    // Separate from Archive, and worded so the difference is plain:
                    // this throws the conversation away and keeps the session,
                    // archiving keeps the conversation and hides the session.
                    label: 'Clear transcript',
                    icon: <UIcon name="solar:eraser-bold-duotone" size={15} aria-hidden />,
                    destructive: true,
                    onClick: () => setConfirmingClear(true),
                  },
                  'separator',
                  {
                    /**
                     * Export what is on screen: full history plus anything that
                     * has streamed in since. Markdown to read or paste into a doc
                     * or PR; JSON to process. Disabled until there is something to
                     * export, rather than saving an empty file.
                     */
                    label: 'Export as Markdown',
                    icon: <UIcon name="solar:document-text-bold-duotone" size={15} aria-hidden />,
                    disabled: entries.length === 0,
                    onClick: () => {
                      const meta = { title: displayTitle, sessionId, workingDir, model: snap?.model };
                      downloadText(
                        exportFileName(displayTitle, 'md'),
                        transcriptToMarkdown(entries, meta),
                        'text/markdown',
                      );
                    },
                  },
                  {
                    label: 'Export as JSON',
                    icon: <UIcon name="solar:code-file-bold-duotone" size={15} aria-hidden />,
                    disabled: entries.length === 0,
                    onClick: () => {
                      const meta = { title: displayTitle, sessionId, workingDir, model: snap?.model };
                      downloadText(
                        exportFileName(displayTitle, 'json'),
                        transcriptToJson(entries, meta),
                        'application/json',
                      );
                    },
                  },
                  'separator',
                  {
                    label: 'Rename session',
                    // Every menu item carries its icon as well as its words: the
                    // glyph is what makes a list of actions scannable, and the words
                    // are what make it unambiguous. Neither alone is enough.
                    icon: <UIcon name="solar:pen-new-square-bold-duotone" size={15} aria-hidden />,
                    onClick: () => {
                      setTitleDraft(displayTitle);
                      setRenaming(true);
                    },
                  },
                  {
                    /**
                     * Sharing, beside Rename rather than near Archive.
                     *
                     * Both are about what the session *is* to other people, where
                     * the items below it change or destroy its contents. Only the
                     * owner can act on this: for anyone else the server answers
                     * 404, so the dialog would show an error rather than a list.
                     */
                    label: 'Share session',
                    icon: <UIcon name="solar:users-group-rounded-bold-duotone" size={15} aria-hidden />,
                    onClick: () => setSharing(true),
                  },
                  /**
                   * Fork (S1): try a different direction without losing this
                   * one. Only jcode can copy a session; the Claude Code and
                   * Codex CLIs resume by id but cannot fork, so the item is
                   * absent there rather than failing.
                   */
                  ...(snap?.runtime && snap.runtime !== 'jcode'
                    ? []
                    : [
                        {
                          label: fork.isPending ? 'Forking…' : fork.isError ? 'Fork failed' : 'Fork session',
                          icon: <UIcon name="solar:branching-paths-down-bold-duotone" size={15} aria-hidden />,
                          disabled: fork.isPending,
                          onClick: () => fork.mutate(),
                        },
                      ]),
                  /**
                   * Open the folder elsewhere (S6). Desktop app only: a
                   * browser cannot launch local apps, and gets no items.
                   */
                  ...(workingDir && openInApps.length > 0
                    ? [
                        'separator' as const,
                        ...openInApps.map((app) => ({
                          label: `Open in ${OPEN_IN_LABELS[app]}`,
                          icon: <UIcon name={OPEN_IN_ICONS[app]} size={15} aria-hidden />,
                          onClick: () => openFolderIn(workingDir, app),
                        })),
                      ]
                    : []),
                  'separator',
                  {
                    // Named for what it does. jcode's protocol has no session deletion,
                    // so offering "Delete" would promise something it cannot do.
                    label: 'Archive session',
                    icon: <UIcon name="solar:archive-down-minimlistic-bold-duotone" size={15} aria-hidden />,
                    destructive: true,
                    onClick: () => setConfirmingArchive(true),
                  },
                ]}
              />
            )}
          </SessionContextStrip>
        )}
        <div
          data-composer-shell
          className="field-chrome relative mx-auto max-w-4xl rounded-2xl border border-border bg-bg-subtle/60 px-2 pb-1 pt-1.5 transition-colors focus-within:border-brand-500/50 focus-within:bg-bg-subtle/80 focus-within:shadow-lg focus-within:shadow-brand-500/5">
        {/* The queue icon: a message sent while the agent is already working
            does not fail, it is held. Before this there was no way to see what
            was waiting, only a transcript line that scrolled away, so a queue
            of two or three prompts typed ahead was invisible and easy to
            forget about.

            On the message box's own top-right corner, which is why it lives
            inside this element rather than in the footer. Positioned against
            the footer it sat at the *window's* right edge, and since the box is
            centred and capped at 4xl, a wide window left the badge floating in
            empty space a long way from the thing it belongs to. Anchoring it
            here makes it the box's corner at every width. */}
        {/**
         * The resize grip, on the top edge.
         *
         * The top edge because the composer is anchored to the bottom of the
         * window: its bottom edge cannot move, so dragging it would do
         * nothing. Six pixels tall with a visible bar inside, because an
         * invisible drag target is one nobody finds.
         *
         * Keyboard users get the same capability through Expand, which opens
         * a full editor — a better answer than arrow-key resizing, which is
         * tedious and which nobody would discover either.
         */}
        <div
          role="separator"
          aria-orientation="horizontal"
          aria-label="Drag to resize the message box"
          onPointerDown={startComposerResize}
          onDoubleClick={() => {
            // Back to the default, so an over-enthusiastic drag is one
            // gesture to undo rather than a careful drag back down.
            setComposerHeight(null);
            try {
              window.localStorage.removeItem(COMPOSER_HEIGHT_KEY);
            } catch {
              // Ignored for the same reason as in the drag handler.
            }
          }}
          title="Drag to resize · double-click to reset"
          className="group absolute -top-1 left-0 right-0 z-10 flex h-2 cursor-ns-resize items-center justify-center"
        >
          <span className="h-0.5 w-8 rounded-full bg-border transition-colors group-hover:bg-brand-500/60" />
        </div>
        {/**
         * Expand, in the corner.
         *
         * It was a labelled button in the toolbar below, competing for space
         * with the controls that put text into the draft. It is not one of
         * those: it changes how you are editing rather than what you are
         * writing, so it belongs on the frame instead of in the row.
         *
         * Icon-only here, with the words carried by the tooltip and the
         * accessible name.
         */}
        <Tooltip side="left" content="Open a larger editor with a markdown preview.">
          <button
            type="button"
            onClick={() => setExpanded(true)}
            aria-label="Expand the composer into a larger editor"
            className="absolute right-1.5 top-1.5 z-10 grid h-6 w-6 place-items-center rounded-md text-fg-subtle transition-colors hover:bg-bg-subtle hover:text-fg"
          >
            <UIcon name="solar:maximize-square-3-bold-duotone" size={15} aria-hidden />
          </button>
        </Tooltip>
        {queued.length > 0 && (
          <button
            ref={queueButtonRef}
            type="button"
            data-testid="queue-count-button"
            aria-haspopup="dialog"
            aria-expanded={queuePanelOpen}
            aria-label={`${queued.length} message${queued.length === 1 ? '' : 's'} queued`}
            onClick={() => setQueuePanelOpen((open) => !open)}
            // Left of the Expand button, which now owns the top-right
            // corner. Overlapping the two put an unreadable badge on top of a
            // button that still took the click.
            className="absolute -top-3 right-10 z-10 flex items-center gap-1 rounded-full border border-border bg-bg px-2 py-1 text-[12px] font-medium text-fg shadow-sm transition-colors hover:bg-bg-muted"
          >
            <UIcon name="solar:layers-minimalistic-bold-duotone" size={14} aria-hidden />
            {queued.length}
          </button>
        )}
        {/* Above the textarea, not below: the composer is already at the bottom
            of the window, so a list under it would be off screen. */}
        {filling && (
          <TemplateFill
            template={filling.template}
            values={filling.values}
            onChange={(values) => setFilling({ ...filling, values })}
            onCancel={() => (setFilling(null), composerRef.current?.focus())}
            onInsert={() => {
              const at = templateInsertRef.current ?? { base: draftRef.current, at: draftRef.current.length };
              insertTemplateText(at.base, at.at, fillTemplate(filling.template.body, filling.values));
              setFilling(null);
            }}
          />
        )}
        {skillMenu && (
          <SkillPicker
            skills={visibleSkills}
            activeIndex={skillIndex}
            onActiveIndexChange={setSkillIndex}
            onChoose={chooseSkill}
            onDismiss={closeSkillMenu}
            query={skillMenu === 'slash' ? skillQuery : ''}
            loading={skills.isLoading}
            labelledBy="skills-button"
          />
        )}
        {/* Above the textarea for the same reason as the skill list: the
            composer sits at the bottom of the window, so a list below it would
            be off screen. */}
        {mentionOpen && (
          <FilePicker
            files={visibleFiles}
            activeIndex={mentionIndex}
            onActiveIndexChange={setMentionIndex}
            onChoose={chooseFile}
            onDismiss={closeMentionMenu}
            query={mentionQuery}
            loading={files.isLoading}
          />
        )}
        <Textarea
          ref={composerRef}
          // Uncontrolled: the browser owns the text, so a keystroke does not
          // re-render the session screen. Programmatic edits go through
          // setDraft, which writes the node directly.
          defaultValue={draftRef.current}
          onChange={(event) => {
            const value = event.target.value;
            composerDraft.typed(value);
            /**
             * Typing `/` at a word boundary opens the skill list, and typing on
             * filters it. Driven from the value rather than from a keydown so
             * that deleting back into a token reopens the list: the question is
             * always "is the caret in a slash token now", not "was a slash key
             * just pressed".
             *
             * The button entry point is left alone here, since it is not tied to
             * any token and typing should not close a list the user just opened
             * deliberately.
             */
            if (skillMenu !== 'button') {
              const token = findSlashToken(value, event.target.selectionStart ?? value.length);
              if (token) {
                setSkillMenu('slash');
                setSkillQuery(token.query);
                // Back to the top: the ranking has changed under the old index,
                // so keeping it would highlight an unrelated row.
                setSkillIndex(0);
              } else if (skillMenu === 'slash') {
                closeSkillMenu();
              }
            }
            /**
             * Typing `@` at a word boundary opens the file list, and typing on
             * filters it. Driven from the value for the same reason as the slash
             * menu: the question is "is the caret in a mention now", not "was an
             * at-sign just pressed", so deleting back into one reopens the list.
             */
            {
              const mention = findMentionToken(
                value,
                event.target.selectionStart ?? value.length,
              );
              if (mention) {
                setMentionOpen(true);
                setMentionQuery(mention.query);
                setMentionIndex(0);
              } else if (mentionOpen) {
                closeMentionMenu();
              }
            }
            /**
             * Typing means the user has taken over from the recalled prompt, so
             * Down should stop walking forward through history.
             *
             * The recall itself sets the draft, which fires this same handler, so
             * the two have to be told apart: comparing against the text the recall
             * just wrote is what distinguishes "the user typed" from "we filled
             * this in". Without the check, stepping back twice reset the cursor
             * after the first step and the second returned the same entry again.
             */
            if (prompts.browsing && value !== recalledRef.current) prompts.reset();
          }}
          // Images are handled by the window-level listener (paste bubbles, and
          // handling them here too uploaded the same screenshot twice). Only a
          // long *text* paste is taken here: it becomes a file attachment, so
          // the agent reads it once instead of carrying it in every turn.
          onPaste={(event) => {
            const data = event.clipboardData;
            if (!data || Array.from(data.files ?? []).length > 0) return;
            const text = data.getData('text/plain');
            if (!text || !isLongPaste(text)) return;
            event.preventDefault();
            const caret = event.currentTarget.selectionStart ?? draftRef.current.length;
            const name = pasteFileName(text);
            const file = new File([text], name, { type: name.endsWith('.json') ? 'application/json' : 'text/plain' });
            // Remembered once saved, so "insert as text" can undo it.
            handlePastedFiles([file], (path) => setLongPaste({ text, path, caret }));
          }}
          onDragOver={(event) => {
            if (Array.from(event.dataTransfer?.types ?? []).includes('Files')) {
              event.preventDefault();
            }
          }}
          onDrop={(event) => {
            // Every dropped file, not only images. This read the clipboard
            // image filter, so dragging a source file or a log onto the
            // composer did nothing: no upload, no message, no error.
            const dropped = filesFromDrop(event.dataTransfer);
            if (dropped.length && handlePastedFiles(dropped)) event.preventDefault();
          }}
          onKeyDown={(event) => {
            const box = event.currentTarget;
            /**
             * While the skill list is open it owns the navigation keys.
             *
             * This has to come first. Enter would otherwise send the message
             * with a half-typed `/dep` in it, and Up would walk the prompt
             * history out from under an open menu. The list is a modal moment
             * inside the textarea, so for as long as it is showing, these keys
             * mean "move in the list" rather than what they usually mean.
             */
            if (skillMenu) {
              if (event.key === 'Escape') {
                event.preventDefault();
                closeSkillMenu();
                return;
              }
              if (event.key === 'ArrowDown') {
                event.preventDefault();
                // Wraps, because a list that stops dead at the bottom makes
                // reaching the last few entries a matter of counting.
                setSkillIndex((index) =>
                  visibleSkills.length ? (index + 1) % visibleSkills.length : 0,
                );
                return;
              }
              if (event.key === 'ArrowUp') {
                event.preventDefault();
                setSkillIndex((index) =>
                  visibleSkills.length
                    ? (index - 1 + visibleSkills.length) % visibleSkills.length
                    : 0,
                );
                return;
              }
              if (event.key === 'Enter' || event.key === 'Tab') {
                const chosen = visibleSkills[skillIndex];
                if (chosen) {
                  event.preventDefault();
                  chooseSkill(chosen);
                  return;
                }
                // Nothing matched, so the list is showing an empty state and
                // has no claim on Enter. Fall through and send the message.
                closeSkillMenu();
              }
            }
            /**
             * The file list owns the same keys while it is open, for the same
             * reason: Enter would otherwise send a message with a half-typed
             * `@src/` in it.
             */
            if (mentionOpen) {
              if (event.key === 'Escape') {
                event.preventDefault();
                closeMentionMenu();
                return;
              }
              if (event.key === 'ArrowDown') {
                event.preventDefault();
                setMentionIndex((index) =>
                  visibleFiles.length ? (index + 1) % visibleFiles.length : 0,
                );
                return;
              }
              if (event.key === 'ArrowUp') {
                event.preventDefault();
                setMentionIndex((index) =>
                  visibleFiles.length
                    ? (index - 1 + visibleFiles.length) % visibleFiles.length
                    : 0,
                );
                return;
              }
              if (event.key === 'Enter' || event.key === 'Tab') {
                const chosen = visibleFiles[mentionIndex];
                if (chosen) {
                  event.preventDefault();
                  chooseFile(chosen);
                  return;
                }
                closeMentionMenu();
              }
            }
            /**
             * Tab accepts the suggested reply.
             *
             * After the skill list, which claims Tab for its own completion, and
             * guarded on the suggestion existing so Tab still moves focus out of
             * an empty composer the way it always has. Swallowing Tab
             * unconditionally would trap keyboard users in the textarea.
             *
             * It fills the draft rather than sending, so the suggestion can be
             * edited before it goes. It is a starting point, not a decision.
             */
            if (event.key === 'Tab' && suggestion && !box.value) {
              event.preventDefault();
              setDraft(suggestion.text);
              return;
            }
            /**
             * Up and down walk the prompt history, as in a shell.
             *
             * Only when the caret is already at the very start (or end), so
             * arrowing through a multi-line prompt still moves the caret. That
             * boundary check is the whole reason this cannot be a bare keybind:
             * hijacking Up unconditionally would make editing anything longer
             * than one line impossible.
             */
            if (event.key === 'ArrowUp' && !event.shiftKey) {
              /**
               * Take Up from the very start of the text, or at any caret position
               * once already walking the history.
               *
               * The start-only rule is what keeps a multi-line prompt editable.
               * But a recall parks the caret at the *end* so the prompt is ready
               * to edit, which made the very next Up fail its own boundary check:
               * you could step back exactly once and no further. While browsing,
               * the arrows belong to the history until the user types or leaves.
               */
              const atStart = box.selectionStart === 0 && box.selectionEnd === 0;
              if (atStart || prompts.browsing) {
                const recalled = prompts.previous(box.value);
                if (recalled !== null) {
                  event.preventDefault();
                  recalledRef.current = recalled;
                  // Caret to the end, so the recalled prompt is ready to edit
                  // rather than needing a click first. Applied after the value
                  // commits; see pendingCaretRef.
                  pendingCaretRef.current = recalled;
                  setDraft(recalled);
                }
                return;
              }
            }
            if (event.key === 'ArrowDown' && !event.shiftKey) {
              const atEnd =
                box.selectionStart === box.value.length && box.selectionEnd === box.value.length;
              if (atEnd && prompts.browsing) {
                const recalled = prompts.next();
                if (recalled !== null) {
                  event.preventDefault();
                  recalledRef.current = recalled;
                  pendingCaretRef.current = recalled;
                  setDraft(recalled);
                }
                return;
              }
            }
            // Enter submits; Shift+Enter is a newline, matching every chat
            // input a developer already has muscle memory for. Which submit
            // depends on the turn: mid-turn on a steerable runtime it
            // processes, matching the primary button, because Enter and the
            // primary button doing different things with the same text is the
            // one way this row can mislead.
            if (event.key === 'Enter' && !event.shiftKey) {
              event.preventDefault();
              submitPrimary();
            }

            /**
             * Space, for hands-free dictation.
             *
             * While recording, one space stops the recording and nothing more.
             * The space would otherwise land in a box the user is not looking
             * at, and stopping is what they mean by pressing anything at all.
             * The transcript is left in the composer for the user to read and
             * send: speech recognition mishears names and commands, and a
             * gesture that sent on their behalf gave them no chance to catch it.
             *
             * Otherwise two quick spaces on an *empty* composer start
             * recording. Empty is what makes this safe to take: two spaces
             * after a full stop is ordinary typing, and hijacking it there
             * would corrupt a sentence as it was being written. The first
             * space is left alone, so a single space on an empty box still
             * just types a space.
             *
             * After Enter, deliberately. Enter is the primary send and must not
             * be reachable through this at all.
             */
            if (event.key === ' ' && !event.shiftKey && !event.metaKey && !event.ctrlKey) {
              if (dictation.state === 'recording') {
                event.preventDefault();
                dictation.stop();
                lastSpaceAtRef.current = 0;
                return;
              }
              /**
               * Nothing typed yet.
               *
               * Trimmed, because the first space of the gesture is allowed
               * through as an ordinary keystroke and so is sitting in the draft
               * by the time the second one arrives. Testing `draft` directly
               * made the second space see a non-empty box and the gesture never
               * fired at all.
               *
               * Read off the textarea rather than from React state, which lags
               * a keystroke behind: typing "Fix it.  Then test" quickly enough
               * had the second space see state from before the sentence and
               * start recording mid-prose, which is exactly the corruption this
               * guard exists to prevent. The DOM node is the truth at the
               * moment the key is pressed.
               */
              if (dictation.available && dictation.state === 'idle' && !box.value.trim()) {
                const now = Date.now();
                if (now - lastSpaceAtRef.current < DOUBLE_SPACE_MS) {
                  event.preventDefault();
                  lastSpaceAtRef.current = 0;
                  // Remove the first space, which was allowed through as an
                  // ordinary keystroke before it was known to be a gesture.
                  setDraft('');
                  void dictation.start();
                  return;
                }
                lastSpaceAtRef.current = now;
              }
            }
          }}
          rows={2}
          // A dragged height overrides the row count. Left unset by default so
          // the box stays exactly as it was for anyone who never drags it.
          style={composerHeight === null ? undefined : { height: `${composerHeight}px` }}
          placeholder={
            workingNow && working.word
              ? `${working.word}… (${working.seconds}s) · your message will queue`
              : running
                ? 'The agent may still be working. Your message will queue.'
                : // The suggestion reads as the message it would send, with the
                  // key that accepts it, so the offer and the way to take it are
                  // in the same place.
                  (suggestion ? `${suggestion.text}  (Tab)` : 'Send a prompt…')
          }
          aria-label="Message the agent"
          /**
           * A plain text box: no spellcheck, autocorrect, autocapitalise, or
           * inline predictions. In the macOS app's WKWebView each of these runs
           * AppKit text checking on every keystroke, outside anything a web
           * profile shows, and was the remaining source of jitter while typing.
           * Prompts are full of paths, identifiers and commands that autocorrect
           * would only damage anyway.
           */
          spellCheck={false}
          autoCorrect="off"
          autoCapitalize="off"
          autoComplete="off"
          {...{ writingsuggestions: 'false' }}
          // Chromeless inside the card: the card already draws the boundary, and
          // two nested borders looked like an input inside an input.
          className="resize-none border-0 bg-transparent px-2 py-1.5 text-sm leading-relaxed shadow-none focus:ring-0"
        />
        <WandError error={wand.error} />
        {attachments.length > 0 && (
          /**
           * Attachments sit with the message: right under the text, inside the
           * same box, as a strip you read as part of what you are sending.
           * They used to be a bar above the box, which read as something
           * separate (and pushed the box's top edge around as files came and
           * went). A pasted or attached image shows a small thumbnail, other
           * files a name; each has its own remove.
           *
           * The paths are still added to the message only at send
           * (composeMessage), so the draft stays a sentence.
           */
          <div className="flex flex-wrap gap-1.5 px-2 pb-1.5 pt-0.5" data-testid="composer-attachments">
            {attachments.map((item) => (
              <Tooltip
                key={item.path}
                side="top"
                content={
                  <span className="block max-w-xs">
                    {item.url && <img src={item.url} alt="" className="mb-1 max-h-40 w-full rounded object-contain" />}
                    <span className="block break-all font-mono text-[12px]">{item.path}</span>
                  </span>
                }
              >
                <span className="group inline-flex max-w-[15rem] items-center gap-1.5 rounded-lg border border-border bg-bg/70 p-0.5 pr-1 text-[12px] text-fg-muted" data-testid="composer-attachment">
                  {item.url ? (
                    <img src={item.url} alt="" className="h-9 w-9 shrink-0 rounded-md object-cover" />
                  ) : (
                    <span className="grid h-9 w-9 shrink-0 place-items-center rounded-md bg-bg-muted/60 text-fg-subtle">
                      <UIcon name="solar:document-text-bold-duotone" size={16} aria-hidden />
                    </span>
                  )}
                  <span className="min-w-0 truncate">{attachmentLabel(item.path)}</span>
                  <button
                    type="button"
                    onClick={() => {
                      // Take the path back out of the draft as well, or the agent
                      // is sent a file the user thought they had removed.
                      setDraft(
                        draftRef.current
                          .split('\n')
                          .filter((line) => line.trim() !== item.path)
                          .join('\n'),
                      );
                      releasePreview(item.url);
                      setAttachments((current) => current.filter((entry) => entry.path !== item.path));
                    }}
                    aria-label={`Remove ${attachmentLabel(item.path)}`}
                    className="grid h-5 w-5 shrink-0 place-items-center rounded text-fg-subtle transition-colors hover:text-danger"
                  >
                    <UIcon name="solar:close-circle-bold-duotone" size={14} aria-hidden />
                  </button>
                </span>
              </Tooltip>
            ))}
          </div>
        )}
        <div className="flex items-center justify-between gap-3 px-1">
            <span className="flex min-w-0 items-center gap-2">
              {/**
               * Attach a file or a folder.
               *
               * Paste and drag-and-drop already reached the same upload path,
               * and both require knowing they work. A visible control is what
               * makes attaching discoverable, and on a laptop trackpad
               * dragging a file into a browser window is genuinely awkward.
               *
               * Two entries rather than one input: `webkitdirectory` is what
               * lets a browser hand over a folder, and it cannot coexist with
               * plain file selection on a single element. The menu keeps that
               * browser limitation out of the user's way.
               */}
              <input
                ref={fileInputRef}
                type="file"
                multiple
                hidden
                onChange={(event) => {
                  const picked = Array.from(event.target.files ?? []);
                  if (picked.length) handlePastedFiles(picked);
                  // Cleared so re-picking the same file fires onChange again;
                  // without this, attaching a file, removing it and attaching
                  // it once more silently does nothing.
                  event.target.value = '';
                }}
              />
              <input
                ref={folderInputRef}
                type="file"
                multiple
                hidden
                // Not in React's DOM typings, and the only way to pick a
                // directory in Chromium and WebKit.
                {...({ webkitdirectory: '' } as Record<string, string>)}
                onChange={(event) => {
                  const picked = Array.from(event.target.files ?? []);
                  if (picked.length) handlePastedFiles(picked);
                  event.target.value = '';
                }}
              />
              <Tooltip side="top" content="Attach a file or a folder to this message.">
                <button
                  type="button"
                  aria-haspopup="menu"
                  aria-expanded={attachMenuOpen}
                  aria-label="Attach a file or folder"
                  onClick={() => setAttachMenuOpen((open) => !open)}
                  className="flex shrink-0 items-center gap-1 rounded-md px-1.5 py-1 text-[12px] text-fg-muted transition-colors hover:bg-bg-subtle hover:text-fg"
                >
                  <UIcon name="solar:paperclip-bold-duotone" size={15} aria-hidden />
                  <span className="hidden sm:inline">Attach</span>
                </button>
              </Tooltip>
              {attachMenuOpen && (
                <>
                  {/* Click-away, as a sibling rather than a window listener:
                      the listener would also have to ignore the button that
                      opened it, which is the usual source of a menu that
                      cannot be opened at all. */}
                  <button
                    type="button"
                    aria-hidden
                    tabIndex={-1}
                    onClick={() => setAttachMenuOpen(false)}
                    className="fixed inset-0 z-20 cursor-default"
                  />
                  <span
                    role="menu"
                    className="absolute bottom-10 left-2 z-30 flex flex-col overflow-hidden rounded-lg border border-border bg-bg py-1 shadow-lg"
                  >
                    <button
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setAttachMenuOpen(false);
                        fileInputRef.current?.click();
                      }}
                      className="flex items-center gap-2 px-3 py-1.5 text-left text-[13px] text-fg transition-colors hover:bg-bg-subtle"
                    >
                      <UIcon name="solar:file-bold-duotone" size={15} aria-hidden />
                      Files…
                    </button>
                    <button
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setAttachMenuOpen(false);
                        folderInputRef.current?.click();
                      }}
                      className="flex items-center gap-2 px-3 py-1.5 text-left text-[13px] text-fg transition-colors hover:bg-bg-subtle"
                    >
                      <UIcon name="solar:folder-bold-duotone" size={15} aria-hidden />
                      Folder…
                    </button>
                  </span>
                </>
              )}
              {/* The wand, beside Dictate: both are ways to fill the box. */}
              <TextWandButton wand={wand} testId="composer-wand" inline />
              {/* Dictation. Shown only when a local speech server answered: a
                  mic that can only ever fail is worse than no mic at all. */}
              {dictation.available && (
                <button
                  type="button"
                  aria-pressed={dictation.state === 'recording'}
                  disabled={dictation.state === 'transcribing'}
                  title={
                    dictation.state === 'recording'
                      ? 'Stop recording and send (or press space)'
                      : dictation.state === 'transcribing'
                        ? 'Transcribing…'
                        : // The gesture is told here because a keystroke nobody
                          // mentions is a keystroke nobody uses, and this is the
                          // control someone looking for the microphone finds.
                          'Dictate a prompt (or press space twice)'
                  }
                  aria-label={
                    dictation.state === 'recording' ? 'Stop recording' : 'Dictate a prompt'
                  }
                  onClick={() => dictation.toggle()}
                  className={`flex shrink-0 items-center gap-1 rounded-md px-1.5 py-1 text-[12px] transition-colors ${
                    dictation.state === 'recording'
                      ? 'bg-danger/15 text-danger'
                      : 'text-fg-muted hover:bg-bg-subtle hover:text-fg'
                  }`}
                >
                  <UIcon
                    name={
                      dictation.state === 'recording'
                        ? 'solar:stop-circle-bold-duotone'
                        : 'solar:microphone-3-bold-duotone'
                    }
                    size={15}
                    aria-hidden
                    // A recording indicator that does not move is easy to
                    // leave running by accident.
                    className={dictation.state === 'recording' ? 'animate-pulse' : undefined}
                  />
                  <span className="hidden sm:inline">
                    {dictation.state === 'recording'
                      ? 'Stop'
                      : dictation.state === 'transcribing'
                        ? 'Transcribing…'
                        : 'Dictate'}
                  </span>
                </button>
              )}
              {/* Keyboard hints, behind an icon.

                  They were a permanent strip of text under the composer, which
                  is a poor trade: they are read once and then never again, but
                  they took a line of the surface forever and competed with the
                  buttons beside them. An affordance you have already learned
                  should be recoverable, not always present.

                  Uploading is the exception and stays inline: it is transient
                  state about something happening now, not a reminder. */}
              {uploading > 0 ? (
                <span className="min-w-0 truncate text-[12px] text-fg-subtle">
                  {`Saving ${uploading} file${uploading === 1 ? '' : 's'}…`}
                </span>
              ) : (
                <Tooltip
                  side="top"
                  content={
                    <span className="flex flex-col gap-1 text-[12px]">
                      <span>
                        {/* Named for what it will do right now. Mid-turn on a
                            steerable runtime Enter processes, and a hint that
                            still read "send" would be the one place left
                            describing the old behaviour. */}
                        <Key>↵</Key> {running && can.steer ? 'process' : 'send'}
                      </span>
                      <span>
                        <Key>⇧↵</Key> newline
                      </span>
                      <span>
                        <Key>/</Key> skills
                      </span>
                      <span>
                        <Key>@</Key> files
                      </span>
                      {running && (
                        <span>
                          <Key>esc</Key> interrupt
                        </span>
                      )}
                      <span>Markdown supported</span>
                      {suggestion && (
                        <span>
                          <Key>⇥</Key> accept suggestion
                        </span>
                      )}
                      <span>Drop or paste to attach</span>
                    </span>
                  }
                >
                  <span
                    // Focusable, so the hints are reachable from the keyboard,
                    // which is the very audience that wants them.
                    tabIndex={0}
                    role="button"
                    aria-label="Keyboard shortcuts"
                    className="flex shrink-0 items-center rounded-md px-1 py-1 text-fg-subtle transition-colors hover:bg-bg-subtle hover:text-fg focus:outline-none focus-visible:ring-1 focus-visible:ring-brand-500/60"
                  >
                    <UIcon name="solar:info-circle-linear" size={15} aria-hidden />
                  </span>
                </Tooltip>
              )}
            </span>
            {/* Both things you can do with the draft, side by side.

                Steer used to live on its own row below the card, under a
                sentence of prose, which put a paragraph between two buttons
                that act on the same text and made the composer grow a whole
                row the moment a turn started. Choosing between two actions
                means seeing them together; the difference between them is
                explained on hover, where an explanation belongs once it has
                been read.

                Everything here acts on the draft. Correcting the prompt the
                agent is already working on is not that: it acts on a message
                in the transcript, so it is offered on that message instead of
                here, where it sat next to an unrelated empty text box and read
                as though it would edit whatever had been typed. */}
            <span className="flex shrink-0 items-center gap-2">
              {/* The model, as a chip beside Send (ROADMAP T7, D10): it is
                  chosen while writing, so it sits with the other things you
                  act on while writing. Short name only; the full provider and
                  model are in the tooltip and the dialog. */}
              <Tooltip
                side="top"
                content={snap?.model ? `${snap.provider ? `${snap.provider} · ` : ''}${snap.model}. Click to change.` : 'Choose a model'}
              >
                <button
                  type="button"
                  onClick={() => setChoosingModel(true)}
                  data-testid="model-chip"
                  aria-label={snap?.model ? `Model ${snap.model}, change` : 'Choose model'}
                  className="inline-flex h-7 max-w-[10rem] items-center gap-1 rounded-lg border border-border/80 bg-bg-subtle/60 px-2 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg"
                >
                  <span className="truncate">{snap?.model ? shortModelName(snap.model) : 'Model'}</span>
                  <UIcon name="solar:alt-arrow-down-linear" size={12} aria-hidden />
                </button>
              </Tooltip>
              {/* The label says what the button will actually do.

                  Mid-turn the message does not go anywhere: it waits for the
                  turn to end. Calling that "Send" describes the click rather
                  than the outcome, and the composer's own placeholder already
                  says it will queue, so the button was disagreeing with the
                  field above it.

                  Secondary while a turn runs, primary otherwise. Mid-turn the
                  action worth having is redirecting the agent now; queuing is
                  the fallback, and the two swap emphasis rather than position,
                  so the button under the pointer does not change meaning as a
                  turn starts. */}
              {remembering && (
                // Where the memory goes, switchable (question 17).
                <Tooltip
                  side="top"
                  content={memoryScope === 'project' ? 'Remember for this project. Click for every project.' : 'Remember for every project. Click for this project only.'}
                >
                  <button
                    type="button"
                    data-testid="memory-scope"
                    onClick={() => {
                      const next = memoryScope === 'project' ? 'global' : 'project';
                      setMemoryScope(next);
                      window.localStorage.setItem('jcode-manager.memory-scope', next);
                    }}
                    className="inline-flex h-7 items-center gap-1 rounded-lg border border-brand-500/40 bg-brand-500/10 px-2 text-[12px] text-fg transition-colors hover:bg-brand-500/20"
                  >
                    <UIcon name={memoryScope === 'project' ? 'solar:folder-with-files-linear' : 'solar:globus-linear'} size={13} aria-hidden />
                    {memoryScope === 'project' ? 'This project' : 'All projects'}
                  </button>
                </Tooltip>
              )}
              {remembering ? (
                <Button size="sm" variant="primary" onClick={submit} disabled={remember.isPending} data-testid="remember-button">
                  {remember.isPending ? 'Saving…' : 'Remember'}
                </Button>
              ) : (
                <Button
                  size="sm"
                  variant={running && can.steer ? 'secondary' : 'primary'}
                  onClick={submit}
                  disabled={!canSend || send.isPending}
                >
                  {send.isPending ? (running ? 'Queueing…' : 'Sending…') : running ? 'Queue' : 'Send'}
                </Button>
              )}
              {running && can.steer && (
                // Only while running: steering an idle session is just a
                // message, and offering it there would suggest two ways to do
                // one thing. And only where the runtime has it: Claude Code
                // runs a turn as a subprocess with nothing to redirect.
                <Tooltip
                  side="top"
                  content="Redirects the agent now, instead of waiting for this turn to finish."
                >
                  <Button
                    size="sm"
                    onClick={processNow}
                    disabled={!canSend || steer.isPending}
                    // The tooltip is not readable by a screen reader, so the
                    // same distinction is carried in the accessible name.
                    aria-label="Process now: redirect the agent instead of queuing"
                  >
                    {steer.isPending ? 'Processing…' : 'Process'}
                  </Button>
                </Tooltip>
              )}
            </span>
          </div>
        </div>
        {steer.isError && (
          <p className="mt-2 text-xs text-danger">{(steer.error as Error).message}</p>
        )}
        {remembering && !remember.isPending && (
          <p className="mt-2 text-xs text-fg-muted" data-testid="memory-hint">
            Starts with <code>#</code>: this will be saved as a memory, not sent. Press Enter or Remember.
          </p>
        )}
        {remember.isError && (
          <p className="mt-2 text-xs text-danger">{(remember.error as Error).message}</p>
        )}
        {remembered && !remembering && (
          <p className="mt-2 flex items-center gap-1.5 text-xs text-fg-muted" data-testid="memory-saved">
            <UIcon name="solar:check-circle-linear" size={13} className="text-success" aria-hidden />
            Remembered {remembered.scope === 'global' ? 'for every project' : 'for this project'}: “{remembered.content}”
            <button type="button" onClick={() => setRemembered(null)} className="underline decoration-dotted">
              Dismiss
            </button>
          </p>
        )}
        {send.isError && (
          <p className="mt-2 text-xs text-danger">{(send.error as Error).message}</p>
        )}
        {dictation.error && (
          // Same treatment as a failed paste: a silent failure would look like
          // the microphone simply not working.
          <p className="mt-2 text-xs text-danger">{dictation.error}</p>
        )}
        {longPaste && (
          <p className="mt-2 text-xs text-fg-muted">
            Pasted {describePaste(longPaste.text)} as a file, so it does not fill the conversation.{' '}
            <button
              type="button"
              onClick={() => {
                const { text, path, caret } = longPaste;
                const current = draftRef.current;
                const at = Math.min(caret, current.length);
                setDraft(current.slice(0, at) + text + current.slice(at));
                setAttachments((items) => items.filter((item) => item.path !== path));
                setLongPaste(null);
              }}
              className="underline decoration-dotted"
            >
              Insert as text instead
            </button>
          </p>
        )}
        {pasteError && (
          // Saying so beats a screenshot vanishing with no explanation.
          <p className="mt-2 text-xs text-danger">
            {pasteError}{' '}
            <button
              type="button"
              onClick={() => setPasteError(null)}
              className="underline decoration-dotted"
            >
              Dismiss
            </button>
          </p>
        )}
      </footer>
      </div>

      {panelOpen && (
        <SessionPanel
          sessionId={sessionId}
          snapshot={snap}
          // A finished turn is when the counts and the plan have actually moved,
          // so that is when the panel is worth re-reading.
          refreshKey={turnsCompleted}
          onClose={closePanel}
          onOpenPage={onOpenPage}
        />
      )}
    </div>
  );
}

/**
 * Whether the details panel is open, remembered across sessions and reloads.
 *
 * Kept here rather than in component state because closing it once and having it
 * reappear on the next session is exactly the kind of small betrayal that makes
 * a panel feel imposed rather than offered.
 */
const PANEL_KEY = 'jcode-manager.panelOpen';

function usePanelPreference(): [boolean, (open: boolean) => void] {
  const [open, setOpenState] = useState(() => {
    try {
      const stored = window.localStorage.getItem(PANEL_KEY);
      // An explicit choice is honoured on every screen: someone who opened the
      // panel on a phone meant it.
      if (stored !== null) return stored !== 'false';
      // Otherwise default to open, because the panel is the point of the
      // feature and it is one click to dismiss. Except where it would cover the
      // transcript: on a phone it is a sheet over the conversation rather than a
      // column beside it, so defaulting to open would hide the thing the
      // session was opened to read.
      return !matchesCompact();
    } catch {
      return true;
    }
  });
  const setOpen = useCallback((next: boolean) => {
    setOpenState(next);
    try {
      window.localStorage.setItem(PANEL_KEY, String(next));
    } catch {
      /* a browser refusing storage must not break the toggle */
    }
  }, []);
  return [open, setOpen];
}


/**
 * One transcript entry.
 *
 * The layout is the reading experience, so it is deliberate rather than default:
 *
 *  - A measure. Assistant prose ran the full width of a 1440px window, which is
 *    roughly 200 characters per line and genuinely hard to read; typographic
 *    guidance puts the comfortable range near 65-80. It is capped instead.
 *  - Sides. The user's messages sit right and tinted, the agent's sit left and
 *    plain, so who said what is answered by position before anything is read.
 *  - A bubble only where it earns one. Wrapping the agent's long markdown in a
 *    card boxes in code blocks and tables; its text sits directly on the page,
 *    which is what every serious reading surface does.
 */
/**
 * One message, memoised.
 *
 * Without this, typing in the composer re-rendered every visible transcript
 * row, and each row re-parsed its markdown from scratch: a CPU profile taken
 * while typing was dominated by react-markdown and remark-gfm, not by the
 * textarea. A transcript message never changes once written, so that work was
 * pure waste on the keystroke path — the one place latency is felt directly.
 *
 * Safe because the props are three values, not a closure over parent state.
 * `onEdit` is a fresh arrow only for the single in-flight row, which is the
 * one row that should re-render anyway; it is `undefined` and therefore stable
 * for every other row.
 *
 * Measured on a real long session: 4.0ms median blocking per keystroke before,
 * 1.1ms after.
 */
const TranscriptEntry = memo(function TranscriptEntry({
  entry,
  onEdit,
  editPending,
}: {
  entry: Entry;
  /**
   * Offered only on the message the agent is currently working on, so passing
   * nothing is the normal case and means this message is not editable.
   */
  onEdit?: () => void;
  editPending?: boolean;
}) {
  if (entry.kind === 'tool') return <ToolEntry entry={entry} />;

  if (entry.kind === 'user') {
    return (
      <div className="flex justify-end">
        {/* `group` so the edit control can stay out of the way until this
            message is pointed at: a button on every reread of a prompt is
            visual noise, and a transcript is read far more often than it is
            corrected. It is always in the DOM and reachable by keyboard, so
            hover is a visual refinement rather than the only way in. */}
        <div className="group flex max-w-[85%] flex-col items-end gap-1">
        {/* `max-w-full`: the bubble is an item in a *column* flex container, so
            it is sized on the cross axis and shrink-to-fit means max-content.
            An unbreakable path therefore made the bubble wider than the 85% cap
            on its parent, and because the row is `justify-end` the excess hung
            off the left. `min-w-0` does not help here: in a column the
            automatic minimum size applies to the height, not the width.
            Capping the width gives the text something to wrap against. */}
        <div className="max-w-full rounded-2xl rounded-br-md border border-brand-500/25 bg-brand-500/10 px-3.5 py-2.5 text-sm leading-relaxed text-fg shadow-sm">
          {/* Markdown, like every other party's text.

              People write prompts with structure: numbered requirements,
              backticked paths, fenced snippets, occasionally a table. Printed
              as plain text those showed their markers raw, so a prompt read
              worse in the transcript than the model's reply to it, and pasted
              code lost its formatting exactly where it mattered.

              The renderer sanitizes, so this does not become an HTML injection
              route for anything pasted into the composer. */}
          <MarkdownView source={entry.text} className="md-transcript" />
        </div>
        {/* Icons, not words.

            "Edit prompt" as a text link took a whole line under the bubble and
            read as part of the conversation rather than as a control. The icon
            keeps its sentence as an accessible name and a tooltip, so nothing
            depends on recognising a glyph.

            Copy used to sit beside it and is gone: hidden with opacity, it kept
            its height in a virtualized list and made scrolling jitter. Prompt
            text is selectable like any other text. */}
        <div className="flex items-center gap-0.5 opacity-0 transition focus-within:opacity-100 group-hover:opacity-100">
          {onEdit && (
            <Tooltip
              side="bottom"
              content={editPending ? 'Resending…' : 'Edit: stop this turn and run a corrected version'}
            >
              <button
                type="button"
                onClick={onEdit}
                disabled={editPending}
                className="rounded-md p-1 text-fg-muted transition hover:bg-surface-2 hover:text-fg disabled:opacity-60"
                // Says what it acts on, because a screen reader user meets this
                // control without the position that makes it obvious visually.
                aria-label="Edit this prompt: stop the current turn and run a corrected version"
              >
                <UIcon
                  name={editPending ? 'solar:refresh-linear' : 'solar:pen-2-linear'}
                  size={14}
                  className={editPending ? 'animate-spin' : undefined}
                  aria-hidden
                />
              </button>
            </Tooltip>
          )}
        </div>
        </div>
      </div>
    );
  }

  if (entry.kind === 'error') {
    /**
     * An error should be unmissable while scrolling.
     *
     * It already had a tinted card and the word "Error", which is easy to skim
     * past in a wall of tool rows. Three reinforcing signals now: a red left
     * rule that runs the height of the card and catches the eye at the margin,
     * a symbol, and the message itself in bold rather than the same weight as
     * ordinary prose.
     *
     * The symbol is a real glyph with a text alternative, not a bare emoji: an
     * emoji alone is announced by its unicode name, so a screen reader would
     * read "cross mark" before the sentence that matters.
     */
    return (
      <div className="rounded-xl border border-danger/30 border-l-4 border-l-danger bg-danger/10 px-3.5 py-2.5">
        <p className="flex items-center gap-1.5 text-[12px] font-semibold uppercase tracking-wide text-danger">
          <UIcon name="solar:danger-triangle-bold" size={14} aria-hidden />
          Error
        </p>
        {/* Plain `text-danger`: this theme gives the colour no numeric scale, so
            a shaded variant would compile to nothing and leave the message at
            default weight and colour, which is the failure being fixed here. */}
        <p className="mt-1 whitespace-pre-wrap break-words text-sm font-semibold text-danger">
          {entry.text}
        </p>
        {entry.detail && (
          // The friendly message says "see details", so the details have to be
          // here. Collapsed by default because the raw text is usually a wall
          // of provider JSON, and open on demand because when the friendly
          // message is the generic fallback this is the only thing that says
          // what actually went wrong.
          <details className="group mt-2">
            <summary className="flex cursor-pointer select-none items-center gap-1.5 text-xs font-medium text-danger/80 marker:content-['']">
              <span className="transition-transform group-open:rotate-90">›</span>
              Raw message
            </summary>
            <pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-bg/60 p-2 font-mono text-[12px] leading-relaxed text-fg-muted">
              {formatErrorDetail(entry.detail)}
            </pre>
          </details>
        )}
      </div>
    );
  }

  if (entry.kind === 'reasoning') {
    return (
      <details className="group rounded-xl border border-border/70 bg-bg-subtle/30 px-3 py-2 transition-colors hover:border-border">
        <summary className="flex cursor-pointer select-none items-center gap-1.5 text-xs font-medium text-fg-muted marker:content-['']">
          <span className="text-fg-subtle transition-transform group-open:rotate-90">›</span>
          Reasoning{entry.streaming ? ' (thinking…)' : ''}
        </summary>
        <p className="mt-2 whitespace-pre-wrap break-words text-xs leading-relaxed text-fg-muted">
          {entry.text}
        </p>
      </details>
    );
  }

  if (entry.kind === 'system' || entry.kind === 'notice') {
    // jcode writes markdown into these too, e.g. a background task summary with
    // bold labels, inline code, and a fenced block. Printing them as plain text
    // showed the markers raw. Truncation happens first, because a summary can
    // carry a whole command's output and this is a one-line notice.
    //
    // Centred between two rules: it reads as a break in the conversation rather
    // than as something either party said.
    return (
      <div className="flex items-center gap-3 py-0.5">
        <span className="h-px flex-1 bg-border/60" aria-hidden />
        <div className="max-w-[70%] text-center text-xs text-fg-subtle">
          <MarkdownView source={truncate(entry.text, 300)} className="md-transcript text-xs" />
        </div>
        <span className="h-px flex-1 bg-border/60" aria-hidden />
      </div>
    );
  }

  /**
   * The agent's reply.
   *
   * Copy belongs here as much as on a prompt, and arguably more: an answer is
   * the thing people lift out of a transcript, a command to run or a snippet to
   * paste. It is offered only once the text has settled, because copying a
   * half-streamed reply gives a truncated one.
   *
   * `group` and the hover reveal mirror the user's message, so the same gesture
   * works on both sides of the conversation. No bubble here, though, so the
   * control sits under the prose rather than beside it.
   */
  return (
    <div className="group">
      {entry.streaming ? (
        // While streaming, render as plain text: markdown is half-written and
        // reformatting on every delta makes the output jump around.
        <div className="whitespace-pre-wrap break-words text-sm leading-relaxed text-fg">
          {entry.text}
          <span className="ml-0.5 inline-block h-3.5 w-[2px] translate-y-0.5 animate-pulse rounded-full bg-brand-400" />
        </div>
      ) : (
        // Settled text renders as markdown. Agents emit it constantly, and the
        // library's renderer sanitizes, so no raw HTML from a model reaches the
        // DOM.
        <MarkdownView source={entry.text} className="md-transcript text-sm leading-relaxed" />
      )}
      {/* No copy control here any more.

          It was a hover-revealed row that still occupied its own height and
          margin, since hiding it used opacity rather than display. In a
          virtualized transcript that is height the list has to measure for
          every settled reply, and scrolling visibly jittered as rows entered
          and left the viewport.

          The text is selectable, which is the ordinary way to copy part of an
          answer, and usually the part rather than all of it. */}
    </div>
  );
});

/**
 * A keycap, for the composer's hint line.
 *
 * Drawn rather than written as plain text so the shortcuts scan as keys at a
 * glance instead of as a sentence the eye has to parse.
 */
function Key({ children }: { children: React.ReactNode }) {
  return (
    <kbd className="rounded border border-border bg-bg-muted/60 px-1 py-px font-sans text-[12px] leading-none text-fg-muted">
      {children}
    </kbd>
  );
}

function truncate(text: string, max: number): string {
  return text.length <= max ? text : `${text.slice(0, max)}…`;
}

/**
 * Make a provider error readable.
 *
 * These arrive as one long line of JSON. The useful sentence is buried inside
 * it, so an object with a `message` is unwrapped to that sentence, and anything
 * else is pretty-printed. Text that is not JSON is returned unchanged, which is
 * the common case for harness errors.
 */
export function formatErrorDetail(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return raw;
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const inner = (parsed as { error?: unknown }).error;
      if (inner && typeof inner === 'object') {
        const message = (inner as { message?: unknown }).message;
        if (typeof message === 'string' && message.length > 0) return message;
      }
      const message = (parsed as { message?: unknown }).message;
      if (typeof message === 'string' && message.length > 0) return message;
    }
    return JSON.stringify(parsed, null, 2);
  } catch {
    // Not valid JSON after all. The raw text is still the most useful thing
    // available, so it is shown rather than swallowed.
    return raw;
  }
}

/**
 * A local preview URL for a pasted image, or null when the browser cannot make
 * one. Never throws: by the time this is called the upload has already
 * succeeded, so losing the thumbnail must not be reported as a failed paste.
 */
function previewUrl(file: File): string | null {
  try {
    return URL.createObjectURL(file);
  } catch {
    return null;
  }
}

/**
 * The name to show on an attachment chip.
 *
 * The full path is sixty characters of directory and the chip has room for a
 * word, so this reduces it to the part that confirms the right file landed.
 *
 * The server's timestamp prefix is dropped too. It exists so two drops of the
 * same file cannot overwrite each other, which is a filesystem concern; on
 * screen it pushed the actual filename out of the truncation, and a chip reading
 * "20260831-050558.175-ma…" identifies nothing. The full name, prefix included,
 * is still on hover and still what gets sent.
 */
export function attachmentLabel(path: string): string {
  const cut = path.lastIndexOf('/');
  const name = cut >= 0 && cut < path.length - 1 ? path.slice(cut + 1) : path;
  // `20260831-050558.175-main.go` -> `main.go`, and a pasted screenshot's
  // `pasted-20260831-050558.175.png` keeps its generated name, which is all it
  // has.
  const dropped = name.match(/^\d{8}-\d{6}\.\d{3}-(.+)$/);
  return dropped ? dropped[1] : name;
}

/** Release a preview URL, tolerating a browser that never made one. */
function releasePreview(url: string): void {
  // Non-image attachments carry no preview, so there is nothing to revoke.
  if (!url) return;
  try {
    URL.revokeObjectURL(url);
  } catch {
    /* nothing to release */
  }
}

/**
 * Narrow the model list.
 *
 * Every whitespace-separated word must appear somewhere in the name, so
 * "sonnet 5" finds `anthropic/claude-sonnet-5` without demanding the exact
 * order. Exported for tests, since this is the only thing standing between the
 * user and a 500-row list.
 */
/**
 * What changing the model actually does, said for the runtime doing it.
 *
 * Both subprocess runtimes take the model per invocation, so a change applies
 * from the next turn rather than to the answer being written now. jcode is the
 * one with a live process whose model is being changed underneath it.
 *
 * Extracted and exported because the wording drifted while inline: Claude Code
 * was corrected and Codex was left being told the change happened "in jcode
 * itself", which is a runtime it has nothing to do with. The condition was
 * written for one runtime where the fact is about both.
 */
export function modelChangeNote(runtime?: string): string {
  if (runtime === 'claude-code' || runtime === 'codex') {
    return 'Applies to this session\u2019s next turn.';
  }
  return 'This changes the model in jcode itself, for this session only.';
}

/**
 * Put a turn's reasoning above the answer it produced.
 *
 * The model reasons and then replies, so that is the order to read them in.
 * They arrive in that order too, but the transcript is (history + live
 * events): the answer is already in the refetched history while the reasoning
 * survives only as a live event, so appending the events puts the thinking
 * below the conclusion it led to.
 *
 * Only a trailing run is moved, and only above the assistant text it belongs
 * to. Reordering anything further back would rewrite a conversation that has
 * already settled.
 */
export function orderReasoningBeforeAnswers(entries: Entry[]): Entry[] {
  const last = entries[entries.length - 1];
  if (!last || last.kind !== 'reasoning') return entries;

  // The assistant text this reasoning preceded: the final run of answers.
  let start = entries.length - 1;
  while (start > 0 && entries[start - 1].kind === 'reasoning') start -= 1;

  let answerAt = start - 1;
  while (answerAt >= 0 && entries[answerAt].kind === 'assistant') answerAt -= 1;
  answerAt += 1;
  if (answerAt >= start) return entries;

  const reasoning = entries.slice(start);
  return [...entries.slice(0, answerAt), ...reasoning, ...entries.slice(answerAt, start)];
}

export function filterModels(models: string[], query: string): string[] {
  const terms = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (terms.length === 0) return models;
  return models.filter((model) => {
    const name = model.toLowerCase();
    return terms.every((term) => name.includes(term));
  });
}

/**
 * The model's short name for the chip beside Send: "claude-opus-5-5" reads as
 * "opus-5-5", "gpt-5.1-codex" stays, provider prefixes and date stamps go.
 */
export function shortModelName(model: string): string {
  let name = model.split('/').pop() ?? model;
  name = name.replace(/^(claude|anthropic)[-.]/i, '');
  name = name.replace(/[-@]20\d{6}$/, '');
  return name;
}
