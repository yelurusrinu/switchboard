import { useEffect, useMemo, useState } from 'react';
import type { ManagerEvent } from '../lib/useEventSocket';
import { ago, doingFrom, type Doing } from '../lib/fleet';
import { FleetView } from './FleetView';
import { SpendSummary } from './CostLine';
import { UIcon } from '@equal-work/ui';
import type { Runtime, SessionSummary } from '../lib/api';
import { StateIndicator, KIND_FOR_STATE } from './StateIndicator';
import { sessionLabel } from './StateBadge';
import { Assurances, Greeting } from './Welcome';
import { ContinueProject } from './StartProject';
import { HomeComposer } from './HomeComposer';

/**
 * What the Manager shows when no session is selected.
 *
 * This was an EmptyState reading "Select a session", centred in a pane that
 * occupies about three quarters of the window. On a 1600px screen that is a
 * very large amount of nothing, and it made the product look like a viewer for
 * one session that happens to have a list beside it.
 *
 * The premise of the Manager is the opposite: many agents at once, most of them
 * unattended, and the question you arrive with is "is anything waiting for me".
 * The sidebar cannot answer that. It is sorted by recency and scoped by the
 * filters, so a session that needs you can sit below the fold behind a filter
 * you set an hour ago. The answer belongs on the landing surface.
 *
 * So the pane leads with the only thing that is ever urgent — agents asking for
 * you — and everything else is deliberately quiet beneath it. When nothing is
 * asking, the section says so rather than disappearing, because "no news" is
 * itself the answer to the question that brought you here.
 *
 * Reads no new data. Every number is derived from the session list App already
 * holds, so this costs one render and no requests.
 */

interface Props {
  sessions: SessionSummary[];
  /**
   * Whether any filter is currently narrowing the list.
   *
   * Not a count of what is hidden: the page total the API returns is computed
   * after filtering, so it is zero exactly when the list is, and could never
   * distinguish "this machine has no agents" from "your filters exclude them
   * all". Those two need different words, and the client's own filter state is
   * the only thing that reliably tells them apart.
   */
  filtered?: boolean;
  loading?: boolean;
  onOpenSession: (sessionId: string) => void;
  /**
   * Start a session from the composer.
   *
   * The only way to start one from this page. There was also an
   * `onNewSession` that opened a dialog; the dialog's first tab was this
   * composer, so it offered a longer route to a control already on screen.
   */
  onCompose: (input: {
    prompt: string;
    runtime: Runtime;
    workingDir: string;
    groupId: string | null;
  }) => void;
  composing?: boolean;
  composeError?: string | null;
  /** Bumped to put the cursor in the message box (New session pressed while already on this page). */
  focusRequest?: number;
  /** The group a new session will be filed into (a group row's "+ session"), shown under the box with a way to drop it. */
  intoGroup?: string;
  onDropGroup?: () => void;
  /** Resume or import a session: a small dialog, reached from the line under the box. */
  onResume?: () => void;
  onImport?: () => void;
  /**
   * Who is looking at this.
   *
   * Only used to address the headline. Optional, because the page has to be
   * right before `me` has answered rather than flashing a name in.
   */
  userName?: string | null;
  /**
   * Whether this account has never had a session.
   *
   * Not derivable here. An empty list means "nothing matched", and the
   * default filter is a three-day window, so someone back from a week away
   * looks identical to someone who has never started anything. App asks the
   * server the unfiltered question and answers it here.
   *
   * Undefined until that answer lands, which is why the welcome waits for
   * `=== true`: guessing would flash the pitch at a returning user.
   */
  firstTime?: boolean;
  /** Live events per session, for what each working agent is doing (A2). */
  eventsBySession?: Record<string, ManagerEvent[]>;
}

/** Why an agent is asking for you, in words rather than a code. */
const REASON_TEXT: Record<string, string> = {
  error: 'hit an error',
  waiting: 'is waiting for you',
  tool_failure: 'had a tool fail',
  no_reply: 'ended without replying',
  completed: 'finished',
  tasks: 'has open tasks for you',
};

