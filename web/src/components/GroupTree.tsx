import { useEffect, useState } from 'react';
import { Button, Input, Tooltip, UIcon } from '@equal-work/ui';
import type { Group, SessionSummary } from '../lib/api';
import { Disclosure, TreeIcon } from './TreeIcon';
import { CountChip } from './CountChip';
import { StateIndicator } from './StateIndicator';

/**
 * Nested group tree with drag-and-drop.
 *
 * Native HTML5 drag events rather than a library: the interaction is two verbs
 * (drop a session onto a group, drop a group onto a group) and the browser
 * already provides them, including the drag image and keyboard-cancel.
 *
 * Two drag payload kinds travel in dataTransfer, distinguished by MIME type so a
 * drop target can tell a session from a group before accepting it. Reading
 * dataTransfer during dragover is not permitted, which is why the kind has to be
 * encoded in the type rather than the value.
 */
export const SESSION_MIME = 'application/x-jcode-session';
export const GROUP_MIME = 'application/x-jcode-group';

/**
 * Where a drop will land relative to a row.
 *
 * A drop in the middle nests into the group; a drop near the top edge places the
 * dragged group before it among its siblings. Without this distinction reordering
 * is inexpressible by drag, and the backend's reorder endpoint stays unreachable.
 */
type DropPosition = 'inside' | 'before';

/**
 * Top fraction of a row that means "before" rather than "inside".
 *
 * Rows are only 30px tall, so a small fraction produced a target a few pixels
 * high that a real drag missed almost every time. A generous fraction with an
 * absolute floor keeps the zone hittable at any row height, while the middle of
 * the row still clearly means "nest inside".
 */
const EDGE_FRACTION = 0.4;
const MIN_EDGE_PX = 10;

/**
 * One style for every icon action in this pane.
 *
 * The GROUPS header's New group and New session were written separately from
 * the per-row New session and Delete, and came out visibly different: 24px
 * boxes against 28px, 15px glyphs against 16px, a lighter resting colour, a
 * different hover, and no focus ring at all on the header pair. Two sets of
 * buttons doing the same kind of job a few pixels apart, each drawn to its
 * own recipe.
 *
 * Shared as a constant rather than described in a comment, because the
 * previous arrangement had them agreeing only by coincidence and they had
 * already drifted once. The hover colour is the one thing left to the call
 * site: delete earns a red hover, and the rest brand.
 */
const ACTION_BUTTON_BASE =
  'grid h-7 w-7 shrink-0 place-items-center rounded transition-colors ' +
  'focus:outline-none focus:ring-2 focus:ring-brand-500/40 text-fg-muted hover:bg-bg-muted';

/** Header and row actions that create something. */
const HEADER_ACTION_CLASS = `${ACTION_BUTTON_BASE} hover:text-brand-300`;

/** The Groups header's create buttons: an icon and a word, "+ group". */
const HEADER_TEXT_ACTION_CLASS =
  'inline-flex h-7 shrink-0 items-center gap-1 rounded px-1.5 text-[12px] font-medium transition-colors ' +
  'focus:outline-none focus:ring-2 focus:ring-brand-500/40 text-fg-muted hover:bg-bg-muted hover:text-brand-300';

/** The one destructive action in the tree. */
const DANGER_ACTION_CLASS = `${ACTION_BUTTON_BASE} hover:text-danger`;

/**
 * Navigation rather than action: the collapse chevron.
 *
 * Neutral on hover, because expanding a group changes what you can see and
 * not what exists, and a brand tint would rank it with the create actions.
 */
const NEUTRAL_ACTION_CLASS = `${ACTION_BUTTON_BASE} hover:text-fg`;

function dropPositionFor(event: React.DragEvent, element: HTMLElement): DropPosition {
  const box = element.getBoundingClientRect();
  if (box.height === 0) return 'inside';
  const edge = Math.max(box.height * EDGE_FRACTION, Math.min(MIN_EDGE_PX, box.height / 2));
  return event.clientY - box.top < edge ? 'before' : 'inside';
}

