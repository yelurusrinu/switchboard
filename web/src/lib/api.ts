import { emailHtml } from './emailHtml';
/**
 * Manager API client.
 *
 * The browser knows only the Manager domain model: no jcode socket paths, no
 * harness frames, no jcode internals. Every failure surfaces as a stable code
 * plus a request id so a user can report it without a stack trace.
 */

import { apiBase } from './server';

export type SessionState =
  | 'IDLE'
  | 'RUNNING'
  | 'WAITING'
  | 'COMPLETED'
  | 'ERROR'
  | 'STOPPING'
  | 'DISCONNECTED'
  | 'RECONNECTING'
  | 'UNKNOWN';

export type Freshness = 'LIVE' | 'CACHED' | 'STALE' | 'LOCAL_METADATA' | 'UNKNOWN';

export type AttentionReason = 'error' | 'waiting' | 'tool_failure' | 'no_reply' | 'completed' | 'tasks';

/** One pending task (ROADMAP X1). */
/** in_progress: the agent is working on it now; shown running and locked. */
export type TaskStatus = 'open' | 'in_progress' | 'waiting' | 'blocked' | 'done' | 'closed';
export interface Task {
  id: string;
  sessionId: string;
  project: string;
  /** plan (agent todo), pending (a pending side-panel page) or manual. */
  source: 'plan' | 'pending' | 'manual' | string;
  title: string;
  detail?: string;
  owner?: string;
  status: TaskStatus;
  closedBy?: string;
  needsYou: boolean;
  createdAt: string;
  updatedAt: string;
  sessionTitle?: string;
}
export interface TaskList {
  items: Task[];
  /** Per status over everything visible, plus needsYou. */
  counts: Partial<Record<TaskStatus | 'needsYou', number>>;
}

/** A Library list grouped by folder; items are one page of the group. */
export interface LibraryGroup<T> {
  folder: string;
  label: string;
  source?: string;
  total: number;
  items?: T[];
  memories?: T[];
}
export interface LibraryGroups<T> {
  groups: LibraryGroup<T>[];
  total: number;
  pageSize: number;
}

function libraryQuery(params: { q?: string; group?: string; offset?: number }): string {
  const search = new URLSearchParams();
  if (params.q) search.set('q', params.q);
  if (params.group) search.set('group', params.group);
  if (params.offset) search.set('offset', String(params.offset));
  const qs = search.toString();
  return qs ? `?${qs}` : '';
}

export interface Usage {
  input: number;
  output: number;
  cacheReadInput: number;
}

/**
 * Which agent runtime a session runs on.
 *
 * Absent means jcode, so every existing response keeps its meaning. The UI uses
 * this to hide controls a runtime cannot honour rather than showing a button
 * whose only outcome is an error.
 */
/**
 * Which agent runs a session.
 *
 * Chosen at creation and never changed: the runtime decides where the
 * conversation lives and what can be done to it, so moving a session between
 * them is not a thing that exists.
 */
export type Runtime = 'jcode' | 'claude-code' | 'codex' | 'terminal';

/** What a runtime can actually do. Absent fields are treated as unsupported. */
export interface RuntimeCapabilities {
  steer: boolean;
  queue: boolean;
  compact: boolean;
  clear: boolean;
  insights: boolean;
  interrupt: boolean;
  resume: boolean;
}

/**
 * One grant on one session.
 *
 * `subjectName` is joined server-side for display: the id alone is not
 * something anyone can read, and a second request per row to resolve it would
 * be worse.
 */
export interface SessionShare {
  sessionId: string;
  subjectKind: 'user' | 'team';
  subjectId: string;
  subjectName?: string;
  sharedBy?: string;
}

/**
 * A team: a set of people, and the projects they work on.
 *
 * Deliberately not the same thing as a session group. A group is a folder in
 * the sidebar for arranging sessions; a team is who works together and with
 * what rights. They share a word in English and nothing else here.
 */
export interface Team {
  id: string;
  name: string;
  slug: string;
  description?: string;
  /** Where this team's projects live on disk. Empty until it is provisioned. */
  workspacePath?: string;
  createdAt: string;
  updatedAt: string;
  memberCount: number;
}

/** One person's place in one team. */
export interface TeamMember {
  teamId: string;
  userId: string;
  name?: string;
  email?: string;
  role: string;
  addedAt: string;
}

/**
 * One of the teams the caller belongs to, with their role in it.
 *
 * The role is per team, which is the whole point: the same person can be a
 * developer on one and an operator on another, so a single role on the account
 * cannot answer "may I send a message here".
 */
export interface TeamMembership {
  teamId: string;
  name: string;
  slug: string;
  role: string;
}

export interface PetAsk {
  sessionId: string;
  title: string;
  question: string;
  options?: string[];
  at: string;
}

export interface AgentLocation {
  /** Only the person at the Mac can change it. */
  editable: boolean;
  /** The folder you chose, or "" to use the Switchboard home. */
  chosen: string;
  /** The Switchboard home (~/.dispatch) and the folder used when nothing is chosen. */
  home?: string;
  fallback?: string;
  /** Why the chosen folder will not be used, when it will not. */
  problem?: string;
}
export type DocKind = 'markdown' | 'html';
/** A document in a session. `content` is only on a single doc, not in a list. `shareToken` only reaches the owner. */
export interface Doc {
  id: string;
  sessionId?: string;
  title: string;
  kind: DocKind;
  content?: string;
  version: number;
  /** Who wrote the latest version. */
  by: 'agent' | 'person';
  shared: boolean;
  shareToken?: string;
  createdAt: string;
  updatedAt: string;
}
/** What a view's refresh may read. */
export type ViewSource = 'mail' | 'chat' | 'github' | 'tickets' | 'meetings' | 'calendar' | 'tasks';
export type ViewSchedule = '' | 'daily' | 'weekly' | 'monthly';
/** A doc pinned to the Inbox with the recipe that rebuilds it (docs/PLAN-custom-views.md). */
export interface View {
  /** plan (Markdown) or dashboard (HTML widgets): the document's own kind. */
  format?: 'plan' | 'dashboard';
  /** The page was made for this view (from a brief), so removing the view can remove it too. */
  ownsDoc?: boolean;
  id: string;
  docId: string;
  title?: string;
  brief: string;
  sources: ViewSource[];
  position: number;
  schedule: ViewSchedule;
  atTime: string;
  dayOfWeek: number;
  dayOfMonth: number;
  nextRunAt?: string;
  lastRunAt?: string;
  lastStatus?: 'ok' | 'unchanged' | 'failed';
  lastNote?: string;
  refreshing: boolean;
  /** Kept at the top of the left bar. */
  bookmarked?: boolean;
  version?: number;
  createdAt: string;
}
export interface ViewDraft {
  /** plan (Markdown, the default) or dashboard (an HTML page of widgets). Read only when a view is made. */
  format?: 'plan' | 'dashboard';
  docId: string;
  brief: string;
  sources: ViewSource[];
  schedule: ViewSchedule;
  atTime: string;
  dayOfWeek: number;
  dayOfMonth: number;
}
export interface DocVersion {
  version: number;
  title: string;
  content?: string;
  by: 'agent' | 'person';
  note?: string;
  createdAt: string;
}

export type RoutineAction = 'agent' | 'done' | 'ignore' | 'snooze' | 'task' | 'loop';

/** One participant in a loop. Roles take turns in order, each in its own agent session (api/loops.go). */
export interface LoopRole {
  index?: number;
  name: string;
  instruction: string;
  sessionId?: string;
}
export type LoopState = 'running' | 'needs_approval' | 'needs_you' | 'max_rounds' | 'done' | 'stopped' | 'failed';
export interface Loop {
  id: string;
  name: string;
  brief: string;
  workdir: string;
  itemId?: string;
  state: LoopState;
  /** Hand-offs so far. */
  turn: number;
  maxRounds: number;
  note?: string;
  gateTask?: string;
  createdAt: string;
  finishedAt?: string;
  roles: LoopRole[];
  /** Filled by the server when listed: the project the folder belongs to, and the groups its agents are in. */
  project?: string;
  groups?: string[];
}
export interface LoopLesson {
  id: string;
  workdir: string;
  note: string;
  loopId?: string;
  createdAt: string;
}
export type LoopVerdict = 'handoff' | 'approve' | 'disagree';
export interface LoopEvent {
  id: string;
  loopId: string;
  turn: number;
  role: string;
  verdict: LoopVerdict;
  text: string;
  at: string;
}
/** What a routine with the action "loop" starts for each message it takes. */
export interface RoutineLoopSpec {
  workdir?: string;
  maxRounds?: number;
  roles: LoopRole[];
}

/** A routine: new mail in a group goes to an agent to leave a draft (api/routines.go). Never sends. */
export interface Routine {
  id: string;
  name: string;
  space: string;
  issue?: string;
  agentSession: string;
  agentTitle: string;
  instruction: string;
  /** The kind of mail it is for, in words. Optional, like the group, but one of the two is needed. */
  description?: string;
  enabled: boolean;
  /** What it learned it is NOT for, from "Wrong". */
  notes?: string[];
  /** What it does with a message it takes (default: hand it to an agent). */
  action?: RoutineAction;
  /** The loop a "loop" routine starts. */
  loop?: RoutineLoopSpec;
  /** An optional filter in the search box's language, e.g. from:support@x.com. */
  match?: string;
  /** How long "snooze" waits. */
  snoozeHours?: number;
  createdAt: string;
  running: number;
  last?: RoutineRun;
}
export type RoutineRunState = 'applied' | 'running' | 'draft_ready' | 'no_draft' | 'reported' | 'failed' | 'timed_out';
export interface RoutineRun {
  id: string;
  routineId: string;
  itemId: string;
  subject: string;
  state: RoutineRunState;
  note?: string;
  startedAt: string;
  finishedAt?: string;
  seen: boolean;
  routineName?: string;
  agentSession?: string;
  /** The agent session that took the message (a loop: its first agent), and the loop it started. */
  sessionId?: string;
  loopId?: string;
}

/** A draft an agent left for you (api/petdrafts.go). */
export interface PetEditQuestion {
  itemId: string;
  subject: string;
  at: string;
  observations: string[];
  questions: LearnQuestion[];
}

export interface PetDraft {
  itemId: string;
  subject: string;
  to?: string;
  account?: string;
  at: string;
}

export interface PetSentItem {
  id: string;
  sessionId: string;
  title: string;
  text: string;
  sentAt: string;
  state: string;
  working: boolean;
  waiting: boolean;
  replied: boolean;
  reply?: string;
  gone?: boolean;
}

export interface SessionSummary {
  sessionId: string;
  serverId: string;
  runtime?: Runtime;
  title?: string;
  displayName?: string;
  workingDir?: string;
  project?: string;
  /** The group this session was dragged into, if any. */
  groupId?: string;
  state: SessionState;
  rawStatus: string;
  /**
   * How the state was arrived at.
   *
   * jcode's `list_sessions` reports "idle" for every session it has ever seen,
   * so a running session in the list is deduced from how recently jcode wrote
   * to it, not observed. INFERRED marks that, and the UI says so rather than
   * presenting a deduction in the same voice as a fact.
   */
  stateSource?: 'OBSERVED' | 'INFERRED';
  transcriptBytes: number;
  archived: boolean;
  archivedAt?: string;
  /**
   * The account that created this session.
   *
   * Absent for sessions made before ownership was recorded, and for anything
   * started from a terminal rather than through the Manager. That is a real
   * state rather than a gap, and the UI says "unassigned" rather than picking
   * a name to show.
   */
  createdBy?: string;
  /** Recovered from the session id; absent when the id carries no timestamp. */
  createdAt?: string;
  /** When jcode last wrote to this session, as reported by the harness. */
  updatedAt?: string;
  watched: boolean;
  /**
   * The session that spawned this one, when jcode's swarm state says it is a
   * sub-agent. Empty for ordinary sessions, including coordinators: delegating
   * work does not make a session someone's child.
   */
  coordinator?: string;
  /** The task label the coordinator gave this agent, e.g. "api reviewer". */
  agentLabel?: string;
  provider?: string;
  model?: string;
  currentActivity?: string;
  attention?: AttentionReason[];
  usage?: Usage;
  freshness: Freshness;
}

/**
 * A skill: a named playbook the agent can be asked to follow.
 *
 * Discovered from disk by the Manager, because protocol v1 does not list them.
 * `name` is the slash command without the slash.
 */
export interface Skill {
  name: string;
  description?: string;
  /** Where it came from: user, project, or plugin. */
  source: string;
  path: string;
}

/** An AGENTS.md / CLAUDE.md file in force for a session. */
export interface Instruction {
  path: string;
  name: string;
  /** project, parent (above it in the repo), or user (every session). */
  scope: string;
  content: string;
  truncated?: boolean;
}

export interface QueuedMessage {
  id: string;
  content: string;
  queuedAt: string;
}

/** One file offered to an `@` mention, relative to the session's project. */
export interface ProjectFile {
  /** Path relative to the working directory: what the agent's file tools expect. */
  path: string;
  name: string;
  /** Parent directory, empty at the project root. Two namesakes differ only by this. */
  dir?: string;
}

export interface SessionSnapshot {
  sessionId: string;
  state: SessionState;
  /** Whether a watcher saw the frames behind `state`, or deduced it from write recency. */
  stateSource?: 'OBSERVED' | 'INFERRED';
  connectionState: 'CONNECTING' | 'CONNECTED' | 'RECONNECTING' | 'DISCONNECTED';
  provider?: string;
  model?: string;
  title?: string;
  workingDir?: string;
  usage: Usage;
  currentActivity?: string;
  attention: AttentionReason[];
  lastError?: string;
  lastSeenAt: string;
  freshness: Freshness;
  /** Prompts jcode refused because a turn was already running, oldest first. */
  queued?: QueuedMessage[];
  /** Which agent runs this session. Absent means jcode. */
  runtime?: Runtime;
  /**
   * What this session's runtime can actually do.
   *
   * Absent means jcode, which supports everything, so the UI treats a missing
   * value as fully capable and existing responses keep their meaning.
   */
  capabilities?: RuntimeCapabilities;
}

export interface HistoryMessage {
  role: string;
  content: string;
}

export interface SessionMetadata {
  sessionId: string;
  serverId: string;
  displayName?: string;
  favorite: boolean;
  hidden: boolean;
  notes?: string;
  tags: string[];
  lastViewedAt?: string;
}

export interface ServerInfo {
  id: string;
  server: string;
  jcodeVersion?: string;
  socketPath: string;
  protocolVersion: number;
  capabilities: string[];
  connectionState: string;
  bridgeOwned: boolean;
  sessionCount: number;
  lastListedAt?: string;
}

/**
 * A user-arranged folder for sessions.
 *
 * Groups nest via parentId to any depth, and `children` is populated by the tree
 * endpoint rather than fetched separately.
 */
export interface Group {
  id: string;
  serverId: string;
  parentId: string | null;
  name: string;
  color?: string;
  position: number;
  collapsed: boolean;
  createdAt: string;
  updatedAt: string;
  children?: Group[];
  sessionIds?: string[];
}

export interface UpdateState {
  current: string;
  latest?: string;
  available: boolean;
  notes?: string;
  checkedAt?: string;
  error?: string;
  installing?: boolean;
  progress?: number;
  installable: boolean;
  /** Installed on disk; restart to run it. */
  ready?: boolean;
}
/** A prompt that runs on its own (A1): weekdays at a time, or every N minutes. */
export interface ScheduleInput {
  name: string;
  prompt: string;
  runtime: 'jcode' | 'claude-code' | 'codex';
  workingDir: string;
  /** Send each run to this session instead of starting a new one. */
  sessionId?: string;
  /** 0 = Sunday. */
  days: number[];
  atTime?: string;
  everyMinutes?: number;
  enabled: boolean;
}
export interface Schedule extends ScheduleInput {
  id: string;
  nextRunAt?: string;
  lastRunAt?: string;
  lastSessionId?: string;
  lastError?: string;
  runs: number;
  createdAt: string;
}
export interface Project {
  id: string;
  serverId: string;
  name: string;
  path: string;
  repository?: string;
  favorite: boolean;
  lastOpenedAt?: string;
}

/**
 * One question the agent wrote about the idea it was given.
 *
 * Multiple choice rather than free text, because the point is to be faster
 * than typing the same thing into the prompt box the person just left.
 */
export interface InterviewQuestion {
  id: string;
  label: string;
  options: string[];
}

export interface InterviewReply {
  /** A kebab-case folder name derived from the idea. Always present. */
  name: string;
  /** Empty when no agent could be reached. Not an error; see `api.interview`. */
  questions: InterviewQuestion[];
}

export interface User {
  id: string;
  name: string;
  /** Absent on accounts created before password sign-in existed. */
  email?: string;
  role: string;
  createdAt: string;
  lastSeenAt?: string;
}

export interface Page<T> {
  items: T[];
  nextCursor: number | null;
  hasMore: boolean;
  total: number;
}

/** One item of the agent's own plan for a session. */
export interface Todo {
  id: string;
  content: string;
  status: 'pending' | 'in_progress' | 'completed' | 'cancelled' | string;
  priority: string;
  group?: string;
  confidence?: string;
}

export interface TodoList {
  items: Todo[];
  plan?: { userIntention?: string; understanding?: string };
  completed: number;
  total: number;
  /** File mtime: the panel says how current the list is rather than implying it is live. */
  updatedAt?: string;
}

export interface Memory {
  id: string;
  category: string;
  content: string;
  tags?: string[];
  trust?: string;
  createdAt?: string;
  accessCount: number;
}

/** Why a memory was put in front of you, so the UI can explain itself. */
export type MemoryReviewReason = 'duplicate' | 'unsure';

export interface MemoryReviewItem extends Memory {
  reason: MemoryReviewReason;
  /** The other memory in a duplicate pair, so both can be compared. */
  counterpart?: Memory;
}

export interface MemoryReviewList {
  items: MemoryReviewItem[];
  /** Everything considered, so the UI can say "12 of 1,968". */
  total: number;
}

