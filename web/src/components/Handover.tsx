import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { TextWandButton, WandError, usePromptWand } from './TextWand';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Kbd, Modal, Spinner, UIcon } from '@equal-work/ui';
import { api, ApiError, type Group, type InboxItem, type Runtime, type SessionSummary } from '../lib/api';
import { HomeComposer, DEFAULT_WORKING_DIR } from './HomeComposer';
import { RuntimeIcon } from './RuntimeIcon';
import { StateIcon, AttentionIcon, sessionLabel } from './StateBadge';

/**
 * Handing an inbox item to an expert: an agent session that does the work.
 *
 * Two choices, named for what they mean to you rather than how they work:
 *   - "A new expert": start a session in a folder, with the conversation as
 *     its brief.
 *   - "An expert already on it": send the conversation to a session you have
 *     (the one on this client's repo, the one fixing this bug), as a new
 *     message. Suggestions come first: sessions in the folder this item
 *     mentions, then ones running now, then the most recent.
 *
 * Either way the session is linked back to the item, and the item shows that
 * session's live state instead of the button.
 */

export type HandoverTarget = { kind: 'new'; prompt: string; runtime: Runtime; workingDir: string; groupId: string | null } | { kind: 'existing'; sessionId: string; prompt: string };

/** Sessions to suggest for an item, best first, with why. */
export function rankExperts(sessions: SessionSummary[], item: InboxItem | null, query: string, limit = 40) {
  const needle = query.trim().toLowerCase();
  const text = item ? `${item.title} ${item.summary} ${item.fullContent ?? ''}`.toLowerCase() : '';
  const scored = sessions
    .filter((s) => !s.archived && s.runtime !== 'terminal')
    .filter((s) => !needle || `${sessionLabel(s)} ${s.project ?? ''} ${s.workingDir ?? ''}`.toLowerCase().includes(needle))
    .map((s) => {
      const project = (s.project ?? '').toLowerCase();
      const mentions = project.length > 2 && text.includes(project);
      const running = s.state === 'RUNNING';
      const linked = item?.sessionId === s.sessionId;
      const reason = linked ? 'Already on this' : mentions ? `Works in ${s.project}` : running ? 'Working now' : '';
      const score = (linked ? 1000 : 0) + (mentions ? 100 : 0) + (running ? 10 : 0) + (s.updatedAt ? new Date(s.updatedAt).getTime() / 1e13 : 0);
      return { session: s, reason, score };
    });
  return scored.sort((a, b) => b.score - a.score).slice(0, limit);
}

/** Every group in the tree, flattened in the order the sidebar shows them, with the nesting kept for the indent. */
export function flattenGroupTree(groups: Group[], depth = 0): { id: string; name: string; depth: number }[] {
  return groups.flatMap((g) => [{ id: g.id, name: g.name, depth }, ...flattenGroupTree(g.children ?? [], depth + 1)]);
}

/**
 * The one way to pick an agent: every group, its agents under it (ungrouped ones last), and a search box that
 * filters by name, folder or group. Used by "Hand over to an expert", the triage "hand to" choice and the routine
 * form, so the three look and behave the same.
 *
 *   - Within a group the agents come best first (already on this, works in this project, working now, newest).
 *   - A group with no match is hidden while searching; with no search, every group shows, empty ones too, so the
 *     structure you built in the sidebar is the structure you see.
 *   - `none`, when given, is a first row for "no agent chosen" (the triage hand-to is optional).
 *   - `keep` keeps one agent listed even when the search or the list cap would hide it (an agent being edited).
 *   - `exclude` hides agents that cannot be chosen here (already given to another role, or busy elsewhere).
 */
