import { ApprovalsTray } from './components/ApprovalsTray';
import { OutboxNoteBar } from './components/OutboxNote';
import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Button, CommandPalette, ConfirmDialog, EmptyState, InlineBanner, Input, Modal, Spinner, Tooltip, UIcon, ColorIcon, Dock, DockSeparator, DockSlot } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, ApiError, onAuthLost, resetAuthLost, tokenStore, type Group, type Runtime, type SessionSummary } from './lib/api';
import { useEventSocket, type ManagerEvent } from './lib/useEventSocket';
import { SessionEventsProvider } from './lib/sessionEvents';
import { maybeAskWhy } from './lib/petWhy';
import { refreshOnInboxChange } from './lib/inboxEvents';
import { useSessionHistory, useSessionRoute } from './lib/useSessionRoute';
import { currentPermission, notificationsEnabled, notificationsSupported, notifyForEvents, requestPermission, setNotificationsEnabled } from './lib/notifications';
import workManagerLogo from './assets/work-manager-logo.png';
import { SessionDetail } from './components/SessionDetail';
import { SessionDrawer } from './components/SessionDrawer';
import { SessionList, SessionRow } from './components/SessionList';
import { sessionLabel } from './components/StateBadge';
import { GroupTree, SESSION_MIME, GROUP_MIME } from './components/GroupTree';
import { useDragAutoScroll } from './lib/dragScroll';
import { Overview } from './components/Overview';
import { SignIn } from './components/SignIn';
import { SharedDocView } from './components/Docs';
import { Connect } from './components/Connect';
import { detectShell, needsServerAddress } from './lib/server';
import { useIsCompact } from './lib/useIsCompact';
import { requestMeeting } from './components/Meetings';
import { installAssistantBridge, openPetChat, petAssistant } from './lib/petBridge';
import { ProfileMenu } from './components/ProfileMenu';
import { AreaPage, AreaRail, preferencesSections, librarySections, pickSection, type AreaSection } from './components/Areas';
import { useArea, type Area } from './lib/useArea';
import { useTabs } from './lib/useTabs';
import { HOME as HOME_TAB, isLoopKey, loopIdOfKey, loopTabKey, pageTabKey, parseTabKey } from './lib/tabs';
import { SessionPage } from './components/SessionPage';
import { TabStrip } from './components/TabStrip';
import { TasksPage, TasksRail, useAllTasks, type TaskScope } from './components/Tasks';
import { Onboarding } from './onboarding/Onboarding';
import { TalkPage, VoiceRail, type VoiceTab } from './talk/TalkPage';
import { useInboxSimple } from './lib/inboxSimple';
import { INBOX_GUIDE_EVENT } from './components/InboxGuide';
import { LIBRARY_ADVANCED } from './components/Areas';
import { InboxNotifier, InboxPage, InboxRail, useInbox, useInboxCounts, type InboxFilter } from './components/Inbox';
import { BackgroundRecorder } from './components/BackgroundRecorder';
import { RecordingHost } from './lib/liveRecording';
import { Assistant } from './components/Assistant';
import { PhoneTabBar } from './components/PhoneTabBar';
import { PhoneBackProvider } from './lib/phoneBack';
import { viewFor } from './lib/inboxView';
import { PairPhone } from './components/PairPhone';
import { KeyboardMap } from './components/KeyboardMap';
import { useAssistantProvider } from './lib/assistant';
import { JcodeSetup } from './components/JcodeSetup';
import { retryDelayWhileServerStarts, retryWhileServerStarts } from './lib/serverWait';
import { FirstRunWelcome } from './components/FirstRunWelcome';
import { useTheme } from './lib/theme';
import { NotificationsPanel } from './components/NotificationsPanel';
import { ResumeSessionPicker } from './components/ResumeSessionPicker';
import { ImportSession } from './components/ImportSession';
import { SidebarFilters } from './components/SidebarFilters';
import { SessionListHeader } from './components/SessionListHeader';
import { UpdateBanner } from './components/UpdateBanner';
import { DictationSetupBanner, FnKeyBanner } from './components/DictationSetup';
import { NativeUpdater } from './components/NativeUpdater';
import { PhoneUpdater } from './components/PhoneUpdater';
import { ShareDialog } from './components/ShareDialog';
import { LoopDetail, NewLoopModal } from './components/Loops';
import { LoopsPanel } from './components/LoopsPanel';
import { FindBar } from './components/FindBar';

/*
 * The filters the command palette offers by name.
 *
 * The sidebar shows three of these as tabs: All, Active, Other. The rest stay
 * here because the palette can afford words where a 320px row cannot, and
 * someone who wants exactly the errored sessions should not have to open
 * Active and read past the running ones.
 *
 * Every key here is understood by MatchesStatus on the server, which is the
 * one place that decides what a status means.
 */
const QUICK_FILTERS = [
  { key: 'ALL', label: 'All' },
  { key: 'ACTIVE', label: 'Running or needs attention' },
  { key: 'OTHER', label: 'Settled' },
  { key: 'RUNNING', label: 'Running' },
  { key: 'ATTENTION', label: 'Needs attention' },
  { key: 'IDLE', label: 'Idle' },
  { key: 'ERROR', label: 'Errors' },
] as const;

/**
 * Recency windows.
 *
 * jcode never forgets a session: this machine had 575, of which 503 held under 2KB
 * and were artifacts of tooling that attached without exchanging a turn.
 *
 * The sidebar used to default to 3 days because of that volume. It now defaults
 * to all time: a narrow window does not tidy the list so much as hide work, and
 * a session that has simply vanished is a worse problem than a long list. The
 * windows remain here for when someone wants to narrow it deliberately.
 */
const RECENCY_WINDOWS = [
  { key: 24, label: 'Today' },
  { key: 72, label: '3 days' },
  { key: 24 * 14, label: '2 weeks' },
  { key: 0, label: 'All time' },
] as const;

/**
 * How many more sessions each step of the pager shows.
 *
 * Shared with the list's own "load more", so the two controls move by the same
 * amount and cannot disagree about where the page ends.
 */
const PAGE_STEP = 50;

/**
 * Draft key for the new-session prompt.
 *
 * Not a session id, because the point is that no session exists yet. One key
 * for the dialog as a whole: opening it from a group row is the same act as
 * opening it from the header, and a half-written prompt should be there either
 * way.
 */
const NEW_SESSION_DRAFT = 'new-session';

/** How many live events to retain per session before dropping the oldest. */
const EVENT_WINDOW = 400;

export function App() {
  // Three gates, in the order the questions actually arise: which Manager, then
  // who you are, then the app. The address comes first because an unreachable
  // Manager would otherwise present as a failed sign-in, and the obvious
  // response to that is to doubt the password rather than the network.
  //
  // needsServerAddress() is false in a browser and on the desktop, so both skip
  // straight to sign-in and neither is shown a question it already knows the
  // answer to.
  const [connected, setConnected] = useState(() => !needsServerAddress());
  const [authed, setAuthed] = useState(() => Boolean(tokenStore.get()));
  const queryClient = useQueryClient();

  /**
   * The server can reject a token while the tab is open.
   *
   * A recreated database, a deleted account, or a release that changes how
   * tokens are stored all leave a token that no longer authenticates. The app
   * used to sit there: every query failed with "The token is not valid.", the
   * socket reconnected forever, and the shell offered a Retry that could not
   * work. Getting back in meant clearing localStorage by hand.
   *
   * `request` clears the token and announces it. All that is left here is to
   * show the sign-in screen and drop the cache, so the next person does not
   * see the previous one's sessions behind the form.
   */
  useEffect(
    () =>
      onAuthLost(() => {
        queryClient.clear();
        setAuthed(false);
      }),
    [queryClient],
  );

  if (!connected) return <Connect onConnected={() => setConnected(true)} />;
  if (!authed) return <PhoneGate onSignIn={() => setAuthed(true)} />;
  return (
    <SharedDocGate>
      <Gate onSignOut={() => setAuthed(false)} />
    </SharedDocGate>
  );
}

/**
 * A link to a shared doc (/?doc=<token>) shows that doc, read only, instead of the app, once you are signed
 * in. Closing it takes the token off the address and shows the app.
 */
function SharedDocGate({ children }: { children: ReactNode }) {
  const [token, setToken] = useState(() => new URLSearchParams(window.location.search).get('doc') ?? '');
  if (!token) return <>{children}</>;
  return (
    <SharedDocView
      token={token}
      onClose={() => {
        const url = new URL(window.location.href);
        url.searchParams.delete('doc');
        window.history.replaceState(null, '', url.pathname + (url.search || '') + url.hash);
        setToken('');
      }}
    />
  );
}

/**
 * Sign in, unless this Manager does not want a password.
 *
 * The desktop app runs the server itself, on loopback, for the person at the
 * machine. A password there guards nothing they could not already take, so the
 * server says so and this skips straight through.
 *
 * The wait matters as much as the answer. Rendering the form while the question
 * is still in flight would flash a sign-in screen at every desktop user on
 * every launch, which is precisely the thing being removed. A blank moment is
 * the honest state: the app does not yet know what to ask for.
 */
function AuthGate({ onReady }: { onReady: () => void }) {
  /**
   * Its own cache key, not `['bootstrap']`.
   *
   * SignIn reads the same endpoint under that key with `gcTime: 0` and
   * `refetchOnMount: 'always'`, deliberately, so signing out cannot show a
   * cached "not initialized" and offer to create a second first-administrator.
   * Sharing the key made this query's settings fight those: SignIn mounted onto
   * this one's cached error and rendered nothing, so a dead backend left the
   * whole app blank instead of explaining itself.
   *
   * Two questions that happen to hit one endpoint are still two questions.
   */
  const status = useQuery({
    queryKey: ['bootstrap', 'local-trust'],
    queryFn: api.bootstrapStatus,
    // Whether this machine wants a password does not change while the app is
    // open, and a retry storm behind a blank screen is the worst failure here.
    staleTime: Infinity,
    gcTime: 0,
    // Not at all, except in the Windows app, where the server is still starting for the first few seconds.
    retry: (count: number) => retryWhileServerStarts(count, 0),
    retryDelay: retryDelayWhileServerStarts,
  });

  const localTrust = status.data?.localTrust === true;

  useEffect(() => {
    if (localTrust) {
      // Re-arm the one-shot guard, exactly as a real sign-in does, so a later
      // failure in this same tab is noticed rather than swallowed.
      resetAuthLost();
      onReady();
    }
  }, [localTrust, onReady]);

  /**
   * Nothing while the answer is in flight, or while stepping through a
   * local-trust server.
   *
   * A spinner would be worse than blank: this resolves in milliseconds against
   * a server on the same machine, and a spinner that appears and vanishes reads
   * as a fault.
   *
   * Deliberately not `isLoading` alone. A backend that is down never answers,
   * and blocking on it left the whole app blank with no way forward: SignIn
   * already explains an unreachable Manager and offers a retry, so a failed
   * question falls through to it rather than being swallowed here. Failing
   * closed is also the safer direction: a Manager that cannot say it is local
   * is not one to trust without a password.
   */
  if (status.isPending && !status.isError) {
    // Only ever shown while the Windows app waits for its own server (see serverWait.ts).
    return status.failureCount > 0 ? (
      <div className="flex h-screen items-center justify-center bg-bg">
        <Spinner size="md" label="Starting Switchboard" />
      </div>
    ) : null;
  }
  if (localTrust) return null;

  return (
    <SignIn
      onReady={() => {
        resetAuthLost();
        onReady();
      }}
    />
  );
}

/**
 * A phone reaching the Mac through phone access (devices.go): the address
 * answers /devices/me. Unpaired, it shows Pair this phone; paired, it is in.
 * Anywhere else (the Mac, a browser on a server) the usual sign-in follows.
 */