/** What happened when the Manager tried to install a runtime for you. */
export interface InstallResult {
  runtime: string;
  /** Whether the binary is on PATH now, which is the only question that matters. */
  installed: boolean;
  /** True when it was already there and nothing ran. */
  alreadyPresent?: boolean;
  path?: string;
  /** The tail of the installer's output, kept because the end explains failures. */
  log?: string;
  error?: string;
}

/** One hit from searching a session's files. */
export interface TextMatch {
  path: string;
  line: number;
  column: number;
  /** The matching line, as the bridge returned it. */
  preview: string;
}

/** A file read back from a session's working directory. */
export interface FileContent {
  path: string;
  content: string;
  size: number;
  /** True when the bridge returned only part of a large file. */
  truncated: boolean;
}

/** One path git considers changed. */
export interface GitFileChange {
  path: string;
  /** git's own letter, or absent when that side is unchanged. */
  staged?: string;
  unstaged?: string;
  /** Set only for a rename, naming where the file came from. */
  renamedFrom?: string;
  untracked: boolean;
}

/**
 * A session's cost (ROADMAP S2). Claude Code and Codex from ccusage; jcode is
 * "included in plan" on a subscription, else estimated from its tokens.
 */
export interface SessionCost {
  usd: number;
  plan?: boolean;
  planName?: string;
  source: 'ccusage' | 'estimate' | 'jcode' | string;
  models?: string[];
  /** False when a model had no price, so no figure could be given. */
  priced: boolean;
}

export interface CostDay {
  date: string;
  usd: number;
  agents?: string[];
}

/** Inbox (ROADMAP I1): what needs a reply in Gmail and Slack. */
export type InboxSource = 'gmail' | 'slack' | 'outlook' | 'teams' | 'github' | 'freshdesk' | 'whatsapp' | 'meetings';
/** Email-shaped sources (threads with From/To), and chat-shaped ones. */
export const isMailSource = (s: InboxSource) => s === 'gmail' || s === 'outlook';
export interface InboxItem {
  id: string;
  source: InboxSource;
  title: string;
  summary: string;
  sender?: string;
  channel?: string;
  /** Where it sits in its source: a Gmail label, a Slack channel, "Direct messages". */
  folder?: string;
  priority: 'high' | 'medium' | 'low';
  group?: string;
  status: 'pending' | 'snoozed' | 'done';
  read: boolean;
  snoozeUntil?: string;
  externalUrl?: string;
  fullContent?: string;
  sourceTime: string;
  taskId?: string;
  sessionId?: string;
  /** An unsent Gmail draft is saved on this thread. */
  hasDraft?: boolean;
  /** Starred (Gmail) or flagged (Outlook) from here. */
  starred?: boolean;
  /** Comes back at snoozeUntil if they still have not answered (E1). */
  remindIfNoReply?: boolean;
  /** You wrote last at this time and they have not answered yet ("Sent, awaiting reply"). */
  awaitingSince?: string;
  /** You are in To, or named in it (set by the server's rules). */
  mentioned?: boolean;
  /** The sender spoke to you by name in what they wrote ("Hi Bhargava,"): the "You" tab. */
  addressed?: boolean;
  /** The sender is one you chose to always see under For you. */
  alwaysForYou?: boolean;
  /** client, team, automated, calendar, newsletter, announcement, other. */
  kind?: string;
  /** The connection (account) it came from: "gmail", "gmail~2". */
  conn?: InboxConn;
  /** The triage agent's read (I2), once made. */
  triage?: InboxTriage;
  /** Which routine took this mail, or that none did (decided once, when new mail was looked at). */
  routine?: { id?: string; name?: string; none?: boolean; reason?: string };
  /** The group (space) and sub-group (issue) it is filed under. Space empty + byPerson: taken out of every group. */
  space?: { itemId: string; space: string; issue: string; byPerson?: boolean; /** The rule of yours that filed it here. */ ruleId?: string; /** A group's written description filed it here. */ byDesc?: boolean };
}
/** "Always do this with mail like that": a filter and an action. */
export interface TriageRule {
  id: string;
  match: string;
  action: 'done' | 'task' | 'handover';
  sessionId?: string;
  label?: string;
  createdAt: string;
  applied: number;
}
/** A pattern you keep accepting, offered as a rule. */
export interface TriageOffer {
  match: string;
  action: TriageRule['action'];
  sessionId?: string;
  count: number;
  example: string;
}
/** What the triage agent made of an item: the ask, and what to do. */
export interface InboxTriage {
  ask: string;
  urgency: 'high' | 'normal' | 'low';
  forMe: boolean;
  suggestion: 'done' | 'reply' | 'handover' | 'task' | 'wait';
  sessionId?: string;
  reason?: string;
  decision?: 'accepted' | 'dismissed' | 'corrected';
  /** Your note on what the read got wrong, when you edited it. */
  correction?: string;
  /** A standing rule of yours acted on it, and how. */
  auto?: string;
  updatedAt: string;
  /** A message arrived after the one it read. */
  stale?: boolean;
}
/** One connection: "gmail" for the first Gmail account, "gmail~2" for another. */
export type InboxConn = string;
export interface InboxSourceState {
  source: InboxSource;
  /** This account's connection id (settings, sync, disconnect go to it). */
  conn: InboxConn;
  connected: boolean;
  hasCredentials: boolean;
  syncing: boolean;
  account?: string;
  status?: string;
  error?: string;
  lastSyncAt?: string;
  lastSyncCount?: number;
  /** The last sync read everything in its window ("nothing missed"). */
  lastComplete?: boolean;
  lastCompleteAt?: string;
  settings?: InboxSettings;
}
/** What a connector syncs. Empty fields are the defaults (Gmail inbox; Slack DMs + mentions; 7 days). */
export interface InboxSettings {
  labels?: string[];
  noDMs?: boolean;
  noMentions?: boolean;
  /** Slack: leave out @here / @channel / @everyone. */
  noGroupMentions?: boolean;
  channels?: string[];
  names?: Record<string, string>;
  windowDays?: number;
  muted?: string[];
  /** Keep this account's message text away from AI (Preferences → Privacy). */
  noAI?: boolean;
  /** Days this Mac keeps the account's done messages (0 = 90). */
  keepDays?: number;
  /** Done here also archives at the source (Gmail, Outlook). */
  archiveOnDone?: boolean;
  /** Added below new emails and replies from this account. */
  signature?: string;
  /** Gmail labels / Outlook folders shown next to Inbox (read live when opened). */
  pinned?: string[];
}
export interface InboxOption {
  id: string;
  name: string;
  system?: boolean;
  private?: boolean;
  members?: number;
}
export interface SlackPersonRef {
  id: string;
  name: string;
  realName?: string;
  handle?: string;
}
export interface SlackChannelRef {
  id: string;
  name: string;
  private?: boolean;
}

export interface InboxSummary {
  itemId: string;
  text: string;
  edited: boolean;
  stale: boolean;
  createdAt: string;
  updatedAt: string;
}

/** Something said about what belongs in a group (space) or sub-group (issue). */
/** A filter of yours that files mail into a group (api/grouprules.go). */
export interface GroupRule {
  id: string;
  space: string;
  issue?: string;
  filter: string;
  enabled: boolean;
  /** How many mails it has filed. */
  applied: number;
  createdAt: string;
}
/** A candidate filter from a move and your reason, measured on today's Inbox. */
export interface FilterProposal {
  filter: string;
  matches: number;
  inGroup: number;
  wouldMove: number;
  why: string;
}
export interface GroupNote {
  id: string;
  kind: 'definition' | 'lesson';
  space: string;
  issue?: string;
  body: string;
  context?: string;
  createdAt: string;
}
export type InboxAction = 'done' | 'reopen' | 'snooze' | 'read' | 'unread' | 'task' | 'reply' | 'forward' | 'handover' | 'mute' | 'summary' | 'open' | 'why';
/** A saved message action (reply all or forward, adding people, with a message). */
export interface CustomAction {
  id: string;
  name: string;
  mode: 'reply' | 'forward';
  addTo?: string[];
  addCc?: string[];
  /** The message; with generate, the instruction a draft is written from. */
  text?: string;
  generate?: boolean;
  /** Offered on messages that mention one of these. */
  keywords?: string[];
  uses: number;
}
/** Done by hand three times: offered to save as an action. */
export interface CustomActionSuggestion {
  sig: string;
  count: number;
  name: string;
  mode: 'reply' | 'forward';
  addTo?: string[];
  addCc?: string[];
  text?: string;
  keywords?: string[];
  titles?: string[];
}
export interface InboxActivityInput {
  itemId: string;
  action: InboxAction;
  /** How: 'key', 'button', 'bulk', 'assistant', 'generated', 'typed'. */
  via?: string;
  sessionId?: string;
  secondsOpen?: number;
  note?: string;
}
export interface InboxActivity extends InboxActivityInput {
  id: number;
  source: string;
  sender?: string;
  senderDomain?: string;
  folder?: string;
  category?: string;
  subject?: string;
  createdAt: string;
}

/** The paged Inbox (GET /inbox/page): one page of a view, and what the whole view holds. */
export interface InboxPage {
  available: boolean;
  items: InboxItem[];
  /** How many the whole view holds (after the tab and the search), not just this page. */
  total: number;
  offset: number;
  limit: number;
  /** How many fall on each day across the whole view, newest first (day = YYYY-MM-DD in your time zone). */
  days: { day: string; count: number }[];
  /** The tab counts over the whole view, before a tab is applied. */
  tabs: {
    all: number;
    you: number;
    mentions: number;
    forYou?: number;
    other: number;
    kinds: Record<string, number>;
  };
  hidden?: { mentions: number; other: number; you?: number; foryou?: number };
}

export interface InboxPageQuery {
  view: string;
  source?: string;
  conn?: string;
  folder?: string;
  tab?: string;
  kind?: string;
  q?: string;
  offset?: number;
  limit?: number;
}

/** What the left bar counts: per view, per account, per folder. */
export interface InboxCounts {
  available: boolean;
  views: Record<
    string,
    {
      total: number;
      unread: number;
      conns: Record<
        string,
        {
          total: number;
          unread: number;
          folders: Record<string, { total: number; unread: number }>;
        }
      >;
    }
  >;
  hidden?: { mentions: number; other: number; you?: number; foryou?: number };
}

export interface InboxState {
  available: boolean;
  items: InboxItem[];
  sources: InboxSourceState[];
  /** Tokens survive a restart (keychain) or not (memory). */
  durable?: boolean;
  /** Waiting items your leave-out rules keep out, by tab. */
  hidden?: { mentions: number; other: number; you?: number; foryou?: number };
  /** The hosted Manager's team Inbox: shared sources (Freshdesk) only. */
  shared?: boolean;
}

/** One Slack message as the reader shows it, read live with its files. */
/** Everything with one person across sources (D2). */
/** One item on the Inbox map. */
export interface InboxSpaceItem {
  id: string
  source: string
  title: string
  sender: string
  ask?: string
  urgency?: 'high' | 'normal' | 'low' | string
  waiting: boolean
  unread: boolean
  at: string
  suggestion?: string
}

/** A space (client, partner, team or project) and the issues in it. */
export interface InboxSpace {
  name: string;
  waiting: number;
  urgent: number;
  total: number;
  latest: string;
  issues: {
    name: string;
    waiting: number;
    urgent: number;
    latest: string;
    items: InboxSpaceItem[];
  }[];
}

export interface PersonPage {
  name: string;
  email?: string;
  items: InboxItem[];
  sources: Record<string, number>;
  usual?: InboxSource;
  waiting: number;
  awaiting: number;
}
/** A conversation in the chats browser (Inbox v2, C1). */
export interface ChatSummary {
  itemId: string;
  name: string;
  kind: 'dm' | 'group' | 'channel' | 'meeting';
  private?: boolean;
  unread?: number;
  last?: string;
  preview?: string;
  lastFrom?: string;
  /** The other person in a Slack DM: active or away (C6). */
  presence?: 'active' | 'away';
}
/** A Slack thread you are in (C2). */
export interface ChatThreadSummary {
  itemId: string;
  channel: string;
  title: string;
  replies: number;
  last: string;
  lastFrom?: string;
  new?: boolean;
}

export interface SlackFullMessage {
  ts: string;
  user: string;
  who: string;
  mine: boolean;
  text: string;
  time: string;
  files?: {
    id: string;
    name: string;
    mimetype: string;
    url: string;
    thumb?: string;
    width?: number;
    height?: number;
  }[];
}

/** One Gmail message as the reader shows it, HTML intact. */
export interface GmailFullMessage {
  id: string;
  from: string;
  to?: string;
  cc?: string;
  date: string;
  html?: string;
  text?: string;
  attachments?: GmailAttachment[];
  sent: boolean;
  /** Saved in Gmail, not sent. */
  draft?: boolean;
  /** The mailing list's own way out (List-Unsubscribe). */
  unsubscribe?: { url?: string; mailto?: string; oneClick?: boolean };
  /** A meeting request (Outlook): your answer so far, and whether the organizer cancelled it. */
  invite?: {
    response: 'none' | 'accepted' | 'tentative' | 'declined';
    cancelled?: boolean;
  };
}
export interface GmailAttachment {
  id: string;
  name: string;
  mimetype: string;
  size: number;
  contentId?: string;
  /** Marked inline by the sender (a picture in the body), not a file. */
  inline?: boolean;
}

/** One entry in the in-app file selector. */
export interface BrowseEntry {
  name: string;
  path: string;
  dir: boolean;
  isRepo?: boolean;
  size?: number;
  modified?: string;
}

/** What an exported transcript holds, and the context a new session starts with. */
export interface ImportPreview {
  title: string;
  sessionId?: string;
  workingDir?: string;
  model?: string;
  format: 'markdown' | 'json';
  messages: number;
  tools: number;
  context: string;
}

/** A pull request for a session's branch, as `gh` reports it. */
export interface PullRequest {
  number: number;
  title: string;
  url: string;
  state: 'open' | 'draft' | 'merged' | 'closed' | string;
  checks?: 'passing' | 'failing' | 'pending';
}

export interface GitStatus {
  /** False when the session's directory is not a git work tree. */
  repository: boolean;
  branch?: string;
  detached: boolean;
  ahead: number;
  behind: number;
  /** Whether an upstream exists: zero ahead and behind is otherwise ambiguous. */
  hasUpstream: boolean;
  files: GitFileChange[];
  /** Every changed path, which can exceed files.length when the list is capped. */
  total: number;
}

export interface MemoryList {
  items: Memory[];
  total: number;
  byCategory: Record<string, number>;
}

/**
 * Token occupancy for a session.
 *
 * usedTokens is what the model read on its last turn, cache included, because
 * that is what fills the context. windowTokens is a measured lower bound: the
 * largest context this session has actually held. It is never a published
 * per-model figure, because the model name does not determine the limit and
 * guessing produced percentages over 100 on real sessions.
 */
export interface SessionContext {
  model?: string;
  provider?: string;
  usedTokens: number;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  totalOutputTokens: number;
  turns: number;
  windowTokens: number;
  windowSource?: string;
  /** True when the counts came from the live event stream rather than the file. */
  live: boolean;
}

/**
 * One of the agent's own side-panel pages.
 *
 * jcode lets a session keep long-lived notes beside the conversation, as
 * markdown: a pending tracker is the motivating case, a table of what is open
 * and who is waiting on whom, maintained across days. Durable state like todos
 * and memory, so it arrives in the same payload.
 */
export interface SidePanelPage {
  id: string;
  title: string;
  /** Markdown as written. Rendered by the panel, which sanitizes. */
  content: string;
  /** The page jcode last had open, so the Manager can show the same one. */
  focused: boolean;
  updatedAt?: string;
  /** The page was longer than the read limit; a cut tracker must not look whole. */
  truncated?: boolean;
}

export interface SessionInsights {
  todos: TodoList;
  memory: MemoryList;
  sidePanel?: { pages: SidePanelPage[] };
  context?: SessionContext;
}

export interface UsageLimit {
  name: string;
  usagePercent: number;
  resetsAt?: string;
  resetIn?: string;
}

export interface ProviderUsage {
  provider: string;
  limits: UsageLimit[];
  extra?: [string, string][];
  /** A provider's own failure, shown rather than hidden: rate limited is not zero. */
  error?: string;
  /**
   * When these limits were actually read, set only when they are a carried-over
   * reading because the provider failed on the latest fetch. Numbers shown as
   * current when they are minutes old is exactly what this type exists to stop.
   */
  staleSince?: string;
}

export interface UsageReport {
  providers: ProviderUsage[];
  fetchedAt?: string;
  stale?: boolean;
  error?: string;
}

/**
 * Whether jcode itself is reachable.
 *
 * `installed` is `false` only when the binary could not be found on `PATH` at
 * all; a version that fails to connect for some other reason still reports
 * `installed: true` with `connectionState: "DISCONNECTED"`, because those are
 * different problems with different fixes.
 */
export interface JcodeStatus {
  installed: boolean;
  version?: string;
  connectionState: 'CONNECTED' | 'DISCONNECTED';
  bridgeOwned: boolean;
  /** The OS the server runs on ('windows', 'darwin', 'linux'). Absent from an older server. */
  platform?: string;
  /** What each install button runs on that machine, by runtime. Absent from an older server. */
  installCommands?: Record<string, string>;
}

/**
 * One provider's sign-in state, as jcode itself reports it.
 *
 * `id` is jcode's own identifier from `jcode auth status`, which is a
 * different id space from the one the harness socket accepts for
 * `set_api_key`/`clear_api_key` — see `API_KEY_PROVIDERS` below for the
 * handful that overlap.
 */
export interface ProviderAuth {
  id: string;
  displayName: string;
  status: string;
  authKind: string;
  method: string;
  recommended: boolean;
}

export interface AuthStatusReport {
  providers: ProviderAuth[];
  anyAvailable: boolean;
  /** Set only when jcode could not be asked at all; providers is then empty. */
  error?: string;
}