export function AgentList({
  item = null,
  value,
  onChange,
  none,
  keep,
  exclude,
  compact = false,
  testId = 'agent-list',
}: {
  item?: InboxItem | null;
  value?: string | null;
  onChange: (id: string | undefined) => void;
  none?: string;
  keep?: { id: string; label: string };
  exclude?: ReadonlySet<string>;
  compact?: boolean;
  testId?: string;
}) {
  const sessions = useQuery({ queryKey: ['sessions', 'handover'], queryFn: () => api.sessions({ limit: 200 }), staleTime: 15_000 });
  const groups = useQuery({ queryKey: ['groups'], queryFn: api.groups, staleTime: 10_000 });
  // Both must be in before anything is listed, or every agent flashes under "Not in a group" until the groups arrive.
  const loading = sessions.isLoading || groups.isLoading;
  const [q, setQ] = useState('');
  const all = Array.isArray(sessions.data?.items) ? sessions.data.items : [];
  const flat = useMemo(() => flattenGroupTree(groups.data?.items ?? []), [groups.data]);
  const needle = q.trim().toLowerCase();
  const sections = useMemo(() => {
    const ranked = rankExperts(all, item, '', 500).filter((r) => !exclude?.has(r.session.sessionId) || r.session.sessionId === value).filter(
      (r) => !needle || `${sessionLabel(r.session)} ${r.session.project ?? ''} ${r.session.workingDir ?? ''}`.toLowerCase().includes(needle) || (flat.find((g) => g.id === r.session.groupId)?.name ?? '').toLowerCase().includes(needle),
    );
    const known = new Set(flat.map((g) => g.id));
    const out = flat.map((g) => ({ id: g.id, name: g.name, depth: g.depth, rows: ranked.filter((r) => r.session.groupId === g.id) }));
    out.push({ id: '', name: 'Not in a group', depth: 0, rows: ranked.filter((r) => !r.session.groupId || !known.has(r.session.groupId)) });
    return out.filter((sec) => sec.rows.length > 0 || (!needle && sec.id !== ''));
  }, [all, item, needle, flat, exclude, value]);
  const shown = new Set(sections.flatMap((sec) => sec.rows.map((r) => r.session.sessionId)));
  const kept = !loading && keep && value === keep.id && !shown.has(keep.id) ? keep : null;
  const row = 'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[12.5px]';
  const pick = (on: boolean) => `${row} ${on ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg'}`;
  const nothing = !loading && sections.every((sec) => sec.rows.length === 0) && !kept;
  return (
    <div className="min-w-0" data-testid={testId}>
      <div className="flex h-8 items-center gap-2 rounded-lg border border-border/70 bg-bg-subtle/50 px-2.5 focus-within:border-brand-500/50">
        <UIcon name="solar:magnifer-linear" size={14} className="text-fg-subtle" aria-hidden />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find an agent by name, folder or group" aria-label="Find an agent" className="min-w-0 flex-1 bg-transparent text-[13px] text-fg placeholder:text-fg-subtle focus:outline-none" />
      </div>
      <ul role="listbox" aria-label="Agents" className={`mt-1.5 ${compact ? 'max-h-48' : 'max-h-64'} overflow-y-auto rounded-lg border border-border/60 p-1`}>
        {none && (
          <li>
            <button type="button" role="option" aria-selected={!value} onClick={() => onChange(undefined)} className={pick(!value)} data-testid="agent-none">
              <UIcon name="solar:question-circle-linear" size={13} aria-hidden />
              {none}
            </button>
          </li>
        )}
        {loading && <li className="p-2"><Spinner size="sm" label="Reading agents" /></li>}
        {kept && (
          <li>
            <button type="button" role="option" aria-selected onClick={() => onChange(kept.id)} className={pick(true)} data-testid="agent-option">
              <span className="min-w-0 flex-1 truncate">{kept.label}</span>
            </button>
          </li>
        )}
        {!loading && sections.map((sec) => (
          <li key={sec.id || 'ungrouped'} data-testid="agent-group" data-group={sec.name}>
            <p className="mt-1 flex items-center gap-1.5 px-2 pb-0.5 pt-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle" style={{ paddingLeft: 8 + sec.depth * 12 }}>
              <UIcon name="solar:folder-linear" size={12} aria-hidden />
              <span className="truncate">{sec.name}</span>
              <span className="font-normal normal-case tracking-normal">{sec.rows.length}</span>
            </p>
            <ul>
              {sec.rows.map(({ session: s, reason }) => (
                <li key={s.sessionId}>
                  <button
                    type="button"
                    role="option"
                    aria-selected={value === s.sessionId}
                    onClick={() => onChange(s.sessionId)}
                    className={pick(value === s.sessionId)}
                    style={{ paddingLeft: 20 + sec.depth * 12 }}
                    data-testid="agent-option"
                  >
                    <StateIcon state={s.state} stateSource={s.stateSource} size={13} />
                    {s.runtime && s.runtime !== 'jcode' && <RuntimeIcon runtime={s.runtime} size={13} />}
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-[13px]">{sessionLabel(s)}</span>
                      <span className="block truncate text-[11px] text-fg-subtle">{s.project || s.workingDir}</span>
                    </span>
                    {reason && <span className="shrink-0 rounded bg-brand-500/15 px-1.5 py-0.5 text-[10.5px] text-brand-400">{reason}</span>}
                  </button>
                </li>
              ))}
            </ul>
          </li>
        ))}
        {nothing && <li className="p-2 text-[12.5px] text-fg-muted">No agent matches.</li>}
      </ul>
    </div>
  );
}