interface Props {
  groups: Group[];
  sessions: SessionSummary[];
  selectedId: string | null;
  activeGroupId: string | null;
  onSelectSession: (id: string) => void;
  onSelectGroup: (id: string | null) => void;
  onAssignSession: (sessionId: string, groupId: string) => void;
  onMoveGroup: (groupId: string, parentId: string | null) => void;
  /** Reorder siblings: place draggedId immediately before beforeId. */
  onReorderGroup: (draggedId: string, beforeId: string) => void;
  onCreateGroup: (name: string, parentId: string | null) => void;
  /**
   * Start a session in no group at all.
   *
   * Distinct from onCreateSessionInGroup, which files the new session under
   * the row it was started from. This one is the header's button and belongs
   * to nothing, which is what the sidebar header used to offer.
   */
  onNewSession: () => void;
  /** Start a loop of agents (it makes no session of its own: each role gets one). */
  onNewLoop?: () => void;
  onRenameGroup: (id: string, name: string) => void;
  onDeleteGroup: (id: string) => void;
  /** Start a new session already filed under this group. */
  onCreateSessionInGroup: (groupId: string) => void;
  /** Create a session with no group, from the tree's own header. */
  /**
   * Lets the sidebar header start a top-level group without owning the form.
   *
   * The name input, its validation and its placement in the tree all live
   * here; only the "begin" is handed out. Passing the whole flow up would put
   * a second copy of the form in a component that has no idea where in the
   * tree the group belongs.
   */
  onReadyToAddGroup?: (begin: () => void) => void;
  onToggleCollapsed: (id: string, collapsed: boolean) => void;
  renderSession: (session: SessionSummary, options?: { hideProject?: boolean }) => React.ReactNode;
}