/**
 * The API-key providers the harness socket can actually set, verified live
 * against a running jcode (see `docs/HARNESS_API_MAPPING.md`).
 *
 * The harness id is what `setProviderApiKey`/`clearProviderApiKey` send. The
 * auth-status id is which row in `AuthStatusReport.providers` to read status
 * from and mark as configured once the call succeeds — these differ for two
 * of the six, because jcode's own CLI names an API key differently from an
 * OAuth login to the same company (`claude` the OAuth login vs `anthropic-api`
 * the key; `gemini` the OAuth login vs `gemini-api` the key). Setting one of
 * these six never touches the corresponding OAuth credential: it writes a
 * separate `.env` file jcode reads only when that provider is explicitly
 * selected, so a working OAuth session is never at risk from this form.
 */
export const API_KEY_PROVIDERS: {
  harnessId: string;
  authStatusId: string;
  label: string;
}[] = [
  {
    harnessId: 'claude-api',
    authStatusId: 'anthropic-api',
    label: 'Anthropic API',
  },
  { harnessId: 'openai-api', authStatusId: 'openai-api', label: 'OpenAI API' },
  { harnessId: 'gemini', authStatusId: 'gemini-api', label: 'Gemini API' },
  { harnessId: 'openrouter', authStatusId: 'openrouter', label: 'OpenRouter' },
  { harnessId: 'cursor', authStatusId: 'cursor', label: 'Cursor' },
  { harnessId: 'jcode', authStatusId: 'jcode', label: 'Jcode Subscription' },
];