/**
 * The one way to say WHO does something: "a new agent" or "an agent you already have". Two cards, and under the second
 * the same AgentList used everywhere. The hand-over dialog and every role of a loop use it, so the choice looks and
 * works the same wherever an agent is asked for. The new-agent side carries whatever the caller needs there (a folder
 * and a first message for a hand-over; nothing for a loop role, which starts in the project the work is about).
 */
export type AgentMode = 'new' | 'existing';

export function AgentModeCards({
  mode,
  onMode,
  newTitle,
  newHint,
  existingTitle,
  existingHint,
  compact = false,
  testPrefix,
  label = 'Who takes this',
}: {
  mode: AgentMode;
  onMode: (m: AgentMode) => void;
  newTitle: string;
  newHint: string;
  existingTitle: string;
  existingHint: string;
  compact?: boolean;
  testPrefix: string;
  label?: string;
}) {
  const card = (id: AgentMode, icon: string, title: string, hint: string) => (
    <button
      type="button"
      role="radio"
      aria-checked={mode === id}
      onClick={() => onMode(id)}
      data-testid={`${testPrefix}-${id}`}
      className={[
        'flex flex-1 items-start gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-colors',
        mode === id ? 'border-brand-500/60 bg-brand-500/10' : 'border-border/70 hover:border-border hover:bg-bg-subtle/40',
      ].join(' ')}
    >
      <UIcon name={icon} size={18} className={mode === id ? 'text-brand-400' : 'text-fg-muted'} aria-hidden />
      <span className="min-w-0">
        <span className="block text-[13px] font-medium text-fg">{title}</span>
        {!compact && <span className="block text-[11.5px] leading-snug text-fg-muted">{hint}</span>}
      </span>
    </button>
  );
  return (
    <div className="flex gap-2" role="radiogroup" aria-label={label}>
      {card('new', 'solar:user-plus-rounded-bold-duotone', newTitle, newHint)}
      {card('existing', 'solar:users-group-rounded-bold-duotone', existingTitle, existingHint)}
    </div>
  );
}

/** The cards plus, for "existing", the agent list. `newSide` is what shows under "new". */
export function AgentChoice({
  value,
  onChange,
  newTitle = 'A new agent',
  newHint = 'Starts its own session',
  existingTitle = 'An agent I already have',
  existingHint = 'Pick one of your sessions',
  newSide,
  exclude,
  onMode,
  compact = false,
  testPrefix = 'agent-choice',
}: {
  /** The chosen existing agent's session id; empty or undefined means a new agent. */
  value?: string;
  onChange: (sessionId: string | undefined) => void;
  newTitle?: string;
  newHint?: string;
  existingTitle?: string;
  existingHint?: string;
  newSide?: ReactNode;
  exclude?: ReadonlySet<string>;
  /** Told when the person switches between "new" and "existing", so a form can wait for an agent to be picked. When given, the caller also clears the picked agent on "new". */
  onMode?: (m: AgentMode) => void;
  compact?: boolean;
  testPrefix?: string;
}) {
  // "Existing" with nothing picked yet is a real state: the person has said which kind and is choosing.
  const [mode, setMode] = useState<AgentMode>(value ? 'existing' : 'new');
  const choose = (m: AgentMode) => {
    setMode(m);
    // A caller that wants to hear about the switch gets one call and does the clearing itself; otherwise the
    // chosen agent is cleared here. Never both, since two updates from one old state undo each other.
    if (onMode) onMode(m);
    else if (m === 'new') onChange(undefined);
  };
  return (
    <div className="space-y-2" data-testid={testPrefix} data-mode={mode}>
      <AgentModeCards mode={mode} onMode={choose} newTitle={newTitle} newHint={newHint} existingTitle={existingTitle} existingHint={existingHint} compact={compact} testPrefix={testPrefix} />
      {mode === 'existing' ? (
        <>
          <AgentList value={value || null} onChange={onChange} exclude={exclude} compact testId={`${testPrefix}-list`} />
          {!value && <p className="text-[11.5px] text-fg-subtle" data-testid={`${testPrefix}-unpicked`}>Pick an agent above, or choose a new one.</p>}
        </>
      ) : (
        newSide
      )}
    </div>
  );
}