export function GroupTree({
  groups,
  sessions,
  activeGroupId,
  onSelectGroup,
  onAssignSession,
  onMoveGroup,
  onReorderGroup,
  onCreateGroup,
  onNewSession,
  onNewLoop,
  onRenameGroup,
  onDeleteGroup,
  onCreateSessionInGroup,
  onReadyToAddGroup,
  onToggleCollapsed,
  renderSession,
}: Props) {
  const [dropTarget, setDropTarget] = useState<string | null>(null);
  const [dropPosition, setDropPosition] = useState<DropPosition>('inside');
  const [rootIsTarget, setRootIsTarget] = useState(false);
  // Which project buckets are open.
  //
  // Deliberately independent of activeGroupId: expansion used to be derived from
  // it, and because that variable also holds the selected *group*, clicking any
  // group collapsed or re-opened an unrelated project folder. A bucket is not a
  // group, so it does not share the group's state.
  //
  // Every bucket starts closed. Opening the busiest one automatically made the
  // sidebar start as a long list of sessions from one project, which is a
  // guess about what the user wants to see and pushes every other folder off
  // screen. Closed, the sidebar is an index of projects and their counts, and
  // opening one is a single click.
  const [openBuckets, setOpenBuckets] = useState<Set<string>>(() => new Set());
  const [addingUnder, setAddingUnder] = useState<string | null | undefined>(undefined);

  // Handed up once, not on every render: the callback is stable because
  // `setAddingUnder` is, so the parent can hold it without re-subscribing.
  useEffect(() => {
    onReadyToAddGroup?.(() => setAddingUnder(null));
  }, [onReadyToAddGroup]);
  const [newName, setNewName] = useState('');

  /**
   * Whether something is being dragged anywhere in the page.
   *
   * The "drop here to ungroup" zone is a two-line instruction that is only
   * meaningful during a drag, and it sat below the tree at all times. It stays
   * mounted, because a target that appears on dragover is one the browser has
   * already dragged past, but it collapses to nothing until a drag starts.
   *
   * Listening on the window rather than the tree: the drag begins on a session
   * row, which may be inside a project bucket, and dragstart does not bubble to
   * this component's own handlers in every path.
   */
  const [dragging, setDragging] = useState(false);
  useEffect(() => {
    const start = () => setDragging(true);
    const end = () => {
      setDragging(false);
      setRootIsTarget(false);
    };
    window.addEventListener('dragstart', start);
    window.addEventListener('dragend', end);
    window.addEventListener('drop', end);
    return () => {
      window.removeEventListener('dragstart', start);
      window.removeEventListener('dragend', end);
      window.removeEventListener('drop', end);
    };
  }, []);

  /**
   * Sub-agents, held out of the tree and hung off the session that spawned them.
   *
   * jcode's swarm tool spawns agents that are full sessions, so they arrive
   * looking exactly like work a person started. On a machine that uses swarms
   * they outnumber the real sessions and bury them, which is the opposite of
   * what a session manager is for. They are still reachable, one disclosure
   * below their coordinator, where they also finally have a context that
   * explains what they are.
   *
   * An agent whose coordinator is not in the current view stays in the list on
   * its own: filtered out by a search or a recency window is not the same as
   * not existing, and hiding a session with no visible parent would make it
   * unreachable.
   */
  const agentsByCoordinator = new Map<string, SessionSummary[]>();
  const present = new Set(sessions.map((s) => s.sessionId));
  for (const session of sessions) {
    const parent = session.coordinator;
    // A session cannot be its own agent. The roster is a file nothing
    // validates, and without this such a session was filtered out of the top
    // level while having no parent to appear under, so it vanished entirely.
    if (!parent || parent === session.sessionId || !present.has(parent)) continue;
    const list = agentsByCoordinator.get(parent) ?? [];
    list.push(session);
    agentsByCoordinator.set(parent, list);
  }
  const topLevel = sessions.filter(
    (s) => !s.coordinator || s.coordinator === s.sessionId || !present.has(s.coordinator),
  );

  /**
   * A session, plus its sub-agents if it spawned any.
   *
   * Wrapped once here rather than threaded through every level of the tree,
   * because a coordinator can appear in a hand-made group, in a project bucket,
   * or nested inside another group, and the agents belong with it in all three.
   */
  const renderWithAgents = (
    session: SessionSummary,
    options?: { hideProject?: boolean },
  ): React.ReactNode => {
    // Everything under this session, flattened.
    //
    // A swarm can spawn a swarm, so an agent can itself be a coordinator. The
    // first attempt rendered that by having the wrapper call itself, which is a
    // component nesting inside itself on every render: the renderer allocated
    // until Node ran out of heap, and the test worker died rather than failed.
    // Collecting the descendants first and drawing one flat list is both
    // cheaper and the right shape, because the question a user has is "what did
    // this session spawn", not "how many levels deep was each one".
    const agents = descendantsOf(session.sessionId, agentsByCoordinator);
    if (!agents?.length) return renderSession(session, options);
    return (
      <AgentGroup
        key={`agents-${session.sessionId}`}
        session={session}
        agents={agents}
        renderSession={renderSession}
        options={options}
      />
    );
  };

  const byGroup = new Map<string, SessionSummary[]>();
  const ungrouped: SessionSummary[] = [];
  for (const session of topLevel) {
    if (session.groupId) {
      const list = byGroup.get(session.groupId) ?? [];
      list.push(session);
      byGroup.set(session.groupId, list);
    } else {
      ungrouped.push(session);
    }
  }

  // Anything the user has not filed by hand is bucketed by its project folder.
  //
  // This is the default arrangement: with hundreds of sessions an empty tree is
  // useless, and the working directory is the grouping a developer already thinks
  // in. These buckets are derived, not stored, so they cost nothing and disappear
  // as sessions are filed into real groups.
  const autoBuckets = new Map<string, SessionSummary[]>();
  for (const session of ungrouped) {
    const key = session.project || 'No project';
    const list = autoBuckets.get(key) ?? [];
    list.push(session);
    autoBuckets.set(key, list);
  }
  // Busiest folder first: that is where the user is most likely working.
  const sortedBuckets = Array.from(autoBuckets.entries()).sort((a, b) => {
    if (b[1].length !== a[1].length) return b[1].length - a[1].length;
    return a[0].localeCompare(b[0]);
  });

  const submitNew = () => {
    const name = newName.trim();
    if (!name) return;
    onCreateGroup(name, addingUnder ?? null);
    setNewName('');
    setAddingUnder(undefined);
  };

  return (
    <div className="space-y-1">
      {/* No create buttons here any more.

          They moved to the sidebar's own header, beside the counts and the
          pager, which is one row higher and always visible. Keeping a copy
          would mean two "New session" controls a few pixels apart, and the
          question of which one a keyboard user reaches first. */}
      {/* Both create actions live in this row.

          The sidebar header above used to carry "New session" while this row
          carried "New group", which split the two things you can make across
          two rows and spent a whole row's height on one button. They are the
          same kind of act, so they sit together, and the header row is now
          free for the filter tabs.

          Icon-only, and the icons are deliberately unalike: a folder with a
          plus for a group, and for a session the same add-circle every group
          row uses for "New session in this group". Matching that one matters
          more than avoiding two plus-shaped marks side by side: this button
          and those do the same thing, differing only in what the session is
          filed under, and a control learned in one place should be
          recognisable in the other. The folder carries the distinction.

          Each keeps a tooltip and an accessible name, so the words are one
          hover or one focus away rather than gone.

          Ghost-weighted, because filing is not the reason the app is open. */}
      <div className="flex items-center justify-between px-1.5 pb-1">
        <span className="text-[12px] font-medium uppercase tracking-wider text-fg-subtle">
          Groups
        </span>
        <span className="flex items-center gap-0.5">
          {/* Icon and word ("+ group", "+ session"): the icons alone were
              two plus-shaped marks a few pixels apart that had to be hovered
              to be told apart. The word makes each one read at a glance; the
              accessible name stays the full phrase. */}
          <Tooltip side="bottom" content="New group">
            <button
              type="button"
              onClick={() => {
                setAddingUnder(null);
                setNewName('');
              }}
              aria-label="New group"
              className={HEADER_TEXT_ACTION_CLASS}
            >
              <UIcon name="solar:add-folder-linear" size={14} aria-hidden />
              group
            </button>
          </Tooltip>
          <Tooltip side="bottom" content="New session">
            <button
              type="button"
              onClick={onNewSession}
              aria-label="New session"
              className={HEADER_TEXT_ACTION_CLASS}
            >
              <TreeIcon name="newSession" size={14} aria-hidden />
              session
            </button>
          </Tooltip>
          {onNewLoop && (
            <Tooltip side="bottom" content="New loop: agents that hand work back and forth">
              <button type="button" onClick={onNewLoop} aria-label="New loop" className={HEADER_TEXT_ACTION_CLASS} data-testid="new-loop">
                <UIcon name="solar:refresh-circle-linear" size={14} aria-hidden />
                loop
              </button>
            </Tooltip>
          )}
        </span>
      </div>

      {addingUnder === null && (
        <NewGroupInput
          value={newName}
          onChange={setNewName}
          onSubmit={submitNew}
          onCancel={() => setAddingUnder(undefined)}
          placeholder="Group name"
        />
      )}

      {groups.map((group) => (
        <GroupNode
          key={group.id}
          group={group}
          depth={0}
          sessionsByGroup={byGroup}
          activeGroupId={activeGroupId}
          dropTarget={dropTarget}
          setDropTarget={setDropTarget}
          dropPosition={dropPosition}
          setDropPosition={setDropPosition}
          onReorderGroup={onReorderGroup}
          onSelectGroup={onSelectGroup}
          onAssignSession={onAssignSession}
          onMoveGroup={onMoveGroup}
          onRenameGroup={onRenameGroup}
          onDeleteGroup={onDeleteGroup}
          onCreateSessionInGroup={onCreateSessionInGroup}
          onToggleCollapsed={onToggleCollapsed}
          renderSession={renderWithAgents}
        />
      ))}

      {/* Sessions not filed by hand, arranged by project folder. */}
      {sortedBuckets.length > 0 && (
        <div className="mt-2 space-y-0.5">
          <p className="px-1.5 pt-1 text-[12px] font-medium uppercase tracking-wider text-fg-subtle">
            By project
          </p>
          {sortedBuckets.map(([project, list]) => (
            <ProjectBucket
              key={project}
              project={project}
              sessions={list}
              expanded={openBuckets.has(project)}
              onToggle={() =>
                setOpenBuckets((previous) => {
                  const next = new Set(previous);
                  if (next.has(project)) next.delete(project);
                  else next.add(project);
                  return next;
                })
              }
              renderSession={renderWithAgents}
            />
          ))}
        </div>
      )}

      {/* Dropping here is how a session or group leaves its parent, which is
          otherwise impossible with only group targets. */}
      <div
        onDragOver={(event) => {
          if (hasDraggable(event)) {
            event.preventDefault();
            setRootIsTarget(true);
          }
        }}
        onDragLeave={() => setRootIsTarget(false)}
        onDrop={(event) => {
          event.preventDefault();
          setRootIsTarget(false);
          const sessionId = event.dataTransfer.getData(SESSION_MIME);
          if (sessionId) {
            onAssignSession(sessionId, '');
            return;
          }
          const groupId = event.dataTransfer.getData(GROUP_MIME);
          if (groupId) onMoveGroup(groupId, null);
        }}
        data-testid="ungrouped-drop"
        // Hidden rather than unmounted: still a valid drop target for a test and
        // for the moment a drag begins, but costing no space while idle.
        aria-hidden={!dragging}
        className={[
          'overflow-hidden rounded-lg border border-dashed transition-all',
          dragging ? 'mt-2 max-h-16 px-2 py-1.5 opacity-100' : 'max-h-0 border-transparent p-0 opacity-0',
          rootIsTarget ? 'border-brand-500 bg-brand-500/10' : dragging ? 'border-border/60' : '',
        ].join(' ')}
      >
        <p className="text-[12px] text-fg-muted">
          Drop a session or group here to remove it from its group
        </p>
      </div>
    </div>
  );
}