function PhoneGate({ onSignIn }: { onSignIn: () => void }) {
  const me = useQuery({
    queryKey: ['devices-me'],
    queryFn: api.deviceMe,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
  const paired = me.data?.phone && me.data.paired;
  useEffect(() => {
    if (paired) onSignIn();
  }, [paired, onSignIn]);
  if (me.isPending || paired) return null;
  if (me.data?.phone) return <PairPhone onPaired={onSignIn} />;
  return <AuthGate onReady={onSignIn} />;
}

/** Skip the first-run jcode setup screen until something actually changes. */
const ONBOARDING_SKIP_KEY = 'jcode-manager.onboarding-skipped';

/**
 * The fourth gate: jcode itself.
 *
 * Signing in to the Manager and jcode being ready to run a session are
 * unrelated facts — the Manager's own accounts exist whether or not jcode is
 * even installed on the machine underneath. An administrator (the only role
 * that can act on either problem — see `PermManageServer`) is walked through
 * fixing it before landing in the app; anyone else just gets a banner inside
 * the app pointing at one, because nothing here is theirs to fix.
 *
 * A missing jcode always blocks: no session can ever work, so there is
 * nothing productive to skip to. A jcode with no provider signed in is a
 * lesser problem — the app is otherwise usable, sessions just can't run yet
 * — so that step alone offers "Skip for now", remembered per browser.
 */
function Gate({ onSignOut }: { onSignOut: () => void }) {
  // A phone is a window onto the Mac: jcode runs there, is set up there, and
  // is not this device's to check or install. Straight into the app.
  if (detectShell() === 'android') return <Manager onSignOut={onSignOut} />;
  return <JcodeGate onSignOut={onSignOut} />;
}

function JcodeGate({ onSignOut }: { onSignOut: () => void }) {
  const me = useQuery({
    queryKey: ['me'],
    queryFn: api.me,
    staleTime: 300_000,
  });
  const status = useQuery({
    queryKey: ['jcode-status'],
    queryFn: api.jcodeStatus,
    staleTime: 15_000,
  });
  const auth = useQuery({
    queryKey: ['jcode-auth'],
    queryFn: api.jcodeAuth,
    enabled: status.data?.installed === true,
    staleTime: 15_000,
  });
  const claudeCode = useQuery({ queryKey: ['claude', 'status'], queryFn: api.claudeStatus, staleTime: 5 * 60 * 1000, retry: false });
  const [skipped, setSkipped] = useState(() => {
    try {
      return window.localStorage.getItem(ONBOARDING_SKIP_KEY) === '1';
    } catch {
      return false;
    }
  });
  // jcode not on this machine: install it straight away, quietly (the same
  // installer the setup page's button runs). Only a failure shows the page.
  const queryClient = useQueryClient();
  const [silentInstall, setSilentInstall] = useState<'idle' | 'running' | 'failed'>('idle');
  const [slowInstall, setSlowInstall] = useState(false);
  const canInstall = (me.data?.role === 'super_admin' || me.data?.role === 'admin') && status.data?.installed === false;
  useEffect(() => {
    if (!canInstall || silentInstall !== 'idle') return;
    setSilentInstall('running');
    api
      .installRuntime('jcode')
      .then((r) => {
        if (!r.installed) return setSilentInstall('failed');
        void queryClient.invalidateQueries({ queryKey: ['jcode-status'] });
      })
      .catch(() => setSilentInstall('failed'));
  }, [canInstall, silentInstall, queryClient]);

  // The first screen must never be a dead end: while it waits it also asks the server again every few seconds (so an
  // install that finished, or a jcode that was already there, moves on at once), says so after 90 s, and after four
  // minutes hands over to the setup page with its log instead of waiting for ever.
  useEffect(() => {
    if (silentInstall !== 'running') return;
    const poll = window.setInterval(() => void status.refetch(), 4000);
    const slow = window.setTimeout(() => setSlowInstall(true), 90_000);
    const giveUp = window.setTimeout(() => setSilentInstall('failed'), 240_000);
    return () => (window.clearInterval(poll), window.clearTimeout(slow), window.clearTimeout(giveUp));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [silentInstall]);

  if (me.isLoading || status.isLoading) {
    // Also transparent: a solid panel here would flash over the backdrop for
    // the moment before the app decides which screen to show.
    return (
      <div className="flex h-screen items-center justify-center">
        <Spinner size="md" label="Checking jcode" />
      </div>
    );
  }

  /**
   * Two roles, two questions.
   *
   * `isAdmin` gates people and teams. `isSuperAdmin` gates the machine —
   * installing runtimes, holding provider keys — and seeing sessions that are
   * not yours. A super admin is also an admin, or the owner would lose access
   * to account management by being promoted.
   */
  const isSuperAdmin = me.data?.role === 'super_admin';
  const isAdmin = isSuperAdmin || me.data?.role === 'admin';
  const mustSetUp = isAdmin && status.data?.installed === false;
  // Waits for `auth` to have answered at least once, so a jcode that just
  // became reachable is not shown as "no provider" for the one tick before
  // its own query has had a chance to run.
  const shouldSetUp = isAdmin && status.data?.installed === true && auth.data && !auth.data.anyAvailable && !claudeCode.data?.available && !skipped;

  // jcode missing: installed quietly, with nothing to read or press. The
  // checklist below only appears if that fails (no network, no curl).
  if (mustSetUp && silentInstall !== 'failed') {
    return <FirstRunWelcome slow={slowInstall} onRetry={() => (setSlowInstall(false), setSilentInstall('idle'))} />;
  }

  if (mustSetUp || shouldSetUp) {
    // No `bg-bg`, for the same reason as the main shell below: it would paint
    // an opaque colour over the fixed backdrop layer, and this is the first
    // screen a new install shows. The card inside paints its own surface, so
    // the artwork only shows in the gaps around it.
    return (
      <div className="flex h-screen items-center justify-center overflow-y-auto p-6">
        <div className="w-full max-w-2xl space-y-5 py-10">
          <div>
            <p className="text-xs font-medium uppercase tracking-wide text-fg-subtle">Switchboard</p>
            <h1 className="mt-1 text-xl font-semibold text-fg">Set up jcode</h1>
            <p className="mt-1 text-sm text-fg-muted">This is a one-time step on this machine, not a per-account setting.</p>
          </div>
          <div className="card p-5">
            <JcodeSetup />
          </div>
          <div className="flex items-center justify-between">
            {mustSetUp ? (
              <span />
            ) : (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  try {
                    window.localStorage.setItem(ONBOARDING_SKIP_KEY, '1');
                  } catch {
                    /* private browsing: the skip simply will not persist */
                  }
                  setSkipped(true);
                }}
              >
                Skip for now
              </Button>
            )}
            <Button
              size="sm"
              onClick={() => {
                void status.refetch();
                void auth.refetch();
              }}
            >
              Continue to Switchboard
            </Button>
          </div>
        </div>
      </div>
    );
  }

  return <Manager onSignOut={onSignOut} />;
}

function Manager({ onSignOut }: { onSignOut: () => void }) {
  const queryClient = useQueryClient();
  const [filter, setFilter] = useState<string>('ALL');
  // Default to all time.
  //
  // A recent window hides work rather than tidying it: a session someone
  // returns to after a week is simply missing, with a filter they may not
  // notice as the reason. Being unable to find a session you know exists is
  // a worse first impression than a longer list, and the list is already
  // paged, grouped and searchable for the volume case.
  const [sinceHours, setSinceHours] = useState<number>(0);
  /**
   * Show only the sessions this account created.
   *
   * Off by default, deliberately. This is a filter and not a boundary: every
   * session belongs to one bridge running as one unix user, so hiding a
   * colleague's row does not stop anyone opening it. Defaulting it on would
   * make the product feel isolated when it is not. See docs/ADR/011.
   *
   * Remembered, because it is a working preference rather than a one-off: a
   * person who wants their own list wants it on every visit.
   */
  // Empty shells are hidden by default; this reveals them for anyone auditing.
  const [showEmpty, setShowEmpty] = useState(false);
  // Archived sessions are hidden by default. Without a way to show them, the
  // Restore action on an archived row could never be reached.
  const [showArchived, setShowArchived] = useState(false);
  // Session being renamed or archived from a sidebar row, and the draft title.
  const [renameTarget, setRenameTarget] = useState<SessionSummary | null>(null);
  const [renameDraft, setRenameDraft] = useState('');
  const [archiveTarget, setArchiveTarget] = useState<SessionSummary | null>(null);
  // The session whose sharing dialog is open, from a sidebar row.
  const [shareTarget, setShareTarget] = useState<SessionSummary | null>(null);
  // A group's sessions are only unfiled, not deleted, but the group itself
  // and its place in the tree are gone for good: the one destructive step in
  // an otherwise reversible feature, and the one row-level action here that
  // had no confirmation at all before this.
  const [deleteGroupTarget, setDeleteGroupTarget] = useState<Group | null>(null);
  const [sessionActionError, setSessionActionError] = useState<string | null>(null);
  // The selection lives in the URL, so a refresh reopens the same session and a
  // link to one can be shared.
  // The URL names a tab: a session, or one of its pages (`<id>::changes`,
  // ROADMAP T3). `selectedId` is always the session, `selectedPage` the page.
  const [selectedKey, setSelectedRouteId] = useSessionRoute();
  const { sessionId: parsedSelectedId, page: selectedPage } = selectedKey ? parseTabKey(selectedKey) : { sessionId: null, page: null };
  const selectedId: string | null = parsedSelectedId;
  /**
   * Opening a session always shows the Sessions area.
   *
   * Sessions are opened from many places (the palette, a notification, the
   * Home cards, a toast), and each of those must bring Sessions forward even
   * when the Toolkit or Admin is showing. Routing every selection through here
   * is what guarantees it, instead of teaching each caller about areas.
   */
  const showSessionsRef = useRef<() => void>(() => {});
  const setSelectedId = useCallback(
    (id: string | null) => {
      setSelectedRouteId(id);
      showSessionsRef.current();
    },
    [setSelectedRouteId],
  );
  // Tabs in Sessions (ROADMAP T1), following the URL's selected session.
  const tabsApi = useTabs(selectedKey, setSelectedId);
  const tabsApiRef = useRef(tabsApi);
  tabsApiRef.current = tabsApi;
  // Browsing shows the folder arrangement, which is only meaningful if most
  // sessions are present: a 50-row page hid entire folders behind "load more".
  // Buckets render collapsed, so the cost is one row per folder, not per session.
  const [limit, setLimit] = useState(200);

  /**
   * The tree's "start a new top-level group", borrowed by the header above it.
   *
   * A ref rather than lifted state: the name input, its validation and where
   * the new group lands are all the tree's business, and only the "begin" is
   * needed up here. Lifting the whole flow would put a second copy of the form
   * in a component that does not know the tree's shape.
   */
  const beginAddGroup = useRef<(() => void) | null>(null);

  // The dialog is only for Resume and Import now. Starting a session is the message box on the first page (no popup).
  const [showCreate, setShowCreate] = useState<null | 'resume' | 'import'>(null);
  // Bumped to put the cursor in the message box (New session pressed while already on the first page).
  const [homeBoxFocus, setHomeBoxFocus] = useState(0);
  const [showNewLoop, setShowNewLoop] = useState(false);
  // The left panel scrolls itself while a session or group is dragged near its top or bottom edge, so a group that is
  // off screen can be reached without dropping and scrolling.
  const listScroll = useDragAutoScroll<HTMLDivElement>([SESSION_MIME, GROUP_MIME]);
  // Preferences is an area (left panel and page, like the Toolkit). Anything that wants to open it, a section or not, goes here.
  // detail.section opens one section (the Inbox's "Connect Freshdesk" asks for 'connectors').
  const openPreferencesRef = useRef<(section?: string) => void>(() => {});
  useEffect(() => {
    const open = (e: Event) => {
      const section = (e as CustomEvent<{ section?: string } | undefined>).detail?.section;
      openPreferencesRef.current(section);
    };
    window.addEventListener('wm-open-preferences', open);
    return () => window.removeEventListener('wm-open-preferences', open);
  }, []);
  const [theme, setTheme] = useTheme();
  // When the new-session dialog was opened from a group's row, the created session
  // is filed into that group instead of landing loose in "By project".
  const [createInGroup, setCreateInGroup] = useState<string | null>(null);
  const [rehydrateKey, setRehydrateKey] = useState(0);
  const [composerFocusRequest, setComposerFocusRequest] = useState(0);
  // Which group's sessions are expanded inline. null means the ungrouped list.
  const [activeGroupId, setActiveGroupId] = useState<string | null>(null);
  const [groupError, setGroupError] = useState<string | null>(null);
  // ⌘K opens the palette: jumping between sessions by name beats scanning a tree
  // of hundreds of rows.
  const [paletteOpen, setPaletteOpen] = useState(false);
  // The left pane folded away: only its top row (traffic lights, back and
  // forward, this toggle, search, bell, avatar) stays. Remembered. ⌘\.
  const [railCollapsed, setRailCollapsedState] = useState(() => localStorage.getItem('dispatch.rail-collapsed') === '1');
  const setRailCollapsed = (v: boolean | ((c: boolean) => boolean)) =>
    setRailCollapsedState((cur) => {
      const next = typeof v === 'function' ? v(cur) : v;
      localStorage.setItem('dispatch.rail-collapsed', next ? '1' : '0');
      return next;
    });
  // Where the floating top row ends when folded, so the page's first header
  // starts right of it (see `.rail-collapsed [data-rail-clear]`).
  useLayoutEffect(() => {
    const row = document.querySelector('aside [data-titlebar]') as HTMLElement | null;
    const root = document.documentElement;
    if (!railCollapsed || !row) return void root.style.removeProperty('--rail-row-w');
    const set = () => root.style.setProperty('--rail-row-w', `${Math.ceil(row.getBoundingClientRect().width)}px`);
    set();
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(set) : null;
    ro?.observe(row);
    return () => ro?.disconnect();
  }, [railCollapsed]);
  // Notifications are opt-in and off until the user turns them on, so the first
  // load never fires a permission prompt with no context.
  const [notifyOn, setNotifyOn] = useState(() => notificationsSupported() && notificationsEnabled() && currentPermission() === 'granted');
  const [notifyError, setNotifyError] = useState<string | null>(null);
  const [notificationsOpen, setNotificationsOpen] = useState(false);
  // The bell, so the portalled panel can be positioned under it.
  const bellRef = useRef<HTMLSpanElement>(null);

  // The event handler is created once, so the data it needs is read through refs
  // rather than captured. Without this a banner would name whatever session was
  // listed when the socket opened.
  const notifyContextRef = useRef<{
    items: SessionSummary[];
    selectedId: string | null;
  }>({
    items: [],
    selectedId: null,
  });

  // Live events, kept per session and bounded so a long-running agent cannot
  // grow this without limit.
  const [eventsBySession, setEventsBySession] = useState<Record<string, ManagerEvent[]>>({});
  const refetchTimer = useRef<number | null>(null);
  const selectSessionRef = useRef<(id: string) => void>(() => {});

  /*
   * Whether this Manager issues tokens at all.
   *
   * The desktop app skips the login on loopback, so nothing is stored and the
   * socket has to connect without one. Read from the same endpoint the gate
   * uses, and cached, so this is one request rather than a second opinion.
   */
  const bootstrap = useQuery({
    queryKey: ['bootstrap', 'socket'],
    queryFn: api.bootstrapStatus,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });

  const socket = useEventSocket({
    localTrust: bootstrap.data?.localTrust === true,
    onEvents: (incoming) => {
      // Tell the user about agents that finished or want them, before anything
      // else: a refetch failing must not swallow the notification.
      notifyForEvents(incoming, {
        labelFor: (id) => {
          const found = notifyContextRef.current.items.find((item) => item.sessionId === id);
          return found ? sessionLabel(found) : 'A session';
        },
        selectedId: notifyContextRef.current.selectedId,
        documentVisible: typeof document === 'undefined' || document.visibilityState === 'visible',
        onActivate: (id) => selectSessionRef.current(id),
      });

      setEventsBySession((current) => {
        const next = { ...current };
        for (const event of incoming) {
          if (!event.sessionId) continue;
          const list = next[event.sessionId] ?? [];
          const appended = [...list, event];
          next[event.sessionId] = appended.length > EVENT_WINDOW ? appended.slice(-EVENT_WINDOW) : appended;
        }
        return next;
      });

      // A tool run outside this page (the pet, an agent, a routine) changed the Inbox: its lists read again.
      refreshOnInboxChange(incoming, queryClient);

      // Status-changing events alter the list, but refetching per event would
      // hammer the harness during a burst, so coalesce.
      const affectsList = incoming.some((event) =>
        ['session.status_changed', 'session.turn_started', 'session.turn_completed', 'session.error', 'session.created', 'session.updated', 'session.attention'].includes(event.type),
      );
      if (affectsList && refetchTimer.current === null) {
        refetchTimer.current = window.setTimeout(() => {
          refetchTimer.current = null;
          void queryClient.invalidateQueries({ queryKey: ['sessions'] });
        }, 1200);
      }
    },
    onGap: () => {
      // Events were dropped and cannot be replayed, so the transcript is
      // refetched rather than shown with a hole in it.
      setRehydrateKey((value) => value + 1);
    },
  });

  useEffect(() => {
    if (socket.state === 'open') setRehydrateKey((value) => value + 1);
  }, [socket.state]);

  const sessions = useQuery({
    queryKey: ['sessions', filter, limit, sinceHours, showEmpty, showArchived],
    queryFn: () =>
      api.sessions({
        status: filter === 'ALL' ? undefined : filter,
        limit,
        sinceHours: sinceHours || undefined,
        // Only sent when switching it off; the server default is true.
        onlyActive: showEmpty ? false : undefined,
        includeArchived: showArchived || undefined,
      }),
    // Events drive updates; this is a safety net for anything not evented.
    refetchInterval: 30_000,
  });

  /**
   * Whether this account has ever had a session, regardless of the filters.
   *
   * The landing page shows a newcomer the promise rather than a fleet status,
   * and it cannot tell who is a newcomer from the filtered list: the default
   * window is three days, so anyone returning after a week looked exactly like
   * someone who had never started anything. Knowing that the filters are on is
   * not enough either, since the default is on.
   *
   * One row is all the question needs, so this costs a `limit=1` query with
   * no window and no status, cached long: the answer flips once in an
   * account's life, and starting a session invalidates it along with the list.
   */
  /*
   * The dock's Sessions count: every session, not the sidebar's filtered
   * page, so switching the list to "Idle" does not zero the badge. Shares
   * the key the Handover picker uses, so it is one request.
   */
  const dockSessions = useQuery({
    queryKey: ['sessions', 'handover'],
    queryFn: () => api.sessions({ limit: 200 }),
    refetchInterval: 15_000,
  });
  const dockNeedsYou = (dockSessions.data?.items ?? []).filter((s) => !s.archived && (s.attention?.length ?? 0) > 0).length;
  const dockRunning = (dockSessions.data?.items ?? []).filter((s) => !s.archived && s.state === 'RUNNING').length;
  const anySession = useQuery({
    queryKey: ['sessions', 'any'],
    queryFn: () => api.sessions({ limit: 1, includeArchived: true, onlyActive: false }),
    staleTime: 300_000,
  });

  // Who is signed in. The header could not say before, and an avatar with no
  // name behind it would be decoration.
  const me = useQuery({
    queryKey: ['me'],
    queryFn: api.me,
    staleTime: 300_000,
  });
  /**
   * Two roles, two questions.
   *
   * `isAdmin` gates people and teams. `isSuperAdmin` gates the machine —
   * installing runtimes, holding provider keys — and seeing sessions that are
   * not yours. A super admin is also an admin, or the owner would lose access
   * to account management by being promoted.
   */
  const isSuperAdmin = me.data?.role === 'super_admin';
  const isAdmin = isSuperAdmin || me.data?.role === 'admin';

  /**
   * The areas, and who may see each (ROADMAP N1, N2).
   *
   * Tasks is second because it is the list of what is waiting on you, the
   * next most frequent reason to leave a session. People is the super
   * administrator's alone; Admin is any admin, with
   * its AI Providers section still limited to the super administrator.
   */
  const allTasks = useAllTasks();
  const needsYouTasks = allTasks.data?.counts.needsYou ?? 0;
  // Inbox (ROADMAP I1): its own badge, never merged with tasks'.
  const inboxState = useInbox();
  const inboxAvailable = inboxState.data?.available ?? false;
  const inboxBadge = useInboxCounts(inboxAvailable).data?.views?.waiting?.total ?? 0;
  const [inboxFilter, setInboxFilter] = useState<InboxFilter>({
    view: 'waiting',
  });
  // A session opened from the Inbox, shown in a drawer over it.
  const [peekSessionId, setPeekSessionId] = useState<string | null>(null);
  const [taskScope, setTaskScope] = useState<TaskScope>({});
  const [voiceTab, setVoiceTab] = useState<VoiceTab>('talk');
  // Tasks name sessions the way the session list does, not by raw id.
  const taskSessionTitle = useCallback(
    (id: string) => {
      const found = sessions.data?.items.find((s) => s.sessionId === id);
      return found ? sessionLabel(found) : undefined;
    },
    [sessions.data],
  );
  const areaDefs = useMemo(() => {
    const defs: {
      area: Area;
      label: string;
      icon: string;
      title: string;
      sections: AreaSection[];
      separatorBefore?: boolean;
      badge?: number;
      /** Agents working now: a small live dot on the slot. */
      running?: number;
    }[] = [
      {
        area: 'voice',
        label: 'Voice',
        icon: 'mic-24',
        title: 'Voice',
        sections: [],
      },
      // Inbox first: it is what a new person comes for, and what they open most. Agents (the Sessions area) are second.
      ...(inboxAvailable
        ? [
            {
              area: 'inbox' as const,
              label: 'Inbox',
              icon: 'mail-multiple-24',
              title: 'Inbox',
              sections: [],
              badge: inboxBadge || undefined,
            },
          ]
        : []),
      {
        area: 'sessions',
        // Needs you is the badge (it is what asks for a click); running is
        // in the name, which the tooltip and screen readers read.
        label: `Agents${dockNeedsYou || dockRunning ? ` · ${[dockNeedsYou && `${dockNeedsYou} need${dockNeedsYou === 1 ? 's' : ''} you`, dockRunning && `${dockRunning} running`].filter(Boolean).join(', ')}` : ''}`,
        icon: 'chat-24',
        title: 'Agents',
        sections: [],
        badge: dockNeedsYou || undefined,
        running: dockRunning,
      },
      {
        area: 'tasks',
        label: 'Tasks',
        icon: 'clipboard-task-24',
        title: 'Tasks',
        sections: [],
        // What makes sessions "Needs you", so the badge and the list agree.
        badge: needsYouTasks || undefined,
      },
      {
        area: 'library',
        label: 'Toolkit',
        icon: 'library-24',
        title: 'Toolkit',
        sections: librarySections({
          desktop: bootstrap.data?.localTrust === true,
          onOpenSession: (id) => setPeekSessionId(id),
        }),
      },
    ];
    return defs;
  }, [needsYouTasks, inboxAvailable, inboxBadge, bootstrap.data?.localTrust, dockNeedsYou, dockRunning]);
  // Preferences is an area too (left panel and page), reached from the avatar menu and never from the dock.
  const prefSections = useMemo(
    () =>
      preferencesSections({
        user: me.data,
        theme,
        onThemeChange: setTheme,
        notificationsOn: notifyOn,
        onNotificationsChange: () => void toggleNotifications(),
        onSignOut: () => {
          tokenStore.clear();
          queryClient.clear();
          onSignOut();
        },
        desktop: bootstrap.data?.localTrust === true,
        isAdmin,
        isSuperAdmin,
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [me.data, theme, notifyOn, bootstrap.data?.localTrust, isAdmin, isSuperAdmin],
  );
  const preferencesArea = {
    area: 'preferences' as const,
    label: 'Preferences',
    icon: 'settings-24',
    title: 'Preferences',
    sections: prefSections,
  };
  const dockAreas = areaDefs;
  // Simple: the dock names its areas (Inbox, Sessions, Tasks, Toolkit) under the icons. Show everything keeps icons only.
  const simpleDock = useInboxSimple();
  /*
   * The assistant's fallback, for pages that register nothing of their own
   * (Home, Toolkit, Admin): the session list, so "which agents need me" and
   * "open the HDFC one" work anywhere. Pages that know more register on top.
   */
  useAssistantProvider({
    id: 'app',
    priority: 0,
    page: 'Home and the session list',
    suggestions: ['Which agents need me right now?', 'What is running?', 'What did I work on today?'],
    context: () => ({
      sessions: items.slice(0, 200).map((s) => ({
        id: s.sessionId,
        name: sessionLabel(s),
        state: s.state,
        project: s.project,
        runtime: s.runtime ?? 'jcode',
        attention: s.attention,
        updated: s.updatedAt,
      })),
      inboxWaiting: inboxBadge,
    }),
    actions: [
      {
        type: 'session.open',
        description: 'Open a session',
        params: { id: 'session id' },
        confirm: false,
        run: async (p) => {
          const id = String(p.id ?? '');
          if (!items.some((s) => s.sessionId === id)) throw new Error('No such session in the list.');
          setSelectedId(id);
          return 'Opened';
        },
      },
      {
        type: 'app.go',
        description: 'Go to an area of the app',
        params: { area: 'sessions, inbox, tasks or library' },
        confirm: false,
        run: async (p) => {
          const area = String(p.area ?? '');
          if (!['sessions', 'voice', 'inbox', 'tasks', 'library'].includes(area)) throw new Error('Unknown area.');
          goArea(area as 'sessions');
          return `Went to ${area}`;
        },
      },
    ],
  });
  const {
    area,
    section: areaSection,
    go: goArea,
  } = useArea((candidate) =>
    // Until the account has loaded, do not bounce a deep link to /admin back
    // to Sessions just because the role is not known yet.
    // The Inbox exists once the server says so; hold its deep link until then.
    me.isLoading || (candidate === 'inbox' && inboxState.isLoading) ? true : candidate === 'preferences' || areaDefs.some((entry) => entry.area === candidate),
  );
  const activeArea = area === 'preferences' ? preferencesArea : areaDefs.find((entry) => entry.area === area);
  // Open Preferences, at a section if one is asked for (one that does not exist for this person lands on the first).
  openPreferencesRef.current = (section) => goArea('preferences', section && prefSections.some((x) => x.id === section) ? section : null);
  showSessionsRef.current = () => {
    if (area !== 'sessions') goArea('sessions');
  };

  // ⌘⌥1–n switch areas, in dock order.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || !event.altKey) return;
      const n = Number(event.code.replace('Digit', ''));
      if (!Number.isInteger(n) || n < 1 || n > dockAreas.length) return;
      event.preventDefault();
      goArea(dockAreas[n - 1].area);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [dockAreas, goArea]);

  /**
   * Whether to offer Share on a row.
   *
   * Only the owner may share, and the server answers 404 to everyone else, so
   * showing the button to a viewer would open a dialog that could only report
   * an error. A super administrator sees other people's sessions but does not
   * get the control here: they can still share their own through the session
   * menu, and putting it on every row invites handing out access to work that
   * is not theirs by a stray click.
   *
   * A session with no recorded owner is nobody's to share; cmd/claim gives
   * those an owner deliberately.
   */
  const canShare = (session: SessionSummary) => Boolean(me.data?.id) && session.createdBy === me.data?.id;

  // Same queries `Gate` used to decide whether to show onboarding at all.
  // Reaching the Manager either means they were fine, or an administrator
  // skipped past a missing provider — either way, a quiet banner rather than
  // a second full-screen gate is enough to keep it visible.
  // Not on a phone: jcode is the Mac's to set up (the banner would only point there).
  const onPhone = detectShell() === 'android';
  const jcodeStatus = useQuery({
    queryKey: ['jcode-status'],
    queryFn: api.jcodeStatus,
    staleTime: 15_000,
    enabled: !onPhone,
  });
  const jcodeAuth = useQuery({
    queryKey: ['jcode-auth'],
    queryFn: api.jcodeAuth,
    enabled: !onPhone && jcodeStatus.data?.installed === true,
    staleTime: 15_000,
  });
  // Optimistic while loading, so the banner does not flash on for the one
  // tick before either query has answered.
  const claudeCode = useQuery({ queryKey: ['claude', 'status'], queryFn: api.claudeStatus, staleTime: 5 * 60 * 1000, retry: false, enabled: !onPhone });
  const jcodeReady = ((jcodeStatus.data?.installed ?? true) && (jcodeAuth.data?.anyAvailable ?? true)) || claudeCode.data?.available === true;
  const jcodeNoProvider = jcodeStatus.data?.installed === true && jcodeAuth.data?.anyAvailable === false;
  const [jcodeBannerHidden, setJcodeBannerHidden] = useState(() => {
    try {
      return localStorage.getItem('jcode-banner-hidden') === '1';
    } catch {
      return false;
    }
  });
  const hideJcodeBanner = () => {
    setJcodeBannerHidden(true);
    try {
      localStorage.setItem('jcode-banner-hidden', '1');
    } catch {
      // storage blocked
    }
  };

  const groups = useQuery({
    queryKey: ['groups'],
    queryFn: api.groups,
    staleTime: 10_000,
  });

  // Every group mutation refetches the tree and the session list, because a move
  // changes both. Optimistic updates are deliberately avoided here: the backend
  // refuses cycles and depth overflows, and showing a move that then snaps back
  // is worse than a brief wait.
  const afterGroupChange = () => {
    void queryClient.invalidateQueries({ queryKey: ['groups'] });
    void queryClient.invalidateQueries({ queryKey: ['sessions'] });
  };
  const reportGroupError = (error: unknown) => {
    setGroupError(error instanceof ApiError ? error.message : 'That group change failed.');
    window.setTimeout(() => setGroupError(null), 6000);
  };

  /**
   * New session: no popup. Go to the first page, where the message box is, and put the cursor in it. A group row's "+ session"
   * keeps its group (shown under the box, with a way to drop it), so the new session is still filed there.
   */
  const startNewSession = (groupId: string | null = null) => {
    setCreateInGroup(groupId);
    setSelectedId(null);
    setHomeBoxFocus((n) => n + 1);
  };

  /**
   * Start a session straight from the overview's composer.
   *
   * Separate from the dialog's own mutation because the two report differently:
   * the dialog shows its error in the form the user is still looking at, while
   * this one has no form to return to, so a failure has to surface in the
   * composer itself.
   */
  const composeSession = useMutation({
    mutationFn: async ({
      prompt,
      runtime,
      workingDir,
      groupId: chosenGroup,
      name,
    }: {
      prompt: string;
      runtime: Runtime;
      workingDir: string;
      groupId: string | null;
      /**
       * What to call this session, when the caller knows.
       *
       * A project is a session here, so a session with no name is a project
       * with no name: the sidebar falls back to the readable segment of the
       * id, and a list of real work reads as "palmtree, octopus, lizard". The
       * folder is the name people actually use for a project, so both doors
       * pass it and neither asks for it twice.
       */
      name?: string;
    }) => {
      // The first page's box has no group chip: a group row's "+ session" is what files it (createInGroup).
      const groupId = chosenGroup ?? createInGroup;
      const session = await api.createSession(workingDir, prompt, runtime);
      /*
       * Named before anything refetches, for the same reason the group is
       * assigned here: a row that appears as "palmtree" and renames itself a
       * second later reads as the app correcting a mistake.
       *
       * A failure is swallowed. The session exists and is what was asked for;
       * refusing to start it because the label did not stick would be the
       * wrong trade, and the name can be changed from the row.
       */
      if (name) {
        try {
          /*
           * `patchMetadata`, not `rename`.
           *
           * They sound interchangeable and are not. `rename` forwards a title
           * to the harness, which jcode keeps on its own side and the listing
           * does not read back; the call returned 200 and the row still said
           * "chicken", which is how this was found. `displayName` is the
           * Manager's own metadata and the first thing `sessionLabel` looks
           * at, so it is the field that actually names a row.
           */
          await api.patchMetadata(session.sessionId, { displayName: name });
        } catch (error) {
          reportGroupError(error);
        }
      }
      /*
       * Filed before the mutation resolves, not after.
       *
       * Awaited here so that by the time the session list refetches the row is
       * already in its group; doing it in onSuccess raced the refetch and the
       * session appeared unfiled for a moment before jumping.
       */
      if (groupId) {
        try {
          await api.assignSession(session.sessionId, groupId);
        } catch (error) {
          // The session exists and is the thing the user asked for. Failing the
          // whole create because the filing failed would be the wrong trade.
          reportGroupError(error);
        }
      }
      return session;
    },
    onSuccess: (session) => {
      setCreateInGroup(null);
      // Straight into it. The prompt has already been sent, so leaving the user
      // on the overview would mean watching a list for a row to appear.
      setSelectedId(session.sessionId);
      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
      void queryClient.invalidateQueries({ queryKey: ['groups'] });
    },
  });

  const createGroup = useMutation({
    mutationFn: ({ name, parentId }: { name: string; parentId: string | null }) => api.createGroup(name, parentId),
    onSuccess: afterGroupChange,
    onError: reportGroupError,
  });
  const renameGroup = useMutation({
    mutationFn: ({ id, name }: { id: string; name: string }) => api.patchGroup(id, { name }),
    onSuccess: afterGroupChange,
    onError: reportGroupError,
  });
  // Session actions offered on each sidebar row. Both invalidate the session list,
  // because a rename changes the label and an archive removes the row.
  const renameSession = useMutation({
    mutationFn: ({ id, title }: { id: string; title: string }) => api.rename(id, title),
    onSuccess: () => {
      setRenameTarget(null);
      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
    },
    onError: (error: Error) => setSessionActionError(error.message),
  });

  const archiveSession = useMutation({
    mutationFn: (id: string) => api.archive(id),
    onSuccess: (_result, id) => {
      setArchiveTarget(null);
      // A session that is no longer listed must not stay open in the detail pane.
      tabsApi.forget(id);
      if (selectedId === id) setSelectedId(null);
      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
      // Its tasks leave the Tasks lists and badge now, not on the next poll.
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
    onError: (error: Error) => setSessionActionError(error.message),
  });

  /**
   * Dismiss one notification.
   *
   * `acknowledge` clears the attention flags in jcode itself, so the session
   * stops asking here and in every other client. Dismissing locally would put the
   * row back on the next refetch.
   */
  const acknowledgeSession = useMutation({
    mutationFn: (id: string) => api.acknowledge(id),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['sessions'] }),
    onError: (error: Error) => setSessionActionError(error.message),
  });

  const restoreSession = useMutation({
    mutationFn: (id: string) => api.restore(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
    onError: (error: Error) => setSessionActionError(error.message),
  });

  const collapseGroup = useMutation({
    mutationFn: ({ id, collapsed }: { id: string; collapsed: boolean }) => api.patchGroup(id, { collapsed }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['groups'] }),
    onError: reportGroupError,
  });
  const deleteGroup = useMutation({
    mutationFn: (id: string) => api.deleteGroup(id),
    onSuccess: () => {
      afterGroupChange();
      setDeleteGroupTarget(null);
    },
    onError: reportGroupError,
  });
  const moveGroup = useMutation({
    mutationFn: ({ id, parentId }: { id: string; parentId: string | null }) => api.moveGroup(id, parentId),
    onSuccess: afterGroupChange,
    onError: reportGroupError,
  });

  // Reordering siblings: the dragged group takes the target's parent and is
  // placed immediately before it. The whole sibling order is then rewritten, so
  // positions stay dense rather than drifting into ties.
  const reorderGroup = useMutation({
    mutationFn: async ({ draggedId, beforeId }: { draggedId: string; beforeId: string }) => {
      const tree = groups.data?.items ?? [];

      const flatten = (list: Group[], out: Group[] = []): Group[] => {
        for (const item of list) {
          out.push(item);
          flatten(item.children ?? [], out);
        }
        return out;
      };
      const all = flatten(tree);
      const target = all.find((g) => g.id === beforeId);
      const dragged = all.find((g) => g.id === draggedId);
      if (!target || !dragged) return;

      // Move into the target's level first if it is not already there.
      if (dragged.parentId !== target.parentId) {
        await api.moveGroup(draggedId, target.parentId);
      }

      const siblings = (target.parentId ? (all.find((g) => g.id === target.parentId)?.children ?? []) : tree).filter((g) => g.id !== draggedId);

      const ordered: string[] = [];
      for (const sibling of siblings) {
        if (sibling.id === beforeId) ordered.push(draggedId);
        ordered.push(sibling.id);
      }
      if (!ordered.includes(draggedId)) ordered.push(draggedId);

      await api.reorderGroups(ordered);
    },
    onSuccess: afterGroupChange,
    onError: reportGroupError,
  });
  const assignSession = useMutation({
    mutationFn: ({ sessionId, groupId }: { sessionId: string; groupId: string }) => api.assignSession(sessionId, groupId),
    onSuccess: afterGroupChange,
    onError: reportGroupError,
  });

  const items: SessionSummary[] = sessions.data?.items ?? [];
  // Tabs name and mark sessions from the list. A pinned session outside the
  // loaded page falls back to its id until it is seen.
  const sessionsById = useMemo(() => new Map(items.map((session) => [session.sessionId, session])), [items]);
  // Loops, for the names and states on their tabs and rows. Shared with the sidebar panel through the query cache.
  const loopsQuery = useQuery({
    queryKey: ['loops'],
    queryFn: api.loops,
    refetchInterval: 5000,
  });
  const loopsById = useMemo(() => new Map((loopsQuery.data?.loops ?? []).map((l) => [l.id, l])), [loopsQuery.data]);
  // The right-click menu on a tab: the session actions that lived on the
  // header before T7, reusing the sidebar's dialogs.
  const [tabMenu, setTabMenu] = useState<{
    id: string;
    x: number;
    y: number;
  } | null>(null);

  const selectSessionForTyping = (id: string) => {
    setSelectedId(id);
    setComposerFocusRequest((value) => value + 1);
  };

  // A session appears exactly once: inside its group in the tree, or in the flat
  // list below when it has no group. Rendering it in both places was confusing and
  // made "which row did I just drag" ambiguous.
  //
  // While filtering, the flat list shows everything, because finding
  // a session matters more than respecting the arrangement.
  // While browsing, the tree owns the whole list: hand-made groups first, then
  // every remaining session bucketed by project folder. The flat list is for
  // search and filters, where finding a session matters more than the arrangement.
  const browsing = filter === 'ALL';
  const listItems = browsing ? [] : items;
  /**
   * The sessions asking for a human.
   *
   * The panel needs the sessions themselves, not a tally: the whole point is
   * saying which agent wants you and why, rather than only how many do.
   */
  const attentionSessions = useMemo(() => items.filter((session) => (session.attention?.length ?? 0) > 0), [items]);
  const attentionCount = attentionSessions.length;
  // Shown in the sidebar's summary line rather than the titlebar, where it was
  // a sentence competing with four controls for 20rem.
  const runningCount = useMemo(() => items.filter((session) => session.state === 'RUNNING').length, [items]);
  // Keep the live-event handler's view of the world current without re-opening
  // the socket.
  notifyContextRef.current = { items, selectedId };
  selectSessionRef.current = setSelectedId;

  /**
   * Everything the palette can do.
   *
   * Sessions come first because jumping to one is the common case, and each row
   * carries its project and state as keywords so "alpha running" finds it.
   */
  const paletteItems = useMemo(() => {
    const actions = [
      {
        id: 'action:new-session',
        label: 'New session',
        section: 'Actions',
        shortcut: 'mod+n',
        keywords: ['create', 'start', 'agent'],
        onSelect: () => startNewSession(),
      },
      ...QUICK_FILTERS.map((quick) => ({
        id: `filter:${quick.key}`,
        label: `Show ${quick.label.toLowerCase()}`,
        section: 'Filters',
        keywords: ['filter', quick.key.toLowerCase()],
        onSelect: () => setFilter(quick.key),
      })),
      ...RECENCY_WINDOWS.map((window) => ({
        id: `since:${window.key}`,
        label: `Recency: ${window.label}`,
        section: 'Filters',
        keywords: ['recent', 'window', 'time'],
        onSelect: () => setSinceHours(window.key),
      })),
      {
        id: 'action:archived',
        label: showArchived ? 'Hide archived sessions' : 'Show archived sessions',
        section: 'Filters',
        onSelect: () => setShowArchived((value) => !value),
      },
      {
        id: 'action:notifications',
        label: notifyOn ? 'Turn off notifications' : 'Turn on notifications',
        section: 'Actions',
        keywords: ['notify', 'alerts', 'desktop'],
        onSelect: () => void toggleNotifications(),
      },
      // Reachable without hunting for the avatar. A control that exists only
      // behind a menu is one keyboard users have to go looking for.
      {
        id: 'action:toggle-sidebar',
        label: railCollapsed ? 'Show the left pane' : 'Hide the left pane',
        section: 'Actions',
        keywords: ['sidebar', 'collapse', 'expand', 'fold', 'panel', 'rail', 'focus'],
        onSelect: () => setRailCollapsed((c) => !c),
      },
      {
        id: 'action:preferences',
        label: 'Preferences',
        section: 'Actions',
        keywords: ['settings', 'options', 'account', 'profile', 'connectors', 'gmail', 'slack'],
        onSelect: () => openPreferencesRef.current(),
      },
      {
        id: 'action:theme',
        // Names the palette it will switch to, not the one already showing.
        label: theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme',
        section: 'Actions',
        keywords: ['dark', 'light', 'appearance', 'colour', 'color'],
        onSelect: () => setTheme(theme === 'dark' ? 'light' : 'dark'),
      },
      {
        id: 'action:sign-out',
        label: 'Sign out',
        section: 'Actions',
        onSelect: () => {
          tokenStore.clear();
          queryClient.clear();
          onSignOut();
        },
      },
    ];

    const sessionItems = items.slice(0, 100).map((session) => ({
      id: `session:${session.sessionId}`,
      label: sessionLabel(session),
      description: session.workingDir || session.project,
      section: 'Sessions',
      keywords: [session.project ?? '', session.state.toLowerCase(), session.model ?? '', session.sessionId].filter(Boolean),
      tone: session.state === 'ERROR' ? ('danger' as const) : session.state === 'RUNNING' ? ('brand' as const) : ('neutral' as const),
      onSelect: () => setSelectedId(session.sessionId),
    }));

    return [...sessionItems, ...actions];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [items, showArchived, notifyOn, theme, railCollapsed]);

  /**
   * Turn desktop notifications on or off.
   *
   * Permission is requested here, inside the click, and a refusal is stated
   * rather than leaving a toggle that silently does nothing.
   */
  const toggleNotifications = async () => {
    setNotifyError(null);
    if (notifyOn) {
      setNotificationsEnabled(false);
      setNotifyOn(false);
      return;
    }
    if (!notificationsSupported()) {
      setNotifyError('This browser does not support notifications.');
      return;
    }
    const permission = await requestPermission();
    if (permission !== 'granted') {
      setNotifyError('Your browser blocked notifications for this site.');
      return;
    }
    setNotificationsEnabled(true);
    setNotifyOn(true);
  };

  // ⌘K and ⌘/ both open the palette, ⌘N starts a session: the things a developer
  // does constantly, without reaching for the mouse.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setPaletteOpen(false);
        return;
      }
      if (!(event.metaKey || event.ctrlKey)) return;
      if (event.key === 'k') {
        event.preventDefault();
        setPaletteOpen((open) => !open);
      }
      if (event.key === 'n') {
        event.preventDefault();
        startNewSession();
      }
      if (event.key === '/') {
        event.preventDefault();
        setPaletteOpen(true);
      }
      if (event.key === '\\') {
        event.preventDefault();
        setRailCollapsed((c) => !c);
      }
      // ⌘[ and ⌘], the macOS back and forward, matching the buttons beside the
      // traffic lights. Not while typing, where ⌘[ is outdent in some editors
      // and a stray history jump would lose the caret.
      const typing = (event.target as HTMLElement | null)?.closest('input, textarea, [contenteditable="true"]');
      if (!typing && (event.key === '[' || event.key === ']')) {
        event.preventDefault();
        if (event.key === '[') window.history.back();
        else window.history.forward();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  // On a phone the two panes become one, and which one is showing depends on
  // whether a session is open. Both are derived here rather than inline so the
  // two regions cannot disagree and leave the window blank or double-stacked.
  const compact = useIsCompact();
  // Sessions: the list, or the open session. Every other area: its rail
  // (folders, scopes) or its page; a tab opens on the page, the back bar
  // returns to the rail, and picking from the rail opens the page again.
  const [phonePane, setPhonePane] = useState<'rail' | 'page'>('page');
  useEffect(() => setPhonePane('page'), [area]);
  // The Mac app's menu bar: take notes, a voice note, the brief, or show the
  // meeting being recorded. Everything opens in the Inbox.
  // dispatch://inbox (and other areas): the Mac app was opened by a link, for
  // example back from connecting Google, Slack or Teams in the browser.
  // A tool the pet ran from any page (send, done, task...): what it changed
  // shows at once.
  useEffect(() => {
    const ran = () => void queryClient.invalidateQueries();
    window.addEventListener('dispatch:tool-ran', ran);
    return () => window.removeEventListener('dispatch:tool-ran', ran);
  }, [queryClient]);
  // Open one Inbox message from anywhere (the pet's news card, in this
  // window or from the Mac's floating pet), with the reply box or the
  // hand-over when asked.
  // One agent session from the Mac pet's Sent tab.
  useEffect(() => {
    const w = window as unknown as { __openSession?: (id: string) => void };
    w.__openSession = (id) => {
      if (!id) return;
      goArea('sessions');
      setSelectedId(id);
    };
    return () => void delete w.__openSession;
  }, [goArea]);
  useEffect(() => {
    const go = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; then?: 'reply' | 'handover' }>).detail;
      if (!d?.id) return;
      goArea('inbox');
      // The view the message is in now: it may have been done, snoozed or
      // answered since the banner or card appeared, and asking Waiting for it
      // then shows some other message.
      // The view the message is in now, from whatever is loaded (a page, or the whole list).
      const loaded: { id: string; status: string }[] = [];
      for (const [, p] of queryClient.getQueriesData<{
        items?: { id: string; status: string }[];
      }>({ queryKey: ['inbox'] }))
        loaded.push(...(p?.items ?? []));
      const known = loaded.find((i) => i.id === d.id);
      setInboxFilter({ view: viewFor(known?.status), itemId: d.id });
      window.setTimeout(() => window.dispatchEvent(new CustomEvent('inbox:open-item', { detail: d })), 300);
    };
    window.addEventListener('dispatch:open-inbox-item', go);
    // "Show the Inbox guide" (Preferences): go to the Inbox, whose page opens the guide as it arrives.
    const guide = () => (goArea('inbox'), setInboxFilter((f) => (f.view === 'tasks' ? { view: 'waiting' } : f)));
    window.addEventListener(INBOX_GUIDE_EVENT, guide);
    const w = window as unknown as {
      __openInboxItem?: (id: string, then?: string) => void;
    };
    w.__openInboxItem = (id, then) => window.dispatchEvent(new CustomEvent('dispatch:open-inbox-item', { detail: { id, then } }));
    return () => (window.removeEventListener('dispatch:open-inbox-item', go), window.removeEventListener(INBOX_GUIDE_EVENT, guide), void delete w.__openInboxItem);
  }, [goArea, queryClient]);
  useEffect(() => {
    const w = window as unknown as { __dispatchOpen?: (path: string) => void };
    w.__dispatchOpen = (path) => {
      const area = path.replace(/^\/+/, '').split('/')[0];
      if (['sessions', 'voice', 'inbox', 'tasks', 'library'].includes(area)) goArea(area as 'inbox');
      if (area === 'inbox') void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    };
    return () => void delete w.__dispatchOpen;
  }, [goArea, queryClient]);
  useEffect(() => {
    const w = window as unknown as {
      __dispatchMeeting?: (what: string, event?: { title?: string; attendees?: string[] }) => void;
    };
    w.__dispatchMeeting = (what, event) => {
      // From the pet's chat: record in the background, without leaving
      // whatever you are looking at (the recorder lives in the Inbox).
      if (what === 'record' || what === 'record-stop') {
        window.dispatchEvent(new CustomEvent(what === 'record' ? 'dispatch:record-start' : 'dispatch:record-stop', { detail: event }));
        return;
      }
      goArea('inbox');
      window.setTimeout(() => {
        // A calendar meeting (from the pet's offer) comes with its title and attendees.
        if (what === 'meeting' && event?.title)
          requestMeeting('meeting', 'general', {
            title: event.title,
            attendees: event.attendees ?? [],
          });
        else if (what === 'meeting' || what === 'note') requestMeeting(what);
        else window.dispatchEvent(new CustomEvent('dispatch:inbox-show', { detail: what }));
      }, 200);
    };
    return () => void delete w.__dispatchMeeting;
  }, [goArea]);
  // "Open it there" on a pinned doc (Toolkit → Docs): go to the Inbox, then open the view in its centre.
  useEffect(() => {
    const open = (e: Event) => {
      const id = (e as CustomEvent<string>).detail;
      if (!id) return;
      goArea('inbox');
      window.setTimeout(() => window.dispatchEvent(new CustomEvent('dispatch:view-open', { detail: id })), 200);
    };
    window.addEventListener('dispatch:open-view', open);
    return () => window.removeEventListener('dispatch:open-view', open);
  }, [goArea]);
  const listHidden = compact && (area === 'sessions' ? selectedId !== null : phonePane === 'page');
  const detailHidden = compact && (area === 'sessions' ? selectedId === null : phonePane === 'rail');

  /**
   * Tab shortcuts (T1), in Sessions only: ⌘1-9 jump (1 is Home, 9 the last),
   * ⌘W close, ⌘⇧T reopen the last closed, ⌘P pin, ⌃Tab / ⌃⇧Tab cycle.
   * ⌥ is the areas' modifier, so anything with ⌥ is left to that handler.
   *
   * Capture phase, so ⌘W is taken before the desktop shell's menu would close
   * the window, and ⌘P before a browser opens its print dialog.
   */
  useEffect(() => {
    if (area !== 'sessions' || compact) return;
    const onKey = (event: KeyboardEvent) => {
      const api = tabsApiRef.current;
      if (event.altKey) return;
      if (event.ctrlKey && event.key === 'Tab') {
        event.preventDefault();
        api.cycle(event.shiftKey ? -1 : 1);
        return;
      }
      if (!(event.metaKey || event.ctrlKey)) return;
      const active = api.tabs.active;
      if (/^[1-9]$/.test(event.key) && !event.shiftKey) {
        event.preventDefault();
        api.byNumber(Number(event.key));
      } else if (event.key.toLowerCase() === 'w' && !event.shiftKey) {
        // Home is not closable; on Home ⌘W does nothing rather than closing
        // the window out from under you.
        event.preventDefault();
        if (active !== HOME_TAB) api.close(active);
      } else if (event.key.toLowerCase() === 't' && event.shiftKey) {
        event.preventDefault();
        api.reopen();
      } else if (event.key.toLowerCase() === 'p' && !event.shiftKey) {
        event.preventDefault();
        if (active !== HOME_TAB) api.togglePin(active);
      }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [area, compact]);

  return (
    /**
     * A row, not a column.
     *
     * The header used to span the window above both panes, which meant the
     * sidebar started below it and the app read as a bar with two things under
     * it. Now the sidebar is the full height of the window and the header sits
     * beside it, so on macOS the traffic lights, the app mark and the title all
     * belong to the one panel rather than floating on a strip above everything.
     *
     * Deliberately no `bg-bg`: the shell is transparent so the fixed backdrop
     * layer (see index.css) shows through. Every region that holds reading
     * matter paints its own surface, so this only affects the gaps.
     */
    <div className={`app-root flex h-screen flex-col text-fg ${compact ? 'app-phone pb-[calc(4.25rem+var(--inset-bottom))]' : ''}`}>
      {/* jcode readiness, for whoever reached the app despite it: an
          administrator who skipped setup, or anyone else, who has no
          `PermManageServer` and so nothing here for them to fix directly. A
          full-screen gate (see `Gate` in this same file) already caught the
          case where an administrator has not seen this yet — reaching here
          at all means either that, or a role that was never going to be
          shown that gate. */}
      {/* Version first: "your app is too old" outranks "jcode is not set up",
          since one explains the other. Renders nothing in the common case. */}
      <UpdateBanner />
      <NativeUpdater />
      <PhoneUpdater />
      <DictationSetupBanner />
      <FnKeyBanner />
      {!jcodeReady && !jcodeBannerHidden && area !== 'voice' && (
        <InlineBanner
          className="mx-[6px] mt-[6px] shrink-0"
          message={
            jcodeNoProvider
              ? `Agents can't run yet: jcode has no AI provider signed in.${isAdmin ? ' Sign in one under Set up; Gemini API takes the same key as voice.' : ' Ask an administrator.'}`
              : isAdmin
                ? "jcode isn't fully set up on this Manager yet."
                : "jcode isn't fully set up on this Manager yet — ask an administrator."
          }
          action={
            <div className="flex gap-1">
              {isAdmin && (
                <Button size="sm" variant="ghost" onClick={() => goArea('preferences', 'runtimes')}>
                  Set up
                </Button>
              )}
              <Button size="sm" variant="ghost" onClick={hideJcodeBanner}>
                Hide
              </Button>
            </div>
          }
        />
      )}
      <div className="relative flex min-h-0 flex-1 md:gap-[6px] md:p-[6px]">
        {/* The sidebar is a full-height sibling of the main column, not a pane
          below a window-wide bar. On macOS that is what lets the traffic
          lights, the app mark and the title live inside the one panel. */}
        {/* Named, so it is a landmark a screen reader can jump to and skip
            past. It was an unnamed aside, which announces as a bare
            "complementary" with no hint of what it holds. */}
        <aside
          data-find-area="sidebar"
          data-find-label="the sidebar"
          aria-label="Sessions"
          // Single-pane on a phone: the list is the whole width, and opening a
          // session replaces it rather than sitting beside it. A 320px sidebar
          // on a 360px screen would leave forty pixels for the transcript,
          // which is the thing you opened the app to read.
          //
          // Hidden rather than unmounted, so returning to the list restores the
          // place you had scrolled to. `flex` and `hidden` are never both
          // emitted, because which of them wins would come down to the order
          // Tailwind happened to write them.
          className={[
            listHidden ? 'hidden' : railCollapsed && !compact ? 'flex w-auto md:absolute md:left-[6px] md:top-[6px] md:z-30' : 'flex w-full md:w-80',
            // `shrink-0` only above `md`. Below it the sidebar is the whole
            // window and the main column is its flex sibling, so an
            // unshrinkable 20rem list and an unshrinkable transcript split the
            // 390px between them and the list came out at 196px. On a phone the
            // list must be allowed to take the width and the other pane is
            // hidden anyway.
            'min-h-0 flex-col overflow-hidden md:shrink-0',
            // A card above `md`, a plain full-bleed column below it. The
            // rounded corners and shadow of a card that touches three window
            // edges are wasted on a phone, and the border-r that used to
            // separate the panes is what the gutter replaces.
            // `sessions-panel` overrides the card's own alpha and carries its
            // own breakpoint, because it is plain CSS and Tailwind emits no
            // `md:` variant for it; see index.css.
            'md:card sessions-panel',
            railCollapsed && !compact ? 'rail-folded' : '',
            compact ? 'border-r border-border/70 bg-bg-subtle/10' : '',
          ].join(' ')}
        >
          {/**
           * The app's identity, inside the panel it belongs to.
           *
           * `data-titlebar` moved here with it. In the macOS app the shell
           * measures this element to place its window drag strip and to leave
           * room for the traffic lights, so the lights now sit inside the
           * sidebar card rather than on a bar floating above everything.
           * `titlebar-inset` is what reserves that room; in a browser the rule
           * is inert and this is just a heading.
           */}
          {/**
           * Two rows, not one.
           *
           * Measured: in the macOS app the traffic lights take 82.5rem-worth of
           * left inset out of a 320px sidebar, leaving 198px for a 124px title
           * and 98px of controls. On one row the title truncated to "Jcode
           * Manag…" and the avatar was clipped. Stacking them gives each the
           * full width, and costs one row in the panel that has the most
           * vertical space to spare.
           *
           * `data-titlebar` wraps both rows: the macOS shell measures this
           * element's bottom edge for its window drag strip, so it has to cover
           * everything that should be draggable.
           */}
          <div data-titlebar className="shrink-0">
            {/* The brand row: mark, title, and now the actions, all in one row.
                Only the title hides in the macOS app, where the traffic lights
                sit exactly where it would; the bell and account menu stay,
                because the sidebar is the one place they are reachable in every
                layout. See `.brand-row h1` in index.css.

                Weighted to the top: the mark is the first thing in the panel, so
                it wants air above it and sits close to what follows. */}
            {/* More on the right than the left: the mark sits close to the
                panel's own edge, and the avatar sits inset from it rather than
                flush, which is what keeps a round badge from reading as
                clipped. More on top than the row otherwise needs, too: the row
                used to sit almost flush with the panel's own rounded top edge,
                and the gap belongs inside the panel, between its own border and
                the mark, not between the window edge and the panel (that one is
                the shell's ordinary `p-3`). */}
            {/* The safe-area inset added directly, not via `.safe-top`.
                That utility sets a plain `padding-top` outside Tailwind's
                layer, which beats any `pt-` class regardless of source order:
                combining them silently zeroed the room this row wants inside
                the panel back to whatever the notch inset alone produced (0 on
                every platform but Android/iOS). `max()` here keeps both: the
                room the row wants, and the status-bar clearance on a phone
                where the two would otherwise need to be added by hand. */}
            {/* `.titlebar-inset` sets a plain `padding-left` outside
                Tailwind's layer, same problem as `.safe-top` had: it always
                won over a `pl-` class, which is why the left gutter never
                moved. The gutters this row actually wants are a CSS custom
                property now, read by `.brand-row` in index.css, which composes
                them with the native-app inset via `max()` instead of one
                replacing the other. */}
            <div
              className="titlebar-inset brand-row flex items-center gap-1 pb-0"
              style={
                {
                  '--brand-row-top': '6px',
                  '--brand-row-left': '8px',
                  paddingRight: '6px',
                } as React.CSSProperties
              }
            >
              <SessionHistoryButtons />
              {!compact && (
                <Tooltip content={`${railCollapsed ? 'Show' : 'Hide'} the left pane  ⌘\\`} side="bottom">
                  <button
                    type="button"
                    onClick={() => setRailCollapsed((c) => !c)}
                    aria-label={railCollapsed ? 'Show the left pane' : 'Hide the left pane'}
                    aria-pressed={railCollapsed}
                    className="rail-toggle grid h-8 w-8 shrink-0 place-items-center rounded-lg border border-border text-fg-muted transition-colors hover:bg-bg-subtle/60 hover:text-fg"
                    data-testid="rail-toggle"
                  >
                    <UIcon name={railCollapsed ? 'solar:sidebar-minimalistic-linear' : 'solar:sidebar-linear'} size={16} aria-hidden />
                  </button>
                </Tooltip>
              )}
              <h1 className={`${railCollapsed && !compact ? 'hidden' : 'flex'} min-w-0 shrink items-center gap-2 truncate text-sm font-semibold tracking-tight`}>
                {/* The platform's own mark, so this reads as part of Equal
                    Work rather than as a separate tool that happens to sit
                    beside it. An image, not a letter tile: the letter was a
                    placeholder for exactly this. */}
                <img src={workManagerLogo} alt="" className="h-6 w-6 shrink-0 rounded-lg object-contain" />
                Switchboard
              </h1>

              {/* The actions, sharing the brand row rather than sitting on one
                  of their own.

                  They were in the main column's bar, which is hidden on a phone
                while the list is showing: the bell and the account menu became
                unreachable, and the only way to a notification was to open a
                session first. The sidebar is on screen in every layout, so this
                  is the one place they are always reachable.

                  `ml-auto` on this cluster and `shrink` on the title above: the
                  actions are a fixed width and the words are the part that can
                  give up space, so "Switchboard" truncates before the bell
                  or the avatar do. */}
              <div className={`brand-row-actions ${railCollapsed && !compact ? 'ml-1' : 'ml-auto'} flex shrink-0 items-center gap-1 self-start`}>
                {/* Search, as an icon here rather than the field it used to be.
                  The field lived in the main column's own header, a separate
                  bar that existed only to hold it: on a phone that header
                  disappeared and so did the only way to search, and even on
                  a desktop it was a few hundred pixels from the sidebar it
                  searches. The command palette underneath is unchanged, so
                  this is still the one search in the product, just reachable
                  from the row that is on screen in every layout. */}
                <HeaderIcon icon="solar:magnifer-linear" label="Search sessions, agents and files" hint="⌘K" onClick={() => setPaletteOpen(true)} />
                {socket.state !== 'open' && (
                  /* An icon, not a word. "Reconnecting" is a nine-character pill
                   in a strip that has four controls to fit, and the state is
                   transient: what matters at a glance is that something is
                   wrong, which a colour and a shape carry. The sentence moves
                   to the tooltip, where it is read once by whoever wants it. */
                  <Tooltip side="bottom" content={socket.state === 'reconnecting' ? 'Reconnecting to the Manager. Live updates are paused.' : 'Connecting to the Manager…'}>
                    <span role="status" aria-label={socket.state === 'reconnecting' ? 'Reconnecting' : 'Connecting'} className="grid h-8 w-8 place-items-center text-warning">
                      <UIcon name="solar:wi-fi-router-minimalistic-bold-duotone" size={17} aria-hidden />
                    </span>
                  </Tooltip>
                )}
                {/* Notifications are how the Manager earns "you do not have to watch
                  every agent". The count rides on the bell and the detail lives in a
                  panel behind it, so the header states how many without spending a
                  sentence on it, and one click says which and why. */}
                <div className="relative">
                  <span ref={bellRef} data-notifications-trigger>
                    <HeaderIcon
                      icon={attentionCount > 0 ? 'solar:bell-bing-bold-duotone' : notifyOn ? 'solar:bell-bold-duotone' : 'solar:bell-off-linear'}
                      label={attentionCount > 0 ? `${attentionCount} need${attentionCount === 1 ? 's' : ''} your attention` : 'Notifications'}
                      badge={attentionCount}
                      pressed={notificationsOpen}
                      suppressTooltip={notificationsOpen}
                      onClick={() => setNotificationsOpen((open) => !open)}
                    />
                  </span>
                  {notificationsOpen && (
                    <NotificationsPanel
                      sessions={attentionSessions}
                      anchorRef={bellRef}
                      onOpenSession={setSelectedId}
                      onDismiss={(id) => acknowledgeSession.mutate(id)}
                      onDismissAll={() => {
                        for (const session of attentionSessions) {
                          acknowledgeSession.mutate(session.sessionId);
                        }
                      }}
                      onClose={() => setNotificationsOpen(false)}
                      notifyOn={notifyOn}
                      onToggleNotify={() => void toggleNotifications()}
                      notifyError={notifyError}
                    />
                  )}
                </div>
                {/* Sign out lives behind the avatar now. It used to sit in the header
                  at the same weight as New session, which put "make something" and
                  "throw me out" a few pixels apart. */}
                <ProfileMenu
                  user={me.data}
                  theme={theme}
                  onThemeChange={setTheme}
                  onPreferences={() => openPreferencesRef.current()}
                  onSignOut={() => {
                    tokenStore.clear();
                    // Drop everything fetched as this user. Without it the next
                    // person to sign in on this machine sees the previous one's
                    // sessions and account until each query happens to refetch.
                    queryClient.clear();
                    onSignOut();
                  }}
                />
              </div>
            </div>
          </div>
          {/* Everything below the top row folds away with the left pane. */}
          <div className={railCollapsed && !compact ? 'hidden' : 'contents'} data-testid="rail-body">
            {/* Sessions' own left bar: filters and the list. Hidden, not
              unmounted, while another area is showing, so the scroll position,
              expanded groups and filters are all still there on return. */}
            <div className={area === 'sessions' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}>
              {/* Filters only. The search box that used to sit here was a second
              way to search the same sessions, a few hundred pixels from the one
              in the titlebar, and the two behaved differently: this one filtered
              the list, that one opened the palette. One search is easier to
              explain than two that disagree. */}
              {/* One row, where there were two.

              The filters had a row to themselves above this one. Status became
              the tabs on the left, the time window moved into the filter menu,
              and that menu now sits on the right with the counts, so the whole
              header is a single line and the list starts higher. */}
              <div className="border-b border-border px-3 pb-[8px] pt-0">
                {/* The counts, the pager and the filters, in one row.
                This replaced a sentence that stated a number nobody could act
                on; see SessionListHeader. */}
                <SessionListHeader
                  running={runningCount}
                  shown={items.length}
                  total={sessions.data?.total ?? 0}
                  /*
                   * There is a "show more" and there is no paging.
                   *
                   * The arrows were a page size being grown and shrunk, which is
                   * not what a pager means, and with a 200-row page against a few
                   * dozen sessions they were disabled every time anyone looked.
                   * The list already has a Load more control at its foot for the
                   * case that actually happens.
                   */
                  onLoadMore={sessions.data?.hasMore ? () => setLimit((value) => value + PAGE_STEP) : undefined}
                  status={filter}
                  onStatusChange={setFilter}
                  filters={
                    <SidebarFilters
                      windows={RECENCY_WINDOWS}
                      sinceHours={sinceHours}
                      onSinceChange={setSinceHours}
                      showEmpty={showEmpty}
                      onShowEmptyChange={setShowEmpty}
                      showArchived={showArchived}
                      onShowArchivedChange={setShowArchived}
                    />
                  }
                />
              </div>

              {groupError && (
                <div className="border-b border-danger/40 bg-danger/10 px-3 py-1.5 text-[12px] text-danger" role="alert">
                  {groupError}
                </div>
              )}

              {/* `relative` is load-bearing, not decoration: sr-only text is
              position:absolute, and with a static scroll container it has no
              positioned ancestor to resolve against, so it anchors to the page
              and stretches the document. That put a scrollbar on the window and
              left an empty gap below the app. Positioning this container makes
              it the containing block, so the offscreen text is clipped here. */}
              <div ref={listScroll} className="relative min-h-0 flex-1 overflow-y-auto p-2" data-testid="left-list-scroll">
                {/* Groups first: the arrangement the user built is the primary way to
                navigate once there are hundreds of sessions. */}
                <LoopsPanel selectedKey={selectedKey} onOpen={(id) => setSelectedId(loopTabKey(id))} onNew={() => setShowNewLoop(true)} />
                {browsing ? (
                  <div className="mb-3 border-b border-border pb-3">
                    <GroupTree
                      groups={groups.data?.items ?? []}
                      sessions={items}
                      selectedId={selectedId}
                      activeGroupId={activeGroupId}
                      onSelectSession={selectSessionForTyping}
                      onSelectGroup={setActiveGroupId}
                      onAssignSession={(sessionId, groupId) => assignSession.mutate({ sessionId, groupId })}
                      onMoveGroup={(id, parentId) => moveGroup.mutate({ id, parentId })}
                      onReorderGroup={(draggedId, beforeId) => reorderGroup.mutate({ draggedId, beforeId })}
                      onCreateGroup={(name, parentId) => createGroup.mutate({ name, parentId })}
                      onNewLoop={() => setShowNewLoop(true)}
                      onNewSession={() => {
                        // No group: this is the Groups row's own button, which
                        // creates a session belonging to nothing. The per-group
                        // rows use onCreateSessionInGroup instead.
                        startNewSession(null);
                      }}
                      onRenameGroup={(id, name) => renameGroup.mutate({ id, name })}
                      onDeleteGroup={(id) => {
                        setDeleteGroupTarget(groupById(groups.data?.items ?? [], id) ?? null);
                      }}
                      onCreateSessionInGroup={(groupId) => {
                        startNewSession(groupId);
                      }}
                      onReadyToAddGroup={(begin) => {
                        beginAddGroup.current = begin;
                      }}
                      onToggleCollapsed={(id, collapsed) => collapseGroup.mutate({ id, collapsed })}
                      renderSession={(session, options) => (
                        <SessionRow
                          key={session.sessionId}
                          session={session}
                          selected={session.sessionId === selectedId}
                          onSelect={selectSessionForTyping}
                          hideProject={options?.hideProject}
                          onRename={(target) => {
                            setRenameDraft(sessionLabel(target));
                            setRenameTarget(target);
                          }}
                          onArchive={setArchiveTarget}
                          // Offered only where it does something: an empty
                          // groupId is what the API takes to mean "ungroup".
                          onUngroup={
                            session.groupId
                              ? (target) =>
                                  assignSession.mutate({
                                    sessionId: target.sessionId,
                                    groupId: '',
                                  })
                              : undefined
                          }
                          onShare={canShare(session) ? setShareTarget : undefined}
                          onRestore={(target) => restoreSession.mutate(target.sessionId)}
                        />
                      )}
                    />
                  </div>
                ) : null}

                {sessions.isError ? (
                  <EmptyState
                    title="Could not load sessions"
                    description={(sessions.error as Error).message}
                    action={
                      <Button size="sm" onClick={() => sessions.refetch()}>
                        Retry
                      </Button>
                    }
                  />
                ) : browsing ? (
                  sessions.data?.hasMore ? (
                    <button
                      type="button"
                      onClick={() => setLimit((value) => value + PAGE_STEP)}
                      disabled={sessions.isFetching}
                      className="btn-elevated mt-2 w-full rounded-lg border border-border bg-bg-subtle/60 py-2 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted"
                    >
                      {sessions.isFetching ? 'Loading…' : 'Load more sessions'}
                    </button>
                  ) : null
                ) : (
                  <SessionList
                    sessions={listItems}
                    selectedId={selectedId}
                    onSelect={selectSessionForTyping}
                    loading={sessions.isLoading}
                    hasMore={sessions.data?.hasMore ?? false}
                    onLoadMore={() => setLimit((value) => value + PAGE_STEP)}
                    loadingMore={sessions.isFetching && !sessions.isLoading}
                    onRename={(target) => {
                      setRenameDraft(sessionLabel(target));
                      setRenameTarget(target);
                    }}
                    onArchive={setArchiveTarget}
                    onUngroup={(target) =>
                      assignSession.mutate({
                        sessionId: target.sessionId,
                        groupId: '',
                      })
                    }
                    onShare={setShareTarget}
                    canShare={canShare}
                    onRestore={(target) => restoreSession.mutate(target.sessionId)}
                  />
                )}
              </div>
            </div>
            {/* The other areas' section lists, in the same place. */}
            {area === 'tasks' && <TasksRail scope={taskScope} onScope={(sc) => (setTaskScope(sc), setPhonePane('page'))} titleOf={taskSessionTitle} />}
            {area === 'inbox' && (
              <InboxRail
                filter={inboxFilter}
                onFilter={(f) => (setInboxFilter(f), setPhonePane('page'))}
                onManage={() => {
                  openPreferencesRef.current('connectors');
                }}
              />
            )}
            {area === 'voice' && <VoiceRail tab={voiceTab} onTab={(t) => (setVoiceTab(t), setPhonePane('page'))} />}
            {area !== 'sessions' && area !== 'tasks' && area !== 'inbox' && area !== 'voice' && activeArea && (
              <AreaRail
                title={activeArea.title}
                sections={activeArea.sections}
                active={pickSection(activeArea.sections, areaSection)?.id ?? ''}
                onSelect={(id) => (goArea(area, id), setPhonePane('page'))}
                foldable={area === 'library' ? [LIBRARY_ADVANCED] : undefined}
              />
            )}
            {/* The dock (ROADMAP N1): switches the whole app between areas. The
              ui-lib Dock, laid horizontally along the bottom of the left bar. */}
            {compact ? null : (
              <div className="shrink-0 px-3 pb-3 pt-2" data-testid="area-dock">
                <Dock
                  orientation="horizontal"
                  label="Areas"
                  className={
                    simpleDock
                      ? 'w-full !gap-0 !px-1.5 !pt-1 !pb-1.5 [&>div]:!h-[46px] [&>div]:!w-auto [&>div]:min-w-0 [&>div]:flex-1 [&_button]:!h-[46px] [&_span.rounded-full.pointer-events-none]:!bottom-[-5px] [&_button]:!w-14 [&_button]:max-w-full'
                      : 'mx-auto w-fit'
                  }
                >
                  {dockAreas.map((entry, index) => (
                    <Fragment key={entry.area}>
                      {entry.separatorBefore && index > 0 && <DockSeparator />}
                      <DockSlot label={entry.label} hint={`⌘⌥${index + 1}`} active={area === entry.area} badge={entry.badge} onClick={() => goArea(entry.area)}>
                        {/* Fluent Color, from the UI library: full colour in the
                        dock, dimmed when not the current area so the active
                        one still reads at a glance. */}
                        <span aria-hidden className={`flex flex-col items-center ${simpleDock ? 'gap-px' : ''} ${area === entry.area ? '' : 'opacity-70 saturate-[.85]'}`}>
                          <ColorIcon name={entry.icon} size={simpleDock ? 18 : 22} desaturate={false} />
                          {/* Simple: the word under the icon, so a first-time person is not left guessing what four pictures are. */}
                          {simpleDock && (
                            <span data-testid="dock-word" className={`text-[12px] font-medium leading-none ${area === entry.area ? 'text-fg' : 'text-fg-muted'}`}>
                              {entry.title}
                            </span>
                          )}
                        </span>
                        {/* Running agents: the count in a small chip on the
                        opposite corner from the needs-you badge, pulsing
                        like the running state elsewhere. */}
                        {entry.running ? (
                          <span
                            aria-hidden
                            data-testid="dock-running"
                            className={`absolute -bottom-1 -right-1 grid h-4 min-w-[16px] place-items-center rounded-full bg-bg-elevated px-[3px] text-[12px] font-semibold leading-none text-brand-300 ring-1 ring-brand-500/60`}
                            title={`${entry.running} running`}
                          >
                            {entry.running > 99 ? '99+' : entry.running}
                          </span>
                        ) : null}
                      </DockSlot>
                    </Fragment>
                  ))}
                </Dock>
              </div>
            )}
          </div>
        </aside>

        {/* Header and content share a column, so the header spans the main
            pane only and the sidebar reaches the full window height. */}
        {/* Hidden with its content on a phone, not just narrowed.

            `<main>` already went away when the list was showing, but this
            column did not, so it stayed in the flex row as a 23px sliver
            holding the header: New session, the notifications bell and the
            account menu were all technically visible and none of them was
            reachable. On a phone the list and the session are one pane at a
            time, and the column has to obey that too. */}
        <div
          className={[
            detailHidden ? 'hidden' : 'flex',
            'min-h-0 min-w-0 flex-1 flex-col',
            // The left pane folded to a floating top row: the page takes the
            // full width, its own header moved clear of that row.
            railCollapsed && !compact ? 'rail-collapsed' : '',
          ].join(' ')}
        >
          <PhoneBackProvider
            back={
              // Pages other than Sessions on a phone: back to the folders (Inbox), lists
              // (Tasks) or sections. The Inbox reading a message supplies its own.
              compact && area !== 'sessions'
                ? {
                    label: area === 'inbox' ? 'Back to folders' : area === 'tasks' ? 'Back to lists' : 'Back to sections',
                    run: () => setPhonePane('rail'),
                  }
                : null
            }
          >
            {/* The search field that used to live in a header here moved into
            the sidebar's own row, beside the notifications bell (see the
            `HeaderIcon` above `Switchboard`'s brand row). That header
            existed only to hold the field, which is also what made it
            disappear below `md`: the icon button has no such reason to
            hide, so the search is now reachable in every layout, not just
            a desktop-width one. */}
            <Onboarding onOpenTalk={() => goArea('voice')} />
            {area === 'voice' && (
              <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden" data-area="voice" data-find-area="page" data-find-label="Voice">
                <TalkPage embedded tab={voiceTab} onTab={setVoiceTab} />
              </main>
            )}
            {area === 'tasks' && (
              <main className="min-h-0 min-w-0 flex-1 overflow-hidden" data-area="tasks" data-find-area="page" data-find-label="Tasks">
                <TasksPage
                  scope={taskScope}
                  onScope={setTaskScope}
                  onOpenSession={(id) => {
                    // A task made from an inbox item opens the Inbox, not a session.
                    if (id.startsWith('inbox:')) {
                      setInboxFilter({
                        view: 'waiting',
                        itemId: id.slice('inbox:'.length),
                      });
                      goArea('inbox');
                    } else setSelectedId(id);
                  }}
                  onOpenInboxItem={(item) => {
                    // Straight to that message, in the view where it now is.
                    setInboxFilter({
                      view: item.status === 'pending' ? 'waiting' : item.status,
                      itemId: item.id,
                    });
                    goArea('inbox');
                  }}
                  runtimeOf={(id) => sessions.data?.items.find((s) => s.sessionId === id)?.runtime}
                  titleOf={taskSessionTitle}
                />
              </main>
            )}
            <SessionDrawer
              sessionId={area === 'inbox' || area === 'library' ? peekSessionId : null}
              title={peekSessionId ? taskSessionTitle(peekSessionId) : undefined}
              events={peekSessionId ? (eventsBySession[peekSessionId] ?? []) : []}
              rehydrateKey={rehydrateKey}
              onClose={() => setPeekSessionId(null)}
              onOpenFull={(id) => {
                setPeekSessionId(null);
                setSelectedId(id);
              }}
            />
            {area === 'inbox' && (
              <main className="relative min-h-0 min-w-0 flex-1 overflow-hidden" data-area="inbox">
                <InboxPage
                  filter={inboxFilter}
                  onFilter={setInboxFilter}
                  // Opens beside the message, in a drawer: you stay in the Inbox. A loop is not a session: it opens in Sessions.
                  onOpenSession={(id) => (isLoopKey(id) ? setSelectedId(id) : setPeekSessionId(id))}
                  onStartSession={async (input) => (await composeSession.mutateAsync(input)).sessionId}
                  onActivity={maybeAskWhy}
                  onManageRules={() => {
                    openPreferencesRef.current('connectors');
                  }}
                />
              </main>
            )}
            {area !== 'sessions' && area !== 'tasks' && area !== 'inbox' && area !== 'voice' && activeArea && (
              <main className="min-h-0 min-w-0 flex-1 overflow-hidden" data-area={area} data-find-area="page" data-find-label="this page">
                <SessionEventsProvider eventsBySession={eventsBySession} rehydrateKey={rehydrateKey}>
                  <AreaPage section={pickSection(activeArea.sections, areaSection)} />
                </SessionEventsProvider>
              </main>
            )}
          </PhoneBackProvider>
          <main
            data-find-area="page"
            data-find-label="this session"
            className={
              detailHidden || area !== 'sessions'
                ? 'hidden'
                : // Not a card. The sidebar is the panel; the main pane is the
                  // page it sits against.
                  //
                  // Two surfaces side by side made the app read as two competing
                  // panels, and a rounded box inside a rounded box wastes width
                  // that dense reading matter wants. Legibility over the artwork
                  // is handled where it belongs, by the backdrop scrim in
                  // index.css, rather than by giving this pane its own glass.
                  'flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden'
            }
          >
            {!compact && (
              <TabStrip
                tabs={tabsApi.tabs}
                sessionsById={sessionsById}
                loopsById={loopsById}
                onActivate={tabsApi.activate}
                onClose={tabsApi.close}
                onTogglePin={tabsApi.togglePin}
                onMove={tabsApi.move}
                onContextMenu={(id, at) => setTabMenu({ id, ...at })}
              />
            )}
            <div className="min-h-0 flex-1">
              {isLoopKey(selectedId) ? (
                // A loop opens in the same pane as a session, wide: its agents side by side and the hand-offs under them.
                <div className="h-full overflow-y-auto px-4 py-3" data-testid="loop-tab">
                  <LoopDetail key={selectedId} id={loopIdOfKey(selectedId)} onBack={compact ? () => setSelectedId(null) : undefined} onOpenSession={(id) => tabsApi.openPinned(id)} />
                </div>
              ) : selectedId && selectedPage ? (
                <SessionPage key={selectedKey} sessionId={selectedId} page={selectedPage} session={sessionsById.get(selectedId)} onOpenSession={() => setSelectedId(selectedId)} />
              ) : selectedId ? (
                <SessionDetail
                  key={selectedId}
                  onEngaged={() => tabsApi.engage(selectedId)}
                  // A fork opens in a pinned tab beside the original (S1).
                  onForked={(id) => tabsApi.openPinned(id)}
                  // A long panel section at full width, pinned beside the
                  // conversation it belongs to (T3).
                  onOpenPage={(page) => tabsApi.openPinned(pageTabKey(selectedId, page))}
                  sessionId={selectedId}
                  events={eventsBySession[selectedId] ?? []}
                  rehydrateKey={rehydrateKey}
                  focusRequest={composerFocusRequest}
                  // Only on a phone, where the list is not on screen to go back to.
                  // On a desktop the sidebar is still right there, so a Back control
                  // would be a second way to do what clicking the list already does.
                  onBack={compact ? () => setSelectedId(null) : undefined}
                  // An archived session drops out of the list, so keeping it selected
                  // would leave the pane showing something the sidebar no longer has.
                  onArchived={() => {
                    tabsApi.forget(selectedId);
                    setSelectedId(null);
                  }}
                />
              ) : (
                /* Not an empty state. This pane is three quarters of the window,
               and the question you arrive with — is anything waiting for me —
               is one the sidebar cannot answer, because it is sorted by
               recency and scoped by filters you may have set an hour ago. */
                <Overview
                  sessions={items}
                  /* Whether anything is being narrowed away. The page's `total` is
                 the count after filtering, so it is zero exactly when `items`
                 is, and could never tell these two cases apart. The filter
                 state is the client's own and is always right. */
                  filtered={filter !== 'ALL' || sinceHours > 0 || !showEmpty}
                  loading={sessions.isLoading}
                  onOpenSession={setSelectedId}
                  eventsBySession={eventsBySession}
                  /* Only the first name: the headline is a greeting, and
                 "What are we building, Bhargava Ramachandran?" is a form
                 letter. */
                  userName={me.data?.name?.trim().split(/\s+/)[0] ?? null}
                  /* Only once the unfiltered question has actually been answered.
                 `items.length === 0` during the first fetch is a loading state
                 wearing an empty list's clothes. */
                  firstTime={anySession.data ? anySession.data.items.length === 0 : undefined}
                  onCompose={(input) => composeSession.mutate(input)}
                  focusRequest={homeBoxFocus}
                  intoGroup={createInGroup ? groupNameById(groups.data?.items ?? [], createInGroup) : undefined}
                  onDropGroup={() => setCreateInGroup(null)}
                  onResume={() => setShowCreate('resume')}
                  onImport={() => setShowCreate('import')}
                  composing={composeSession.isPending}
                  composeError={composeSession.isError ? (composeSession.error as Error).message : null}
                />
              )}
            </div>
          </main>
        </div>
      </div>

      {/* Rename, from either the sidebar row or the search results. A Modal rather
          than window.prompt: promptable dialogs cannot be styled or tested, and are
          blocked outright in some embedded browsers. */}
      <Modal open={renameTarget !== null} onClose={() => setRenameTarget(null)} title="Rename session">
        <form
          className="space-y-3"
          onSubmit={(event) => {
            event.preventDefault();
            const next = renameDraft.trim();
            const target = renameTarget;
            if (!target) return;
            // An empty name would leave the session with no readable label at all.
            if (!next || next === sessionLabel(target)) {
              setRenameTarget(null);
              return;
            }
            renameSession.mutate({ id: target.sessionId, title: next });
          }}
        >
          <Input autoFocus aria-label="New session name" value={renameDraft} onChange={(event) => setRenameDraft(event.target.value)} placeholder="Session name" />
          <p className="text-xs text-fg-muted">This renames the session in jcode itself, so other clients see it too.</p>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => setRenameTarget(null)}>
              Cancel
            </Button>
            <Button type="submit" disabled={renameSession.isPending}>
              {renameSession.isPending ? 'Saving' : 'Save'}
            </Button>
          </div>
        </form>
      </Modal>

      {/* Mounted only while a row asked for it, so the dialog's queries do not
          run for every session in the sidebar. */}
      {shareTarget && <ShareDialog sessionId={shareTarget.sessionId} open onClose={() => setShareTarget(null)} />}

      {/* Archive is the strongest action available: protocol v1 has no session
          deletion, so the wording must not imply anything was destroyed. */}
      {/* The tab's right-click menu (T1/T7): what the header's menu held for
          the session as a whole, beside the tab's own pin and close. */}
      {tabMenu && (
        <>
          <div
            className="fixed inset-0 z-40"
            onClick={() => setTabMenu(null)}
            onContextMenu={(e) => {
              e.preventDefault();
              setTabMenu(null);
            }}
            aria-hidden
          />
          <div
            role="menu"
            aria-label="Tab actions"
            data-testid="tab-menu"
            style={{ left: tabMenu.x, top: tabMenu.y }}
            className="fixed z-50 w-52 rounded-lg border border-border bg-bg-elevated p-1 text-[13px] shadow-lg"
            onKeyDown={(e) => e.key === 'Escape' && setTabMenu(null)}
          >
            {(() => {
              const id = tabMenu.id;
              const session = sessionsById.get(parseTabKey(id).sessionId);
              const pinned = tabsApi.tabs.pinned.includes(id);
              const item = (label: string, icon: string, run: () => void, opts: { danger?: boolean; disabled?: boolean } = {}) => (
                <button
                  key={label}
                  type="button"
                  role="menuitem"
                  disabled={opts.disabled}
                  onClick={() => {
                    setTabMenu(null);
                    run();
                  }}
                  className={`flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left disabled:opacity-40 ${opts.danger ? 'text-danger hover:bg-danger/10' : 'text-fg-muted hover:bg-bg-muted hover:text-fg'}`}
                >
                  <UIcon name={icon} size={15} aria-hidden />
                  {label}
                </button>
              );
              return (
                <>
                  {item(pinned ? 'Unpin tab' : 'Keep tab open', pinned ? 'solar:pin-bold' : 'solar:pin-linear', () => tabsApi.togglePin(id))}
                  {item('Close tab', 'solar:close-square-linear', () => tabsApi.close(id))}
                  {item('Close other tabs', 'solar:close-square-linear', () => tabsApi.closeOthers(id), {
                    disabled: tabsApi.tabs.pinned.length + (tabsApi.tabs.preview ? 1 : 0) < 2,
                  })}
                  <div className="my-1 h-px bg-border/70" />
                  {item(
                    'Rename session',
                    'solar:pen-new-square-bold-duotone',
                    () => {
                      if (!session) return;
                      setRenameDraft(sessionLabel(session));
                      setRenameTarget(session);
                    },
                    { disabled: !session },
                  )}
                  {item('Share session', 'solar:users-group-rounded-bold-duotone', () => session && setShareTarget(session), { disabled: !session || !canShare(session) })}
                  {item('Archive session', 'solar:archive-down-minimlistic-bold-duotone', () => session && setArchiveTarget(session), { danger: true, disabled: !session })}
                </>
              );
            })()}
          </div>
        </>
      )}
      <ConfirmDialog
        open={archiveTarget !== null}
        onClose={() => setArchiveTarget(null)}
        onConfirm={() => archiveTarget && archiveSession.mutate(archiveTarget.sessionId)}
        pending={archiveSession.isPending}
        tone="warning"
        title={archiveTarget ? `Archive "${sessionLabel(archiveTarget)}"?` : 'Archive session'}
        description="Archiving hides the session from the list. The transcript is kept and you can restore it later. jcode has no way to delete a session, so nothing is erased."
        confirmLabel="Archive"
      />

      {/* Deleting a group used to fire on the first click: the row's delete
          button sat beside rename and new-session, all styled the same, and
          nothing distinguished "gone for good" from the two reversible
          actions next to it. The group's sessions survive (they fall back to
          unfiled), but the group itself and any subgroups do not, which is
          worth a second click to confirm. */}
      <ConfirmDialog
        open={deleteGroupTarget !== null}
        onClose={() => setDeleteGroupTarget(null)}
        onConfirm={() => deleteGroupTarget && deleteGroup.mutate(deleteGroupTarget.id)}
        pending={deleteGroup.isPending}
        tone="danger"
        title={deleteGroupTarget ? `Delete "${deleteGroupTarget.name}"?` : 'Delete group'}
        description={
          deleteGroupTarget && (deleteGroupTarget.children?.length ?? 0) > 0
            ? 'This also deletes every subgroup inside it. Sessions filed here are not deleted: they fall back to unfiled.'
            : 'Sessions filed here are not deleted: they fall back to unfiled. This cannot be undone.'
        }
        confirmLabel="Delete"
      />

      {sessionActionError && (
        <div role="alert" className="fixed bottom-4 left-1/2 z-50 -translate-x-1/2 rounded-lg border border-danger/40 bg-bg px-4 py-2 text-xs text-danger shadow-lg">
          {sessionActionError}
          <button type="button" onClick={() => setSessionActionError(null)} className="ml-3 underline decoration-dotted">
            Dismiss
          </button>
        </div>
      )}

      {/* The page-aware assistant, bottom right on every screen (⌘J). */}
      {/* On a phone it opens full screen from the centre of the tab bar. */}
      {/* In the Mac app the floating pet is the assistant (chat and voice);
          this window only lends it what is on screen and runs its actions. */}
      {petAssistant() ? <PetAssistantLink /> : <Assistant fullScreen={compact} />}
      {/* Recording started from the pet's chat, wherever you are. */}
      {petAssistant() && <BackgroundRecorder />}
      {/* The one live recording: runs whatever page is open, until Stop. */}
      <RecordingHost />
      {/* ? shows every shortcut (E4). */}
      {!compact && <KeyboardMap />}
      {/* The phone's tab bar: outside the panes, so it stays when one hides. */}
      {compact && (
        <PhoneTabBar
          areas={dockAreas.map((e) => ({
            area: e.area,
            label: e.label,
            icon: e.icon,
            badge: e.badge,
          }))}
          active={area}
          onArea={(a) => (a === area ? setPhonePane('page') : goArea(a as Area))}
        />
      )}
      {/* Banners for new mail and chats, per Preferences → Notifications (D5). */}
      {inboxAvailable && <InboxNotifier onOpen={(id) => window.dispatchEvent(new CustomEvent('dispatch:open-inbox-item', { detail: { id } }))} />}
      {/* An AI app's sends, held for your yes (MCP Phase 0). */}
      <ApprovalsTray />
      {/* "Sending in 10s · Undo" (Inbox v2, B7). */}
      <OutboxNoteBar />
      <FindBar />

      {showNewLoop && <NewLoopModal onClose={() => setShowNewLoop(false)} />}

      {showCreate && (
        <CreateSessionModal
          mode={showCreate}
          onClose={() => setShowCreate(null)}
          onImported={(id, groupId) => {
            setShowCreate(null);
            if (groupId) assignSession.mutate({ sessionId: id, groupId });
            setSelectedId(id);
            void queryClient.invalidateQueries({ queryKey: ['sessions'] });
          }}
          onResumed={(id) => {
            setShowCreate(null);
            // Not filed anywhere: an existing session already lives wherever the user put it.
            setSelectedId(id);
          }}
        />
      )}

      {/* One place to reach any session or action by name. */}
      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        items={paletteItems}
        placeholder="Jump to a session, or run an action…"
        empty="Nothing matches. Try a project name or a status like running."
      />

      {/* No toast for a notification-permission failure. It is reported inside
          the panel, beside the switch that caused it, which is where the user is
          looking; a corner toast said the same thing a second time and in a
          place unrelated to the control. */}
    </div>
  );
}