/** Where an item came from, in words ("an email", "a Slack message in #ops"). */
function whereOf(item: InboxItem): string {
  return item.source === 'gmail' || item.source === 'outlook'
    ? 'an email'
    : item.source === 'github'
      ? `a GitHub notification${item.channel ? ` in ${item.channel}` : ''}`
      : item.source === 'freshdesk'
        ? `a Freshdesk support ticket${item.channel && item.channel !== 'Freshdesk' ? ` (${item.channel})` : ''}`
        : `a ${item.source === 'teams' ? 'Teams' : 'Slack'} message${item.channel ? ` in ${item.channel}` : ''}`;
}

/** The most of a conversation put in a brief. */
const BRIEF_CONVERSATION_MAX = 12000;

/**
 * What the expert is told about the conversation, without any ask: who it is from, the link and the
 * conversation itself. What the person wants done is added in front by composeHandover.
 */
export function handoverContext(item: InboxItem): string {
  return [
    `I'm handing you ${whereOf(item)}${item.sender ? ` from ${item.sender}` : ''}: "${item.title}".`,
    item.externalUrl ? `Link: ${item.externalUrl}` : '',
    '',
    '--- Conversation ---',
    (item.fullContent || item.summary).slice(0, BRIEF_CONVERSATION_MAX),
    '--- End ---',
  ]
    .filter((l, i, all) => l !== '' || all[i - 1] !== '')
    .join('\n');
}

/**
 * The message an expert gets: what the person wants done FIRST (so it is the first thing read, not the
 * last line of a long email), then the conversation. With nothing to ask, just the conversation, as a
 * heads-up, and the expert is left to work out what is wanted.
 */
export function composeHandover(item: InboxItem, instruction: string): string {
  return composeWith(handoverContext(item), instruction);
}

/** The same, from a context already built (the picker holds it, and shows it before it is sent). */
export function composeWith(context: string, instruction: string): string {
  const ask = instruction.trim();
  return ask ? `${ask}\n\n${context}` : context;
}

/** The brief an expert starts from: the conversation, then what you want. (The pet and shortcuts use this.) */
export function handoverBrief(item: InboxItem): string {
  return `${handoverContext(item)}\n\nPlease: `;
}

/** "12 KB", "1.2 MB": how big what is sent is. */
export function sizeOf(text: string): string {
  const n = new Blob([text]).size;
  return n < 1000 ? `${n} bytes` : n < 1_000_000 ? `${Math.max(1, Math.round(n / 1000))} KB` : `${(n / 1_000_000).toFixed(1)} MB`;
}

/**
 * What will be sent, in full, so the person can read it and change it before it goes. Closed it is one
 * line with the size; open it shows the message (the ask first, then the conversation) and Edit turns it
 * into a box. Editing it replaces what the ask box and the conversation would have made: Reset goes back.
 */