/**
 * A project folder bucket: a derived grouping, not a stored one.
 *
 * It is not a drop target, because "project" is a fact about the session's working
 * directory rather than something the user assigns. Dropping onto it would imply
 * the Manager could move a session between directories, which it cannot.
 */
/**
 * A coordinator with the agents it spawned tucked underneath.
 *
 * Collapsed by default. A swarm can be a dozen agents, and the question the
 * sidebar answers is "what am I working on", not "what did that session
 * delegate". The count on the disclosure is what makes the closed state useful:
 * it says how many without spending a row on each.
 *
 * The agents render through the same row component as any other session, so
 * they keep their state icon, their menu and their click target. Only their
 * position changes.
 */
/**
 * Every session spawned under this one, however deep.
 *
 * Flattened rather than nested: a swarm can spawn a swarm, and drawing that as
 * a tree of disclosures buries a grandchild behind two clicks for no gain. What
 * the user wants to know is what this session spawned.
 *
 * The seen set is defence in depth rather than a live concern, and it is worth
 * being exact about which. Each session names one coordinator, so every member
 * of a cycle has a present parent and none of them is a root: the walk is never
 * entered from one, and no test can reach it through this component. It stays
 * because `descendantsOf` takes a map, and the day someone builds that map from
 * something other than a single parent field, an unguarded walk here would hang
 * the tab rather than fail a test.
 */