/**
 * A header action.
 *
 * The header used to carry four text buttons, which is a lot of prose for a bar
 * whose job is to stay out of the way. Icons buy that space back, but an icon
 * alone is a guess: every one is labelled for screen readers and carries a
 * tooltip so the meaning is one hover away rather than something to learn.
 */
/**
 * Back and forward through the sessions visited in this window.
 *
 * One pill split in two, as Safari and Finder draw it, placed right after the
 * traffic lights so it reads as window chrome rather than as a page control.
 * Only in the native macOS app: a browser tab already has these buttons in its
 * own toolbar, and a second pair in the page would be two of the same thing.
 * Disabled, not hidden, at either end, so the control does not jump about.
 */
function SessionHistoryButtons() {
  const { canBack, canForward, back, forward } = useSessionHistory();
  const half = 'grid h-8 w-7 place-items-center text-fg-muted transition-colors hover:bg-bg-subtle/60 hover:text-fg disabled:pointer-events-none disabled:opacity-35';
  return (
    <div role="group" aria-label="Session history" className="session-history hidden h-8 shrink-0 items-center overflow-hidden rounded-lg border border-border">
      <Tooltip content="Previous session  ⌘[" side="bottom">
        <button type="button" aria-label="Previous session" disabled={!canBack} onClick={back} className={half}>
          <UIcon name="solar:alt-arrow-left-linear" size={16} />
        </button>
      </Tooltip>
      <span aria-hidden className="h-4 w-px bg-border" />
      <Tooltip content="Next session  ⌘]" side="bottom">
        <button type="button" aria-label="Next session" disabled={!canForward} onClick={forward} className={half}>
          <UIcon name="solar:alt-arrow-right-linear" size={16} />
        </button>
      </Tooltip>
    </div>
  );
}