export function SendPreview({
  text,
  edited,
  onEdit,
  onReset,
}: {
  text: string;
  edited: boolean;
  onEdit: (text: string) => void;
  onReset: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState(false);
  return (
    <div className="rounded-lg border border-border/60" data-testid="send-preview">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        className="flex w-full items-center gap-2 px-3 py-2 text-left text-[12px] text-fg-muted hover:text-fg"
        data-testid="send-preview-toggle"
      >
        <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={12} aria-hidden />
        <span className="flex-1">What will be sent</span>
        {edited && <span className="rounded bg-brand-500/15 px-1.5 py-0.5 text-[10.5px] text-brand-400" data-testid="send-preview-edited">Edited</span>}
        <span className="tabular-nums text-fg-subtle" data-testid="send-preview-size">{sizeOf(text)}</span>
      </button>
      {open && (
        <div className="border-t border-border/50 p-2">
          {editing ? (
            <textarea
              value={text}
              onChange={(e) => onEdit(e.target.value)}
              rows={12}
              aria-label="The full message to the expert"
              className="w-full resize-y rounded-md border border-border/70 bg-bg px-2.5 py-2 font-mono text-[11.5px] leading-relaxed text-fg focus:border-brand-500/50 focus:outline-none"
              data-testid="send-preview-editor"
            />
          ) : (
            <pre className="max-h-60 overflow-auto whitespace-pre-wrap break-words rounded-md bg-bg-subtle/50 px-2.5 py-2 font-mono text-[11.5px] leading-relaxed text-fg-muted" data-testid="send-preview-text">
              {text}
            </pre>
          )}
          <div className="mt-1.5 flex items-center gap-3 text-[12px]">
            <button type="button" onClick={() => setEditing((v) => !v)} className="font-medium text-brand-500 hover:underline" data-testid="send-preview-edit">
              {editing ? 'Done editing' : 'Edit'}
            </button>
            {edited && (
              <button
                type="button"
                onClick={() => {
                  onReset();
                  setEditing(false);
                }}
                className="text-fg-subtle hover:text-fg"
                data-testid="send-preview-reset"
              >
                Start again from the box above
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/**
 * Choose who takes it. Used in the dialog and, compact, inside the assistant.
 * Calls onPick with the choice; the caller sends it.
 */
export function ExpertPicker({
  item,
  initialPrompt = '',
  context,
  initialInstruction = '',
  onPick,
  busy,
  error,
  compact = false,
}: {
  item: InboxItem | null;
  /** The whole message in one box (the old form). Left out when `context` is given. */
  initialPrompt?: string;
  /**
   * The conversation the expert is given (handoverContext). When set, the person writes only what they
   * WANT in a short optional box, and "What will be sent" shows the whole message, with the ask first,
   * which they can read and edit.
   */
  context?: string;
  /** Something to start the ask box with (the pet's wording). */
  initialInstruction?: string;
  onPick: (target: HandoverTarget) => void;
  busy?: boolean;
  error?: string | null;
  compact?: boolean;
}) {
  const sessions = useQuery({ queryKey: ['sessions', 'handover'], queryFn: () => api.sessions({ limit: 200 }), staleTime: 15_000 });
  // Where a new expert runs is the server's choice (your default agent location, else a fresh folder under the
  // Switchboard home), so this starts empty and says so. It used to be pre-filled with the folder picker's root, which
  // is the whole Mac in the desktop app.
  const agentWhere = useQuery({ queryKey: ['agent-location'], queryFn: () => api.agentLocation(), staleTime: 60_000, retry: 0 });
  const [mode, setMode] = useState<'new' | 'existing'>('new');
  const query = '';
  const [chosen, setChosen] = useState<string | null>(item?.sessionId ?? null);
  const structured = context !== undefined;
  // The box: the whole message in the old form, or just the ask when `context` is given.
  const [prompt, setPrompt] = useState(structured ? initialInstruction : initialPrompt);
  // The person's own edit of the full message, if they made one (it then wins over box + conversation).
  const [override, setOverride] = useState<string | null>(null);
  const box = useRef<HTMLTextAreaElement>(null);
  const wand = usePromptWand({
    boxRef: box,
    value: prompt,
    setValue: setPrompt,
    about: structured
      ? 'what the user wants an expert (another coding session) to do about an email or message they are handing over: a short, specific instruction'
      : 'a hand over message to another coding session (an expert), saying what to do and what it needs to know',
  });
  // What goes: their edit, else the ask in front of the conversation (the old form sends the box as it is).
  const message = (ask: string) => (override ?? (structured ? composeWith(context!, ask) : ask.trim()));
  const preview = structured ? (
    <SendPreview text={message(prompt)} edited={override !== null} onEdit={setOverride} onReset={() => setOverride(null)} />
  ) : null;
  const ranked = useMemo(() => rankExperts(sessions.data?.items ?? [], item, query), [sessions.data, item, query]);
  // Suggest "already on it" when there is a clearly relevant session.
  const suggested = ranked[0]?.reason ? ranked[0] : null;
  const didSuggest = useRef(false);
  useEffect(() => {
    if (!didSuggest.current && suggested && (suggested.reason === 'Already on this' || suggested.reason.startsWith('Works in'))) {
      didSuggest.current = true;
      setMode('existing');
      setChosen(suggested.session.sessionId);
    }
  }, [suggested]);
  const seed = useMemo(() => ({ text: initialPrompt, at: Date.now() }), [initialPrompt]);
  // The pet's wording for the short ask goes into the box once, when it opens (not on every keystroke).
  const askSeed = useMemo(() => (initialInstruction.trim() ? { text: initialInstruction, at: 1 } : null), [initialInstruction]);
  const chosenSession = (sessions.data?.items ?? []).find((x) => x.sessionId === chosen);

  return (
    <div className="space-y-3" data-testid="expert-picker">
      <AgentModeCards
        mode={mode}
        onMode={setMode}
        newTitle="A new expert"
        newHint="Start a session in a folder, briefed with this conversation"
        existingTitle="An expert already on it"
        existingHint="Send it to a session you have running or used before"
        compact={compact}
        testPrefix="handover"
      />

      {mode === 'new' ? (
        agentWhere.isLoading ? (
          <div className="grid place-items-center py-6"><Spinner size="sm" label="Finding where agents run" /></div>
        ) : (
        <>
        <HomeComposer
          seed={structured ? askSeed : seed}
          // A new key for the short ask: the old one holds whole briefs from before.
          draftKey={`jcode-manager.handover.${item?.id ?? 'chat'}${structured ? '.ask' : ''}`}
          autoFocus={!compact}
          hideTerminal
          allowEmptyPrompt={structured}
          initialWorkingDir={agentWhere.data?.chosen || undefined}
          creating={!!busy}
          error={error}
          placeholder={structured ? 'What should the expert do with this? (optional)' : 'What should the expert do with this?'}
          onTextChange={structured ? setPrompt : undefined}
          // The composer's "no folder chosen" marker (/tmp) means "you choose": the server then uses the default agent
          // location or a fresh folder under the Switchboard home, never a shared scratch folder.
          onCreate={(input) => onPick({ kind: 'new', ...input, workingDir: input.workingDir === DEFAULT_WORKING_DIR ? '' : input.workingDir, prompt: message(input.prompt) })}
        />
        {preview}
        </>
        )
      ) : (
        <div className="space-y-2.5">
          <AgentList item={item} value={chosen} onChange={(id) => setChosen(id ?? null)} compact={compact} testId="expert-agents" />
          <div className="relative">
          <div className="absolute right-1.5 top-1.5 z-10"><TextWandButton wand={wand} testId="handover-wand" /></div>
          <textarea
            ref={box}
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            rows={structured ? (compact ? 2 : 3) : compact ? 3 : 5}
            aria-label={structured ? 'What should the expert do with this? (optional)' : 'Message to the expert'}
            placeholder={structured ? 'What should the expert do with this? (optional)' : undefined}
            className="w-full resize-y rounded-lg border border-border/70 bg-bg py-2 pl-3 pr-10 text-[12.5px] text-fg focus:border-brand-500/50 focus:outline-none"
          />
          </div>
          <WandError error={wand.error} />
          {preview}
          {error && <p className="text-[12px] text-danger">{error}</p>}
          <div className="flex items-center justify-between gap-2">
            <p className="min-w-0 truncate text-[11.5px] text-fg-subtle">
              {chosenSession
                ? chosenSession.state === 'RUNNING'
                  ? `${sessionLabel(chosenSession)} is working; this waits in its queue.`
                  : `Sent to ${sessionLabel(chosenSession)} as a new message.`
                : 'Pick a session above.'}
            </p>
            <Button
              size="sm"
              variant="primary"
              disabled={!chosen || (!structured && !prompt.trim()) || busy}
              onClick={() => chosen && onPick({ kind: 'existing', sessionId: chosen, prompt: message(prompt) })}
            >
              {busy ? 'Handing over…' : 'Hand over'}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}

/** The dialog behind "Hand over to an expert". */
export function HandoverDialog({
  item,
  onClose,
  onHandover,
}: {
  item: InboxItem;
  onClose: () => void;
  onHandover: (target: HandoverTarget) => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const context = useMemo(() => handoverContext(item), [item]);
  return (
    <Modal open onClose={onClose} title="Hand over to an expert" size="lg">
      <p className="mb-3 text-[12.5px] text-fg-muted">
        An expert is an agent session that does the work. Say what you want from it (or leave that empty), and it also gets this conversation. You can read and edit all of it before it goes, and follow it from here.
      </p>
      <ExpertPicker
        item={item}
        context={context}
        busy={busy}
        error={error}
        onPick={async (t) => {
          setBusy(true);
          setError(null);
          try {
            await onHandover(t);
          } catch (e) {
            setError(e instanceof ApiError ? e.message : (e as Error).message);
          } finally {
            setBusy(false);
          }
        }}
      />
    </Modal>
  );
}

const STATE_WORDS: Record<string, string> = {
  RUNNING: 'Working on it',
  IDLE: 'Waiting for you',
  COMPLETED: 'Finished its turn',
  ERROR: 'Hit an error',
  WAITING_FOR_USER: 'Needs you',
};

/**
 * Where an item stands once handed over: which expert, what it is doing, and
 * the way to it. Replaces the hand-over button, since the question is no
 * longer "who should do this" but "how is it going".
 */
export function ExpertStatus({
  sessionId,
  onOpen,
  onHandOverAgain,
  compact = false,
  icon = false,
}: {
  sessionId: string;
  onOpen: () => void;
  onHandOverAgain: () => void;
  /** One line, to sit in the reader's action row in place of the Agent button. */
  compact?: boolean;
  /** A phone: just the agent's state as an icon (its words are the label), and Reassign as an icon. */
  icon?: boolean;
}) {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ['sessions', 'handover'], queryFn: () => api.sessions({ limit: 200 }), refetchInterval: 5_000 });
  const s = list.data?.items.find((x) => x.sessionId === sessionId);
  useEffect(() => {
    // The first look after a hand-over: the new session may not be listed yet.
    if (list.data && !s) void queryClient.invalidateQueries({ queryKey: ['sessions'] });
  }, [list.data, s, queryClient]);
  const needsYou = (s?.attention?.length ?? 0) > 0;
  const word = !s ? 'Starting…' : needsYou ? 'Needs you' : STATE_WORDS[s.state] ?? s.state.toLowerCase();
  if (icon) {
    const running = s?.state === 'RUNNING';
    const showAttention = !!s && needsYou && !running;
    const stateWord = !s ? 'Starting' : running ? 'Working on it' : showAttention ? `Needs you${s.attention?.length ? `: ${s.attention.join(', ')}` : ''}` : STATE_WORDS[s.state] ?? s.state.toLowerCase();
    return (
      <div className="flex shrink-0 items-center gap-1" data-testid="expert-status" data-state={s?.state ?? 'PENDING'}>
        <button
          type="button"
          onClick={onOpen}
          title={`${stateWord}${s?.project ? ` · ${s.project}` : ''}. Open the session.`}
          aria-label={`${s ? sessionLabel(s) : 'Agent'}: ${stateWord}. Open the session.`}
          data-shown={!s ? 'pending' : running ? 'running' : showAttention ? 'attention' : s.state.toLowerCase()}
          className="grid h-8 w-9 place-items-center rounded-lg border border-brand-500/35 bg-brand-500/10"
          data-testid="expert-open"
        >
          <span className="grid h-5 w-5 place-items-center" aria-hidden>
            {!s ? <Spinner size="sm" /> : showAttention ? <AttentionIcon reasons={s.attention} size={14} /> : <StateIcon state={s.state} stateSource={s.stateSource} size={15} />}
          </span>
        </button>
        <button
          type="button"
          onClick={onHandOverAgain}
          title="Send this to another or a new agent"
          aria-label="Reassign to another agent"
          className="grid h-8 w-8 place-items-center rounded-lg text-fg-muted hover:bg-bg-muted hover:text-fg"
          data-testid="expert-reassign"
        >
          <UIcon name="solar:transfer-horizontal-linear" size={17} aria-hidden />
        </button>
      </div>
    );
  }
  if (compact) {
    // Running wins over "needs you": an agent mid-turn is working, whatever
    // it asked earlier; the question is back when the turn ends.
    const running = s?.state === 'RUNNING';
    const showAttention = !!s && needsYou && !running;
    const stateWord = !s ? 'Starting' : running ? 'Working on it' : showAttention ? `Needs you${s.attention?.length ? `: ${s.attention.join(', ')}` : ''}` : STATE_WORDS[s.state] ?? s.state.toLowerCase();
    return (
      <div className="flex min-w-0 shrink items-center justify-end gap-1" data-testid="expert-status" data-state={s?.state ?? 'PENDING'}>
        <button
          type="button"
          onClick={onOpen}
          title={`${s ? sessionLabel(s) : 'Agent'} · ${stateWord}${s?.project ? ` · ${s.project}` : ''}. Open the session.`}
          aria-label={`${s ? sessionLabel(s) : 'Agent'}: ${stateWord}. Open the session.`}
          data-shown={!s ? 'pending' : running ? 'running' : showAttention ? 'attention' : s.state.toLowerCase()}
          // A long agent name wraps (two lines at most) inside a narrow button, instead of making one wide line that pushes the button
          // under Reply, Done and Snooze. The full name is the tooltip.
          className="inline-flex h-auto min-h-8 min-w-[7rem] max-w-[14rem] items-center gap-2 rounded-lg border border-brand-500/35 bg-brand-500/10 px-2.5 py-1 text-left text-[12.5px] transition-colors hover:bg-brand-500/15"
          data-testid="expert-chip"
        >
          <span className="grid h-4 w-4 shrink-0 place-items-center" aria-hidden>
            {!s ? <Spinner size="sm" /> : showAttention ? <AttentionIcon reasons={s.attention} size={12} /> : <StateIcon state={s.state} stateSource={s.stateSource} size={13} />}
          </span>
          <span className="line-clamp-2 min-w-0 break-words font-medium leading-snug text-fg" data-testid="expert-name">{s ? sessionLabel(s) : 'Agent'}</span>
          <UIcon name="solar:arrow-right-up-linear" size={13} className="shrink-0 text-fg-subtle" aria-hidden />
        </button>
        <button
          type="button"
          onClick={onHandOverAgain}
          title="Reassign: send this to another or a new agent"
          aria-label="Reassign to another agent"
          className="grid h-8 w-8 shrink-0 place-items-center rounded-lg text-fg-muted hover:bg-bg-muted hover:text-fg"
          data-testid="expert-reassign"
        >
          <UIcon name="solar:transfer-horizontal-linear" size={16} aria-hidden />
        </button>
      </div>
    );
  }
  return (
    <div
      className="flex items-center gap-3 rounded-xl border border-brand-500/30 bg-brand-500/[0.07] px-3 py-2"
      data-testid="expert-status"
      data-state={s?.state ?? 'PENDING'}
    >
      <span className="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-brand-500/15">
        {s ? needsYou ? <AttentionIcon reasons={s.attention} size={13} /> : <StateIcon state={s.state} stateSource={s.stateSource} size={14} /> : <Spinner size="sm" />}
      </span>
      <div className="min-w-0 flex-1">
        <p className="truncate text-[13px] text-fg">
          <span className="font-medium">{s ? sessionLabel(s) : 'Expert'}</span>
          <span className="text-fg-muted"> · {word}</span>
        </p>
        <p className="truncate text-[11.5px] text-fg-subtle">Handed over{s?.project ? ` · ${s.project}` : ''}</p>
      </div>
      <Button size="sm" variant="primary" onClick={onOpen}>
        Open session
        <UIcon name="solar:arrow-right-up-linear" size={13} aria-hidden />
      </Button>
      <button
        type="button"
        onClick={onHandOverAgain}
        title="Send this to another or a new expert"
        className="rounded-md px-2 py-1 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg"
      >
        Reassign
      </button>
    </div>
  );
}

export function HandoverKey() {
  return (
    // On the teal primary button: white on a light wash, not the default
    // grey key (which measured 2.5:1 there).
    <Kbd size="sm" className="ml-1 border-white/40 bg-white/20 text-white shadow-none">
      h
    </Kbd>
  );
}