function descendantsOf(
  sessionId: string,
  byCoordinator: Map<string, SessionSummary[]>,
): SessionSummary[] {
  const out: SessionSummary[] = [];
  const seen = new Set<string>([sessionId]);
  const queue = [sessionId];
  while (queue.length) {
    for (const agent of byCoordinator.get(queue.shift()!) ?? []) {
      if (seen.has(agent.sessionId)) continue;
      seen.add(agent.sessionId);
      out.push(agent);
      queue.push(agent.sessionId);
    }
  }
  return out;
}

function AgentGroup({
  session,
  agents,
  renderSession,
  options,
}: {
  session: SessionSummary;
  agents: SessionSummary[];
  renderSession: (session: SessionSummary, options?: { hideProject?: boolean }) => React.ReactNode;
  options?: { hideProject?: boolean };
}) {
  const [open, setOpen] = useState(false);
  const running = agents.filter((a) => a.state === 'RUNNING').length;

  return (
    <div data-agent-group={session.sessionId}>
      {renderSession(session, options)}
      <div className="pl-4">
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          data-agent-toggle={session.sessionId}
          className="flex w-full items-center gap-1 rounded px-1.5 py-0.5 text-left text-[12px] text-fg-subtle hover:bg-bg-subtle/60 hover:text-fg-muted"
        >
          <Disclosure open={open} size={10} />
          <span className="truncate">
            {agents.length} sub-agent{agents.length === 1 ? '' : 's'}
          </span>
          {running > 0 && (
            <CountChip
              count={running}
              tone="brand"
              label="running"
              icon={<StateIndicator kind="running" size={10} inheritColor />}
            />
          )}
        </button>
        {open && (
          // Same rows as anywhere else, indented. hideProject because a
          // sub-agent always shares its coordinator's folder, so repeating it
          // on every child is noise.
          <div className="space-y-0.5 border-l border-border/40 pl-1">
            {agents.map((agent) => renderSession(agent, { hideProject: true }))}
          </div>
        )}
      </div>
    </div>
  );
}