function HeaderIcon({
  icon,
  label,
  hint,
  onClick,
  pressed,
  emphasis,
  badge,
  suppressTooltip,
}: {
  icon: string;
  label: string;
  /** A keyboard shortcut shown beside the label, e.g. ⌘K. */
  hint?: string;
  onClick: () => void;
  /** Set for a toggle, so the control reports its state rather than implying it. */
  pressed?: boolean;
  /** The primary action, which stays visually distinct from the rest. */
  emphasis?: boolean;
  /**
   * A count drawn on the icon. Zero renders nothing: a badge reading "0" is
   * noise, and its absence already says the same thing.
   */
  badge?: number;
  /**
   * Hide the tooltip.
   *
   * Set while this control's own popover is open: the tooltip is anchored to the
   * same spot and drew straight over the panel it had just opened, describing
   * something the user is already looking at.
   */
  suppressTooltip?: boolean;
}) {
  const button = (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      aria-pressed={pressed}
      className={[
        'relative grid h-8 w-8 place-items-center rounded-lg border transition-colors',
        emphasis
          ? 'border-brand-500/50 bg-brand-500/15 text-brand-300 hover:bg-brand-500/25'
          : pressed
            ? 'border-brand-500/50 bg-brand-500/10 text-brand-300'
            : 'border-border text-fg-muted hover:bg-bg-subtle/60 hover:text-fg',
      ].join(' ')}
    >
      <UIcon name={icon} size={16} aria-hidden />
      {badge !== undefined && badge > 0 && (
        // Overlaid on the icon rather than beside it, so the control keeps its
        // 32px square and the row of header icons stays evenly spaced however
        // many notifications there are. A count past 9 becomes 9+ for the same
        // reason: the badge must not change the button's width.
        <span aria-hidden className="absolute -right-1 -top-1 grid h-[15px] min-w-[15px] place-items-center rounded-full bg-warning px-1 text-[12px] font-semibold leading-none text-bg">
          {badge > 9 ? '9+' : badge}
        </span>
      )}
    </button>
  );

  if (suppressTooltip) return button;

  return (
    <Tooltip
      content={
        <span className="flex items-center gap-2">
          {label}
          {hint && <kbd className="rounded bg-white/10 px-1 font-mono text-[12px]">{hint}</kbd>}
        </span>
      }
      side="bottom"
    >
      {button}
    </Tooltip>
  );
}