function reasonFor(session: SessionSummary): string {
  const reasons = session.attention ?? [];
  // Errors outrank a polite "finished" when a session reports both, because the
  // one that needs a human is the one worth naming.
  for (const key of ['error', 'tool_failure', 'no_reply', 'waiting', 'tasks', 'completed']) {
    if (reasons.includes(key as never)) return REASON_TEXT[key];
  }
  return 'needs you';
}

export function Overview({
  sessions,
  filtered,
  loading,
  onOpenSession,
  onCompose,
  composing,
  composeError,
  focusRequest = 0,
  intoGroup,
  onDropGroup,
  onResume,
  onImport,
  userName,
  firstTime,
  eventsBySession,
}: Props) {
  /*
   * Which door is open, if any.
   *
   * Null is the chooser itself. Kept here rather than in the router because
   * this is a state of the landing pane and not a place: someone who picks
   * "continue" and changes their mind has not navigated anywhere, and should
   * not have to press Back in a browser to say so.
   */
  // 'continue' is the project chooser, reached by a link under the message box. Nothing else hides the box.
  const [door, setDoor] = useState<'continue' | null>(null);

  const groups = useMemo(() => {
    const attention = sessions.filter((s) => (s.attention?.length ?? 0) > 0);
    const running = sessions.filter((s) => s.state === 'RUNNING');
    // "Idle" here means everything that is neither asking nor working, which is
    // the useful complement rather than the literal IDLE state: a completed or
    // disconnected session is equally not-busy from where you are standing.
    const resting = sessions.filter(
      (s) => (s.attention?.length ?? 0) === 0 && s.state !== 'RUNNING',
    );
    return { attention, running, resting };
  }, [sessions]);

  const projects = useMemo(() => {
    const byProject = new Map<string, number>();
    for (const session of sessions) {
      const key = session.project || 'No project';
      byProject.set(key, (byProject.get(key) ?? 0) + 1);
    }
    return [...byProject.entries()].sort((a, b) => b[1] - a[1]).slice(0, 6);
  }, [sessions]);

  /**
   * What this machine is actually holding.
   *
   * Every number here is already in the session list, but nowhere in the app
   * adds them up, so the scale of what the Manager is looking after is
   * invisible until you scroll a sidebar.
   *
   * Token totals are deliberately absent. The harness only reports usage for
   * sessions it currently has open, so summing the list gives 0 on a normal
   * landing, and a headline number that is almost always zero teaches people to
   * ignore the row it sits in. Per-session context lives in the details pane,
   * where it is measured rather than guessed.
   */
  const fleet = useMemo(() => {
    let bytes = 0;
    let largest = 0;
    const models = new Map<string, number>();
    for (const session of sessions) {
      const size = session.transcriptBytes ?? 0;
      bytes += size;
      if (size > largest) largest = size;
      if (session.model) models.set(session.model, (models.get(session.model) ?? 0) + 1);
    }
    return {
      bytes,
      largest,
      models: [...models.entries()].sort((a, b) => b[1] - a[1]),
    };
  }, [sessions]);

  if (loading) {
    // A skeleton rather than a spinner: the shape of what is coming is itself
    // information, and it stops the pane jumping when the data lands.
    return (
      <div className="mx-auto max-w-4xl p-6" aria-busy="true" aria-label="Loading overview">
        <div className="h-7 w-56 animate-pulse rounded-md bg-bg-muted/70" />
        <div className="mt-6 space-y-3">
          {[0, 1, 2].map((row) => (
            <div key={row} className="h-16 animate-pulse rounded-2xl bg-bg-muted/50" />
          ))}
        </div>
      </div>
    );
  }

  const nothingAtAll = sessions.length === 0;

  return (
    <div className="relative h-full overflow-y-auto">
      <div className="mx-auto max-w-4xl px-6 py-8">
        {/*
         * One of three things, never two at once.
         *
         * The doors, a door you have opened, or the dashboard. Earlier drafts
         * showed the composer and the fleet together, which meant the page
         * both asked "what do you want to build" and answered "here are your
         * twelve sessions" in the same breath, and the eye had nowhere to
         * start.
         */}
        {door === 'continue' ? (
          <ContinueProject
            onStart={onCompose}
            onOpenSession={onOpenSession}
            starting={Boolean(composing)}
            error={composeError}
            onBack={() => setDoor(null)}
          />
        ) : (
          <>
            <Greeting name={userName} />

            {/* The message box, on the first page: type what you want and Enter. It runs in the default agent folder (named in
                the box), with no group to choose and no dialog. A different folder is one tap on the folder chip. */}
            <div className="mx-auto mt-6 max-w-2xl" data-testid="home-message-box">
              <HomeComposer
                onCreate={(input) => onCompose({ ...input, groupId: null })}
                creating={Boolean(composing)}
                error={composeError}
                hideGroup
                autoFocus
                focusRequest={focusRequest}
              />
              {intoGroup && (
                <p className="mt-2 text-center text-[12px] text-fg-muted" data-testid="home-into-group">
                  Filed into <span className="font-medium text-fg">{intoGroup}</span>
                  {onDropGroup && (
                    <>
                      {' · '}
                      <button type="button" onClick={onDropGroup} className="underline underline-offset-2 hover:text-fg">
                        don&rsquo;t file it
                      </button>
                    </>
                  )}
                </p>
              )}
              <p className="mt-2 text-center text-[12px] text-fg-subtle">
                <button type="button" onClick={() => setDoor('continue')} className="underline underline-offset-2 hover:text-fg">
                  Continue a project
                </button>
                {onResume && (
                  <>
                    {' · '}
                    <button type="button" onClick={onResume} className="underline underline-offset-2 hover:text-fg">
                      Resume a session
                    </button>
                  </>
                )}
                {onImport && (
                  <>
                    {' · '}
                    <button type="button" onClick={onImport} className="underline underline-offset-2 hover:text-fg">
                      Import one
                    </button>
                  </>
                )}
              </p>
            </div>

            {nothingAtAll ? (
              <div className="mt-6 space-y-4">
                {/* The reassurance goes to the person who has nothing yet,
                    because that is the person deciding whether to build here
                    at all. Someone with twelve sessions behind a filter has
                    already been told by the product itself. */}
                {firstTime === true ? (
                  <Assurances />
                ) : (
                  /* Not shown to a newcomer at all.

                     The default window is three days, so a brand new account
                     is technically "filtered" and this panel greeted a first
                     visit with "Nothing matches the current filters" — a
                     complaint about a control they have not touched, about
                     sessions that do not exist. */
                  <EmptyOverview filtered={Boolean(filtered)} />
                )}
              </div>
            ) : (
              /* The dashboard, under the doors rather than instead of them.

                 This is what the page was before, and it is still the right
                 answer to "is anything waiting for me". It sits below because
                 that question is asked on arrival and answered in one glance,
                 while the doors are what the page is *for*. */
              <div className="mt-8 space-y-6">
                <Header attention={groups.attention.length} running={groups.running.length} />

                <AttentionSection sessions={groups.attention} onOpenSession={onOpenSession} />

                <div className="grid items-start gap-4 md:grid-cols-2">
                  <RunningSection sessions={groups.running} onOpenSession={onOpenSession} eventsBySession={eventsBySession} />
                  <QuietSection
                    sessions={groups.resting}
                    projects={projects}
                    onOpenSession={onOpenSession}
                  />
                </div>

                <FleetSection fleet={fleet} count={sessions.length} projects={projects.length} />
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}

/**
 * The one line that answers "why did I open this".
 *
 * Stated in a sentence rather than as a row of metric tiles. Three numbers in
 * boxes make the reader do the arithmetic of what they mean together; a sentence
 * says it. The count that matters is bold, the rest is context.
 */
/**
 * No "New session" button here any more.
 *
 * It opened a dialog whose first tab was the composer that is already on this
 * page, two inches below. Two controls for one act, and the button was the one
 * that took an extra click to reach the thing you could already see.
 *
 * What the dialog also held was Resume, which is a different act and had no
 * other way in from here. That moved next to the composer, where the choice
 * between "start something" and "go back to something" is actually made.
 */
function Header({
  attention,
  running,
}: {
  attention: number;
  running: number;
}) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-4">
      <div className="min-w-0">
        <h2 className="flex items-center gap-2 text-lg font-semibold tracking-tight text-fg">
          {attention > 0 ? (
            <>
              <UIcon
                name="solar:bell-bing-bold-duotone"
                size={18}
                className="text-warning"
                aria-hidden
              />
              <span>
                <span className="text-warning">
                  {attention} agent{attention === 1 ? '' : 's'}
                </span>{' '}
                need{attention === 1 ? 's' : ''} you
              </span>
            </>
          ) : (
            <>
              {/* The tick carries the reassurance the removed empty strip used
                  to, without spending a second sentence on it. */}
              <UIcon
                name="solar:check-circle-bold-duotone"
                size={18}
                className="text-success"
                aria-hidden
              />
              Nothing needs you
            </>
          )}
        </h2>
        <p className="mt-0.5 text-[13px] text-fg-muted">
          {running > 0
            ? `${running} working right now.`
            : 'No agent is working at the moment.'}
        </p>
        <SpendSummary />
      </div>

    </div>
  );
}

/**
 * The section that justifies the page.
 *
 * Present even when empty. A section that vanishes when there is nothing to
 * report forces the reader to remember whether it exists, and "nothing is
 * asking" is a real answer worth reading, not an absence.
 */
function AttentionSection({
  sessions,
  onOpenSession,
}: {
  sessions: SessionSummary[];
  onOpenSession: (id: string) => void;
}) {
  // Nothing to report renders nothing. The heading above already says "Nothing
  // needs you"; a strip beneath it reading "Nothing is waiting on you" is the
  // same sentence twice, and two ways of saying nothing is worse than one.
  if (sessions.length === 0) return null;

  return (
    <section aria-labelledby="overview-attention" className="card overflow-hidden">
      {/* The one elevated surface on the page. Card shadow is a scarce
          resource: if every section floats, nothing does, and the eye has no
          idea where to land. */}
      <h3
        id="overview-attention"
        className="flex items-center gap-2 border-b border-border/60 px-4 py-2.5 text-[13px] font-semibold text-fg"
      >
        <UIcon name="solar:bell-bing-bold-duotone" size={16} className="text-warning" />
        Needs you
        <span className="ml-auto text-[12px] font-normal text-fg-muted">{sessions.length}</span>
      </h3>

      <ul className="divide-y divide-border/50">
        {sessions.map((session) => (
          <li key={session.sessionId}>
            <button
              type="button"
              onClick={() => onOpenSession(session.sessionId)}
              className="flex w-full items-center gap-3 px-4 py-2.5 text-left transition-colors hover:bg-bg-muted/50"
            >
              <StateIndicator kind={KIND_FOR_STATE[session.state]} size={14} />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[13px] font-medium text-fg">
                  {sessionLabel(session)}
                </span>
                <span className="block truncate text-[12px] text-fg-muted">
                  {session.project ? `${session.project} · ` : ''}
                  {reasonFor(session)}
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
    </section>
  );
}

/** What is working right now, so a long wait is visibly a wait and not a hang. */
function RunningSection({
  sessions,
  onOpenSession,
  eventsBySession,
}: {
  sessions: SessionSummary[];
  onOpenSession: (id: string) => void;
  eventsBySession?: Record<string, ManagerEvent[]>;
}) {
  // Ticks the "for 3m" labels while anything is working.
  const [, setTick] = useState(0);
  const [fleetOpen, setFleetOpen] = useState(false);
  useEffect(() => {
    if (!sessions.length) return;
    const t = window.setInterval(() => setTick((n) => n + 1), 5_000);
    return () => window.clearInterval(t);
  }, [sessions.length]);
  return (
    /* `.card`, not a hand-rolled border.

       These three panels drew their own `rounded-2xl border bg-bg-subtle/30`,
       which looked close to the library card beside them and had no shadow at
       all, so the dashboard read as one flat sheet with lines ruled across it
       while "Needs you" sat above the surface. The token shadow is what makes a
       card a card; matching the border by hand and omitting the shadow is how
       that difference goes unnoticed. */
    <section aria-labelledby="overview-running" className="card p-4">
      <h3
        id="overview-running"
        className="flex items-center gap-2 text-[13px] font-semibold text-fg"
      >
        <UIcon name="solar:play-circle-bold-duotone" size={16} className="text-brand-300" />
        Working
        <span className="ml-auto text-[12px] font-normal text-fg-muted">{sessions.length}</span>
        {sessions.length > 0 && (
          <button
            type="button"
            onClick={() => setFleetOpen(true)}
            className="rounded px-1.5 py-0.5 text-[11.5px] font-normal text-brand-300 hover:bg-brand-500/10"
            data-testid="open-fleet"
            title="Every working agent side by side: what it was asked, its last steps, what it said"
          >
            See all
          </button>
        )}
      </h3>
      {fleetOpen && <FleetView sessions={sessions} onOpenSession={onOpenSession} onClose={() => setFleetOpen(false)} />}

      {sessions.length === 0 ? (
        <p className="mt-2 text-[13px] text-fg-muted">No agent is working.</p>
      ) : (
        <ul className="mt-2 space-y-0.5">
          {sessions.slice(0, 8).map((session) => (
            <li key={session.sessionId}>
              <button
                type="button"
                onClick={() => onOpenSession(session.sessionId)}
                className="flex w-full items-center gap-2 rounded-md px-1.5 py-1 text-left transition-colors hover:bg-bg-muted/60"
              >
                <StateIndicator kind="running" size={13} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] text-fg">{sessionLabel(session)}</span>
                  <DoingLine session={session} doing={doingFrom(eventsBySession?.[session.sessionId] ?? [])} />
                </span>
              </button>
            </li>
          ))}
          {sessions.length > 8 && (
            <li className="px-1.5 pt-1 text-[12px] text-fg-subtle">
              and {sessions.length - 8} more
            </li>
          )}
        </ul>
      )}
    </section>
  );
}

/** Everything else, summarised rather than listed: the sidebar already lists it. */
function QuietSection({
  sessions,
  projects,
  onOpenSession,
}: {
  sessions: SessionSummary[];
  projects: [string, number][];
  onOpenSession: (id: string) => void;
}) {
  /*
   * Three, not eight.
   *
   * "Recent" is a shortcut back to what you were just doing, and that is a
   * handful at most. Eight rows made a second session list beside the sidebar's
   * own, competing with it and winning nothing: the sidebar can be searched,
   * filtered and grouped, and this cannot. The count in the heading still says
   * how many there are in total.
   */
  const recent = sessions.slice(0, 3);

  return (
    <section aria-labelledby="overview-quiet" className="card p-4">
      <h3 id="overview-quiet" className="flex items-center gap-2 text-[13px] font-semibold text-fg">
        <UIcon name="solar:history-bold-duotone" size={16} className="text-fg-subtle" />
        Recent
        <span className="ml-auto text-[12px] font-normal text-fg-muted">{sessions.length}</span>
      </h3>

      {recent.length === 0 ? (
        <p className="mt-2 text-[13px] text-fg-muted">Nothing else here.</p>
      ) : (
        <ul className="mt-2 space-y-0.5">
          {recent.map((session) => (
            <li key={session.sessionId}>
              <button
                type="button"
                onClick={() => onOpenSession(session.sessionId)}
                className="flex w-full items-center gap-2 rounded-md px-1.5 py-1 text-left transition-colors hover:bg-bg-muted/60"
              >
                <StateIndicator kind={KIND_FOR_STATE[session.state]} size={13} />
                <span className="min-w-0 flex-1 truncate text-[13px] text-fg">
                  {sessionLabel(session)}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}

      {projects.length > 1 && (
        <p className="mt-3 border-t border-border/50 pt-2 text-[12px] text-fg-subtle">
          {projects.length} projects · {projects[0][0]} has the most
        </p>
      )}
    </section>
  );
}

/**
 * No sessions at all.
 *
 * Two very different situations reach here and they need different words: a
 * genuinely empty machine, and a filter that happens to exclude everything. The
 * second is much more common and much more confusing, so it is named.
 */
function EmptyOverview({ filtered }: { filtered: boolean }) {
  return (
    <div className="mt-6 rounded-2xl border border-dashed border-border px-6 py-10 text-center">
      <UIcon
        name="solar:programming-bold-duotone"
        size={28}
        className="mx-auto text-fg-subtle"
        aria-hidden
      />
      <p className="mt-3 text-[14px] font-medium text-fg">
        {filtered ? 'Nothing matches the current filters' : 'No agents yet'}
      </p>
      <p className="mx-auto mt-1 max-w-sm text-[13px] text-fg-muted">
        {filtered
          ? 'Widen the time range or status filter on the left to see the sessions that are hidden.'
          : 'Start one and it will appear here. Sessions are private to whoever created them, so you see your own and anything shared with you.'}
      </p>
      {/* No button. The composer is directly above this panel, so a control
          here would point at something already on screen and in view. */}
    </div>
  );
}

/**
 * The totals, stated once at the bottom.
 *
 * Deliberately the quietest thing on the page and deliberately last: it is
 * context, not a call to action, and a row of big numbers at the top would
 * compete with the one line that actually matters. Everything here is summed
 * from the list already in hand.
 */
function FleetSection({
  fleet,
  count,
  projects,
}: {
  fleet: { bytes: number; largest: number; models: [string, number][] };
  count: number;
  projects: number;
}) {
  return (
    <section aria-labelledby="overview-fleet" className="card p-4">
      <h3
        id="overview-fleet"
        className="flex items-center gap-2 text-[13px] font-semibold text-fg"
      >
        <UIcon name="solar:chart-square-bold-duotone" size={16} className="text-fg-subtle" />
        Across all agents
      </h3>

      <dl className="mt-3 grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-4">
        <Stat label="Sessions" value={String(count)} />
        <Stat label={projects === 1 ? 'Project' : 'Projects'} value={String(projects)} />
        <Stat label="Transcript" value={formatBytes(fleet.bytes)} />
        <Stat label="Largest" value={formatBytes(fleet.largest)} />
      </dl>

      {fleet.models.length > 0 && (
        <p className="mt-3 border-t border-border/50 pt-2 text-[12px] text-fg-subtle">
          {fleet.models.map(([model, n], index) => (
            <span key={model}>
              {index > 0 && ' · '}
              {model} <span className="text-fg-muted">{n}</span>
            </span>
          ))}
        </p>
      )}
    </section>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-[12px] text-fg-subtle">{label}</dt>
      <dd className="mt-0.5 text-[15px] font-semibold tabular-nums text-fg">{value}</dd>
    </div>
  );
}

/** Bytes at one decimal, which is as much precision as a glance can use. */
function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`;
}

/**
 * One quiet line under a working agent: what it is doing now and for how
 * long, and what it last finished. Words only where there is evidence: a
 * session whose events this window has not seen shows its listed activity,
 * or nothing.
 */
function DoingLine({ session, doing }: { session: SessionSummary; doing: Doing | null }) {
  const now = Date.now();
  const parts: string[] = [];
  if (doing?.tool) parts.push(`${doing.tool}${doing.toolSince ? ` for ${ago(doing.toolSince, now)}` : ''}`);
  else if (doing?.writing) parts.push('writing');
  else if (session.currentActivity) parts.push(session.currentActivity);
  if (doing?.lastTool && doing.lastTool !== doing.tool) parts.push(`last: ${doing.lastTool}${doing.lastFailed ? ' (failed)' : ''}`);
  if (doing?.tools) parts.push(`${doing.tools} tool${doing.tools === 1 ? '' : 's'}`);
  if (doing?.turnSince) parts.push(`turn ${ago(doing.turnSince, now)}`);
  if (!parts.length) return null;
  return (
    <span className="block truncate text-[11.5px] text-fg-subtle" data-testid="doing-line">
      {parts.join(' · ')}
    </span>
  );
}