function ProjectBucket({
  project,
  sessions,
  expanded,
  onToggle,
  renderSession,
}: {
  project: string;
  sessions: SessionSummary[];
  expanded: boolean;
  onToggle: () => void;
  renderSession: (session: SessionSummary, options?: { hideProject?: boolean }) => React.ReactNode;
}) {
  const needsAttention = sessions.filter((s) => (s.attention?.length ?? 0) > 0).length;
  const running = sessions.filter((s) => s.state === 'RUNNING').length;

  return (
    <div>
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={expanded}
        data-project-bucket={project}
        className="flex w-full items-center gap-1 rounded-lg px-1.5 py-1 text-left hover:bg-bg-subtle/60"
      >
        <span className="grid h-7 w-7 shrink-0 place-items-center text-fg-muted">
          <Disclosure open={expanded} size={12} />
        </span>
        <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-fg-muted">{project}</span>
        {/* Counts as chips. A bare digit at the end of a row does not read as a
            count, and two bare digits side by side are ambiguous. The exceptional
            counts also carry the same shape used for that state elsewhere, so a
            spinner means "running" wherever it appears. */}
        <span className="flex shrink-0 items-center gap-1">
          {running > 0 && (
            <CountChip
              count={running}
              tone="brand"
              label="running"
              icon={<StateIndicator kind="running" size={10} inheritColor />}
            />
          )}
          {needsAttention > 0 && (
            <CountChip
              count={needsAttention}
              tone="warning"
              label="need your attention"
              icon={<StateIndicator kind="attention" size={10} inheritColor />}
            />
          )}
          <CountChip count={sessions.length} label="sessions" />
        </span>
      </button>

      {expanded && (
        // No scroller of its own. The sidebar already scrolls, and a second
        // scrollbar inside it meant a busy project like /tmp put two side by
        // side: you had to work out which one moved the rows you wanted. The
        // list grows to its natural height and the sidebar scrolls it.
        <div className="space-y-1 py-1 pl-3">
          {/* The bucket heading already names the project, so the row does not
              repeat it: at 64 rows that was 64 wasted lines. */}
          {sessions.map((session) => renderSession(session, { hideProject: true }))}
        </div>
      )}
    </div>
  );
}

/** Whether the current drag carries something this tree accepts. */
function hasDraggable(event: React.DragEvent): boolean {
  // Values are unreadable during dragover, so only the types are consulted.
  return event.dataTransfer.types.includes(SESSION_MIME) ||
    event.dataTransfer.types.includes(GROUP_MIME);
}

interface NodeProps {
  group: Group;
  depth: number;
  sessionsByGroup: Map<string, SessionSummary[]>;
  activeGroupId: string | null;
  dropTarget: string | null;
  setDropTarget: (id: string | null) => void;
  dropPosition: DropPosition;
  setDropPosition: (position: DropPosition) => void;
  onReorderGroup: (draggedId: string, beforeId: string) => void;
  onSelectGroup: (id: string | null) => void;
  onAssignSession: (sessionId: string, groupId: string) => void;
  onMoveGroup: (groupId: string, parentId: string | null) => void;
  onRenameGroup: (id: string, name: string) => void;
  onDeleteGroup: (id: string) => void;
  /** Start a new session already filed under this group. */
  onCreateSessionInGroup: (groupId: string) => void;
  onToggleCollapsed: (id: string, collapsed: boolean) => void;
  renderSession: (session: SessionSummary, options?: { hideProject?: boolean }) => React.ReactNode;
}

/**
 * How many sessions are running in a group, including every group nested inside
 * it.
 *
 * Counted through the subtree because a collapsed parent still has to answer
 * "is anything working under here". Counting only its own sessions would show a
 * quiet row above a child group with an agent mid-turn in it.
 */
function countRunning(group: Group, sessionsByGroup: Map<string, SessionSummary[]>): number {
  const own = (sessionsByGroup.get(group.id) ?? []).filter((s) => s.state === 'RUNNING').length;
  return (group.children ?? []).reduce(
    (total, child) => total + countRunning(child, sessionsByGroup),
    own,
  );
}