/** Find a group's name anywhere in the nested tree, for the note under the first page's box. */
function groupNameById(groups: Group[], id: string): string | undefined {
  for (const group of groups) {
    if (group.id === id) return group.name;
    const nested = groupNameById(group.children ?? [], id);
    if (nested) return nested;
  }
  return undefined;
}

/** Same walk as `groupNameById`, but for the whole record: the confirm
 *  dialog for deleting a group needs more than the name (a subgroup count,
 *  say), and groups nest arbitrarily deep, so a flat `.find` on the top
 *  level misses anything filed under another group. */
function groupById(groups: Group[], id: string): Group | undefined {
  for (const group of groups) {
    if (group.id === id) return group;
    const nested = groupById(group.children ?? [], id);
    if (nested) return nested;
  }
  return undefined;
}

/**
 * Resume or import a session. Starting a new one is not here any more: that is the message box on the first page (no popup).
 */
function CreateSessionModal({
  mode,
  onClose,
  onResumed,
  onImported,
}: {
  mode: 'resume' | 'import';
  onClose: () => void;
  /** An existing session to open. Not filed anywhere: it already lives where the user put it. */
  onResumed: (sessionId: string) => void;
  onImported: (sessionId: string, groupId: string | null) => void;
}) {
  return (
    <Modal open onClose={onClose} size="xl" title={mode === 'resume' ? 'Resume a session' : 'Import a session'}>
      <div className="space-y-3">
        {mode === 'resume' ? (
          <ResumeSessionPicker onResume={onResumed} />
        ) : (
          // A transcript from a session's Export menu, continued as a new session with its conversation carried over as context.
          <ImportSession onImported={(id, groupId) => onImported(id, groupId)} draftKey={`${NEW_SESSION_DRAFT}.import`} initialGroupId={null} />
        )}
      </div>
    </Modal>
  );
}

/**
 * The Mac app: the floating pet chats, this window answers its questions
 * about the page (lib/petBridge.ts). ⌘J and "open the assistant" requests
 * (the phone layout's centre button never applies here) go to the pet.
 */
function PetAssistantLink() {
  useEffect(() => installAssistantBridge(), []);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'j') {
        e.preventDefault();
        openPetChat(false);
      }
    };
    const onOpen = (e: Event) => openPetChat(!!(e as CustomEvent<{ voice?: boolean }>).detail?.voice);
    window.addEventListener('keydown', onKey);
    window.addEventListener('assistant:open', onOpen);
    return () => (window.removeEventListener('keydown', onKey), window.removeEventListener('assistant:open', onOpen));
  }, []);
  return null;
}