/** A Manager API failure with a stable code the UI can branch on. */
export class ApiError extends Error {
  constructor(
    readonly code: string,
    message: string,
    readonly requestId: string,
    readonly status: number,
    readonly details?: string,
    readonly retryable?: boolean,
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

const TOKEN_KEY = 'jcode-manager.token';

/**
 * The bearer token lives in localStorage.
 *
 * It is a Manager credential, not a provider credential: provider secrets stay
 * with jcode and are never sent here. The alternative, a cookie, would need CSRF
 * defences for no gain on a loopback tool.
 */
export const tokenStore = {
  get(): string | null {
    try {
      return window.localStorage.getItem(TOKEN_KEY);
    } catch {
      return null;
    }
  },
  set(token: string): void {
    try {
      window.localStorage.setItem(TOKEN_KEY, token);
    } catch {
      /* private browsing: the session simply will not persist */
    }
  },
  clear(): void {
    try {
      window.localStorage.removeItem(TOKEN_KEY);
    } catch {
      /* ignore */
    }
  },
};

/**
 * Signing out when the server stops accepting the token.
 *
 * A token can stop working while the tab is open: the database is recreated,
 * the account is deleted, a release changes how tokens are stored. The app had
 * no answer for that. Every query failed with "The token is not valid.", the
 * socket reconnected forever, and the shell stayed on screen offering a Retry
 * that could not succeed. The only way out was to clear localStorage by hand.
 *
 * Listeners rather than a direct import of the React state: `request` is a
 * plain function used by queries, mutations and the socket alike, and it cannot
 * reach into a component. Whoever owns the signed-in state subscribes.
 */
type AuthLostListener = () => void;
const authLostListeners = new Set<AuthLostListener>();

/** Subscribe to "the server rejected our token". Returns an unsubscribe. */
export function onAuthLost(listener: AuthLostListener): () => void {
  authLostListeners.add(listener);
  return () => authLostListeners.delete(listener);
}

/**
 * Drop the token and tell the app, once.
 *
 * A single page load fires many requests, and a dead token fails all of them.
 * Without this guard a stale token produced one sign-out per in-flight query.
 */
let authLostAnnounced = false;
function announceAuthLost(): void {
  if (authLostAnnounced) return;
  authLostAnnounced = true;
  tokenStore.clear();
  for (const listener of authLostListeners) listener();
}

/**
 * Re-arm after a real sign-in, so a later expiry is noticed too.
 *
 * Without this the guard above would suppress every subsequent sign-out for the
 * life of the tab.
 */
export function resetAuthLost(): void {
  authLostAnnounced = false;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const token = tokenStore.get();
  const headers = new Headers(init.headers);
  if (token) headers.set('Authorization', `Bearer ${token}`);
  if (init.body) headers.set('Content-Type', 'application/json');

  // apiBase() is "" for the browser, which leaves this the relative URL it has
  // always been. Only the packaged apps resolve it to a real origin.
  const response = await fetch(`${apiBase()}/api/v1${path}`, {
    ...init,
    headers,
  });

  if (response.status === 204) return undefined as T;

  const text = await response.text();
  const body = text ? JSON.parse(text) : undefined;

  if (!response.ok) {
    /**
     * A 401 on a request we authenticated means the token is dead.
     *
     * Deliberately not every 401. The test is whether we actually sent a
     * token: an unauthenticated endpoint answering 401 is not an expiry, and
     * treating it as one would sign you out over a request that never carried
     * a session in the first place.
     *
     * 403 is left alone on purpose. That is "your role does not allow this",
     * which is a working token being told no, and signing out would lose a
     * valid session over a button somebody should not have seen.
     */
    if (response.status === 401 && token) announceAuthLost();

    const err = body?.error;
    throw new ApiError(
      err?.code ?? 'UNKNOWN',
      err?.message ?? `Request failed with status ${response.status}.`,
      err?.requestId ?? response.headers.get('X-Request-Id') ?? '',
      response.status,
      err?.details,
      err?.retryable,
    );
  }
  return body as T;
}

export interface SessionQuery {
  status?: string;
  project?: string;
  groupId?: string;
  ungrouped?: boolean;
  q?: string;
  sort?: string;
  tag?: string;
  favorite?: boolean;
  includeArchived?: boolean;
  includeHidden?: boolean;
  /** Hide sessions that were never really used. Defaults to true server-side. */
  onlyActive?: boolean;
  /** Keep only sessions created within this many hours. 0 or absent means all. */
  sinceHours?: number;
  /**
   * Whose sessions to list. "me" keeps only the caller's own.
   *
   * A filter, not a boundary. Every session on a Manager belongs to one bridge
   * running as one unix user, so this changes what is listed and not what can
   * be reached. See docs/ADR/011.
   */
  owner?: 'me';
  limit?: number;
  cursor?: number;
}

/** Exported for tests: the false-flag handling here is easy to regress. */
export function buildQueryString(query: SessionQuery | Record<string, unknown>): string {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') continue;
    // `false` must be sent for onlyActive, whose server-side default is true.
    // Dropping every false silently made "show everything" unreachable.
    if (value === false && key !== 'onlyActive') continue;
    params.set(key, String(value));
  }
  const encoded = params.toString();
  return encoded ? `?${encoded}` : '';
}


/** One line of a meeting transcript (docs/MEETINGS_PLAN.md). */
export interface MeetingLine {
  who: string;
  text: string;
  at: number;
  flag?: 'action' | 'decision';
}
export interface MeetingAction {
  text: string;
  owner?: string;
  due?: string;
  mine: boolean;
  taskId?: string;
}
export interface MeetingResult {
  notes: string;
  summary: string;
  decisions: string[];
  questions: string[];
  actions: MeetingAction[];
  model?: string;
  madeAt?: string;
}
export interface Meeting {
  id: string;
  itemId: string;
  title: string;
  kind: 'meeting' | 'note';
  template: string;
  attendees: string[];
  state: 'live' | 'paused' | 'ended';
  startedAt: string;
  endedAt?: string;
  seconds: number;
  notes: string;
  transcript: MeetingLine[];
  result?: MeetingResult;
  device?: string;
  updatedAt: string;
  /** Being written up on the server now. */
  writing?: boolean;
}
export interface MeetingTemplate {
  id: string;
  label: string;
  hint: string;
}

export interface CalendarEvent {
  id: string;
  account: string;
  title: string;
  start: string;
  end: string;
  attendees: string[] | null;
  joinUrl?: string;
  online: boolean;
}

export interface DayPlanTask {
  id: string;
  title: string;
  project: string;
  /** You put it at `start` (it stays there). Otherwise Switchboard placed it. */
  placed: boolean;
  /** HH:MM, "" when it did not fit the working day. */
  start: string;
  minutes: number;
  /** You set the length. */
  sized: boolean;
  /** 1 first, 2, 3 later: what is used. */
  priority: number;
  /** You chose the priority (else it is a suggestion or normal). */
  prioritySet: boolean;
  suggested: number;
  why?: string;
  fits: boolean;
  /** Where you put it overlaps a meeting or another task. */
  clash?: boolean;
}
export interface DayPlan {
  day: string;
  workStart: string;
  workEnd: string;
  meetings: {
    id: string;
    title: string;
    start: string;
    end: string;
    joinUrl?: string;
  }[];
  tasks: DayPlanTask[];
  calendar: {
    accounts: { conn: string; account: string; ok: boolean; note?: string }[];
    readOnly: boolean;
  };
  calendarNote?: string;
}

export interface FnKeyState {
  supported: boolean;
  usage: number;
  conflict: boolean;
  action: string;
}
export interface SpeechSetupPart {
  id: 'engine' | 'ffmpeg' | 'model' | string;
  label: string;
  state: 'ready' | 'pending' | 'working' | 'error';
  done?: number;
  total?: number;
  note?: string;
}
export interface SpeechSetup {
  ready: boolean;
  busy: boolean;
  offered: boolean;
  source: string;
  error?: string;
  parts: SpeechSetupPart[];
}

export interface RelayStatus {
  url: string;
  configured: boolean;
  connected: boolean;
  address?: string;
  error?: string;
  off?: boolean;
}

export const api = {
  health: () => request<{ status: string; version: string }>('/health'),

  bootstrapStatus: () =>
    request<{
      initialized: boolean;
      version: string;
      /**
       * Whether this Manager has an identity provider.
       *
       * False for the desktop app and a local dev server, which show no
       * sign-in screen at all. A button that cannot work is worse than no
       * button, so the screen asks rather than assuming one is there.
       */
      sso?: boolean;
      /**
       * The server wants no password at all.
       *
       * True only for a Manager the desktop app started on loopback for the
       * person at the machine. Asked rather than inferred: probing an
       * authenticated route and reading a 200 as permission would be a guess,
       * and this endpoint already answers "what should the first screen show".
       */
      localTrust?: boolean;
    }>('/bootstrap'),

  /**
   * Where the browser goes to sign in.
   *
   * A full page navigation, not a fetch. The provider answers with an HTML
   * login page and needs to set its own cookies on its own origin, neither of
   * which works from XHR. `returnTo` survives the round trip so a deep link
   * still lands where it was going; the server refuses anything off-site.
   */
  ssoStartUrl: (returnTo?: string) => {
    const target = returnTo ?? window.location.pathname + window.location.search;
    return `/api/v1/auth/sso/start?returnTo=${encodeURIComponent(target)}`;
  },

  claim: (name: string) =>
    request<{ user: User; token: string }>('/bootstrap', {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),


  /**
   * Directories under the browse root, for choosing where a session runs.
   *
   * Rooted server-side at the user's home; see backend/internal/api/browse.go.
   * The client cannot widen it, and an out-of-root path is refused with the
   * same message as one that does not exist.
   */
  browse: (path?: string) =>
    request<{
      path: string;
      /** Empty at the root, so "up" has somewhere to stop. */
      parent: string;
      root: string;
      items: { name: string; path: string; isRepo: boolean }[];
    }>(`/browse${path ? `?path=${encodeURIComponent(path)}` : ''}`),

  jcodeUpdateCheck: (force = false) =>
    request<{
      installed?: string;
      latest?: string;
      available: boolean;
      releaseUrl?: string;
      published?: string;
      checkedAt: string;
      error?: string;
    }>(`/jcode/update${force ? '?force=1' : ''}`),
  jcodeUpdate: () =>
    request<{
      before?: string;
      after?: string;
      updated: boolean;
      log?: string;
      error?: string;
    }>('/jcode/update', { method: 'POST' }),

  /** The in-app assistant (see components/Assistant.tsx). */
  assistant: (
    body: {
      question: string;
      /** Said aloud: the model reads misheard words against its actions and people. */
      spoken?: boolean;
      page: string;
      context: unknown;
      /** The front window read as text, when "Look at my screen" is on (Mac pet). */
      screen?: {
        app: string;
        title: string;
        text: string;
        truncated?: boolean;
      };
      /** Files and images the person attached (see assistantFile). */
      attachments?: { path: string; name: string; image: boolean }[];
      actions: {
        type: string;
        description: string;
        params?: Record<string, string>;
      }[];
      history: { role: string; text: string }[];
    },
    signal?: AbortSignal,
  ) =>
    request<{
      reply: string;
      actions: {
        type: string;
        params?: Record<string, unknown>;
        label?: string;
      }[];
      learned?: PetMemoryLine[];
      model?: string;
      tookMs: number;
    }>(
      '/assistant',
      // `signal`: Stop. Cancelling the request ends the model run on the server too.
      { method: 'POST', body: JSON.stringify(body), signal },
    ),

  /** Store a file or image for the pet's chat; the question then carries its path. */
  assistantFile: (data: string, mimeType: string, name: string) =>
    request<{ path: string; name: string; bytes: number; image: boolean }>('/assistant/files', {
      method: 'POST',
      body: JSON.stringify({ data, mimeType, name }),
    }),
  assistantReset: () => request<{ reset: boolean }>('/assistant/reset', { method: 'POST' }),
  /** The chat as it was left (kept on this Mac, sealed). */
  assistantHistory: () => request<{ messages: unknown[]; updatedAt?: string }>('/assistant/history'),
  assistantHistorySave: (messages: unknown[]) =>
    request<{ saved: boolean }>('/assistant/history', {
      method: 'PUT',
      body: JSON.stringify({ messages }),
    }),

  inbox: () => request<InboxState>('/inbox'),
  inboxSync: (conn?: InboxConn) => request<{ started: boolean }>(`/inbox/sync${conn ? `?source=${encodeURIComponent(conn)}` : ''}`, { method: 'POST' }),
  inboxImportFocus: () =>
    request<{ imported: string[]; from: string }>('/inbox/credentials', {
      method: 'POST',
      body: JSON.stringify({ import: 'focus' }),
    }),
  inboxSaveCredentials: (provider: 'google' | 'slack' | 'microsoft', clientId: string, clientSecret: string, tenant?: string) =>
    request<{ saved: string }>('/inbox/credentials', {
      method: 'POST',
      body: JSON.stringify({ provider, clientId, clientSecret, tenant }),
    }),
  /** A setup file from another Mac's Share setup: sets up every app in it. */
  inboxImportSetup: (setup: unknown) =>
    request<{ imported: string[]; from: string }>('/inbox/credentials', {
      method: 'POST',
      body: JSON.stringify({ setup }),
    }),
  /** Which sign-in apps this Mac has, whether equal-focus is here, and the redirects to allow. */
  inboxSetup: () =>
    request<{
      apps: Record<'google' | 'slack' | 'microsoft', boolean>;
      focus: boolean;
      redirects: Record<string, string>;
    }>('/inbox/setup'),
  inboxSetupExportUrl: () => `${apiBase()}/api/v1/inbox/setup/export`,
  /** Connect (or reconnect) a connection; `another` adds a new account of that kind. */
  /** Microsoft organisations for Add account, and whether each signs in without asking. */
  microsoftOrgs: () =>
    request<{
      items: { domain: string; label: string; ready: boolean }[];
      googleDomain?: string;
    }>('/inbox/microsoft/orgs'),
  /** Keep a known organisation's app secret, once. */
  microsoftOrgSecret: (domain: string, clientSecret: string) =>
    request<{ items: { domain: string; label: string; ready: boolean }[] }>('/inbox/microsoft/orgs', { method: 'PUT', body: JSON.stringify({ domain, clientSecret }) }),
  // OAuth sources answer a sign-in url; GitHub (a token, no sign-in page) answers the account at once.
  inboxConnect: (
    conn: InboxConn,
    another = false,
    app?: {
      clientId?: string;
      clientSecret?: string;
      tenant?: string;
      org?: string;
      token?: string;
      domain?: string;
      key?: string;
    },
  ) =>
    request<{ url?: string; connected?: boolean; account?: string }>(`/inbox/sources/${encodeURIComponent(conn)}/connect${another ? '?another=1' : ''}`, {
      method: 'POST',
      ...(app ? { body: JSON.stringify(app) } : {}),
    }),
  inboxPurge: (conn: InboxConn) => request<{ deleted: number }>(`/inbox/sources/${encodeURIComponent(conn)}/data`, { method: 'DELETE' }),
  inboxDisconnect: (conn: InboxConn) => request<{ disconnected: boolean }>(`/inbox/sources/${encodeURIComponent(conn)}`, { method: 'DELETE' }),
  inboxPatch: (
    id: string,
    patch: {
      status?: InboxItem['status'];
      snoozeUntil?: string;
      read?: boolean;
    },
  ) =>
    request<InboxItem>(`/inbox/items/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  inboxToTask: (id: string, title?: string) =>
    request<{ task: Task; item: InboxItem }>(`/inbox/items/${encodeURIComponent(id)}/task`, {
      method: 'POST',
      body: JSON.stringify(title ? { title } : {}),
    }),
  inboxSaveSettings: (conn: InboxConn, settings: InboxSettings) =>
    request<InboxSettings>(`/inbox/sources/${encodeURIComponent(conn)}/settings`, { method: 'PUT', body: JSON.stringify(settings) }),
  /** Pin a label or folder next to Inbox (pin=false unpins). */
  inboxPinFolder: (conn: InboxConn, id: string, name: string, pin: boolean) =>
    request<InboxSettings>(`/inbox/sources/${encodeURIComponent(conn)}/pinned`, { method: 'POST', body: JSON.stringify({ id, name, pin }) }),
  /** Saved message actions, open suggestions, and (with item) which fit it. */
  inboxActions: (item?: string) =>
    request<{
      actions: CustomAction[];
      suggestions: CustomActionSuggestion[];
      matching?: string[];
    }>(`/inbox/actions${item ? `?item=${encodeURIComponent(item)}` : ''}`),
  inboxActionSave: (a: Partial<CustomAction> & { sig?: string }) =>
    request<CustomAction>('/inbox/actions', {
      method: 'POST',
      body: JSON.stringify(a),
    }),
  inboxActionDelete: (id: string) =>
    request<{ deleted: boolean }>(`/inbox/actions/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  inboxActionUsed: (id: string) =>
    request<{ ok: boolean }>(`/inbox/actions/${encodeURIComponent(id)}/used`, {
      method: 'POST',
    }).catch(() => ({ ok: false })),
  inboxActionDismiss: (sig: string) =>
    request<{ dismissed: boolean }>('/inbox/actions/dismiss', {
      method: 'POST',
      body: JSON.stringify({ sig }),
    }),
  /** A sent reply or forward that added people: counted toward a suggestion. */
  inboxActionObserve: (o: { itemId: string; mode: 'reply' | 'forward'; addTo: string[]; addCc: string[]; text?: string }) =>
    request<{ recorded: boolean; suggestion?: CustomActionSuggestion }>('/inbox/actions/observe', { method: 'POST', body: JSON.stringify(o) }).catch(
      () =>
        ({ recorded: false }) as {
          recorded: boolean;
          suggestion?: CustomActionSuggestion;
        },
    ),
  /** Records that older messages of a picked chat are being loaded (audited). The Mac window does the loading. */
  whatsappHistory: (chat: string, count: number) =>
    request<{ ok: boolean; count: number }>('/whatsapp/history', {
      method: 'POST',
      body: JSON.stringify({ chat, count }),
    }),
  /** The small preview kept for one photo of a picked WhatsApp chat. */
  whatsappPhotoUrl: (chat: string, key: string) => `${apiBase()}/api/v1/whatsapp/photo?chat=${encodeURIComponent(chat)}&key=${encodeURIComponent(key)}`,
  whatsappState: () => request<{ state: string; at: string; rows: number; picked: string[] }>('/whatsapp/state'),
  inboxOptions: (conn: InboxConn) => request<{ items: InboxOption[] }>(`/inbox/sources/${encodeURIComponent(conn)}/options`),
  /** Every stored item, including those leave-out rules hide (for counting what a rule catches). */
  inboxAll: () => request<InboxState>('/inbox?all=1'),
  /** One page of a view. `tz` is minutes ahead of UTC, so the days are yours. */
  inboxPage: (q: InboxPageQuery) => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== '') p.set(k, String(v));
    p.set('tz', String(-new Date().getTimezoneOffset()));
    return request<InboxPage>(`/inbox/page?${p.toString()}`);
  },
  inboxCounts: () => request<InboxCounts>('/inbox/counts'),
  /** The accounts and their state, with no messages. */
  inboxStateOnly: () => request<Omit<InboxState, 'items'>>('/inbox/state'),
  inboxItem: (id: string) => request<InboxItem>(`/inbox/items/${encodeURIComponent(id)}`),
  inboxItemOfTask: (taskId: string) => request<InboxItem>(`/inbox/by-task/${encodeURIComponent(taskId)}`),
  inboxBrief: () =>
    request<{
      available: boolean;
      overnight: InboxItem[];
      urgent: InboxItem[];
      waitingOnOthers: InboxItem[];
    }>(`/inbox/brief?tz=${-new Date().getTimezoneOffset()}`),
  /** Take a leave-out rule off again (undo a mute). */
  inboxUnmute: (conn: InboxConn, match: string) =>
    request<InboxSettings>(`/inbox/sources/${encodeURIComponent(conn)}/mute`, {
      method: 'DELETE',
      body: JSON.stringify({ match }),
    }),
  /** Always show this item's sender under For you (or stop): their mail counts as yours. */
  inboxAlwaysForYou: (id: string, on: boolean) =>
    request<{ sender: string; on: boolean; senders: string[] }>(`/inbox/items/${encodeURIComponent(id)}/always-for-you`, { method: 'POST', body: JSON.stringify({ on }) }),
  inboxMute: (conn: InboxConn, match: string) =>
    request<InboxSettings>(`/inbox/sources/${encodeURIComponent(conn)}/mute`, {
      method: 'POST',
      body: JSON.stringify({ match }),
    }),
  /** A Slack DM to a person as you (their email, name or id), new chat or old. */
  slackMessage: (to: string, text: string) =>
    request<{ sent: boolean; to: string }>('/inbox/slack/message', {
      method: 'POST',
      body: JSON.stringify({ to, text }),
    }),
  /** A new chat message to a person: Slack or Teams, by account. */
  chatMessage: (conn: string, to: string, text: string, files?: { name: string; mimetype: string; data: string }[]) =>
    request<{ sent?: boolean; to?: string }>(conn.startsWith('teams') ? '/inbox/teams/message' : '/inbox/slack/message', {
      method: 'POST',
      // Files only go to Slack (Teams keeps them in OneDrive, which this app does not ask for): the server refuses them for Teams.
      body: JSON.stringify({
        to,
        text,
        conn,
        ...(files?.length ? { files } : {}),
      }),
    }),
  inboxBulkDone: (ids: string[]) =>
    request<{ done: number }>('/inbox/done', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    }),
  /** Reply; for email, `to`/`cc` replace the default reply-all list. */
  inboxReply: (id: string, text: string, recipients?: { to: string[]; cc: string[] }, rich?: RichParts, undo?: boolean, note?: boolean) =>
    request<{
      sent?: boolean;
      to?: string[];
      cc?: string[];
      outbox?: string;
      undoSeconds?: number;
    }>(`/inbox/items/${encodeURIComponent(id)}/reply`, {
      method: 'POST',
      body: JSON.stringify({
        text,
        ...recipients,
        ...richBody(rich),
        ...(undo ? { undo: true } : {}),
        ...(note ? { note: true } : {}),
      }),
    }),
  /** A new email from one account, held for undo (see outboxUndo). */
  inboxComposeNew: (
    m: {
      from: string;
      to: string[];
      cc: string[];
      bcc: string[];
      subject: string;
      text: string;
    },
    rich?: RichParts,
  ) =>
    request<{ outbox: string; undoSeconds: number }>('/inbox/compose', {
      method: 'POST',
      body: JSON.stringify({ ...m, ...richBody(rich) }),
    }),
  outbox: (id: string) =>
    request<{
      id: string;
      status: 'waiting' | 'sending' | 'sent' | 'cancelled' | 'failed';
      error?: string;
    }>(`/outbox/${encodeURIComponent(id)}`),
  outboxUndo: (id: string) =>
    request<{ status: string }>(`/outbox/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  /** Today's meetings from the connected Outlook and Google calendars. */
  calendar: (days: 1 | 7 = 1) =>
    request<{
      events: CalendarEvent[];
      accounts: { conn: string; account: string; ok: boolean; note?: string }[];
    }>(`/calendar${days === 7 ? '?days=7' : ''}`),
  /** The meeting starting now (3 min before to 10 min after its start), if any. */
  /**
   * Plan my day: the day's meetings (fixed, read from the calendar) and your open tasks
   * laid out in the free time, most important first. Lives in Switchboard: it never writes to
   * a calendar.
   */
  dayPlan: (day?: string) => request<DayPlan>(`/dayplan${day ? `?day=${encodeURIComponent(day)}` : ''}`),
  /** Place, size or rank one task for a day. `start` is "HH:MM", or "" to take it off the timeline. */
  dayPlanSet: (taskId: string, body: { day: string; start?: string; minutes?: number; priority?: number }) =>
    request<{ saved: boolean }>(`/dayplan/${encodeURIComponent(taskId)}`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),
  calendarNow: () => request<{ event: CalendarEvent | null }>('/calendar/now'),
  /** File an email in a Gmail label or Outlook folder (drag to a folder); INBOX moves it back. */
  inboxMove: (id: string, to: string, name?: string, from?: string) =>
    request<{ moved: string }>(`/inbox/items/${encodeURIComponent(id)}/move`, {
      method: 'POST',
      body: JSON.stringify({ to, name, ...(from ? { from } : {}) }),
    }),
  inboxSourceAction: (id: string, action: 'archive' | 'unarchive' | 'trash' | 'untrash' | 'star' | 'unstar') =>
    request<{ done: string }>(`/inbox/items/${encodeURIComponent(id)}/source`, {
      method: 'POST',
      body: JSON.stringify({ action }),
    }),
  inboxInviteRespond: (id: string, message: string, answer: 'accept' | 'tentative' | 'decline') =>
    request<{ sent: boolean; reconnect?: boolean }>(`/inbox/items/${encodeURIComponent(id)}/invite`, { method: 'POST', body: JSON.stringify({ message, answer }) }),
  inboxUnsubscribe: (id: string) =>
    request<{ how: 'one-click' | 'email' | 'link'; link?: string }>(`/inbox/items/${encodeURIComponent(id)}/unsubscribe`, { method: 'POST' }),
  inboxSearch: (q: string, limit = 100) =>
    request<{
      items: InboxItem[];
      total: number;
      people?: { email: string; name?: string; seen: number }[];
    }>(`/inbox/search?limit=${limit}&q=${encodeURIComponent(q)}`),
  inboxPerson: (who: { name?: string; email?: string }) => request<PersonPage>(`/inbox/person?${new URLSearchParams(Object.entries(who).filter(([, v]) => v) as [string, string][]).toString()}`),
  /** The Inbox by topic: space -> issue -> items, most pressing first. */
  inboxSpaces: () => request<{ spaces: InboxSpace[]; days: number }>('/inbox/spaces'),
  /** File what has no space yet, now. */
  inboxSpacesSort: () =>
    request<{ filed: number }>('/inbox/spaces/sort', {
      method: 'POST',
      body: '{}',
    }),
  /** Move an item to a space (and issue). */
  inboxFile: (id: string, space: string, issue = '') =>
    request<{ space: string; issue: string }>(`/inbox/items/${encodeURIComponent(id)}/space`, { method: 'PUT', body: JSON.stringify({ space, issue }) }),
  /** What belongs in a group or sub-group: your definitions and the lessons from moves. */
  groupNotes: () => request<{ notes: GroupNote[] }>('/inbox/group-notes'),
  groupDefinitionSet: (space: string, issue: string, body: string) =>
    request<{ saved: boolean }>('/inbox/group-notes/definition', {
      method: 'PUT',
      body: JSON.stringify({ space, issue, body }),
    }),
  groupLesson: (itemId: string, space: string, issue: string, why: string) =>
    request<{ saved: boolean; note: GroupNote; proposals?: FilterProposal[] }>('/inbox/group-notes/lesson', { method: 'POST', body: JSON.stringify({ itemId, space, issue, why }) }),
  /** Filters that file mail into a group in code (domain:, from:, subject:, body:, ...). */
  groupRules: () => request<{ rules: GroupRule[] }>('/inbox/group-rules'),
  groupRuleSave: (r: { id?: string; space: string; issue?: string; filter: string; enabled: boolean; applyNow?: boolean }) =>
    request<{ rule: GroupRule; filed: number }>('/inbox/group-rules', {
      method: 'PUT',
      body: JSON.stringify(r),
    }),
  groupRuleDelete: (id: string) => request<{ deleted: boolean }>(`/inbox/group-rules/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** What a filter would catch today, and where each mail sits now. Writes nothing. */
  groupRulePreview: (space: string, issue: string, filter: string) =>
    request<{
      total: number;
      wouldChange?: number;
      empty?: boolean;
      rows: {
        id: string;
        title: string;
        sender?: string;
        now?: string;
        byYou?: boolean;
        changes: boolean;
      }[];
    }>('/inbox/group-rules/preview', {
      method: 'POST',
      body: JSON.stringify({ space, issue, filter }),
    }),
  groupNoteForget: (id: string) => request<{ deleted: boolean }>(`/inbox/group-notes/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** Rename a space, or one issue in it. */
  inboxSpaceRename: (space: string, name: string, issue = '') =>
    request<{ renamed: number; name: string }>('/inbox/spaces/rename', {
      method: 'PUT',
      body: JSON.stringify({ space, issue, name }),
    }),
  /** Triage these items (those without a current read); returns how many were read. */
  inboxTriage: (body: { ids: string[]; agents: { id: string; label: string; project?: string }[]; habits: string[] }) =>
    request<{ triaged: number; busy?: boolean }>('/inbox/triage', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  /** Standing rules, offers to make one, and whether triage is on. */
  triageRules: () => request<{ enabled: boolean; rules: TriageRule[]; offers: TriageOffer[] }>('/inbox/triage/rules'),
  addTriageRule: (rule: { match: string; action: TriageRule['action']; sessionId?: string; label?: string }) =>
    request<TriageRule>('/inbox/triage/rules', {
      method: 'POST',
      body: JSON.stringify(rule),
    }),
  deleteTriageRule: (id: string) => request<{ deleted: boolean }>(`/inbox/triage/rules/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  setTriageEnabled: (enabled: boolean) =>
    request<{ enabled: boolean }>('/inbox/triage/settings', {
      method: 'PUT',
      body: JSON.stringify({ enabled }),
    }),
  /** What you did with a triage suggestion. */
  /** Your corrected read: kept in its place, and learned from (later reads, memory). */
  inboxTriageCorrect: (
    id: string,
    t: {
      ask: string;
      urgency: InboxTriage['urgency'];
      forMe: boolean;
      suggestion: InboxTriage['suggestion'];
      sessionId?: string;
      reason?: string;
      note?: string;
    },
  ) => request<{ triage: InboxTriage; memory: string; learned: string[] }>(`/inbox/items/${encodeURIComponent(id)}/triage`, { method: 'PUT', body: JSON.stringify(t) }),
  inboxTriageDecide: (id: string, decision: 'accepted' | 'dismissed') =>
    request<{ recorded: boolean }>(`/inbox/items/${encodeURIComponent(id)}/triage`, { method: 'POST', body: JSON.stringify({ decision }) }).catch(() => ({ recorded: false })),
  /** A Gmail draft on the thread (by its message id), to edit. */
  inboxDraft: (id: string, messageId: string) =>
    request<{
      draftId: string;
      messageId: string;
      to: string[];
      cc: string[];
      subject: string;
      text: string;
      html: string;
      files: GmailAttachment[] | null;
    }>(`/inbox/items/${encodeURIComponent(id)}/drafts/${encodeURIComponent(messageId)}`),
  /** Save the edited draft back to Gmail (it stays a draft), or send it. */
  inboxDraftSave: (id: string, messageId: string, body: { text: string; to: string[]; cc: string[]; send: boolean }, rich?: RichParts & { keep?: string[] }) =>
    request<{ saved: boolean; sent: boolean; messageId: string }>(`/inbox/items/${encodeURIComponent(id)}/drafts/${encodeURIComponent(messageId)}`, {
      method: 'PUT',
      body: JSON.stringify({
        ...body,
        ...richBody(rich),
        ...(rich?.keep?.length ? { keep: rich.keep } : {}),
      }),
    }),
  /** Who an email reply goes to by default (reply-all, without you). */
  /** The signature the mail provider (Gmail) has for the account this thread is in, as HTML ('' when there is none). */
  accountSignature: (conn: string) => request<{ html: string; source: string }>(`/inbox/signature?conn=${encodeURIComponent(conn)}`),
  inboxSignature: (id: string) => request<{ html: string; source: string }>(`/inbox/items/${encodeURIComponent(id)}/signature`),
  inboxReplyTo: (id: string) => request<{ to: string[]; cc: string[]; subject: string }>(`/inbox/items/${encodeURIComponent(id)}/reply-to`),
  inboxForward: (id: string, to: string[], text: string, rich?: RichParts, undo?: boolean) =>
    request<{
      sent?: boolean;
      to?: string[];
      outbox?: string;
      undoSeconds?: number;
    }>(`/inbox/items/${encodeURIComponent(id)}/forward`, {
      method: 'POST',
      body: JSON.stringify({
        to,
        text,
        ...richBody(rich),
        ...(undo ? { undo: true } : {}),
      }),
    }),
  /** Send a thread's Gmail draft as it is in Gmail (no edit). */
  inboxDraftSend: (id: string, messageId: string, opts?: { noTrail?: boolean }) =>
    request<{ sent: boolean }>(`/inbox/items/${encodeURIComponent(id)}/drafts/${encodeURIComponent(messageId)}/send`, { method: 'POST', ...(opts?.noTrail ? { body: JSON.stringify({ noTrail: true }) } : {}) }),
  /** The earlier emails a reply on this item would carry, newest first (Gmail). `supported` is false for Outlook and chat. */
  inboxTrail: (id: string) =>
    request<{
      supported: boolean;
      messages: { lead: string; text: string }[];
      cut?: number;
    }>(`/inbox/items/${encodeURIComponent(id)}/trail`),
  /** Discard a thread's Gmail draft (deleted in Gmail). */
  inboxDraftDiscard: (id: string, messageId: string) =>
    request<{ discarded: boolean }>(`/inbox/items/${encodeURIComponent(id)}/drafts/${encodeURIComponent(messageId)}`, { method: 'DELETE' }),
  /** What your edits to a model's draft say about how you write, and questions to confirm it. */
  inboxLearn: (id: string, before: string, after: string) =>
    request<{
      changed: boolean;
      observations: string[];
      questions: LearnQuestion[];
    }>(`/inbox/items/${encodeURIComponent(id)}/learn`, {
      method: 'POST',
      body: JSON.stringify({ before, after }),
    }),
  /** Addresses seen in your mail, best first (for To / Cc). */
  contacts: (q: string, limit = 8) =>
    request<{ items: Contact[]; known: number }>(`/contacts?q=${encodeURIComponent(q)}&limit=${limit}`),
  /** What these sessions have been doing lately, from their transcripts (Fleet). */
  fleet: (ids: string[]) => request<{ sessions: Record<string, FleetRecent> }>(`/fleet?ids=${ids.map(encodeURIComponent).join(',')}`),
  templates: () => request<{ items: Template[] }>('/templates'),
  templateSave: (t: { id?: string; name: string; body: string; shared: boolean }) =>
    request<Template>(t.id ? `/templates/${encodeURIComponent(t.id)}` : '/templates', {
      method: t.id ? 'PUT' : 'POST',
      body: JSON.stringify({ name: t.name, body: t.body, shared: t.shared }),
    }),
  templateDelete: (id: string) =>
    request<{ deleted: boolean }>(`/templates/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  templateUsed: (id: string) =>
    request<{ ok: boolean }>(`/templates/${encodeURIComponent(id)}/used`, {
      method: 'POST',
    }),
  inboxStyle: () => request<{ rules: StyleRule[] }>('/inbox/style'),
  /** People, domains and accounts the brain does not learn from (Toolkit → Writing). */
  writingExclude: () => request<{ items: string[] }>('/writing/exclude'),
  writingExcludeSet: (items: string[]) =>
    request<{ items: string[] }>('/writing/exclude', {
      method: 'PUT',
      body: JSON.stringify({ items }),
    }),
  /** How you open a message to one person, as learned from what you sent. */
  writingGreetings: (to: string) =>
    request<{
      greetings: { form: string; uses: number }[];
      chosen: string;
      settled: boolean;
      pinned?: string;
      excluded: boolean;
    }>(`/writing/greetings?to=${encodeURIComponent(to)}`),
  /** Always open this way for this person (an empty form removes it). */
  writingGreetingPin: (to: string, form: string) =>
    request<{ to: string; pinned: string }>('/writing/greetings/pin', {
      method: 'PUT',
      body: JSON.stringify({ to, form }),
    }),
  writingGreetingsForget: (to?: string) => request<{ ok: boolean }>(`/writing/greetings${to ? `?to=${encodeURIComponent(to)}` : ''}`, { method: 'DELETE' }),
  /** Read recent Sent mail once, keeping only how each message opens, per recipient. */
  /** Habits found in your recent sent Gmail, as proposals: nothing is saved until you accept one. */
  writingStyleFromSent: (conn = 'gmail') => request<{ read: number; used?: number; rules: StyleRule[] }>('/writing/style-from-sent', { method: 'POST', body: JSON.stringify({ conn }) }),
  writingLearnSent: (conn = 'gmail') => request<{ read: number; learned: number; skipped: number; people: number }>('/writing/learn-sent', { method: 'POST', body: JSON.stringify({ conn }) }),
  inboxStyleAdd: (rules: { text: string; source?: string }[]) =>
    request<{ rules: StyleRule[]; added: number }>('/inbox/style', {
      method: 'POST',
      body: JSON.stringify({ rules }),
    }),
  inboxStyleSet: (rules: StyleRule[]) =>
    request<{ rules: StyleRule[] }>('/inbox/style', {
      method: 'PUT',
      body: JSON.stringify({ rules }),
    }),
  /**
   * Summary, or a reply / forward note in your voice. Nothing is sent. With `current` (what you have
   * typed) it is rewritten the way you would answer, reading the thread; with `selection` as well, only
   * that passage is rewritten and only its replacement comes back.
   */
  inboxCompose: (
    id: string,
    mode: 'summary' | 'reply' | 'forward',
    opts: {
      hint?: string;
      to?: string;
      current?: string;
      selection?: string;
    } = {},
    signal?: AbortSignal,
  ) => request<{ text: string; tookMs: number }>(`/inbox/items/${encodeURIComponent(id)}/compose`, { method: 'POST', body: JSON.stringify({ mode, ...opts }), signal }),
  /**
   * Generate for a New email or New message (no thread to read): from what you
   * want it to say, who it is to and the subject. With text already written,
   * `mode` says whether it replaces it or follows it (append returns only the
   * new part).
   */
  inboxComposeDraft: (
    body: {
      conn: string;
      kind: 'email' | 'message';
      to?: string;
      cc?: string;
      subject?: string;
      hint?: string;
      current?: string;
      selection?: string;
      mode?: 'replace' | 'append' | 'rewrite';
    },
    signal?: AbortSignal,
  ) =>
    request<{
      text: string;
      mode: 'replace' | 'append';
      whole?: boolean;
      tookMs: number;
    }>('/inbox/compose-draft', {
      method: 'POST',
      body: JSON.stringify(body),
      signal,
    }),
  /** The thread's kept summary (null until made). */
  inboxSummary: (id: string) => request<{ summary: InboxSummary | null }>(`/inbox/items/${encodeURIComponent(id)}/summary`),
  /** Make it once (kept); refresh remakes it. */
  inboxSummarize: (id: string, refresh = false) =>
    request<{ summary: InboxSummary; cached: boolean }>(`/inbox/items/${encodeURIComponent(id)}/summary`, { method: 'POST', body: JSON.stringify({ refresh }) }),
  /** Your correction; kept over later regenerates unless you ask. */
  inboxSummaryEdit: (id: string, text: string) =>
    request<{ summary: InboxSummary }>(`/inbox/items/${encodeURIComponent(id)}/summary`, { method: 'PUT', body: JSON.stringify({ text }) }),
  /** The pet's morning briefing: today's (or none), one you have not seen yet, and its settings. */
  petBriefing: () =>
    request<{
      today: PetBriefing | null;
      unseen: PetBriefing | null;
      settings: PetBriefingSettings;
    }>('/pet/briefing'),
  petBriefingNow: () => request<PetBriefing>('/pet/briefing', { method: 'POST', body: '{}' }),
  petBriefingSeen: (day: string) =>
    request<{ seen: boolean }>('/pet/briefing/seen', {
      method: 'POST',
      body: JSON.stringify({ day }),
    }),
  petBriefingSettings: (s: { on?: boolean; time?: string }) =>
    request<PetBriefingSettings>('/pet/briefing/settings', {
      method: 'PUT',
      body: JSON.stringify(s),
    }),
  /** The pet's own memory of you: everything it has written down, yours to change. */
  petMemory: () => request<{ memories: PetMemoryLine[]; max: number }>('/pet/memory'),
  petRemember: (text: string, kind: PetMemoryKind = 'fact') =>
    request<PetMemoryLine>('/pet/memory', {
      method: 'POST',
      body: JSON.stringify({ kind, text }),
    }),
  petMemoryEdit: (id: string, patch: { text?: string; pinned?: boolean }) =>
    request<{ saved: boolean }>(`/pet/memory/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  petForget: (id: string) =>
    request<{ forgotten: boolean }>(`/pet/memory/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  petStartOver: () => request<{ forgotten: number }>('/pet/memory', { method: 'DELETE' }),
  /** Record what you did with an item (the pet learns from these). */
  inboxActivity: (a: InboxActivityInput) =>
    request<{ recorded: boolean }>('/inbox/activity', {
      method: 'POST',
      body: JSON.stringify(a),
    }).catch(() => ({ recorded: false })),
  /** Your answer to the pet's "why?": kept with the activity and as a memory. */
  inboxWhy: (itemId: string, action: string, answer: string) =>
    request<{ saved: boolean }>('/inbox/why', {
      method: 'POST',
      body: JSON.stringify({ itemId, action, answer }),
    }),
  /** People and channels to @mention / #link in a Slack reply. */
  slackDirectory: () =>
    request<{
      people: SlackPersonRef[];
      channels: SlackChannelRef[];
      emoji?: Record<string, string>;
    }>('/inbox/slack/people'),
  inboxActivityList: (days = 30) => request<{ items: InboxActivity[] }>(`/inbox/activity?days=${days}`),
  inboxReact: (id: string, emoji: string) =>
    request<{ reacted: boolean }>(`/inbox/items/${encodeURIComponent(id)}/react`, { method: 'POST', body: JSON.stringify({ emoji }) }),
  /** `fresh`: read it from the provider now, not from the copy kept from earlier (the message's Refresh button). */
  inboxFull: (id: string, fresh = false) =>
    request<{ messages?: GmailFullMessage[]; slack?: SlackFullMessage[] }>(`/inbox/items/${encodeURIComponent(id)}/full${fresh ? '?fresh=1' : ''}`),
  /** A private Slack file, loaded through the Manager with your token. */
  gmailAttachmentUrl: (messageId: string, a: { id: string; name: string; mimetype: string }, download = false, conn?: string) =>
    `${apiBase()}/api/v1/inbox/gmail-attachment?message=${encodeURIComponent(messageId)}&id=${encodeURIComponent(a.id)}&name=${encodeURIComponent(a.name)}&type=${encodeURIComponent(a.mimetype)}${download ? '&download=1' : ''}${conn ? `&conn=${encodeURIComponent(conn)}` : ''}`,
  /** Sleep: the nightly tidy-up. status shows the last run and what the next would do. */
  sleepStatus: () => request<SleepStatus>('/sleep'),
  sleepRun: (dryRun: boolean) =>
    request<SleepReport>('/sleep/run', {
      method: 'POST',
      body: JSON.stringify({ dryRun }),
    }),
  sleepRuns: () => request<{ items: SleepRunRow[] }>('/sleep/runs'),
  sleepRunEvents: (run: string, kind = '', after = 0) =>
    request<{ items: SleepEvent[]; counts: Record<string, number> }>(`/sleep/runs/${encodeURIComponent(run)}/events?after=${after}&limit=200${kind ? `&kind=${kind}` : ''}`),
  auditLog: (area = '', before = 0) =>
    request<{ items: AuditEntry[]; areas: Record<string, number> }>(`/audit?limit=100${area ? `&area=${encodeURIComponent(area)}` : ''}${before ? `&before=${before}` : ''}`),
  sleepUndo: () =>
    request<SleepReport>('/sleep/undo', {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  sleepSkills: () => request<{ items: SkillDraft[] }>('/sleep/skills'),
  sleepSkillsMine: () =>
    request<{ items: SkillDraft[] }>('/sleep/skills/mine', {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  sleepSkillApprove: (id: string) =>
    request<SkillDraft>(`/sleep/skills/${encodeURIComponent(id)}/approve`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  sleepSkillReject: (id: string) => request<{ rejected: boolean }>(`/sleep/skills/${encodeURIComponent(id)}/reject`, { method: 'POST', body: JSON.stringify({}) }),
  /** On the phone listener: whether this phone is paired. Elsewhere: {phone:false}. */
  deviceMe: () =>
    request<{ phone: boolean; paired: boolean }>('/devices/me').catch(() => ({
      phone: false,
      paired: false,
    })),
  devicePair: (code: string, name: string) =>
    request<{ token: string }>('/devices/pair', {
      method: 'POST',
      body: JSON.stringify({ code, name }),
    }),
  devices: () =>
    request<{
      devices: {
        id: string;
        name: string;
        createdAt: string;
        lastSeenAt?: string;
      }[];
      on: boolean;
    }>('/devices'),
  deviceCode: () => request<{ code: string; urls: string[]; expiresIn: number }>('/devices/code', { method: 'POST' }),
  deviceRemove: (id: string) =>
    request<{ removed: boolean }>(`/devices/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  devicesOff: () => request<{ on: boolean }>('/devices/off', { method: 'POST' }),
  /** Phone access over the internet (a hosted relay the Mac dials out to). The key is never sent back. */
  relayStatus: () => request<RelayStatus>('/devices/relay'),
  relaySave: (url: string, key: string) =>
    request<RelayStatus>('/devices/relay', {
      method: 'PUT',
      body: JSON.stringify({ url, key }),
    }),
  relayRemove: () => request<{ removed: boolean }>('/devices/relay', { method: 'DELETE' }),
  meetings: () => request<{ items: Meeting[]; templates: MeetingTemplate[] }>('/meetings'),
  meeting: (id: string) => request<Meeting>(`/meetings/${encodeURIComponent(id)}`),
  meetingStart: (body: { title?: string; kind?: 'meeting' | 'note'; template?: string; attendees?: string[]; device?: string }) =>
    request<Meeting>('/meetings', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  meetingLines: (id: string, lines: MeetingLine[], seconds: number) =>
    request<{ lines: number; state: string }>(`/meetings/${encodeURIComponent(id)}/lines`, { method: 'POST', body: JSON.stringify({ lines, seconds }) }),
  meetingPatch: (id: string, patch: Partial<Pick<Meeting, 'title' | 'notes' | 'template' | 'attendees' | 'state' | 'seconds'>>) =>
    request<Meeting>(`/meetings/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  meetingSummarise: (id: string) =>
    request<Meeting>(`/meetings/${encodeURIComponent(id)}/summarise`, {
      method: 'POST',
    }),
  meetingTasks: (id: string, indexes?: number[]) =>
    request<{ made: number; meeting: Meeting }>(`/meetings/${encodeURIComponent(id)}/tasks`, { method: 'POST', body: JSON.stringify({ indexes: indexes ?? [] }) }),
  meetingContext: (id: string, text?: string, who?: string) =>
    request<{ cards: MeetingContextCard[] | null }>(`/meetings/${encodeURIComponent(id)}/context`, {
      method: 'POST',
      body: JSON.stringify({ text: text ?? '', who: who ?? '' }),
    }),
  meetingSuggest: (id: string, question?: string) =>
    request<{
      question: string;
      answer: string;
      found?: boolean;
      sources: {
        kind: 'doc' | 'meeting' | 'message';
        title: string;
        id?: string;
        text: string;
      }[];
    }>(`/meetings/${encodeURIComponent(id)}/suggest`, {
      method: 'POST',
      body: JSON.stringify(question ? { question } : {}),
    }),
  /** Where agents that Switchboard starts by itself run (Preferences → Agents). `chosen` is "" when unset. */
  agentLocation: () => request<AgentLocation>('/agents/location'),
  setAgentLocation: (dir: string) =>
    request<AgentLocation>('/agents/location', {
      method: 'PUT',
      body: JSON.stringify({ dir }),
    }),
  knowledge: () => request<{ dir: string; files: number; passages: number }>('/knowledge'),
  knowledgeOpen: () => request<{ dir: string }>('/knowledge/open', { method: 'POST' }),
  meetingDelete: (id: string) =>
    request<{ deleted: boolean }>(`/meetings/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  inboxRemind: (id: string, at: string) =>
    request<InboxItem>(`/inbox/items/${encodeURIComponent(id)}/remind`, {
      method: 'POST',
      body: JSON.stringify({ at }),
    }),
  inboxSafety: (id: string) => request<{ hints: { kind: string; text: string }[] }>(`/inbox/items/${encodeURIComponent(id)}/safety`),
  inboxPresence: (id: string) => request<{ presence: '' | 'active' | 'away' }>(`/inbox/items/${encodeURIComponent(id)}/presence`),
  inboxTeamsMembers: (id: string) => request<{ people: TeamsMember[] }>(`/inbox/items/${encodeURIComponent(id)}/members`),
  inboxChatEdit: (id: string, msg: string, text: string) =>
    request<{ edited: boolean }>(`/inbox/items/${encodeURIComponent(id)}/messages/${encodeURIComponent(msg)}`, { method: 'PATCH', body: JSON.stringify({ text }) }),
  inboxChatDelete: (id: string, msg: string) =>
    request<{ deleted: boolean }>(`/inbox/items/${encodeURIComponent(id)}/messages/${encodeURIComponent(msg)}`, { method: 'DELETE' }),
  inboxChatMarkRead: (id: string) => request<{ marked: boolean; reconnect?: boolean }>(`/inbox/items/${encodeURIComponent(id)}/mark-read`, { method: 'POST' }),
  inboxChats: (conn: string, fresh = false) => request<{ chats: ChatSummary[] }>(`/inbox/sources/${encodeURIComponent(conn)}/chats${fresh ? '?fresh=1' : ''}`),
  inboxChatThreads: (conn: string) => request<{ threads: ChatThreadSummary[] }>(`/inbox/sources/${encodeURIComponent(conn)}/threads`),
  inboxChatOpen: (conn: string, chat: ChatSummary) =>
    request<InboxItem>(`/inbox/sources/${encodeURIComponent(conn)}/chats/open`, { method: 'POST', body: JSON.stringify(chat) }),
  inboxMailboxes: (conn: string) => request<{ folders: { id: string; name: string; system?: boolean }[] }>(`/inbox/sources/${encodeURIComponent(conn)}/folders`),
  /** Unsent drafts from every mail account, newest first (read live). */
  inboxDrafts: () =>
    request<{
      items: InboxItem[];
      errors?: Record<string, string>;
      more?: string[];
    }>('/inbox/drafts'),
  inboxMailbox: (conn: string, box: string, page = '') =>
    request<{ items: InboxItem[]; next?: string }>(`/inbox/sources/${encodeURIComponent(conn)}/folders/${encodeURIComponent(box)}${page ? `?page=${encodeURIComponent(page)}` : ''}`),
  /** Starred folders' totals and unread counts (cached 2 min on the server). */
  inboxFolderCounts: (conn: string, ids: string[]) =>
    request<{ counts: Record<string, { total: number; unread: number }> }>(`/inbox/sources/${encodeURIComponent(conn)}/counts?ids=${encodeURIComponent(ids.join(','))}`),
  inboxAttachmentsZipUrl: (id: string) => `${apiBase()}/api/v1/inbox/items/${encodeURIComponent(id)}/attachments.zip`,
  slackFileUrl: (url: string) => `${apiBase()}/api/v1/inbox/slack-file?url=${encodeURIComponent(url)}`,
  inboxLinkSession: (id: string, sessionId: string) =>
    request<InboxItem>(`/inbox/items/${encodeURIComponent(id)}/session`, {
      method: 'POST',
      body: JSON.stringify({ sessionId }),
    }),

  /** Folders and files under a path in the workspace, for the in-app file selector. */
  browseFiles: (path?: string) =>
    request<{
      path: string;
      parent: string;
      root: string;
      items: BrowseEntry[];
    }>(`/browse?files=1${path ? `&path=${encodeURIComponent(path)}` : ''}`),

  /** A text file chosen in the file selector (workspace only, up to 8 MB). */
  browseFile: (path: string) =>
    request<{ path: string; name: string; size: number; content: string }>(
      `/browse/file?path=${encodeURIComponent(path)}`,
    ),

  /**
   * Clone a repository into the browse root.
   *
   * For a fresh machine with nothing to pick yet. Credentials are the
   * machine's own ssh keys and git config: this deliberately takes no token,
   * because an endpoint that accepted one would be an endpoint that logs one.
   */
  clone: (url: string, name?: string) =>
    request<{ path: string; name: string }>('/clone', {
      method: 'POST',
      body: JSON.stringify({ url, name: name ?? '' }),
    }),

  /**
   * Create a folder inside the browse root.
   *
   * `name` is one path component: the server refuses anything containing a
   * separator rather than quietly creating a tree.
   */
  makeFolder: (name: string, parent?: string) =>
    request<{ path: string; name: string }>('/folders', {
      method: 'POST',
      body: JSON.stringify({ name, parent: parent ?? '' }),
    }),

  /**
   * Ask the agent what to ask, before a project exists.
   *
   * Slow on purpose-built hardware and slower on a laptop: this starts a whole
   * `jcode run`, which was 12–14s in testing regardless of model, because the
   * cost is process startup rather than inference. Callers must show that as
   * progress and must keep the skip available throughout.
   *
   * Never rejects for a missing or broken agent. An empty `questions` with a
   * usable `name` is the documented degraded answer, so there is one path to
   * handle rather than a success path and an error path that mean the same.
   */
  interview: (idea: string) =>
    request<InterviewReply>('/interview', {
      method: 'POST',
      body: JSON.stringify({ idea }),
    }),

  /**
   * Write the interview answers into the new folder as AGENTS.md.
   *
   * The answers also go into the first prompt, which is what informs the first
   * turn. This is what informs the tenth session, months later, once that
   * prompt has scrolled out of anyone's memory.
   *
   * `written: false` is a normal outcome, not a failure: a cloned repository
   * may already have an AGENTS.md its authors wrote, and that one is better.
   */
  projectBrief: (input: {
    path: string;
    idea: string;
    answers: { label: string; answer: string }[];
  }) =>
    request<{ written: boolean; path?: string; reason?: string }>('/projects/brief', {
      method: 'POST',
      body: JSON.stringify(input),
    }),

  me: () => request<User>('/me'),

  /**
   * The teams the caller belongs to, and their role in each.
   *
   * Available to every signed-in account, not just administrators: this is how
   * the UI knows which role someone holds where, and it returns only the
   * caller's own memberships.
   */
  myTeams: () =>
    request<{ items: TeamMembership[]; accountRole: string }>('/teams/my'),

  /** Every team. Administrators only. */
  teams: () => request<{ items: Team[] }>('/teams'),

  createTeam: (name: string, description?: string) =>
    request<Team>('/teams', {
      method: 'POST',
      body: JSON.stringify({ name, description: description ?? '' }),
    }),

  deleteTeam: (id: string) =>
    request<void>(`/teams/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  teamMembers: (id: string) =>
    request<{ items: TeamMember[] }>(`/teams/${encodeURIComponent(id)}/members`),

  /** Add someone, or change the role they already have. One call for both. */
  setTeamMember: (teamId: string, userId: string, role: string) =>
    request<{ added: boolean }>(`/teams/${encodeURIComponent(teamId)}/members`, {
      method: 'POST',
      body: JSON.stringify({ userId, role }),
    }),

  removeTeamMember: (teamId: string, userId: string) =>
    request<void>(
      `/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(userId)}`,
      { method: 'DELETE' },
    ),

  servers: () => request<{ items: ServerInfo[] }>('/servers'),

  diagnostics: () => request<Record<string, unknown>>('/diagnostics'),

  sessions: (query: SessionQuery = {}) =>
    request<Page<SessionSummary>>(`/sessions${buildQueryString(query)}`),

  /**
   * Start a session on the chosen runtime.
   *
   * Two endpoints rather than a flag, because creating is the one genuinely
   * runtime-specific act: jcode is asked to make a session over its bridge,
   * while Claude Code sessions are the Manager's own. Everything afterwards
   * goes through the shared /sessions routes, so the caller only chooses here.
   */
  createSession: (workingDir: string, prompt?: string, runtime: Runtime = 'jcode') =>
    runtime === 'terminal'
      ? // No prompt: a shell starts empty. An unset folder means the caller's
        // workspace, which the server resolves; the agents' /tmp default is
        // outside it and would be refused.
        request<{ session: { sessionId: string } }>('/terminal/sessions', {
          method: 'POST',
          body: JSON.stringify({
            workingDir: workingDir === '/tmp' ? '' : workingDir,
          }),
        }).then((reply) => ({ sessionId: reply.session.sessionId }) as SessionSummary)
      : runtime === 'codex'
      ? // Normalised to the same shape the other two return, so the caller
        // does not branch on runtime a second time after having chosen once.
        request<{ session: { sessionId: string } }>('/codex/sessions', {
          method: 'POST',
          body: JSON.stringify({ workingDir, prompt: prompt ?? '' }),
        }).then((reply) => ({ sessionId: reply.session.sessionId }) as SessionSummary)
      : runtime === 'claude-code'
      ? request<{ session: { sessionId: string } }>('/claude/sessions', {
          method: 'POST',
          body: JSON.stringify({ workingDir, prompt: prompt ?? '' }),
        }).then((reply) => ({ sessionId: reply.session.sessionId }) as SessionSummary)
      : request<SessionSummary>('/sessions', {
          method: 'POST',
          body: JSON.stringify({ workingDir, prompt: prompt ?? '' }),
        }),

  /**
   * Start a session from an imported conversation.
   *
   * jcode saves the history as context with no turn (the session opens with
   * it in place and costs nothing until you write). The Claude Code and Codex
   * CLIs have no way to add context without running a turn, so for them the
   * history leads the first prompt, which defaults to asking the agent to
   * pick up where it left off.
   */
  importSession: (context: string, workingDir: string, runtime: Runtime, prompt = '') => {
    if (runtime === 'jcode') {
      return request<SessionSummary>('/sessions', {
        method: 'POST',
        body: JSON.stringify({ workingDir, prompt, context }),
      });
    }
    const first = `${context}\n${prompt.trim() || 'Continue from where this conversation left off. Start by summarising where things stand in two or three lines.'}`;
    return api.createSession(workingDir, first, runtime);
  },

  /**
   * Whether Claude Code can be offered at all.
   *
   * Asked before showing the choice: offering a runtime whose CLI is missing
   * would produce a session that fails on its first turn, which is worse than
   * not offering it.
   */
  /**
   * How replies should be written.
   *
   * Manager-wide rather than per session, because it is a matter of taste
   * rather than a property of one conversation. `appliesTo` names the runtimes
   * it can actually reach, so the UI can say so instead of implying it changes
   * every agent.
   */
  replyStyle: () =>
    request<{ expressive: boolean; terse?: boolean; appliesTo: string[] }>('/reply-style'),

  setReplyStyle: (expressive: boolean) =>
    request<{ expressive: boolean; terse?: boolean }>('/reply-style', {
      method: 'PUT',
      body: JSON.stringify({ expressive }),
    }),

  /** "Save tokens": short replies for every session started afterwards. Leaves the expressive switch alone. */
  setTerseStyle: (terse: boolean) =>
    request<{ expressive: boolean; terse?: boolean }>('/reply-style', {
      method: 'PUT',
      body: JSON.stringify({ terse }),
    }),

  /**
   * What this server thinks of the running app's version.
   *
   * Unauthenticated, so it answers before sign-in: a client too old to be
   * supported may also be too old to sign in correctly, and refusing the
   * password is a poor way to say "you need to update".
   */
  appVersion: (version: string) =>
    request<{
      status: 'current' | 'outdated' | 'deprecated' | 'unsupported';
      latest?: string;
      downloadUrl?: string;
      message?: string;
    }>(`/app-version${buildQueryString({ version })}`),

  claudeStatus: () =>
    request<{
      available: boolean;
      version?: string;
      capabilities: RuntimeCapabilities;
    }>('/claude/status'),

  /**
   * Whether Codex can be offered.
   *
   * Two facts, not one: installed and logged in fail differently and need
   * different fixes, and either produces a session that dies on its first
   * turn. `authDetail` is the CLI's own words rather than a message invented
   * here about a state this code cannot see.
   */
  /** Whether a terminal can be opened here, and how it would be confined. */
  terminalStatus: () =>
    request<{
      available: boolean;
      reason?: string;
      confinement: { available: boolean; mechanism?: string; reason?: string };
    }>('/terminal/status'),

  /** Ends a shell. */
  closeTerminal: (id: string) =>
    request<{ closed: boolean }>(`/terminal/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  codexStatus: () =>
    request<{
      available: boolean;
      version?: string;
      loggedIn?: boolean;
      authDetail?: string;
    }>('/codex/status'),

  session: (id: string) =>
    request<{
      summary?: SessionSummary;
      snapshot?: SessionSnapshot;
      watched: boolean;
    }>(`/sessions/${encodeURIComponent(id)}`),

  openSession: (id: string) =>
    request<SessionSnapshot>(`/sessions/${encodeURIComponent(id)}/open`, {
      method: 'POST',
    }),

  forceOpenSession: (id: string) =>
    request<SessionSnapshot>(`/sessions/${encodeURIComponent(id)}/force-open`, {
      method: 'POST',
    }),

  closeSession: (id: string) =>
    request<{ closed: boolean }>(`/sessions/${encodeURIComponent(id)}/close`, {
      method: 'POST',
    }),

  history: (id: string) =>
    request<{
      sessionId: string;
      messages: HistoryMessage[];
      freshness: Freshness;
    }>(`/sessions/${encodeURIComponent(id)}/history`),

  /**
   * The wand in a session's message box: write the next message to the agent from what the session
   * has been doing, rewrite what you typed, or rewrite only the selected part. Nothing is sent.
   */
  sessionCompose: (id: string, body: { current?: string; selection?: string }, signal?: AbortSignal) =>
    request<{ text: string; tookMs: number }>(`/sessions/${encodeURIComponent(id)}/compose`, { method: 'POST', body: JSON.stringify(body), signal }),
  /** What the pet sent to agents, and where each one stands. */
  petSent: () => request<{ items: PetSentItem[] }>('/pet/sent'),
  /** Agents that are asking you something now, newest first. */
  petAsks: () => request<{ items: PetAsk[] }>('/pet/asks'),
  petAskDismiss: (sessionId: string) =>
    request<{ ok: boolean }>(`/pet/asks/${encodeURIComponent(sessionId)}`, {
      method: 'DELETE',
    }),
  loops: () => request<{ loops: Loop[] }>('/loops'),
  loop: (id: string) => request<{ loop: Loop; events: LoopEvent[] }>(`/loops/${encodeURIComponent(id)}`),
  loopStart: (b: { name?: string; brief: string; maxRounds?: number; roles: { name: string; instruction: string; sessionId?: string }[] }) =>
    request<Loop>('/loops', { method: 'POST', body: JSON.stringify(b) }),
  /** continue (with words for the role whose turn it is), accept, or stop. */
  loopDecide: (id: string, action: 'continue' | 'accept' | 'stop', message?: string) =>
    request<Loop>(`/loops/${encodeURIComponent(id)}/decide`, {
      method: 'POST',
      body: JSON.stringify({ action, message: message ?? '' }),
    }),
  /** What loops learned about this loop's folder. */
  loopMemory: (id: string) => request<{ notes: LoopLesson[] }>(`/loops/${encodeURIComponent(id)}/memory`),
  loopForget: (noteId: string) => request<{ forgotten: boolean }>(`/loops/memory/${encodeURIComponent(noteId)}`, { method: 'DELETE' }),
  routines: () => request<{ routines: Routine[] }>('/routines'),
  /** A dry run: which routine would take this mail (any mail, past ones too). Starts nothing, saves nothing. */
  routineTry: (itemId: string) =>
    request<{
      considered: { id: string; name: string; action?: RoutineAction }[];
      would: {
        id: string;
        name: string;
        reason?: string;
        action?: RoutineAction;
      } | null;
      matcher?: string;
      note?: string;
    }>(`/inbox/items/${encodeURIComponent(itemId)}/routine/try`, {
      method: 'POST',
      body: '{}',
    }),
  /** "That is the wrong routine": your own choice for this mail, a routine or none (''). */
  routineSet: (itemId: string, routineId: string) =>
    request<{ routineId: string; reason: string }>(`/inbox/items/${encodeURIComponent(itemId)}/routine`, { method: 'PUT', body: JSON.stringify({ routineId }) }),
  /** "Wrong": ask for a rule (what the routine is not for) to confirm. Saves nothing. */
  /** What "Create" starts from for a message: a generic "about" line and the steps, written for the KIND of message. */
  routineDraft: (itemId: string) =>
    request<{
      description: string;
      instruction: string;
      by: 'model' | 'you';
      why?: string;
    }>(`/inbox/items/${encodeURIComponent(itemId)}/routine/draft`, {
      method: 'POST',
      body: '{}',
    }),
  routineWrongSuggest: (itemId: string, routineId: string, reason: string) =>
    request<{ note: string; by: 'model' | 'you'; why?: string }>(`/inbox/items/${encodeURIComponent(itemId)}/routine/wrong/suggest`, { method: 'POST', body: JSON.stringify({ routineId, reason }) }),
  /** Confirm: the routine learns the rule and this message comes off it. */
  routineWrong: (itemId: string, routineId: string, note: string) =>
    request<{ notes: string[]; learned: boolean }>(`/inbox/items/${encodeURIComponent(itemId)}/routine/wrong`, { method: 'POST', body: JSON.stringify({ routineId, note }) }),
  /** Replace what a routine has learned (remove or edit rules). */
  routineNotes: (routineId: string, notes: string[]) =>
    request<{ notes: string[] }>(`/routines/${encodeURIComponent(routineId)}/notes`, { method: 'PUT', body: JSON.stringify({ notes }) }),
  /** Run a routine on this message now (the same hand-over the automatic sweep makes). */
  routineStart: (itemId: string, routineId: string) =>
    request<{
      started: boolean;
      routine: string;
      agent: string;
      action?: RoutineAction;
      note?: string;
      run?: RoutineRun | null;
    }>(`/inbox/items/${encodeURIComponent(itemId)}/routine/start`, {
      method: 'POST',
      body: JSON.stringify({ routineId }),
    }),
  /** What each routine has done with this message: how it is going, and which agent session or loop has it. */
  itemRoutineRuns: (itemId: string) => request<{ runs: RoutineRun[] }>(`/inbox/items/${encodeURIComponent(itemId)}/routine/runs`),
  routineSave: (r: {
    id?: string;
    name?: string;
    space: string;
    issue?: string;
    description?: string;
    match?: string;
    action?: RoutineAction;
    snoozeHours?: number;
    loop?: RoutineLoopSpec;
    agentSession: string;
    agentTitle?: string;
    instruction: string;
    enabled: boolean;
  }) =>
    request<{ routine: Routine }>('/routines', {
      method: 'PUT',
      body: JSON.stringify(r),
    }),
  /** What the routines did, newest first (the executions list). `total` is the whole count, `runs` one page. */
  routineRuns: (
    q: {
      routine?: string;
      state?: string;
      limit?: number;
      offset?: number;
    } = {},
  ) => {
    const p = new URLSearchParams();
    if (q.routine) p.set('routine', q.routine);
    if (q.state) p.set('state', q.state);
    if (q.limit) p.set('limit', String(q.limit));
    if (q.offset) p.set('offset', String(q.offset));
    const qs = p.toString();
    return request<{ runs: RoutineRun[]; total: number }>(`/routines/runs${qs ? `?${qs}` : ''}`);
  },
  routineDelete: (id: string) =>
    request<{ deleted: boolean }>(`/routines/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  /** Routine runs that ended and you have not been told about (the pet shows each once). */
  petRoutines: () => request<{ items: RoutineRun[] }>('/pet/routines'),
  petRoutineSeen: (id: string) =>
    request<{ ok: boolean }>(`/pet/routines/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  /** Docs: documents an agent or a person writes in a session, with versions and a share link (docs/PLAN-docs.md). */
  sessionDocs: (sessionId: string) => request<{ items: Doc[] }>(`/sessions/${encodeURIComponent(sessionId)}/docs`),
  allDocs: (q = '') => request<{ items: Doc[] }>(`/docs${q ? `?q=${encodeURIComponent(q)}` : ''}`),
  doc: (id: string) => request<Doc>(`/docs/${encodeURIComponent(id)}`),
  /** Views: docs pinned to the Inbox, rebuilt by the pet. */
  views: () => request<{ views: View[]; sources: { id: ViewSource; label: string }[] }>('/views'),
  /** A view made from a brief alone (no document to start from): the pet writes its first version at once. */
  viewCreate: (v: Omit<ViewDraft, 'docId'> & { title?: string }) =>
    request<{ view: View }>('/views/new', {
      method: 'POST',
      body: JSON.stringify(v),
    }),
  viewBookmark: (id: string, on: boolean) =>
    request<{ views: View[] }>(`/views/${encodeURIComponent(id)}/bookmark`, {
      method: 'POST',
      body: JSON.stringify({ on }),
    }),
  /** The Write button beside a view's prompt: what was typed, said better for the chosen format. A suggestion, never applied by itself. */
  viewWrite: (text: string, format: 'plan' | 'dashboard') =>
    request<{ text: string }>('/views/write', {
      method: 'POST',
      body: JSON.stringify({ text, format }),
    }),
  viewSave: (v: ViewDraft) =>
    request<{ view: View }>('/views', {
      method: 'PUT',
      body: JSON.stringify(v),
    }),
  /** Remove a view from the bar. withPage also removes the page the view made (never a page pinned from Docs). */
  viewDelete: (id: string, withPage = false) => request<{ deleted: boolean; docDeleted?: boolean }>(`/views/${encodeURIComponent(id)}${withPage ? '?doc=1' : ''}`, { method: 'DELETE' }),
  viewRefresh: (id: string) =>
    request<{ view: View }>(`/views/${encodeURIComponent(id)}/refresh`, {
      method: 'POST',
      body: '{}',
    }),
  /** The view as a file to send to anyone: the recipe, and (unless snapshot is false) the document as it is now. No messages. */
  viewExport: (id: string, snapshot = true) => request<Record<string, unknown>>(`/views/${encodeURIComponent(id)}/export${snapshot ? '' : '?snapshot=0'}`),
  /** Make a view from a file someone sent. It starts manual whatever the file asked for. */
  viewImport: (fileText: string) =>
    request<{ view: View; scheduleWas?: string }>('/views/import', {
      method: 'POST',
      body: fileText,
    }),
  viewMove: (id: string, to: number) =>
    request<{ views: View[] }>(`/views/${encodeURIComponent(id)}/move`, {
      method: 'POST',
      body: JSON.stringify({ to }),
    }),
  docCreate: (sessionId: string, body: { title: string; content: string; kind?: DocKind }) =>
    request<Doc>(`/sessions/${encodeURIComponent(sessionId)}/docs`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  docSave: (id: string, body: { title?: string; content: string; kind?: DocKind; note?: string }) =>
    request<Doc>(`/docs/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),
  docVersions: (id: string) => request<{ items: DocVersion[] }>(`/docs/${encodeURIComponent(id)}/versions`),
  docRestore: (id: string, version: number) => request<Doc>(`/docs/${encodeURIComponent(id)}/versions/${version}/restore`, { method: 'POST', body: '{}' }),
  docShare: (id: string, on: boolean) => request<{ shared: boolean; shareToken: string }>(`/docs/${encodeURIComponent(id)}/share`, { method: 'POST', body: JSON.stringify({ on }) }),
  docFile: (id: string, sessionId: string) =>
    request<Doc>(`/docs/${encodeURIComponent(id)}/session`, {
      method: 'PUT',
      body: JSON.stringify({ sessionId }),
    }),
  docDelete: (id: string) => request<void>(`/docs/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  sharedDoc: (token: string) => request<Doc>(`/shared-docs/${encodeURIComponent(token)}`),
  /** Drafts an agent left for you, newest first (empty when you turned the card off). */
  petDrafts: () => request<{ items: PetDraft[]; off?: boolean }>('/pet/drafts'),
  /** What the pet asks about a draft you changed after it announced it. */
  petDraftEdits: () => request<{ items: PetEditQuestion[]; off?: boolean }>('/pet/draft-edits'),
  petDraftEditDismiss: (id: string) =>
    request<{ ok: boolean }>(`/pet/draft-edits/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  petDraftEditAnswer: (id: string, rules: { text: string; source?: string }[]) =>
    request<{ rules: number; remembered: number }>(`/pet/draft-edits/${encodeURIComponent(id)}/answer`, { method: 'POST', body: JSON.stringify({ rules }) }),
  petDraftDismiss: (itemId: string) =>
    request<{ ok: boolean }>(`/pet/drafts/${encodeURIComponent(itemId)}`, {
      method: 'DELETE',
    }),
  petDraftsOff: (off: boolean) =>
    request<{ off: boolean }>('/pet/drafts/off', {
      method: 'PUT',
      body: JSON.stringify({ off }),
    }),
  /** Note a message the pet handed to an agent, so the Sent tab follows it. */
  petSentAdd: (sessionId: string, text: string) =>
    request<{ ok: boolean }>('/pet/sent', {
      method: 'POST',
      body: JSON.stringify({ sessionId, text }),
    }),
  promptCompose: (body: { current: string; selection?: string; about?: string }, signal?: AbortSignal) =>
    request<{ text: string; tookMs: number }>('/compose/prompt', {
      method: 'POST',
      body: JSON.stringify(body),
      signal,
    }),
  sendMessage: (id: string, content: string) =>
    request<{ accepted: boolean }>(`/sessions/${encodeURIComponent(id)}/message`, {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  steer: (id: string, content: string, urgent = false) =>
    request<{ accepted: boolean }>(`/sessions/${encodeURIComponent(id)}/steer`, {
      method: 'POST',
      body: JSON.stringify({ content, urgent }),
    }),

  interrupt: (id: string) =>
    request<{ interrupted: boolean }>(`/sessions/${encodeURIComponent(id)}/interrupt`, {
      method: 'POST',
    }),

  /** Removes one held prompt without ever sending it. */
  deleteQueuedMessage: (id: string, messageId: string) =>
    request<{ removed: boolean }>(
      `/sessions/${encodeURIComponent(id)}/queue/${encodeURIComponent(messageId)}`,
      { method: 'DELETE' },
    ),

  /**
   * Rewrites a held prompt in place, keeping its position in the queue.
   *
   * PATCH rather than a delete and a fresh send: a resend joins the back of the
   * queue, so correcting the first of several held prompts would silently
   * reorder them.
   */
  editQueuedMessage: (id: string, messageId: string, content: string) =>
    request<{ edited: boolean }>(
      `/sessions/${encodeURIComponent(id)}/queue/${encodeURIComponent(messageId)}`,
      { method: 'PATCH', body: JSON.stringify({ content }) },
    ),

  /**
   * Interrupts the running turn, sends a held prompt immediately, and
   * removes it from the queue. Acceptance only: `session.turn_started`
   * confirms it actually went through.
   */
  forcePushQueuedMessage: (id: string, messageId: string) =>
    request<{ sent: boolean }>(
      `/sessions/${encodeURIComponent(id)}/queue/${encodeURIComponent(messageId)}/force`,
      { method: 'POST' },
    ),

  /**
   * Ask jcode to summarise the transcript so far, freeing context.
   *
   * Acceptance only: the summary lands later as a `session.compacted` event.
   * A session with nothing to compact is refused by the harness, and that
   * refusal reaches the caller as an ApiError rather than a silent no-op.
   */
  compact: (id: string) =>
    request<{ accepted: boolean }>(`/sessions/${encodeURIComponent(id)}/compact`, {
      method: 'POST',
    }),

  /** Save a memory through jcode, for this session's project or globally (S5). */
  remember: (id: string, content: string, scope: 'project' | 'global' = 'project') =>
    request<{ id: string; content: string; scope: string; folder?: string }>(
      `/sessions/${encodeURIComponent(id)}/memories`,
      { method: 'POST', body: JSON.stringify({ content, scope }) },
    ),

  /** Copy a jcode session into a new one named "<original> (fork)" (S1). */
  fork: (id: string) =>
    request<{
      sessionId: string;
      name: string;
      workingDir?: string;
      forkedFrom: string;
    }>(`/sessions/${encodeURIComponent(id)}/fork`, { method: 'POST' }),

  /** Discard the transcript, keeping the session. Not undoable. */
  clear: (id: string) =>
    request<{ cleared: boolean }>(`/sessions/${encodeURIComponent(id)}/clear`, {
      method: 'POST',
    }),

  /** Skills this session can be asked to run, read from disk by the Manager. */
  skills: (id: string) =>
    request<{ items: Skill[] }>(`/sessions/${encodeURIComponent(id)}/skills`),

  /** Skills available to every session (user and plugin), for the Library. */
  librarySkills: () => request<{ items: Skill[] }>('/skills'),

  /**
   * Library lists grouped by folder, one page per group. Without `group`,
   * every group with its first page; with it, that group's page at `offset`.
   */
  librarySkillGroups: (params: { q?: string; group?: string; offset?: number } = {}) =>
    request<LibraryGroups<Skill>>(`/library/skills${libraryQuery(params)}`),
  libraryMemoryGroups: (params: { q?: string; group?: string; offset?: number } = {}) =>
    request<LibraryGroups<Memory>>(`/library/memories${libraryQuery(params)}`),

  /** Pending tasks (X1). Status defaults to open on the server. */
  tasks: (
    params: {
      status?: string;
      session?: string;
      project?: string;
      source?: string;
      q?: string;
    } = {},
  ) => {
    const search = new URLSearchParams();
    for (const [k, v] of Object.entries(params)) if (v) search.set(k, v);
    const qs = search.toString();
    return request<TaskList>(`/tasks${qs ? `?${qs}` : ''}`).then((data) => ({
      // An older server has no /tasks; whatever it answers must not crash the
      // dock badge that reads this on every screen.
      items: Array.isArray(data?.items) ? data.items : [],
      counts: data?.counts && typeof data.counts === 'object' ? data.counts : {},
    }));
  },
  addTask: (sessionId: string, title: string, detail = '', project?: string) =>
    request<Task>('/tasks', {
      method: 'POST',
      body: JSON.stringify({
        sessionId,
        title,
        detail,
        ...(project ? { project } : {}),
      }),
    }),
  /** done, closed, or open to reopen. A person's choice overrides the agent's. */
  setTaskStatus: (id: string, status: 'done' | 'closed' | 'open') =>
    request<Task>(`/tasks/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ status }),
    }),

  /** One discovered SKILL.md, for reading in the Library. */
  skillFile: (path: string) =>
    request<{ path: string; content: string }>(`/skills/file?path=${encodeURIComponent(path)}`),

  /** The instruction files this session's agent reads, nearest first. */
  instructions: (id: string) =>
    request<{ items: Instruction[] }>(`/sessions/${encodeURIComponent(id)}/instructions`),

  /**
   * Project files for an `@` mention, ranked against what has been typed.
   *
   * Queried per keystroke rather than fetched once, because a project can hold
   * far more files than a picker should ever hold in memory, and the ranking
   * that makes a partial path useful belongs where the walk happens.
   */
  files: (id: string, query = '', limit = 50) =>
    request<{ items: ProjectFile[] }>(
      `/sessions/${encodeURIComponent(id)}/files${buildQueryString({ q: query, limit })}`,
    ),

  acknowledge: (id: string) =>
    request<SessionSnapshot>(`/sessions/${encodeURIComponent(id)}/acknowledge`, { method: 'POST' }),

  archive: (id: string) =>
    request<{ archived: boolean }>(`/sessions/${encodeURIComponent(id)}/archive`, { method: 'POST' }),

  restore: (id: string) =>
    request<{ archived: boolean }>(`/sessions/${encodeURIComponent(id)}/restore`, { method: 'POST' }),

  /**
   * Upload a pasted image.
   *
   * jcode cannot carry an image in a message, so the Manager writes it next to
   * the session and returns a path the agent can open.
   */
  uploadImage: (id: string, data: string, mimeType: string, name?: string) =>
    request<{
      path: string;
      name: string;
      bytes: number;
      type: string;
      image?: boolean;
    }>(
      `/sessions/${encodeURIComponent(id)}/images`,
      // `name` matters for a dropped file and not for a pasted screenshot: the
      // agent can do something with `main.go` and nothing with a generated
      // name. The server sanitises it and ignores it for images.
      {
        method: 'POST',
        body: JSON.stringify({ data, mimeType, name: name ?? '' }),
      },
    ),

  /** Whether a local speech server is available for dictation. */
  speechStatus: () => request<{ available: boolean; url: string; speak?: boolean }>('/speech/status'),
  /** The Mac reads a reply aloud: audio (an .m4a) for the phone to play. */
  speechSpeak: async (text: string): Promise<Blob> => {
    const token = tokenStore.get();
    const response = await fetch(`${apiBase()}/api/v1/speech/speak`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: JSON.stringify({ text }),
    });
    if (!response.ok) throw new Error(`speech failed (${response.status})`);
    return response.blob();
  },
  /** Dictation setup on the Mac app: engine, ffmpeg and model, and how far along. */
  speechSetup: () => request<SpeechSetup>('/speech/setup'),
  /** What macOS does when the Fn/Globe key is held (emoji picker by default). */
  fnKey: () => request<FnKeyState>('/speech/fn'),
  fnKeyFree: () =>
    request<FnKeyState>('/speech/fn', {
      method: 'POST',
      body: JSON.stringify({ usage: 0 }),
    }),
  fnKeyReset: () => request<FnKeyState>('/speech/fn', { method: 'POST', body: '{}' }),
  speechSetupStart: () => request<SpeechSetup>('/speech/setup', { method: 'POST', body: '{}' }),

  /**
   * Turns recorded audio into text.
   *
   * Sent as multipart rather than through `request`, which sets a JSON content
   * type: the boundary has to be the browser's own or the server cannot parse
   * the parts.
   */
  transcribe: async (
    audio: Blob,
    filename = 'speech.webm',
    vocabulary?: string,
    mode?: 'command',
  ): Promise<string> => {
    const form = new FormData();
    form.append('audio', audio, filename);
    // Terms from the session, so names and acronyms come back spelled the way
    // the user says them rather than as plausible-sounding English.
    if (vocabulary) form.append('vocabulary', vocabulary);
    // A command to the assistant: English, hinted with the app's commands and
    // your people, and read against what the app can do on the server.
    if (mode) form.append('mode', mode);
    const token = tokenStore.get();
    const response = await fetch(`${apiBase()}/api/v1/speech/transcribe`, {
      method: 'POST',
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
      body: form,
    });
    const text = await response.text();
    const body = text ? JSON.parse(text) : undefined;
    if (!response.ok) {
      const err = body?.error;
      throw new ApiError(
        err?.code ?? 'UNKNOWN',
        err?.message ?? `Transcription failed with status ${response.status}.`,
        err?.requestId ?? response.headers.get('X-Request-Id') ?? '',
        response.status,
        err?.details,
        err?.retryable,
      );
    }
    return (body as { text?: string })?.text ?? '';
  },
  /**
   * Transcribe a piece of a recording and say who spoke it: matched by voice
   * to the speakers already heard under `speakers` (a recording + track key),
   * when the voiceprint server on this Mac runs; else no speaker.
   */
  transcribeWho: async (
    audio: Blob,
    filename = 'speech.webm',
    who?: { speakers: string; prefix: string },
  ): Promise<{ text: string; speaker?: string }> => {
    const form = new FormData();
    form.append('audio', audio, filename);
    // Terms from the session, so names and acronyms come back spelled the way
    // the user says them rather than as plausible-sounding English.
    if (who) (form.append('speakers', who.speakers), form.append('speakerPrefix', who.prefix));
    const token = tokenStore.get();
    const response = await fetch(`${apiBase()}/api/v1/speech/transcribe`, {
      method: 'POST',
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
      body: form,
    });
    const text = await response.text();
    const body = text ? JSON.parse(text) : undefined;
    if (!response.ok) {
      const err = body?.error;
      throw new ApiError(
        err?.code ?? 'UNKNOWN',
        err?.message ?? `Transcription failed with status ${response.status}.`,
        err?.requestId ?? response.headers.get('X-Request-Id') ?? '',
        response.status,
        err?.details,
        err?.retryable,
      );
    }
    const b = body as { text?: string; speaker?: string };
    return { text: b?.text ?? '', speaker: b?.speaker };
  },

  /**
   * Who a session has been shared with.
   *
   * Owner-only on the server, and answered with 404 rather than 403 for
   * anyone else, so a caller who is not the owner cannot tell a session they
   * may not share from one that does not exist.
   */
  shares: (id: string) =>
    request<{ items: SessionShare[] }>(`/sessions/${encodeURIComponent(id)}/shares`),

  /** Grant a person or a team read access. Repeating a grant is not an error. */
  share: (id: string, subjectKind: 'user' | 'team', subjectId: string) =>
    request<{ items: SessionShare[] }>(`/sessions/${encodeURIComponent(id)}/shares`, {
      method: 'POST',
      body: JSON.stringify({ subjectKind, subjectId }),
    }),

  /** Withdraw a grant. */
  unshare: (id: string, subjectKind: 'user' | 'team', subjectId: string) =>
    request<void>(
      `/sessions/${encodeURIComponent(id)}/shares/${subjectKind}/${encodeURIComponent(subjectId)}`,
      { method: 'DELETE' },
    ),

  /** The people and teams a session could be shared with, excluding yourself. */
  shareSubjects: () =>
    request<{
      users: { id: string; name: string }[];
      teams: { id: string; name: string }[];
    }>('/share-subjects'),

  rename: (id: string, title: string) =>
    request<{ renamed: boolean }>(`/sessions/${encodeURIComponent(id)}/rename`, {
      method: 'POST',
      body: JSON.stringify({ title }),
    }),

  models: (id: string) =>
    request<{ models: string[]; current?: string }>(`/sessions/${encodeURIComponent(id)}/models`),

  setModel: (id: string, model: string) =>
    request<SessionSnapshot>(`/sessions/${encodeURIComponent(id)}/model`, {
      method: 'POST',
      body: JSON.stringify({ model }),
    }),

  metadata: (id: string) =>
    request<SessionMetadata>(`/sessions/${encodeURIComponent(id)}/metadata`),

  patchMetadata: (
    id: string,
    patch: Partial<Omit<SessionMetadata, 'sessionId' | 'serverId'>> & {
      viewed?: boolean;
    },
  ) =>
    request<SessionMetadata>(`/sessions/${encodeURIComponent(id)}/metadata`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  groups: () => request<{ items: Group[] }>('/groups'),

  createGroup: (name: string, parentId?: string | null) =>
    request<Group>('/groups', {
      method: 'POST',
      body: JSON.stringify({ name, parentId: parentId ?? null }),
    }),

  patchGroup: (id: string, patch: { name?: string; color?: string; collapsed?: boolean }) =>
    request<Group>(`/groups/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  /** Renest a group. A null parent moves it to the top level. */
  moveGroup: (id: string, parentId: string | null, position?: number) =>
    request<Group>(`/groups/${encodeURIComponent(id)}/move`, {
      method: 'POST',
      body: JSON.stringify({ parentId, position: position ?? null }),
    }),

  deleteGroup: (id: string) =>
    request<{ removed: boolean; note: string }>(`/groups/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  reorderGroups: (orderedIds: string[]) =>
    request<{ reordered: number }>('/groups/reorder', {
      method: 'POST',
      body: JSON.stringify({ orderedIds }),
    }),

  /** Move a session into a group. An empty groupId ungroups it. */
  assignSession: (sessionId: string, groupId: string) =>
    request<{ sessionId: string; groupId: string }>(
      `/sessions/${encodeURIComponent(sessionId)}/group`,
      { method: 'POST', body: JSON.stringify({ groupId }) },
    ),

  projects: () => request<{ items: Project[] }>('/projects'),
  /** The desktop app's self-update (M2). */
  updateState: () => request<UpdateState>('/update'),
  /** The app's actions as tools (MCP Phase 0): the list, and running one. */
  tools: () => request<{ items: ToolInfo[] }>('/tools'),
  runTool: (name: string, args: Record<string, unknown>) =>
    request<{ text: string; data?: unknown }>(`/tools/${encodeURIComponent(name)}`, { method: 'POST', body: JSON.stringify({ args }) }),
  approvals: () => request<{ items: Approval[] }>('/mcp/approvals'),
  decideApproval: (id: string, decision: 'approve' | 'decline') =>
    request<{ status: string; result?: string }>(`/mcp/approvals/${encodeURIComponent(id)}`, { method: 'POST', body: JSON.stringify({ decision }) }),
  mcpClients: () => request<{ items: McpClient[]; activity: McpActivity[]; endpoint: string }>('/mcp/clients'),
  addMcpClient: (name: string, maxRisk: ToolRisk) =>
    request<{ client: McpClient; token: string }>('/mcp/clients', {
      method: 'POST',
      body: JSON.stringify({ name, maxRisk }),
    }),
  patchMcpClient: (id: string, patch: { maxRisk?: ToolRisk; revoke?: boolean; rotate?: boolean }) =>
    request<{ token?: string }>(`/mcp/clients/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  /** The hub's administrator side (hosted Manager): the list, requests, Macs, audit, and the setup file. */
  hubAdmin: (email?: string) => request<HubAdminState>(`/hub/admin${email ? `?email=${encodeURIComponent(email)}` : ''}`),
  hubDecide: (email: string, decision: 'approved' | 'denied' | 'revoked' | 'add') =>
    request<{ ok: boolean }>('/hub/members', {
      method: 'POST',
      body: JSON.stringify({ email, decision }),
    }),
  hubEndDevice: (id: string) =>
    request<{ ok: boolean }>(`/hub/devices/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  hubSetConfig: (json: string) =>
    request<{ saved: boolean; version: string }>('/hub/config', {
      method: 'PUT',
      body: json,
    }),
  /** This Mac's sign-in to the hub (manager.dev.equal.in): updates and the setup file come from there. */
  hubMac: () => request<HubMacState>('/hub/mac'),
  hubSetDomain: (domain: string) =>
    request<{ status: HubMacStatus }>('/hub/mac/domain', {
      method: 'POST',
      body: JSON.stringify({ domain }),
    }),
  hubSignIn: () => request<{ url: string }>('/hub/mac/signin', { method: 'POST' }),
  hubSignOut: () => request<{ ok: boolean }>('/hub/mac/signout', { method: 'POST' }),
  hubPull: () => request<{ status: HubMacStatus }>('/hub/mac/pull', { method: 'POST' }),
  /** Switchboard workspace sign-in (ADR 014). */
  dispatchStatus: () => request<DispatchStatus>('/dispatch'),
  dispatchSignIn: () => request<{ url: string }>('/dispatch/signin', { method: 'POST' }),
  dispatchSignOut: () => request<{ signedIn: boolean }>('/dispatch/signout', { method: 'POST' }),
  updateCheck: () => request<UpdateState>('/update/check', { method: 'POST' }),
  updateInstall: () => request<UpdateState>('/update/install', { method: 'POST' }),
  schedules: () => request<{ items: Schedule[] }>('/schedules'),
  saveSchedule: (sc: ScheduleInput, id?: string) => request<Schedule>(id ? `/schedules/${encodeURIComponent(id)}` : '/schedules', { method: id ? 'PUT' : 'POST', body: JSON.stringify(sc) }),
  deleteSchedule: (id: string) =>
    request<{ deleted: boolean }>(`/schedules/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  runScheduleNow: (id: string) =>
    request<{ sessionId: string }>(`/schedules/${encodeURIComponent(id)}/run`, {
      method: 'POST',
    }),

  createProject: (path: string, name?: string) =>
    request<Project>('/projects', {
      method: 'POST',
      body: JSON.stringify({ path, name: name ?? '' }),
    }),

  deleteProject: (id: string) =>
    request<{ removed: boolean }>(`/projects/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  users: () => request<{ items: User[] }>('/users'),

  createUser: (name: string, role: string) =>
    request<{ user: User; token: string }>('/users', {
      method: 'POST',
      body: JSON.stringify({ name, role }),
    }),

  deleteUser: (id: string) =>
    request<{ removed: boolean }>(`/users/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  /**
   * Change an existing account's role.
   *
   * Roles used to be fixed at creation, so the only way to give someone
   * SEND_MESSAGE afterwards was to delete the account and make a new one,
   * losing their sessions with it.
   */
  setUserRole: (id: string, role: string) =>
    request<{ id: string; role: string }>(`/users/${encodeURIComponent(id)}/role`, {
      method: 'PATCH',
      body: JSON.stringify({ role }),
    }),

  /**
   * The memories worth a second look.
   *
   * Two signals, both measured on a real store rather than guessed at:
   * memories that say nearly the same thing as another, and ones the agent
   * recorded with low confidence and has never retrieved since. Deliberately
   * not "old ones" -- the oldest memory on that store was 27 days old.
   */
  memoriesToReview: () => request<MemoryReviewList>('/memories/review'),

  /**
   * Rewrite one memory's text.
   *
   * Not scoped to a session: a memory belongs to a project and is shared by
   * every session in it, so a session-scoped route would suggest that editing
   * one only affects the session you happened to be looking at.
   */
  updateMemory: (id: string, content: string) =>
    request<Memory>(`/memories/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ content }),
    }),

  /**
   * Delete a memory outright.
   *
   * A hard delete, because marking it inactive does not work: jcode's own CLI
   * still lists and searches an inactive memory, so a soft delete would hide
   * it here while the agent went on being steered by it.
   */
  deleteMemory: (id: string) =>
    request<{ removed: boolean }>(`/memories/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  /**
   * What this session has changed on disk, according to git.
   *
   * A directory that is not a repository answers `repository: false` rather
   * than failing: sessions run in /tmp as often as in a checkout.
   */
  gitStatus: (id: string) => request<GitStatus>(`/sessions/${encodeURIComponent(id)}/git`),

  /** Read an exported transcript (Markdown or JSON) for import. */
  parseImport: (content: string) =>
    request<ImportPreview>('/import/parse', {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  /** Cost of a session; null when it cannot be known on this machine. */
  sessionCost: (id: string) =>
    request<{ cost: SessionCost | null }>(`/sessions/${encodeURIComponent(id)}/cost`),

  /** Claude Code + Codex spend per day, last 14 days (ccusage). */
  dailyCosts: () => request<{ days: CostDay[]; available: boolean }>('/costs/daily'),

  /** The pull request for the session's branch, via `gh` on the host; null when there is none. */
  sessionPR: (id: string) =>
    request<{ pr: PullRequest | null; branch?: string }>(`/sessions/${encodeURIComponent(id)}/pr`),

  /**
   * The diff for one file, fetched only when asked for.
   *
   * Separate from the status because a status is small and a diff is not:
   * fetching every diff to draw the list would send megabytes to describe a
   * panel nobody has opened.
   */
  gitDiff: (id: string, path: string, staged = false) =>
    request<{ path: string; diff: string }>(
      `/sessions/${encodeURIComponent(id)}/git/diff?path=${encodeURIComponent(path)}` +
        (staged ? '&staged=true' : ''),
    ),

  /**
   * Find text in the session's working directory.
   *
   * Content, not file names: `files` above ranks paths for an `@` mention,
   * which cannot answer "where is this function called". Scoped to the
   * session's own directory by the bridge, and jcode only -- the subprocess
   * runtimes have no bridge to ask, and answer 501 rather than pretending
   * their directories hold no matches.
   */
  searchText: (id: string, query: string, subdir = '', limit = 100) =>
    request<{ matches: TextMatch[]; query: string }>(
      // `path` scopes the walk to a subdirectory. Empty is omitted by
      // buildQueryString, which means the whole working directory.
      `/sessions/${encodeURIComponent(id)}/search${buildQueryString({ q: query, path: subdir, limit })}`,
    ),

  /**
   * Read one file from the session's working directory.
   *
   * Read-only, and fetched only when a result is opened: a search returns
   * paths, and loading every file to show a list would send the repository.
   */
  readFile: (id: string, path: string) =>
    request<FileContent>(
      `/sessions/${encodeURIComponent(id)}/file?path=${encodeURIComponent(path)}`,
    ),

  /** Side panel data: todos, project memories, and context occupancy. */
  insights: (id: string) =>
    request<SessionInsights>(`/sessions/${encodeURIComponent(id)}/insights`),

  /** Provider limits. Account-wide, not per session, and cached server-side. */
  usage: () => request<UsageReport>('/usage'),

  /** Whether jcode is installed and reachable. */
  jcodeStatus: () => request<JcodeStatus>('/jcode/status'),

  /** Try to (re)connect to jcode now, after installing it or fixing PATH. */
  recheckJcode: () => request<JcodeStatus>('/jcode/recheck', { method: 'POST' }),

  /**
   * Install a runtime on the machine the Manager is running on.
   *
   * The runtime is a name, never a command: the server picks the installer
   * from a fixed table. Synchronous, and it can take minutes, so callers
   * should expect a long request rather than a job id to poll.
   */
  installRuntime: (runtime: 'jcode' | 'codex' | 'claude-code') =>
    request<InstallResult>(`/jcode/install/${runtime}`, { method: 'POST' }),

  /** Per-provider sign-in status, as jcode itself reports it. */
  jcodeAuth: () => request<AuthStatusReport>('/jcode/auth'),
  /** On this Mac: run `jcode login <provider>`; it opens the browser and finishes by itself. */
  providerLoginLocal: (provider: 'claude' | 'openai') =>
    request<{
      provider: string;
      label: string;
      started: boolean;
      already?: boolean;
    }>(`/jcode/providers/${provider}/login/local`, { method: 'POST' }),
  /** Elsewhere (a server): the sign-in link to open here, then the address it lands on. */
  providerLoginStart: (provider: 'claude' | 'openai') =>
    request<{ provider: string; label: string; authUrl: string }>(`/jcode/providers/${provider}/login`, { method: 'POST' }),
  providerLoginComplete: (provider: 'claude' | 'openai', callback: string) =>
    request<{ provider: string; signedIn: boolean; error?: string }>(`/jcode/providers/${provider}/login/complete`, {
      method: 'POST',
      body: JSON.stringify(/^https?:\/\//.test(callback.trim()) ? { callbackUrl: callback.trim() } : { authCode: callback.trim() }),
    }),

  /** `providerId` is a harness id from `API_KEY_PROVIDERS`, not an auth-status id. */
  setProviderApiKey: (providerId: string, apiKey: string) =>
    request<{ configured: boolean }>(`/jcode/providers/${encodeURIComponent(providerId)}/api-key`, {
      method: 'POST',
      body: JSON.stringify({ apiKey }),
    }),

  clearProviderApiKey: (providerId: string) =>
    request<{ configured: boolean }>(`/jcode/providers/${encodeURIComponent(providerId)}/api-key`, {
      method: 'DELETE',
    }),
};

export type LearnQuestion = {
  q: string;
  options: { label: string; rule: string; source?: string }[];
};
/** A writing rule learned from your edits, given to every later draft. */
export type StyleRule = { text: string; source?: string; at: string };

/** A rich message's extras: its HTML (when formatted) and attached files (base64). */
export type RichParts = {
  html?: string;
  files?: { name: string; mimetype: string; data: string }[];
  /** Files already in the thread to attach again (read by the server). */
  thread?: {
    messageId: string;
    attachmentId: string;
    name: string;
    mimetype: string;
  }[];
  /** Teams: the chat members picked with @, to notify (C5). */
  mentions?: TeamsMember[];
  /** Send without the earlier emails under the reply (the default is with them). */
  noTrail?: boolean;
  /** The signature block as the editor holds it at the end of `html`: the server swaps it for the mail provider's own. */
  signature?: string;
};
export interface TeamsMember {
  id: string;
  name: string;
  email?: string;
}
function richBody(r?: RichParts): Record<string, unknown> {
  if (!r) return {};
  const out: Record<string, unknown> = {};
  if (r.html) out.html = emailHtml(r.html);
  // The signature block goes through the same rewrite as the body, so it is still the very tail of it when it reaches the server,
  // which swaps it for the mail provider's own.
  if (r.html && r.signature) out.signature = emailHtml(r.signature);
  if (r.files?.length)
    out.files = r.files.map(({ name, mimetype, data }) => ({
      name,
      mimetype,
      data,
    }));
  if (r.thread?.length) out.thread = r.thread;
  if (r.mentions?.length) out.mentions = r.mentions;
  if (r.noTrail) out.noTrail = true;
  return out;
}

/** An address seen in your mail. */
export type Contact = {
  email: string;
  name?: string;
  seen: number;
  sentTo: number;
  lastSeen: string;
};

export type FleetRecent = {
  steps: { tool: string; what?: string; at?: string; failed?: boolean }[];
  lastText?: string;
  lastAt?: string;
  asked?: string;
};

/** A prompt you send often (S4); {{vars}} are asked for on insert. */
export type Template = {
  id: string;
  owner?: string;
  name: string;
  body: string;
  shared: boolean;
  uses: number;
  vars: string[];
  createdAt: string;
  updatedAt: string;
};

export interface HubMember { email: string; name: string; status: 'approved' | 'requested' | 'denied' | 'revoked'; requestedAt?: string; decidedBy?: string; decidedAt?: string; lastLoginAt?: string; devices: number }
export interface HubDeviceRow { id: string; email: string; deviceName: string; appVersion: string; createdAt: string; lastSeenAt?: string; revoked: boolean }
export interface HubAuditRow { id: number; at: string; email: string; event: string; deviceId?: string; ip?: string; detail?: string }
export interface HubAdminState { members: HubMember[]; devices: HubDeviceRow[]; audit: HubAuditRow[]; config: { set: boolean; updatedBy?: string; updatedAt?: string } }

export interface HubMacStatus {
  domain: string;
  signedIn: boolean;
  email?: string;
  waiting?: boolean;
  denied?: boolean;
  error?: string;
  configAt?: string;
  configVersion?: string;
  configApplied?: string[];
  /** The hub answered and has no setup file yet. */
  configNone?: boolean;
}
export interface HubMacState { available: boolean; status?: HubMacStatus; defaultDomain?: string }

export interface DispatchStatus {
  configured: boolean;
  label?: string;
  signedIn: boolean;
  identity?: {
    sub: string;
    email: string;
    name?: string;
    workspaceId?: string;
    role?: string;
    signedInAt: string;
    checkedAt: string;
  };
  error?: string;
}

export type ToolRisk = 'read' | 'change' | 'send';
export interface ToolInfo { name: string; title: string; description: string; risk: ToolRisk; quiet?: boolean; inputSchema: { properties?: Record<string, { description?: string }> } }
export interface Approval { id: string; clientId: string; client?: string; tool: string; summary: string; status: string; result?: string; createdAt: string; decidedAt?: string }
export interface McpClient { id: string; name: string; maxRisk: ToolRisk; builtin: boolean; createdAt: string; lastUsedAt?: string; revokedAt?: string }
export interface McpActivity { client: string; tool: string; risk: ToolRisk; outcome: string; ms: number; at: string }

export type PetMemoryKind = 'fact' | 'preference' | 'person' | 'habit' | 'voice' | 'persona';
/** One thing the pet has written down about you. */
export interface PetMemoryLine {
  id: string;
  kind: PetMemoryKind;
  text: string;
  source: 'told' | 'saw' | 'reflected' | 'edited';
  pinned: boolean;
  uses: number;
  createdAt: string;
  updatedAt: string;
}

export interface PetBriefing {
  day: string;
  text: string;
  source: 'morning' | 'asked';
  createdAt: string;
  seen: boolean;
}
export interface PetBriefingSettings {
  on: boolean;
  time: string;
}

export interface SleepReport {
  run: string;
  at: string;
  dryRun: boolean;
  undone?: boolean;
  tasks: { id: string; sessionId: string; title: string; idleDays: number }[];
  sessions: { id: string; reason: string; bytes: number }[];
  archive?: { id: string; title: string; idleDays: number }[];
  bytes: number;
  memory?: {
    total: number;
    junk: number;
    duplicates: number;
    refused: number;
    superseded?: number;
    examples: { file: string; id: string; reason: string; content: string }[];
    flagged: { file: string; id: string; content: string; why: string }[];
    skippedFiles?: string[];
  };
}
export interface SleepStatus {
  enabled: boolean;
  last:
    | (SleepReport & {
        taskCount: number;
        sessionCount: number;
        archiveCount?: number;
      })
    | null;
  next: SleepReport;
}
export interface SleepRunRow {
  run: string;
  at: string;
  trigger: 'nightly' | 'manual';
  tasks: number;
  sessions: number;
  archived: number;
  memories: number;
  lessons: number;
  failed: number;
  bytes: number;
  undoneAt?: string;
}
export type SleepEventKind = 'task_closed' | 'session_moved' | 'session_archived' | 'memory_removed' | 'lessons_kept' | 'check_failed';
export interface SleepEvent {
  id: number;
  run: string;
  at: string;
  kind: SleepEventKind;
  target: string;
  title?: string;
  outcome: 'done' | 'failed' | 'skipped' | 'restored';
  note?: string;
}
export interface AuditEntry {
  id: number;
  at: string;
  actor: string;
  via: 'app' | 'phone' | 'token' | 'system';
  area: string;
  action: string;
  target?: string;
  status?: number;
  outcome: 'ok' | 'failed' | 'refused' | 'partial';
  requestId?: string;
  detail?: string;
}

export interface SkillDraft {
  id: string;
  name: string;
  description: string;
  body: string;
  sessions: number;
  days: number;
  examples: string[];
  path?: string;
}

export interface MeetingContextCard {
  topic: string;
  kind: 'asset' | 'item' | 'customer' | 'person' | 'topic' | 'question';
  heard: string;
  who?: string;
  live: string[] | null;
  knowledge:
    | {
        id: string;
        kind: string;
        title: string;
        lang: string;
        source: string;
        date: string;
        snippet: string;
      }[]
    | null;
  people: { name: string; role: string; style?: string }[] | null;
}