function GroupNode(props: NodeProps) {
  const {
    group,
    depth,
    sessionsByGroup,
    activeGroupId,
    dropTarget,
    setDropTarget,
    dropPosition,
    setDropPosition,
    onReorderGroup,
    onSelectGroup,
    onAssignSession,
    onMoveGroup,
    onRenameGroup,
    onDeleteGroup,
    onCreateSessionInGroup,
    onToggleCollapsed,
    renderSession,
  } = props;

  const [renaming, setRenaming] = useState(false);
  const [draftName, setDraftName] = useState(group.name);

  const children = group.children ?? [];
  const own = sessionsByGroup.get(group.id) ?? [];

  // Running is counted through the whole subtree, unlike the session count
  // beside the name, which is deliberately the group's own.
  //
  // The difference is what each answers. "How many sessions are in this group"
  // is about this group. "Is anything working under here" is the question a
  // collapsed parent has to answer, and it would answer it wrongly if a child
  // group held the only running session: the row would look idle while an agent
  // was mid-turn inside it.
  const runningBelow = countRunning(group, sessionsByGroup);
  const isTarget = dropTarget === group.id;
  const showBeforeLine = isTarget && dropPosition === 'before';
  const showNestHighlight = isTarget && dropPosition === 'inside';
  const isActive = activeGroupId === group.id;

  // Nested rows are indented by depth. Tailwind cannot see a computed class, so
  // the padding is inline.
  const indent = { paddingLeft: `${depth * 12}px` };

  return (
    <div>
      <div
        style={indent}
        draggable
        onDragStart={(event) => {
          // The MIME type is the payload kind, so a target can decide whether to
          // accept before it is allowed to read any value.
          event.dataTransfer.setData(GROUP_MIME, group.id);
          event.dataTransfer.effectAllowed = 'move';
        }}
        onDragOver={(event) => {
          if (!hasDraggable(event)) return;
          event.preventDefault();
          event.dataTransfer.dropEffect = 'move';
          setDropTarget(group.id);
          // Only a group drag can reorder; a session has no sibling order here.
          setDropPosition(
            event.dataTransfer.types.includes(GROUP_MIME)
              ? dropPositionFor(event, event.currentTarget)
              : 'inside',
          );
        }}
        onDragLeave={(event) => {
          // Only clear when the pointer actually leaves this row, or moving over a
          // child element would flicker the highlight off.
          if (!event.currentTarget.contains(event.relatedTarget as Node)) {
            setDropTarget(null);
            setDropPosition('inside');
          }
        }}
        onDrop={(event) => {
          event.preventDefault();
          event.stopPropagation();

          // The landing position is recomputed from the drop event itself rather
          // than read from state. Reading state here was wrong twice over: the
          // reset below had not been applied yet, and even without it the value
          // belonged to the previous render, so a drop in the edge zone always
          // took the "inside" branch and reordering could never happen.
          const isGroupDrag = event.dataTransfer.types.includes(GROUP_MIME);
          const landing = isGroupDrag ? dropPositionFor(event, event.currentTarget) : 'inside';

          setDropTarget(null);
          setDropPosition('inside');

          const sessionId = event.dataTransfer.getData(SESSION_MIME);
          if (sessionId) {
            onAssignSession(sessionId, group.id);
            return;
          }
          const draggedGroup = event.dataTransfer.getData(GROUP_MIME);
          // Dropping a group on itself is a no-op rather than an error round trip.
          if (!draggedGroup || draggedGroup === group.id) return;

          if (landing === 'before') {
            // Near the top edge: place it among this group's siblings instead of
            // nesting inside, which is the only way to express reordering.
            onReorderGroup(draggedGroup, group.id);
            return;
          }
          onMoveGroup(draggedGroup, group.id);
        }}
        data-group-id={group.id}
        data-drop-position={isTarget ? dropPosition : undefined}
        className={[
          'group/row relative flex items-center gap-1 rounded-lg px-1.5 py-1 transition-colors',
          showNestHighlight
            ? 'bg-brand-500/20 ring-1 ring-brand-500/50'
            : isActive
              ? 'bg-bg-subtle'
              : 'hover:bg-bg-subtle/60',
          // A line above the row reads as "goes here", distinct from the filled
          // highlight that means "goes inside".
          showBeforeLine ? 'before:absolute before:inset-x-0 before:-top-px before:h-0.5 before:bg-brand-500' : '',
        ].join(' ')}
      >
        <button
          type="button"
          onClick={() => onToggleCollapsed(group.id, !group.collapsed)}
          className={NEUTRAL_ACTION_CLASS}
          aria-label={group.collapsed ? `Expand ${group.name}` : `Collapse ${group.name}`}
          aria-expanded={!group.collapsed}
        >
          <Disclosure open={!group.collapsed} size={12} />
        </button>

        {renaming ? (
          <Input
            autoFocus
            value={draftName}
            inputSize="sm"
            onChange={(event) => setDraftName(event.target.value)}
            onBlur={() => {
              setRenaming(false);
              if (draftName.trim() && draftName !== group.name) onRenameGroup(group.id, draftName.trim());
            }}
            onKeyDown={(event) => {
              if (event.key === 'Enter') {
                setRenaming(false);
                if (draftName.trim()) onRenameGroup(group.id, draftName.trim());
              }
              if (event.key === 'Escape') {
                setDraftName(group.name);
                setRenaming(false);
              }
            }}
            aria-label={`Rename ${group.name}`}
          />
        ) : (
          <button
            type="button"
            // Clicking the name expands, the same as clicking the disclosure. It
            // used to only mark the group "active", which gated whether its
            // sessions rendered, so a click looked like it did nothing and the
            // disclosure looked broken.
            onClick={() => {
              onSelectGroup(group.id);
              onToggleCollapsed(group.id, !group.collapsed);
            }}
            onDoubleClick={() => setRenaming(true)}
            className="min-w-0 max-w-full truncate text-left text-[13px] font-medium text-fg"
            title={`${group.name} — double-click to rename`}
          >
            {group.name}
          </button>
        )}

        {/* The count belongs next to the name it counts, not pushed to the far
            edge by the action buttons. */}
        {/* Running first, because it is the one thing on this row that changes
            on its own. Same chip and same spinner as a project bucket, so the
            shape means "running" everywhere it appears rather than being learned
            twice. */}
        {runningBelow > 0 && (
          <CountChip
            count={runningBelow}
            tone="brand"
            label="running"
            icon={<StateIndicator kind="running" size={10} inheritColor />}
          />
        )}
        {own.length > 0 && <CountChip count={own.length} label="sessions in this group" />}

        {/* Revealed on hover, and on keyboard focus so they are never
            unreachable without a mouse.

            They were visible at 60% before, which is defensible for
            discoverability but competed with the counts on every row of a dense
            tree: two icons per group, repeated down the sidebar, against one
            number that actually changes. Destructive actions in particular do
            not need to advertise themselves. */}
        <span className="ml-auto flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover/row:opacity-100 focus-within:opacity-100">
          <button
            type="button"
            onClick={() => onCreateSessionInGroup(group.id)}
            className={HEADER_ACTION_CLASS}
            aria-label={`New session in ${group.name}`}
            title="New session in this group"
          >
            <TreeIcon name="newSession" size={16} />
          </button>
          <button
            type="button"
            onClick={() => onDeleteGroup(group.id)}
            className={DANGER_ACTION_CLASS}
            aria-label={`Delete ${group.name}`}
            title="Delete this group"
          >
            <TreeIcon name="remove" size={16} />
          </button>
        </span>
      </div>

      {!group.collapsed && (
        <>
          {children.map((child) => (
            <GroupNode {...props} key={child.id} group={child} depth={depth + 1} />
          ))}
          {own.length > 0 && (
            // Marked with the owning group so a caller can find the sessions that
            // belong to it. data-group-id sits on the header row, and these render
            // as its sibling, so there is otherwise no way to tell a group's
            // sessions apart from a project folder's.
            <div
              data-group-sessions={group.id}
              style={{ paddingLeft: `${(depth + 1) * 12}px` }}
              className="space-y-1 py-1"
            >
              {own.map((session) => renderSession(session))}
            </div>
          )}
        </>
      )}
    </div>
  );
}

function NewGroupInput({
  value,
  onChange,
  onSubmit,
  onCancel,
  placeholder,
}: {
  value: string;
  onChange: (value: string) => void;
  onSubmit: () => void;
  onCancel: () => void;
  placeholder: string;
}) {
  return (
    <div className="flex items-center gap-1 px-1.5 py-1">
      <Input
        autoFocus
        inputSize="sm"
        value={value}
        placeholder={placeholder}
        onChange={(event) => onChange(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === 'Enter') onSubmit();
          if (event.key === 'Escape') onCancel();
        }}
        aria-label={placeholder}
      />
      <Button size="sm" onClick={onSubmit} disabled={!value.trim()}>
        Add
      </Button>
      {/* A visible way out.
    
          Escape already cancelled, and Escape is invisible: someone who opens
          this by accident, or changes their mind, had a text box with one
          button that does not apply to an empty name and no apparent way to
          dismiss it. A keystroke nobody is told about is not an exit. */}
      <Button size="sm" variant="ghost" onClick={onCancel}>
        Cancel
      </Button>
    </div>
  );
}
