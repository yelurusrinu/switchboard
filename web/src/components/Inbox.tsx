import { Fragment, useDeferredValue, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { VDots } from './VDots';
import { keepPreviousData, useInfiniteQuery, useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { canUseWhatsApp, whatsappWindow, loadOlderMessages, cancelOlderMessages, onWhatsAppHistory, type HistoryProgress } from '../lib/whatsappBridge';
import { Avatar, Button, Kbd, MarkdownView, Modal, Popover, ResizeHandle, Spinner, UIcon } from '@equal-work/ui';
import { createPortal } from 'react-dom';
import { inboxSimple, useInboxSimple } from '../lib/inboxSimple';
import { InboxGuide } from './InboxGuide';
import { drawerNow, useDrawerMode } from '../lib/useDrawerMode';
import { useAiPanelShown, setAiPanelShown } from '../lib/aiPanel';
import { answerPlainQuestion, noteHtmlSwitch, notePlainSwitch, useMailView } from '../lib/mailView';
import { moveItem, nudgeItem, RAIL_GROUP_LABEL, RAIL_ORDER_EVENT, readOrder, writeOrder, type RailId, type RailOrder, type RailPlace } from '../lib/railOrder';
import { trackOutbox } from '../lib/outbox';
import { sendWarnings } from './OutboxNote';
import { ProviderSignature, signatureFromProvider, signatureHtml } from './Signatures';
import { GenerateNew } from './GenerateNew';
import { PlanDay } from './PlanDay';
import { findCallLinks } from '../lib/callLinks';
import { useIsCompact } from '../lib/useIsCompact';
import { PhoneBack } from '../lib/phoneBack';
import { MyTasks, myTask, taskFolder, useAllTasks } from './Tasks';
import { MEETING_EVENT, MeetingPage, StartRecording, type RecordingRequest } from './Meetings';
import { liveRecording } from '../lib/liveRecording';
import { digestOff, setDigestOff, type Digest } from '../lib/digest';
import { interruptOn } from '../lib/interrupts';
import { focusUntil, notifyNewItems, passesFocus, readNotifyPrefs, setFocus, shouldNotify, writeNotifyPrefs } from '../lib/inboxNotify';
import { currentPermission, notificationsEnabled } from '../lib/notifications';
import { api, isMailSource, type CustomAction, type InboxAction, type InboxActivityInput, type InboxItem, type InboxSource, type InboxSourceState, type Runtime, type ChatSummary, type ChatThreadSummary, type PersonPage, type SlackFullMessage, type GmailAttachment, type TeamsMember, type SlackPersonRef, type View } from '../lib/api';
import { SourceIcon } from './SourceIcon';
import { RoutineLine } from './RoutineLine';
import { SetUpAppButton } from './AppSetup';
import { dragFor, endMailDrag, MOVE_EVENT, readDrop, requestMove, startMailDrag, type MoveRequest } from '../lib/mailDrag';
import { sessionLabel } from './StateBadge';
import { QUERY_HELP, isStructured, matchQuery } from '../lib/inboxQuery';
import { mentionAt, suggest, toSlackMarkup, type Picked } from '../lib/slackMentions';
import { AgentList, ExpertPicker, ExpertStatus, HandoverDialog, composeHandover, handoverBrief, handoverContext, type HandoverTarget } from './Handover';
import { useAssistantProvider } from '../lib/assistant';
import { toolAction } from '../lib/tools';
import { MailTrail } from './MailTrail';
import { MailEditor, keptNames, outFiles, type MailAttachment } from './MailEditor';
import { DropToAttach } from './DropToAttach';
import { editorIn, replaceInHtml, replacePicked, selectionOf, type MailSelection } from '../lib/mailSelection';
import { TextWandButton, WandError, useInboxWand, useRichWand, useTextWand } from './TextWand';
import { installUndoKeys, pushUndo, redo as redoAction, undo as undoAction, useUndo } from '../lib/undo';
import { applyMrkdwn, emojiAt, fileToOut, fmtSize, hasFormatting, htmlToText as editorText, textToHtml, type Mrkdwn, type OutFile } from '../lib/compose';
import { emojify, searchEmoji } from '../lib/slackEmoji';
import { slackPlain, slackTokens, type SlackToken } from '../lib/slackFormat';
import { copyRich } from '../lib/copyRich';
import { copyableMailHtml } from '../lib/mailHtml';
import { ImageViewer } from './ImageViewer';
import { SUGGESTION_META, triageEnabled, useTriage } from '../lib/triage';
import { InboxMap, mapOrder, nextOnMap } from './InboxMap';
import { ViewPage } from './Views';
import { ViewWizard } from './ViewWizard';
import { useRemoveView } from './RemoveView';
import { BRIEF_PROMPT } from '../lib/viewWizard';
import { spacesFromItems } from '../lib/inboxSpaces';
import { groupItems, groupedOrder, showsIssueHeading } from '../lib/groupedList';
import { petNewsOn, setPetNews } from '../lib/petNews';
import { petIsAlive } from '../lib/petAlive';
import { BulkGroupButton, GroupChip } from './GroupChip';
import { ACTION_SUGGESTION_EVENT, ActionEditor, ActionSuggestionCard, EDIT_ACTION_EVENT, RUN_ACTION_EVENT, ThreadActionButtons, mergeAdded, useCustomActions } from './CustomActions';
import { inView, folderOf, splitCounts } from '../lib/inboxRules';
export { inView, folderOf, splitCounts };
import { useInboxPage, useNewestWaiting, INBOX_PAGE_SIZE } from '../lib/useInboxPage';
import { loadInboxCounts, loadInboxState, loadInboxItem, loadInboxBrief, patchInboxPages, wholeInbox } from '../lib/inboxLoad';
import { clearReplyDraft, hasWrittenText, readReplyDraft, restoreKeptText, useHasReplyDraft, useKeptText, writeReplyDraft } from '../lib/replyDrafts';
import { dropGeneration, useGeneration } from '../lib/backgroundGenerate';

/**
 * The Inbox (ROADMAP I1): Gmail threads and Slack messages waiting on you,
 * in one list, with the thread beside it and the next action one key away.
 *
 * The connectors and their rules come from equal-focus (see
 * backend/internal/inbox); the view is new. It is built for the one job an
 * inbox has, getting to zero: a quiet list you move through with j and k, a
 * reading pane that shows the whole conversation, and actions that each
 * remove the item from view (done, snooze) or hand it on (task, agent).
 */

export type InboxActivityEvent = { item: InboxItem; action: InboxAction; secondsOpen?: number; sessionId?: string; note?: string; via?: string };


/**
 * Drafts waiting to be sent, read live from every mail account (Gmail and
 * Outlook), newest first. Shared by the left bar's count and the list.
 *
 * A draft is usually finished in the mail app itself (Gmail's own tab), where this page cannot see it go. So
 * the list is read again whenever the window comes back to the front (the app turns refetch-on-focus off for
 * everything else), and every 30 seconds while the Drafts list is the one on screen, and every 2 minutes
 * otherwise (the left bar's count). Without that a draft sent from Gmail stayed here until the next 5 minute read.
 */
export function useDrafts(enabled = true, watching = false) {
  const queryClient = useQueryClient();
  // The window coming back to the front (a click on it, switching back from the browser or the mail app). Asked
  // for here, not left to the library's own focus handling, which the app turns off and which a Mac window
  // does not always raise.
  useEffect(() => {
    if (!enabled) return;
    const back = () => void queryClient.invalidateQueries({ queryKey: ['inbox-drafts'] });
    const visible = () => document.visibilityState === 'visible' && back();
    window.addEventListener('focus', back);
    document.addEventListener('visibilitychange', visible);
    return () => {
      window.removeEventListener('focus', back);
      document.removeEventListener('visibilitychange', visible);
    };
  }, [enabled, queryClient]);
  return useQuery({
    queryKey: ['inbox-drafts'],
    queryFn: api.inboxDrafts,
    enabled,
    staleTime: 15_000,
    refetchInterval: watching ? 30_000 : 2 * 60_000,
    retry: 1,
  });
}

/** How the Inbox is laid out: rows by day, rows under their space and issue, or the map. */
export type Layout = 'list' | 'grouped' | 'map';

export type InboxFilter = {
  source?: InboxSource;
  /** One account of the source, when it has several ("gmail~2"). */
  conn?: string;
  /** A sub-folder of the source: a Gmail label, a Slack channel, "Direct messages". */
  folder?: string;
  view: 'waiting' | 'drafts' | 'snoozed' | 'done' | 'awaiting' | 'saved' | 'meetings' | 'tasks';
  /** A mail folder or label browsed live (B2): Sent, Archive, a label… */
  mailbox?: { conn: string; id: string; name: string };
  /** The chats browser (C1) or Slack threads (C2) of one chat account. */
  chats?: { conn: string; mode: 'chats' | 'threads'; name: string };
  /** One person's page (D2): everything with them, across sources. */
  person?: { name?: string; email?: string };
  /** Open this item (from a task's "Open in Inbox"). */
  itemId?: string;
};

const SOURCE_META: Record<InboxSource, { label: string }> = {
  gmail: { label: 'Gmail' },
  slack: { label: 'Slack' },
  outlook: { label: 'Outlook' },
  teams: { label: 'Teams' },
  github: { label: 'GitHub' },
  freshdesk: { label: 'Freshdesk' },
  whatsapp: { label: 'WhatsApp' },
  meetings: { label: 'Meetings' },
};

/**
 * The accounts and their state: which are connected, syncing, in error. No messages (those come a page at a
 * time, lib/useInboxPage.ts), so it is small and cheap to refresh while a sync runs. On a server without the
 * light route it is read from the whole list, which is then also where `items` comes from.
 */
export function useInbox() {
  return useQuery({
    queryKey: ['inbox', 'state'],
    queryFn: loadInboxState,
    // Faster while a sync runs, so new items appear as it finishes.
    refetchInterval: (q) => (Array.isArray(q.state.data?.sources) && q.state.data.sources.some((s) => s.syncing) ? 3_000 : 30_000),
    select: (d) => ({
      available: Boolean(d?.available),
      sources: Array.isArray(d?.sources) ? d.sources : [],
      durable: d?.durable,
      shared: Boolean(d?.shared),
    }),
  });
}

const store_kind = (conn: string) => (conn.includes('~') ? conn.slice(0, conn.indexOf('~')) : conn);

/** What the left bar counts and the Inbox badge shows: per view, account and folder. */
export function useInboxCounts(enabled = true) {
  return useQuery({
    queryKey: ['inbox', 'counts'],
    queryFn: loadInboxCounts,
    enabled,
    refetchInterval: 30_000,
    placeholderData: keepPreviousData,
  });
}

/** Items still waiting on you: the Inbox badge. */
export function inboxWaiting(items: InboxItem[] | undefined): number {
  return (items ?? []).filter((i) => i.status === 'pending').length;
}

/* ─────────────────────────── rail ─────────────────────────── */

/**
 * A click on a connector, one of its folders, a mailbox or a chat list: show that connector's "Waiting on you".
 *
 * Two things were wrong before. The click only changed the filter, so a view that was open stayed on top and nothing seemed to
 * happen. And it kept whatever view the person had been in (Done, Drafts), so Gmail could open on something else than what
 * needs them. Now the view and the brief close, and the list is Waiting on you, which is what a connector is opened for.
 */
function connectorFilter(f: InboxFilter): InboxFilter {
  return { ...f, view: 'waiting' };
}
function leaveViewForList() {
  markBriefClosed(true);
  window.dispatchEvent(new CustomEvent('dispatch:inbox-show', { detail: 'list' }));
}
/** What every connector-level row does with its click. */
function openConnectorWith(onFilter: (f: InboxFilter) => void) {
  return (f: InboxFilter) => {
    leaveViewForList();
    onFilter(connectorFilter(f));
  };
}

export function InboxRail({
  filter,
  onFilter,
  onManage,
}: {
  filter: InboxFilter;
  onFilter: (f: InboxFilter) => void;
  /** Open Preferences at Connectors. */
  onManage?: () => void;
}) {
  const inbox = useInbox();
  const openConnector = openConnectorWith(onFilter);
  // What the bar counts comes from the server, per view, account and folder: no message is downloaded for it.
  const countsQ = useInboxCounts();
  const viewCounts = countsQ.data?.views?.[filter.view];
  const drafts = useDrafts((inbox.data?.sources ?? []).some((s) => s.connected && (s.source === 'gmail' || s.source === 'outlook')));
  const connected = (inbox.data?.sources ?? []).filter((s) => s.connected);
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  // ⌘F in the left bar: narrow it to the entries whose name matches.
  const [railQuery, setRailQuery] = useState<string | null>(null);
  const railInput = useRef<HTMLInputElement>(null);
  const [railAsk, setRailAsk] = useState(0);
  useEffect(() => {
    const open = () => {
      setRailQuery((q) => q ?? '');
      setRailAsk((n) => n + 1);
    };
    window.addEventListener('wm-rail-find', open);
    return () => window.removeEventListener('wm-rail-find', open);
  }, []);
  // Focus once the box is on screen (it may have just been rendered).
  useEffect(() => {
    if (!railAsk) return;
    railInput.current?.focus();
    railInput.current?.select();
  }, [railAsk]);
  const rq = (railQuery ?? '').trim().toLowerCase();
  const railMatch = (label: string) => !rq || label.toLowerCase().includes(rq);
  // Pinned views (docs/PLAN-custom-views.md): your own, in the order you put them, under the Inbox group.
  const pinnedViews = useQuery({ queryKey: ['views'], queryFn: api.views, staleTime: 15_000, retry: 0, refetchInterval: (q) => ((Array.isArray(q.state.data?.views) ? q.state.data!.views : []).some((v) => v.refreshing) ? 3_000 : false) });
  const [viewShown, setViewShown] = useState<string | null>(null);
  useEffect(() => {
    const on = (e: Event) => setViewShown((e as CustomEvent<string | null>).detail ?? null);
    window.addEventListener('dispatch:view-shown', on);
    return () => window.removeEventListener('dispatch:view-shown', on);
  }, []);
  const [briefGone, setBriefGone] = useState(() => digestOff());
  useEffect(() => {
    const on = (e: Event) => setBriefGone(!!(e as CustomEvent<boolean>).detail);
    window.addEventListener('dispatch:digest-off', on);
    return () => window.removeEventListener('dispatch:digest-off', on);
  }, []);
  const myTasks = useAllTasks();
  const myOpen = (myTasks.data?.items ?? []).filter((t) => myTask(t) && t.status === 'open');
  const folderCounts = [...myOpen.reduce((m, t) => m.set(taskFolder(t), (m.get(taskFolder(t)) ?? 0) + 1), new Map<string, number>())].sort(([a], [b]) => (a === 'My tasks' ? -1 : b === 'My tasks' ? 1 : a.localeCompare(b)));
  const row = (selected: boolean, depth = 0) =>
    [
      'flex w-full items-center gap-2.5 rounded-lg py-1.5 pr-2.5 text-left text-[13px] transition-colors data-[drop-over]:bg-brand-500/25 data-[drop-over]:text-fg data-[drop-over]:ring-1 data-[drop-over]:ring-brand-500/60',
      depth ? 'pl-8' : 'pl-2.5',
      selected ? 'bg-brand-500/10 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg',
    ].join(' ');
  // Whether the page is showing the brief (it says so as it opens and closes).
  const [briefShown, setBriefShown] = useState(false);
  useEffect(() => {
    const on = (e: Event) => setBriefShown(!!(e as CustomEvent<boolean>).detail);
    window.addEventListener('dispatch:brief-shown', on);
    return () => window.removeEventListener('dispatch:brief-shown', on);
  }, []);
  // The connector tab shown (kept across launches).
  const [railTab, setRailTabState] = useState<string>(() => {
    try {
      const t = localStorage.getItem('dispatch.rail-tab') ?? 'all';
      return t === 'notes' ? 'all' : t;
    } catch {
      return 'all';
    }
  });
  const setRailTab = (t: string) => {
    setRailTabState(t);
    try {
      localStorage.setItem('dispatch.rail-tab', t);
    } catch {
      /* not kept */
    }
  };
  // The two groups at the top of the bar fold, so the bar has room for more views. Remembered per group.
  const [shut, setShutState] = useState<Record<string, boolean>>(() => {
    try {
      return JSON.parse(localStorage.getItem('dispatch.rail-shut') ?? '{}') as Record<string, boolean>;
    } catch {
      return {};
    }
  });
  const setShut = (key: string, value: boolean) =>
    setShutState((cur) => {
      const next = { ...cur, [key]: value };
      try {
        localStorage.setItem('dispatch.rail-shut', JSON.stringify(next));
      } catch {
        /* not kept */
      }
      return next;
    });
  // The Inbox group holds only the mail views, Waiting on you to Saved. Meeting notes and Tasks stand on their own.
  const views: { id: InboxFilter['view']; label: string; icon: string }[] = [
    { id: 'waiting', label: 'Waiting on you', icon: 'solar:inbox-in-bold-duotone' },
    { id: 'drafts', label: 'Drafts', icon: 'solar:pen-new-square-bold-duotone' },
    { id: 'snoozed', label: 'Snoozed', icon: 'solar:alarm-sleep-bold-duotone' },
    { id: 'done', label: 'Done', icon: 'solar:check-circle-bold-duotone' },
    { id: 'awaiting', label: 'Sent, awaiting reply', icon: 'solar:plain-3-bold-duotone' },
    { id: 'saved', label: 'Saved', icon: 'solar:star-bold-duotone' },
  ];
  // Simple: every navigation item is in view, with no fold: some loose at the top, the rest in one group, in the order you
  // arranged (drag a row, or Alt and the arrow keys). Show everything keeps the full bar.
  const simpleRail = useInboxSimple();
  const [order, setOrderState] = useState<RailOrder>(readOrder);
  useEffect(() => {
    const on = () => setOrderState(readOrder());
    window.addEventListener(RAIL_ORDER_EVENT, on);
    return () => window.removeEventListener(RAIL_ORDER_EVENT, on);
  }, []);
  const setOrder = (next: RailOrder) => (setOrderState(next), writeOrder(next));
  const dragging = useRef<RailId | null>(null);
  const [dropMark, setDropMark] = useState<string | null>(null);
  const meetingsView = { id: 'meetings' as InboxFilter['view'], label: 'Meeting Notes', icon: 'solar:microphone-3-bold-duotone' };
  const allViews = Array.isArray(pinnedViews.data?.views) ? pinnedViews.data!.views : [];
  // Bookmarked views sit at the very top, in the order they were bookmarked; the rest are under My views.
  const bookmarked = allViews.filter((pv) => pv.bookmarked);
  const mine = allViews.filter((pv) => !pv.bookmarked);
  const [newViewOpen, setNewViewOpen] = useState(false);
  const railClient = useQueryClient();
  const bookmark = useMutation({
    mutationFn: (v: { id: string; on: boolean }) => api.viewBookmark(v.id, v.on),
    onSuccess: () => void railClient.invalidateQueries({ queryKey: ['views'] }),
  });
  // If the view that is open is the one removed, the page goes with it (it would point at nothing).
  const removeView = useRemoveView((v) => {
    if (viewShown === v.id) window.dispatchEvent(new CustomEvent('dispatch:view-removed', { detail: v.id }));
  });

  return (
    <nav aria-label="Inbox" className="min-h-0 flex-1 overflow-y-auto px-2 pb-2 pt-1" data-testid="inbox-rail" data-find-area="rail" data-find-label="the left bar">
      {removeView.dialog}
      {railQuery !== null && (
        <div className="mx-1 mb-2 flex h-8 items-center gap-2 rounded-lg border border-brand-500/50 bg-bg-subtle/50 px-2.5" data-testid="rail-find">
          <UIcon name="solar:magnifer-linear" size={14} className="text-fg-subtle" aria-hidden />
          <input
            ref={railInput}
            value={railQuery}
            onChange={(e) => setRailQuery(e.target.value)}
            onKeyDown={(e) => e.key === 'Escape' && (e.preventDefault(), setRailQuery(null))}
            placeholder="Find a folder or channel"
            aria-label="Find in the left bar"
            className="min-w-0 flex-1 bg-transparent text-[13px] text-fg placeholder:text-fg-subtle focus:outline-none"
          />
          <button type="button" onClick={() => setRailQuery(null)} aria-label="Close find" className="grid h-5 w-5 place-items-center rounded text-fg-subtle hover:text-fg">
            <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
          </button>
        </div>
      )}
      {(() => {
        // Every group is the same thing: a header (chevron, label, a count while shut, an optional action on the right),
        // rows under it, and a hairline above it. Folding works the same everywhere and is remembered per group. A search
        // opens what is shut, so a match is never hidden. Top to bottom: Bookmarked, My views, Inbox, Meeting Notes, Tasks.
        const waitingN = countsQ.data?.views?.waiting?.total ?? 0;
        const meetingsN = countsQ.data?.views?.meetings?.total ?? 0;
        const viewRow = (pv: View) => (
          <li key={pv.id} className="group relative">
            <button
              type="button"
              className={row(viewShown === pv.id)}
              onClick={() => {
                // Always, even when already there: on a phone this is what moves from the folder list to the page.
                onFilter({ view: 'waiting' });
                window.dispatchEvent(new CustomEvent('dispatch:view-open', { detail: pv.id }));
              }}
              data-testid="rail-view"
              data-view={pv.id}
              title={pv.title}
            >
              <UIcon name={pv.bookmarked && !simpleRail ? 'solar:bookmark-bold' : 'solar:document-text-bold-duotone'} size={16} className={pv.bookmarked && !simpleRail ? 'text-brand-400' : ''} aria-hidden />
              <span className="min-w-0 flex-1 truncate">{pv.title}</span>
              {pv.refreshing ? <Spinner size="sm" /> : pv.lastStatus === 'failed' ? <span className="h-1.5 w-1.5 rounded-full bg-danger" title="The last refresh failed" aria-label="The last refresh failed" /> : null}
            </button>
            {/* Every view can be removed, in every layout: a view somebody just made must not be a thing they are stuck with. */}
            <button
              type="button"
              onClick={() => removeView.ask(pv)}
              aria-label={`Remove ${pv.title}`}
              title="Remove this view"
              data-testid="rail-view-remove"
              className={`absolute ${simpleRail ? 'right-1' : 'right-7'} top-1/2 grid h-5 w-5 -translate-y-1/2 place-items-center rounded text-fg-subtle opacity-0 hover:bg-bg-muted hover:text-danger focus:opacity-100 group-hover:opacity-100 max-md:opacity-100`}
            >
              <UIcon name="solar:trash-bin-minimalistic-linear" size={13} aria-hidden />
            </button>
            {!simpleRail && <button
              type="button"
              onClick={() => bookmark.mutate({ id: pv.id, on: !pv.bookmarked })}
              aria-label={pv.bookmarked ? `Remove ${pv.title} from Bookmarked` : `Bookmark ${pv.title}`}
              aria-pressed={!!pv.bookmarked}
              title={pv.bookmarked ? 'Remove from Bookmarked' : 'Bookmark: keep it at the top'}
              data-testid="rail-view-bookmark"
              className="absolute right-1 top-1/2 grid h-5 w-5 -translate-y-1/2 place-items-center rounded text-fg-subtle opacity-0 hover:bg-bg-muted hover:text-fg focus:opacity-100 group-hover:opacity-100"
            >
              <UIcon name={pv.bookmarked ? 'solar:bookmark-bold' : 'solar:bookmark-linear'} size={13} aria-hidden />
            </button>}
          </li>
        );
        const viewRows = (list: typeof views) =>
      list.filter((v) => railMatch(v.label)).map((v) => {
                const n = v.id === 'drafts' ? (drafts.data?.items?.length ?? countsQ.data?.views?.drafts?.total ?? 0) : (countsQ.data?.views?.[v.id]?.total ?? 0);
                return (
                  <li key={v.id}>
                    <button
                      type="button"
                      className={row(filter.view === v.id && !filter.source && !viewShown && (simpleRail || !(v.id === 'waiting' && briefShown && filter.view !== 'tasks')))}
                      onClick={() => {
                        onFilter({ ...filter, view: v.id, source: undefined, conn: undefined, folder: undefined, mailbox: undefined, chats: undefined, person: undefined });
                        // Today's brief and Waiting on you are two places: this one shows the list (and closes the brief).
                        if (v.id === 'waiting') (markBriefClosed(true), window.dispatchEvent(new CustomEvent('dispatch:inbox-show', { detail: 'list' })));
                      }}
                    >
                      <UIcon name={v.icon} size={16} aria-hidden />
                      <span className="min-w-0 flex-1 truncate">{v.label}</span>
                      {n > 0 && <span className="text-[11px] tabular-nums text-fg-subtle">{n}</span>}
                    </button>
                  </li>
                );
      });
        const bm = bookmarked.filter((pv) => railMatch(pv.title ?? ''));
        const mv = mine.filter((pv) => railMatch(pv.title ?? ''));
        const showBrief = !briefGone && railMatch("Today's brief");
        const meetingsShown = railMatch(meetingsView.label) || railMatch('Recordings');
        const tasksShown = railMatch('Tasks') || railMatch('All tasks') || folderCounts.some(([name]) => railMatch(name));

        const briefRow = (
            <li className="group relative">
              <button
                type="button"
                className={row(briefShown && !viewShown && filter.view !== 'tasks')}
                onClick={() => {
                  markBriefClosed(false);
                  // Always, even when already there: on a phone this is what
                  // moves from the folder list to the page.
                  onFilter({ view: 'waiting' });
                  window.dispatchEvent(new CustomEvent('dispatch:inbox-show', { detail: 'brief' }));
                }}
                data-testid="rail-brief"
              >
                <UIcon name="solar:sun-2-bold-duotone" size={16} className="text-warning" aria-hidden />
                <span className="min-w-0 flex-1 truncate">Today's brief</span>
              </button>
              {/* The brief is a view like any other, so it can be taken off the bar. Preferences → Morning digest brings it back. */}
              <button type="button" onClick={() => (setDigestOff(true), setBriefGone(true))} aria-label="Remove Today's brief from the bar" title="Remove from the bar (Preferences → Morning digest brings it back)" data-testid="rail-brief-remove" className="absolute right-1 top-1/2 grid h-5 w-5 -translate-y-1/2 place-items-center rounded text-fg-subtle opacity-0 hover:bg-bg-muted hover:text-fg focus:opacity-100 group-hover:opacity-100">
                <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
              </button>
            </li>
        );

        let first = true;
        /** One group. `count` is shown beside the label only while the group is shut, so the number that matters stays in sight. */
        const section = (key: string, label: string, body: ReactNode, opts: { count?: number; action?: ReactNode; testid?: string } = {}) => {
          const isShut = !!shut[key] && !rq;
          const lead = first;
          first = false;
          return (
            <section key={key} className={lead ? 'pt-1' : 'mt-2 border-t border-border/50 pt-1.5'} data-testid={`rail-section-${key}`} data-shut={isShut}>
              <div className="group/head flex items-center pr-1">
                <button
                  type="button"
                  onClick={() => setShut(key, !shut[key])}
                  aria-expanded={!isShut}
                  data-testid={opts.testid ?? `rail-fold-${key}`}
                  className="flex min-w-0 flex-1 items-center gap-1.5 rounded px-2 py-1.5 text-left text-[11px] font-semibold uppercase tracking-wider text-fg-subtle hover:text-fg"
                >
                  <UIcon name={isShut ? 'solar:alt-arrow-right-linear' : 'solar:alt-arrow-down-linear'} size={12} aria-hidden />
                  <span className="min-w-0 flex-1 truncate">{label}</span>
                  {isShut && !!opts.count && opts.count > 0 && (
                    <span className="rounded-full bg-bg-muted px-1.5 text-[10.5px] font-medium normal-case tabular-nums tracking-normal text-fg-muted" data-testid={`rail-fold-${key}-count`}>
                      {opts.count}
                    </span>
                  )}
                </button>
                {opts.action}
              </div>
              <div hidden={isShut} data-testid={`rail-body-${key}`}>
                {body}
              </div>
            </section>
          );
        };

        const out: ReactNode[] = [];
        if (simpleRail) {
          const NAV: Record<RailId, { label: string; icon: string }> = {
            waiting: { label: 'Waiting on you', icon: 'solar:inbox-in-bold-duotone' },
            snoozed: { label: 'Later', icon: 'solar:alarm-sleep-bold-duotone' },
            awaiting: { label: 'Waiting on others', icon: 'solar:plain-3-bold-duotone' },
            done: { label: 'Done', icon: 'solar:check-circle-bold-duotone' },
            drafts: { label: 'Drafts', icon: 'solar:pen-new-square-bold-duotone' },
            saved: { label: 'Saved', icon: 'solar:star-bold-duotone' },
            meetings: { label: 'Meeting notes', icon: 'solar:microphone-3-bold-duotone' },
          };
          const commit = (to: RailPlace, before: RailId | null) => {
            const id = dragging.current;
            dragging.current = null;
            setDropMark(null);
            if (id) setOrder(moveItem(order, id, to, before));
          };
          const zone = (place: RailPlace) => ({
            onDragOver: (e: React.DragEvent) => {
              if (!dragging.current) return;
              e.preventDefault();
              setDropMark(`${place}:end`);
            },
            onDrop: (e: React.DragEvent) => {
              e.preventDefault();
              commit(place, null);
            },
          });
          const navItem = (id: RailId, place: RailPlace) => {
            const def = NAV[id];
            if (!railMatch(def.label) && !(id === 'meetings' && railMatch('Recordings'))) return null;
            const n = id === 'drafts' ? (drafts.data?.items?.length ?? countsQ.data?.views?.drafts?.total ?? 0) : id === 'meetings' ? meetingsN : (countsQ.data?.views?.[id]?.total ?? 0);
            // One thing is selected at a time: while Today's brief or one of your views is open, no list row is.
            const here = id === 'meetings' ? filter.view === 'meetings' && !filter.source && !viewShown && !briefShown : filter.view === id && !filter.source && !viewShown && !briefShown;
            return (
              <li
                key={id}
                data-testid={`rail-item-${id}`}
                data-place={place}
                data-drop={dropMark === `${place}:${id}` ? 'before' : undefined}
                draggable
                onDragStart={(e) => {
                  dragging.current = id;
                  e.dataTransfer.effectAllowed = 'move';
                  e.dataTransfer.setData('application/x-rail-item', id);
                }}
                onDragEnd={() => {
                  dragging.current = null;
                  setDropMark(null);
                }}
                onDragOver={(e) => {
                  if (!dragging.current) return;
                  e.preventDefault();
                  e.stopPropagation();
                  setDropMark(`${place}:${id}`);
                }}
                onDrop={(e) => {
                  e.preventDefault();
                  e.stopPropagation();
                  commit(place, id);
                }}
                className={dropMark === `${place}:${id}` ? 'shadow-[0_-2px_0_0_rgb(45,212,191)]' : ''}
              >
                <button
                  type="button"
                  className={row(here)}
                  title="Drag to reorder, or Alt and the arrow keys"
                  data-testid={id === 'meetings' ? 'rail-meetings' : undefined}
                  onKeyDown={(e) => {
                    if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
                      e.preventDefault();
                      setOrder(nudgeItem(order, id, e.key === 'ArrowUp' ? -1 : 1));
                    }
                  }}
                  onClick={() => {
                    onFilter({ ...filter, view: id, source: undefined, conn: undefined, folder: undefined, mailbox: undefined, chats: undefined, person: undefined });
                    // Today's brief and Waiting on you are two places: this one shows the list (and closes the brief).
                    if (id === 'waiting') (markBriefClosed(true), window.dispatchEvent(new CustomEvent('dispatch:inbox-show', { detail: 'list' })));
                  }}
                >
                  <UIcon name={def.icon} size={16} aria-hidden />
                  <span className="min-w-0 flex-1 truncate">{def.label}</span>
                  {n > 0 && <span className="text-[11px] tabular-nums text-fg-subtle">{n}</span>}
                </button>
              </li>
            );
          };
          const topRows = order.top.map((id) => navItem(id, 'top'));
          const groupRows = order.group.map((id) => navItem(id, 'group'));
          out.push(
            <ul key="top" className="min-h-2 space-y-0.5 pb-1 pt-1" data-testid="rail-top-list" {...zone('top')}>
              {topRows}
              {dropMark === 'top:end' && <li aria-hidden className="h-0.5 rounded bg-brand-400" />}
            </ul>,
          );
          first = false;
          out.push(
            section(
              'conversations',
              RAIL_GROUP_LABEL,
              <ul className="min-h-2 space-y-0.5 pb-1" data-testid="rail-group-list" {...zone('group')}>
                {groupRows}
                {order.group.length === 0 && !rq && <li className="px-2.5 py-1 text-[12px] text-fg-subtle">Drag items here</li>}
                {dropMark === 'group:end' && <li aria-hidden className="h-0.5 rounded bg-brand-400" />}
              </ul>,
              { testid: 'rail-group-conversations', count: waitingN },
            ),
          );
          // Today's brief is a view like the others you made, so it lives with them.
          out.push(
            section(
              'myviews',
              'My views',
              <ul className="space-y-0.5 pb-1" data-testid="rail-myviews-list">
                {showBrief && briefRow}
                {[...bm, ...mv].map(viewRow)}
                {mine.length + bm.length === 0 && !rq && (
                  <li className="px-2.5 py-1 text-[12px] leading-snug text-fg-subtle" data-testid="rail-myviews-empty">
                    Pages you make by saying what you want to see.{' '}
                    <button type="button" onClick={() => setNewViewOpen(true)} data-testid="rail-new-view-empty" className="text-brand-400 underline-offset-2 hover:underline">
                      Create your first view
                    </button>
                  </li>
                )}
              </ul>,
              {
                testid: 'rail-group-myviews',
                count: allViews.length + (showBrief ? 1 : 0),
                action: (
                  <button type="button" onClick={() => setNewViewOpen(true)} aria-label="New view" title="New view: say what you want to see and the pet builds it" data-testid="rail-new-view" className="grid h-6 w-6 shrink-0 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
                    <UIcon name="solar:add-circle-linear" size={15} aria-hidden />
                  </button>
                ),
              },
            ),
          );
          return <>{out}</>;
        }
        if (bm.length > 0 || showBrief) {
          out.push(
            section(
              'bookmarked',
              'Bookmarked',
              <ul className="space-y-0.5 pb-1" data-testid="rail-bookmarked-list">
                {showBrief && briefRow}
                {bm.map(viewRow)}
              </ul>,
              { testid: 'rail-group-bookmarked' },
            ),
          );
        }
        out.push(
          section(
            'myviews',
            'My views',
            <ul className="space-y-0.5 pb-1" data-testid="rail-myviews-list">
              {mv.map(viewRow)}
              {mine.length === 0 && !rq && (
                <li className="px-2.5 py-1 text-[12px] leading-snug text-fg-subtle" data-testid="rail-myviews-empty">
                  Pages you make by saying what you want to see.{' '}
                  <button type="button" onClick={() => setNewViewOpen(true)} data-testid="rail-new-view-empty" className="text-brand-400 underline-offset-2 hover:underline">
                    Create your first view
                  </button>
                </li>
              )}
            </ul>,
            {
              testid: 'rail-group-myviews',
              count: mine.length,
              action: (
                <button
                  type="button"
                  onClick={() => setNewViewOpen(true)}
                  aria-label="New view"
                  title="New view: say what you want to see and the pet builds it"
                  data-testid="rail-new-view"
                  className="grid h-6 w-6 shrink-0 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg"
                >
                  <UIcon name="solar:add-circle-linear" size={15} aria-hidden />
                </button>
              ),
            },
          ),
        );
        out.push(
          section(
            'inbox',
            'Inbox',
            <ul className="space-y-0.5 pb-1" data-testid="rail-inbox-list" hidden={false}>
              {viewRows(views)}
            </ul>,
            { count: waitingN },
          ),
        );
        if (meetingsShown) {
          out.push(
            section(
              'meetings',
              'Meeting Notes',
              <ul className="space-y-0.5 pb-1" data-testid="rail-own-list">
                <li>
                  <button
                    type="button"
                    className={row(filter.view === 'meetings' && !filter.source && !viewShown)}
                    onClick={() => onFilter({ ...filter, view: 'meetings', source: undefined, conn: undefined, folder: undefined, mailbox: undefined, chats: undefined, person: undefined })}
                    data-testid="rail-meetings"
                  >
                    <UIcon name={meetingsView.icon} size={16} aria-hidden />
                    <span className="min-w-0 flex-1 truncate">Recordings and notes</span>
                    {meetingsN > 0 && <span className="text-[11px] tabular-nums text-fg-subtle">{meetingsN}</span>}
                  </button>
                </li>
              </ul>,
              { count: meetingsN },
            ),
          );
        }
        if (tasksShown) {
          out.push(
            section(
              'tasks',
              'Tasks',
              <ul className="space-y-0.5 pb-1" data-testid="rail-task-folders-list">
                <li>
                  <button
                    type="button"
                    className={row(filter.view === 'tasks' && !filter.folder)}
                    onClick={() => onFilter({ view: 'tasks' })}
                    data-testid="rail-tasks"
                  >
                    <UIcon name="solar:clipboard-list-bold-duotone" size={16} aria-hidden />
                    <span className="min-w-0 flex-1 truncate">All tasks</span>
                    {myOpen.length > 0 && <span className="text-[11px] tabular-nums text-fg-subtle">{myOpen.length}</span>}
                  </button>
                </li>
                {folderCounts.filter(([name]) => railMatch(name) || railMatch('Tasks')).map(([name, n]) => (
                  <li key={name}>
                    <button type="button" className={row(filter.view === 'tasks' && filter.folder === name)} onClick={() => onFilter({ view: 'tasks', folder: name })} data-testid="rail-task-folder">
                      <UIcon name="solar:folder-linear" size={16} aria-hidden />
                      <span className="min-w-0 flex-1 truncate">{name}</span>
                      <span className="text-[11px] tabular-nums text-fg-subtle">{n}</span>
                    </button>
                  </li>
                ))}
              </ul>,
              { count: myOpen.length },
            ),
          );
        }
        return <>{out}</>;
      })()}

      {newViewOpen && (
        <Modal open onClose={() => setNewViewOpen(false)} title="New view" size="xl">
          <div data-testid="new-view-dialog">
            <ViewWizard
              onCancel={() => setNewViewOpen(false)}
              onDone={(v) => {
                setNewViewOpen(false);
                // Open it: it fills in by itself while the pet writes the first version.
                onFilter({ view: 'waiting' });
                window.dispatchEvent(new CustomEvent('dispatch:view-open', { detail: v.id }));
              }}
            />
          </div>
        </Modal>
      )}
      {connected.length > 0 && (
        // Which services' accounts show below: one icon tab per service that
        // is connected (All first), so a long list narrows to one kind.
        // A segmented control: one track, the chosen tab a raised pill, so
        // it reads as tabs, not a row of loose icons.
        <div className="mx-1 mb-2 mt-4 flex items-stretch gap-0.5 rounded-xl bg-bg-muted/60 p-1 ring-1 ring-border/60" role="tablist" aria-label="Show accounts" data-testid="connector-tabs">
          {connectorTabs(connected).map((t) => {
            const on = railTab === t.id;
            return (
              <button
                key={t.id}
                type="button"
                role="tab"
                aria-selected={on}
                title={t.label}
                aria-label={t.label}
                onClick={() => setRailTab(t.id)}
                className={`grid h-9 min-w-0 flex-1 place-items-center rounded-lg text-[13px] font-semibold transition-colors ${
                  on ? 'bg-brand-500/25 text-fg shadow-sm ring-1 ring-brand-400/60' : 'text-fg-muted opacity-60 grayscale-[35%] hover:bg-bg-elevated/60 hover:opacity-100 hover:grayscale-0'
                }`}
                data-testid={`connector-tab-${t.id}`}
              >
                {t.id === 'all' ? 'All' : <SourceIcon source={t.kinds[0]} size={20} />}
              </button>
            );
          })}
        </div>
      )}
      <ul className="space-y-0.5">
        {connected.filter((s) => railTab === 'all' || (connectorTabs(connected).find((t) => t.id === railTab)?.kinds ?? []).includes(s.source)).map((s) => {
          const conn = s.conn ?? s.source;
          // Named by its account ("support@acme.com"); the icon says which
          // service, which is how Outlook and Teams on one sign-in differ.
          const several = connected.filter((x) => x.source === s.source).length > 1;
          const label = s.account || SOURCE_META[s.source].label;
          // Outlook and Teams from one Microsoft sign-in share the address:
          // a quiet word says which is which.
          const hint = s.account && (s.source === 'outlook' || s.source === 'teams') ? (s.source === 'outlook' ? 'Mail' : 'Chat') : '';
          // This account's count in the view being looked at (all of this kind's accounts when it has one).
          const mine = Object.entries(viewCounts?.conns ?? {})
            .filter(([c]) => (several ? c === conn : store_kind(c) === s.source))
            .map(([, v]) => v);
          const mineTotal = mine.reduce((n, v) => n + v.total, 0);
          const mineUnread = mine.reduce((n, v) => n + v.unread, 0);
          const folderTotals = new Map<string, { total: number; unread: number }>();
          for (const v of mine) for (const [name, c] of Object.entries(v.folders)) {
            const was = folderTotals.get(name) ?? { total: 0, unread: 0 };
            folderTotals.set(name, { total: was.total + c.total, unread: was.unread + c.unread });
          }
          // Finding: an account shows when its name or one of its folders matches.
          const folders = foldersOf(s, [...folderTotals.keys()]).filter((f) => railMatch(f.name) || railMatch(label));
          if (rq && !railMatch(label) && folders.length === 0) return null;
          const open = !collapsed[conn] || !!rq;
          const here = filter.source === s.source && (!several || filter.conn === conn);
          return (
            <li key={conn}>
              <div className="flex items-center">
                <button
                  type="button"
                  aria-label={open ? `Collapse ${label}` : `Expand ${label}`}
                  aria-expanded={open}
                  onClick={() => setCollapsed((c) => ({ ...c, [conn]: open }))}
                  className="grid h-7 w-5 shrink-0 place-items-center text-fg-subtle hover:text-fg"
                >
                  <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={12} aria-hidden />
                </button>
                <button
                  type="button"
                  className={`${row(here && !filter.folder && !filter.mailbox && !filter.chats)} !pl-1`}
                  onClick={() => openConnector({ ...filter, source: s.source, conn: several ? conn : undefined, folder: undefined, mailbox: undefined, chats: undefined, person: undefined })}
                  title={`${SOURCE_META[s.source].label} · ${s.account ?? ''}`}
                  data-testid="rail-connector"
                  data-conn={conn}
                >
                  <SourceIcon source={s.source} size={15} />
                  <span className="min-w-0 flex-1 truncate">
                    {label}
                    {hint && <span className="ml-1.5 text-[11px] text-fg-subtle">{hint}</span>}
                  </span>
                  {s.syncing ? (
                    <Spinner size="sm" />
                  ) : s.status === 'error' ? (
                    <UIcon name="solar:danger-triangle-bold" size={13} className="text-warning" aria-label="Sync failed" />
                  ) : (
                    <Count total={mineTotal} unread={mineUnread} />
                  )}
                </button>
              </div>
              {open && (s.source === 'slack' || s.source === 'teams') && !rq && (
                <ChatEntries conn={conn} source={s.source} several={several} filter={filter} onFilter={onFilter} row={row} />
              )}
              {open && folders.length > 0 && (
                <ul className="space-y-0.5" data-testid={`folders-${conn}`}>
                  {folders.map((f) => {
                    const inFolder = folderTotals.get(f.name) ?? { total: 0, unread: 0 };
                    return (
                      <li key={f.name}>
                        <button
                          type="button"
                          {...(f.moveTo ? dropProps(conn, f.moveTo, f.name) : {})}
                          className={row(here && !filter.mailbox && !filter.chats && filter.folder === f.name, 1)}
                          onClick={() => openConnector({ ...filter, source: s.source, conn: several ? conn : undefined, folder: f.name, mailbox: undefined, chats: undefined, person: undefined })}
                        >
                          <UIcon name={f.icon} size={14} aria-hidden className="shrink-0" />
                          <span className="min-w-0 flex-1 truncate">{f.name}</span>
                          <Count total={inFolder.total} unread={inFolder.unread} />
                        </button>
                      </li>
                    );
                  })}
                  {/* Starred folders, beside Inbox: read live when opened. */}
                  {(s.source === 'gmail' || s.source === 'outlook') && (s.settings?.pinned?.length ?? 0) > 0 && (
                    <PinnedFolders
                      conn={conn}
                      ids={s.settings?.pinned ?? []}
                      names={s.settings?.names ?? {}}
                      match={rq ? railMatch : undefined}
                      selected={(id) => filter.mailbox?.conn === conn && filter.mailbox?.id === id}
                      row={row}
                      onOpen={(id, name) => openConnector({ ...filter, source: s.source, conn: several ? conn : undefined, folder: undefined, chats: undefined, person: undefined, mailbox: { conn, id, name } })}
                    />
                  )}
                </ul>
              )}
              {open && (s.source === 'gmail' || s.source === 'outlook') && !rq && (
                <MoreFolders conn={conn} filter={filter} onFilter={onFilter} row={row} source={s.source} several={several} pinned={s.settings?.pinned ?? []} />
              )}
            </li>
          );
        })}
      </ul>
      {onManage && (
        <button
          type="button"
          onClick={onManage}
          className="mt-2 flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[12.5px] text-fg-subtle hover:bg-bg-muted hover:text-fg"
          data-testid="manage-connectors"
        >
          <UIcon name={connected.length ? 'solar:settings-linear' : 'solar:add-circle-linear'} size={14} aria-hidden />
          {connected.length ? 'Manage connectors' : 'Add a connector'}
        </button>
      )}
    </nav>
  );
}

/** How long your message has waited for an answer; amber after three days. */
function AwaitingTag({ since }: { since: string }) {
  const days = Math.floor((Date.now() - new Date(since).getTime()) / 86_400_000);
  const label = days < 1 ? 'Sent today' : days === 1 ? 'No reply · 1 day' : `No reply · ${days} days`;
  return <Tag tone={days >= 3 ? 'warning' : 'neutral'}>{label}</Tag>;
}

function Count({ total, unread }: { total: number; unread: number }) {
  if (!total) return null;
  return (
    <span className={`text-[11px] tabular-nums ${unread ? 'font-semibold text-fg' : 'text-fg-subtle'}`} title={unread ? `${unread} unread of ${total}` : `${total}`}>
      {unread || total}
    </span>
  );
}

/**
 * Starred folders under an account's Inbox, with their counts from Gmail or
 * Outlook (unread, else total; cached on the server, asked every 2 minutes).
 */
function PinnedFolders({
  conn,
  ids,
  names,
  match,
  selected,
  row,
  onOpen,
}: {
  conn: string;
  ids: string[];
  names: Record<string, string>;
  match?: (name: string) => boolean;
  selected: (id: string) => boolean;
  row: (selected: boolean, depth?: number) => string;
  onOpen: (id: string, name: string) => void;
}) {
  const counts = useQuery({
    queryKey: ['inbox-folder-counts', conn, ids.join(',')],
    queryFn: () => api.inboxFolderCounts(conn, ids),
    staleTime: 2 * 60_000,
    refetchInterval: 2 * 60_000,
    retry: 0,
  });
  return (
    <>
      {ids.map((id) => {
        const name = names[id] ?? id;
        if (match && !match(name)) return null;
        const c = counts.data?.counts?.[id];
        return (
          <li key={`pin-${id}`}>
            <button type="button" {...dropProps(conn, id, name)} className={row(selected(id), 1)} onClick={() => onOpen(id, name)} data-testid={`pinned-${id}`}>
              <UIcon name="solar:star-bold" size={14} aria-hidden className="shrink-0 text-warning" />
              <span className="min-w-0 flex-1 truncate">{name}</span>
              {c && <Count total={c.total} unread={c.unread} />}
            </button>
          </li>
        );
      })}
    </>
  );
}

function briefClosed(): boolean {
  try {
    return sessionStorage.getItem('dispatch.brief-closed') === '1';
  } catch {
    return false;
  }
}
function markBriefClosed(closed: boolean) {
  try {
    if (closed) sessionStorage.setItem('dispatch.brief-closed', '1');
    else sessionStorage.removeItem('dispatch.brief-closed');
  } catch {
    /* not kept */
  }
}

/** The rail's service tabs: All, then each connected service (Notes always last when there are notes). */
export function connectorTabs(connected: InboxSourceState[]): { id: string; label: string; kinds: InboxSource[] }[] {
  const all: { id: string; label: string; kinds: InboxSource[] }[] = [
    { id: 'gmail', label: 'Gmail', kinds: ['gmail'] },
    { id: 'slack', label: 'Slack', kinds: ['slack'] },
    { id: 'microsoft', label: 'Microsoft 365 (Outlook, Teams)', kinds: ['outlook', 'teams'] },
    { id: 'github', label: 'GitHub', kinds: ['github'] },
    { id: 'freshdesk', label: 'Freshdesk', kinds: ['freshdesk'] },
    { id: 'whatsapp', label: 'WhatsApp', kinds: ['whatsapp'] },
    // Jira: add { id: 'jira', … } here when the Jira source exists (not yet).
  ];
  // Meetings & notes is in the top section; no tab for it here.
  return [{ id: 'all', label: 'All accounts', kinds: [] }, ...all.filter((t) => connected.some((c) => t.kinds.includes(c.source)))];
}

/** An item's folder, with a fallback for items synced before folders existed. */

/**
 * The sub-folders under a connector: the ones it is set to sync (so an empty
 * label still shows, and you can see what is being watched), plus any that
 * items arrived in.
 */
export function foldersOf(state: InboxSourceState, names: string[]): { name: string; icon: string; moveTo?: string }[] {
  const out: { name: string; icon: string; moveTo?: string }[] = [];
  // moveTo: where an email dropped on the folder goes (a Gmail label id, an
  // Outlook folder); folders without one do not take drops.
  const add = (name: string, icon: string, moveTo?: string) => {
    if (!out.some((f) => f.name === name)) out.push({ name, icon, moveTo });
  };
  const st = state.settings ?? {};
  if (state.source === 'outlook') {
    add('Inbox', 'solar:inbox-linear', 'inbox');
  } else if (state.source === 'freshdesk') {
    // Who has the ticket; on the team Inbox (hosted) mine/others become Assigned.
    for (const n of names) add(n, n === 'Unassigned' ? 'solar:inbox-unread-linear' : 'solar:user-check-linear');
  } else if (state.source === 'whatsapp') {
    add('Chats', 'solar:chat-round-linear');
  } else if (state.source === 'github') {
    add('Review requested', 'solar:eye-linear');
    add('Mentioned', 'solar:mention-circle-linear');
    for (const n of names) add(n, 'solar:code-square-linear');
  } else if (state.source === 'teams') {
    add('Direct messages', 'solar:user-speak-rounded-linear');
    add('Chats', 'solar:chat-round-linear');
    add('Meeting chats', 'solar:videocamera-record-linear');
  } else if (state.source === 'gmail') {
    const labels = st.labels?.length ? st.labels : ['INBOX'];
    for (const l of labels) add(st.names?.[l] ?? ({ INBOX: 'Inbox', IMPORTANT: 'Important', STARRED: 'Starred' } as Record<string, string>)[l] ?? l, l === 'INBOX' ? 'solar:inbox-linear' : 'solar:tag-linear', l === 'IMPORTANT' ? undefined : l);
    for (const n of names) add(n, 'solar:tag-linear');
  } else {
    if (!st.noDMs) add('Direct messages', 'solar:user-speak-rounded-linear');
    if (!st.noMentions) add('Mentions', 'solar:mention-circle-linear');
    if (!st.noGroupMentions) add('@here / @channel', 'solar:users-group-rounded-linear');
    for (const c of st.channels ?? []) add(`#${(st.names?.[c] ?? c).replace(/^#/, '')}`, 'solar:hashtag-linear');
    for (const n of names) add(n, n.startsWith('#') ? 'solar:hashtag-linear' : 'solar:chat-round-linear');
  }
  return out;
}

/* ─────────────────────────── page ─────────────────────────── */

export function InboxPage(props: Parameters<typeof InboxPageInner>[0]) {
  // Tasks is a provider of its own: your tasks in folders, no mail machinery.
  if (props.filter.view === 'tasks') return <MyTasks folder={props.filter.folder} onOpenInboxItem={(item) => props.onFilter?.({ view: item.status === 'pending' ? 'waiting' : item.status, itemId: item.id })} />;
  return <InboxPageInner {...props} />;
}

function InboxPageInner({
  filter,
  onFilter: onFilterProp,
  onOpenSession,
  onStartSession,
  onActivity,
  onManageRules,
}: {
  filter: InboxFilter;
  /** Change what the list shows (a person's page, from search or a name). */
  onFilter?: (f: InboxFilter) => void;
  /** Open Connectors, where the leave-out rules are. */
  onManageRules?: () => void;
  onOpenSession: (sessionId: string) => void;
  /** Create a session and return its id (App owns naming and filing). */
  onStartSession: (input: { prompt: string; runtime: Runtime; workingDir: string; groupId: string | null; name: string }) => Promise<string>;
  /** Something the person did with an item (the pet may ask why). */
  onActivity?: (a: InboxActivityEvent) => void;
}) {
  const inbox = useInbox();
  const queryClient = useQueryClient();
  const onFilter = (f: InboxFilter) => onFilterProp?.(f);
  // Focus mode (E5): until when, re-read when it changes or runs out.
  const [focus, setFocusState] = useState(() => focusUntil());
  useEffect(() => {
    const on = () => setFocusState(focusUntil());
    window.addEventListener('dispatch:focus', on);
    const t = window.setInterval(on, 30_000);
    return () => (window.removeEventListener('dispatch:focus', on), window.clearInterval(t));
  }, []);
  // A name clicked anywhere: their page (D2). "Write on Slack": open their chat.
  useEffect(() => {
    const person = (e: Event) => {
      const d = (e as CustomEvent<{ name?: string; email?: string }>).detail;
      if (d?.name || d?.email) onFilterProp?.({ view: 'waiting', person: { name: d.name, email: d.email } });
    };
    const open = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; then?: 'reply' | 'handover' }>).detail;
      if (!d?.id) return;
      setSelectedId(d.id);
      // From the pet's card: the reply box or the hand-over, once it shows.
      if (d.then) window.setTimeout(() => window.dispatchEvent(new CustomEvent('inbox:then', { detail: d })), 350);
    };
    window.addEventListener('inbox:person', person);
    window.addEventListener('inbox:open-item', open);
    return () => (window.removeEventListener('inbox:person', person), window.removeEventListener('inbox:open-item', open));
  }, [onFilterProp]);
  const [selectedId, setSelectedIdState] = useState<string | null>(filter.itemId ?? null);
  // The day's brief (D4) lives in the reading pane: open on the first visit
  // of the day (unless an item was asked for), and again from the header
  // button or b. Picking any item replaces it; the button brings it back.
  // Phone: one pane at a time. The list until something is opened (an item,
  // the brief, the recorder); Back returns to the list. The brief does not
  // open itself there: it would hide the list.
  const compact = useIsCompact();
  // Under 1500px: two panels, with the message in a drawer from the right. Only in the simple layout (Show everything keeps the
  // three panels as they were). `readerClosed` is "nothing open": wide, it leaves a note where the message was; narrow, no drawer.
  const narrowWindow = useDrawerMode();
  const simpleLayout = useInboxSimple();
  const drawer = simpleLayout && narrowWindow && !compact;
  const [readerClosed, setReaderClosed] = useState(false);
  // Open by default (on a phone it would hide the list, so it waits there).
  // Closing it keeps it closed until the next launch (sessionStorage).
  const [briefOpen, setBriefOpenState] = useState(() => !filter.itemId && !digestOff() && !compact && !briefClosed() && !(inboxSimple() && drawerNow()));
  const setBriefOpen = (v: boolean | ((cur: boolean) => boolean)) =>
    setBriefOpenState((cur) => {
      const next = typeof v === 'function' ? v(cur) : v;
      if (next) markBriefClosed(false);
      return next;
    });
  useEffect(() => {
    window.dispatchEvent(new CustomEvent('dispatch:brief-shown', { detail: briefOpen }));
    return () => void window.dispatchEvent(new CustomEvent('dispatch:brief-shown', { detail: false }));
  }, [briefOpen]);
  // The brief goes with Waiting on you: another folder (or an account,
  // person or chat list) shows its own first item instead.
  const briefHome = filter.view === 'waiting' && !filter.source && !filter.person && !filter.chats && !filter.mailbox && !filter.folder;
  useEffect(() => {
    if (!briefHome) setBriefOpenState(false);
  }, [briefHome]);
  // A pinned view open in the middle, like the brief: it takes the whole centre. Opened from the left bar (or after
  // pinning a doc), closed by choosing any folder or message.
  const [viewOpen, setViewOpenState] = useState<string | null>(null);
  const setViewOpen = (id: string | null) => {
    setViewOpenState(id);
    if (id) {
      setBriefOpenState(false);
      setStartingMeeting(null);
    }
  };
  useEffect(() => {
    const on = (e: Event) => {
      const id = (e as CustomEvent<string>).detail;
      if (id) (setViewOpen(id), setPhoneReading(true));
    };
    window.addEventListener('dispatch:view-open', on);
    return () => window.removeEventListener('dispatch:view-open', on);
  }, []);
  useEffect(() => {
    // A view removed from the bar while it is open: the page it showed is gone, so leave it.
    const on = (e: Event) => {
      if ((e as CustomEvent<string>).detail === viewOpen) setViewOpenState(null);
    };
    window.addEventListener('dispatch:view-removed', on);
    return () => window.removeEventListener('dispatch:view-removed', on);
  }, [viewOpen]);
  useEffect(() => {
    window.dispatchEvent(new CustomEvent('dispatch:view-shown', { detail: viewOpen }));
    return () => void window.dispatchEvent(new CustomEvent('dispatch:view-shown', { detail: null }));
  }, [viewOpen]);
  const [phoneReading, setPhoneReading] = useState(false);
  // Meetings: the start sheet (from the header, ⌘J, the phone), and which
  // just-started meeting should begin listening at once.
  const [startingMeeting, setStartingMeeting] = useState<null | RecordingRequest>(null);
  const [liveMeeting, setLiveMeeting] = useState<string | null>(null);
  const liveMeetingRef = useRef(liveMeeting);
  liveMeetingRef.current = liveMeeting;
  // Tell the app's phone back bar ("Folders") to step aside while reading:
  // one back at a time, and here it is "List".
  const phoneReadingNow = compact && (phoneReading || !!startingMeeting || briefOpen || !!viewOpen);
  useEffect(() => {
    window.dispatchEvent(new CustomEvent('dispatch:phone-reading', { detail: phoneReadingNow }));
    return () => void window.dispatchEvent(new CustomEvent('dispatch:phone-reading', { detail: false }));
  }, [phoneReadingNow]);

  useEffect(() => {
    const on = (e: Event) => {
      const req = (e as CustomEvent<RecordingRequest>).detail ?? {};
      setBriefOpen(false);
      // One at a time: while one runs, this shows it rather than start another.
      const running = liveRecording().meeting;
      if (running) {
        setStartingMeeting(null);
        setSelectedIdState(running.itemId);
        setPhoneReading(true);
        return;
      }
      setStartingMeeting({ ...req });
      setPhoneReading(true);
    };
    window.addEventListener(MEETING_EVENT, on);
    return () => window.removeEventListener(MEETING_EVENT, on);
  }, []);
  // From the menu bar: show the brief, or the meeting being recorded.
  useEffect(() => {
    const on = (e: Event) => {
      const what = (e as CustomEvent<string>).detail;
      if (what === 'list') return void (setBriefOpen(false), setViewOpenState(null));
      if (what === 'brief') return void (setStartingMeeting(null), setViewOpenState(null), setBriefOpen(true), setPhoneReading(true));
      if (what === 'show') {
        const live = liveRecording().meeting?.id ?? liveMeetingRef.current;
        if (live) (setBriefOpen(false), setStartingMeeting(null), setSelectedIdState('meeting-' + live), setPhoneReading(true));
      }
    };
    window.addEventListener('dispatch:inbox-show', on);
    return () => window.removeEventListener('dispatch:inbox-show', on);
  }, []);
  const setSelectedId = (id: string | null) => {
    setViewOpenState(null);
    setBriefOpen(false);
    setStartingMeeting(null);
    if (id) (setPhoneReading(true), setReaderClosed(false));
    setSelectedIdState(id);
  };
  // The reader's close button: nothing is open until you pick a message again.
  const closeReader = () => {
    setReaderClosed(true);
    if (briefOpen) markBriefClosed(true);
    setBriefOpen(false);
    setViewOpenState(null);
    setSelectedIdState(null);
  };
  useEffect(() => {
    if (filter.itemId) setSelectedId(filter.itemId);
  }, [filter.itemId]);
  const [query, setQuery] = useState('');
  // Everything stored (done, archived, older), searched on this Mac (B5).
  const [searchAll, setSearchAll] = useState(false);
  const [debounced, setDebounced] = useState('');
  useEffect(() => {
    const t = window.setTimeout(() => setDebounced(query.trim()), 250);
    return () => window.clearTimeout(t);
  }, [query]);
  useEffect(() => {
    if (!query.trim()) setSearchAll(false);
  }, [query]);
  // B2: a folder's pages, newest first, read live from Gmail or Outlook.
  const draftsView = filter.view === 'drafts' && !filter.mailbox && !filter.chats && !filter.person;
  const drafts = useDrafts(draftsView, draftsView);
  const mailbox = useInfiniteQuery({
    queryKey: ['inbox-mailbox', filter.mailbox?.conn, filter.mailbox?.id],
    queryFn: ({ pageParam }) => api.inboxMailbox(filter.mailbox!.conn, filter.mailbox!.id, pageParam),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    enabled: !!filter.mailbox,
    // Opened again: the last list shows at once, refreshed in the background
    // (the server re-reads only threads that changed).
    staleTime: 2 * 60_000,
    gcTime: 30 * 60_000,
  });
  // D2: everything with one person.
  const personPage = useQuery({
    queryKey: ['inbox-person', filter.person?.name, filter.person?.email],
    queryFn: () => api.inboxPerson(filter.person!),
    enabled: !!filter.person,
    staleTime: 30_000,
  });
  // C1/C2: a chat account's conversations or threads, read live.
  const chatList = useQuery({
    queryKey: ['inbox-chats', filter.chats?.conn, filter.chats?.mode],
    queryFn: async (): Promise<InboxItem[]> => {
      const c = filter.chats!;
      if (c.mode === 'threads') return (await api.inboxChatThreads(c.conn)).threads.map((t) => threadAsItem(c.conn, t));
      return (await api.inboxChats(c.conn)).chats.map((x) => chatAsItem(c.conn, x));
    },
    enabled: !!filter.chats,
    staleTime: 30_000,
  });
  const [chatsShown, setChatsShown] = useState(60);
  // A conversation opened from the browser is kept on this Mac (out of
  // Waiting and Done), so read, snooze and task work on it as on any item.
  const openedChats = useRef(new Set<string>());
  useEffect(() => {
    const c = filter.chats;
    const it = c && (chatList.data ?? []).find((i) => i.id === selectedId);
    if (!c || !it || openedChats.current.has(it.id)) return;
    openedChats.current.add(it.id);
    void api
      .inboxChatOpen(c.conn, itemAsChat(it))
      .then(() => {
        // Read now: the row stops counting as unread (the list is cached).
        if (!it.read) queryClient.setQueryData<InboxItem[]>(['inbox-chats', c.conn, c.mode], (rows) => rows?.map((r) => (r.id === it.id ? markRead(r) : r)));
      })
      .catch(() => openedChats.current.delete(it.id));
  }, [filter.chats, selectedId, chatList.data]);
  useEffect(() => setChatsShown(60), [filter.chats?.conn, filter.chats?.mode]);
  const everywhere = useQuery({
    queryKey: ['inbox-search', debounced],
    queryFn: () => api.inboxSearch(debounced, 200),
    enabled: debounced.length >= 2,
    staleTime: 15_000,
  });
  const [snoozing, setSnoozing] = useState(false);
  // A new email (Inbox v2, B1): open while true. Only with a mail account.
  const [composingNew, setComposingNew] = useState(false);
  const [messaging, setMessaging] = useState(false);
  // Undo on a new email: the composer opens again with what was written.
  const [reopenNew, setReopenNew] = useState<NewEmailDraft | null>(null);
  useEffect(() => {
    const on = (e: Event) => {
      setReopenNew((e as CustomEvent<NewEmailDraft>).detail);
      setComposingNew(true);
    };
    window.addEventListener('inbox:reopen-new', on);
    return () => window.removeEventListener('inbox:reopen-new', on);
  }, []);
  const canCompose = (inbox.data?.sources ?? []).some((x) => x.connected && (x.source === 'gmail' || x.source === 'outlook'));
  // List, Grouped list (rows under their space and issue) or Map. Remembered.
  const [layoutPref, setLayoutState] = useState<Layout>(() => {
    const v = localStorage.getItem('inbox.layout');
    return v === 'map' || v === 'grouped' ? v : 'list';
  });
  const setLayout = (l: Layout) => (localStorage.setItem('inbox.layout', l), setLayoutState(l));
  // Folded groups (a space's name, or "space\0issue") in the grouped list. Kept on this device.
  const [folded, setFolded] = useState<Set<string>>(() => {
    try {
      return new Set(JSON.parse(localStorage.getItem('inbox.grouped-folded') ?? '[]') as string[]);
    } catch {
      return new Set();
    }
  });
  const toggleFold = (key: string) =>
    setFolded((was) => {
      const next = new Set(was);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      try {
        localStorage.setItem('inbox.grouped-folded', JSON.stringify([...next]));
      } catch {
        /* not kept */
      }
      return next;
    });
  // The map is the Waiting inbox by space; other views stay lists.
  // Every list can be a map: the whole Waiting inbox by space, or exactly
  // what this view shows (a provider, a folder, Done, a person...). Not the
  // chats browser, which lists conversations rather than messages.
  const canMap = !filter.chats;
  const mapping = canMap && layoutPref === 'map';
  // The grouped list: the same rows, under their space and issue. Not for a person's page or a search
  // across everything (those have their own sections).
  const grouping = canMap && layoutPref === 'grouped' && !searchAll && !filter.person;
  const [starting, setStarting] = useState<InboxItem | null>(null);
  // The pet's "Hand to agent": the hand-over for that message.
  useEffect(() => {
    const go = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; then?: string }>).detail;
      if (d?.then !== 'handover') return;
      void loadInboxItem(d.id).then((it) => it && setStarting(it));
    };
    window.addEventListener('inbox:then', go);
    return () => window.removeEventListener('inbox:then', go);
  }, []);
  const [notice, setNotice] = useState<string | null>(null);
  const layout = layoutPref;
  const [mapDone, setMapDone] = useState(false);
  // Multi-select: a set of item ids, plus where a shift-click range starts.
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const anchor = useRef<string | null>(null);
  const listRef = useRef<HTMLDivElement>(null);

  // Mentions (yours: in To, named, a DM or @mention) and Other, and within
  // Other a kind to narrow by. Remembered, since it is how you like to work.
  const [storedSplit, setSplitState] = useState<Split>(() => readSplit());
  // Simple shows two tabs, For you and Other. A tab kept from the full layout that Simple has no button for (All, You,
  // Mentions) is read as the nearest one: All and You and Mentions all mean "for you" first, in a layout whose first tab is it.
  // Nothing is rewritten: switching to Show everything brings the kept tab back.
  const simpleTabs = useInboxSimple();
  const split: Split = simpleTabs ? simpleSplit(storedSplit) : storedSplit;
  const setSplit = (next: Split) => {
    setSplitState(next);
    try {
      window.localStorage.setItem(SPLIT_KEY, JSON.stringify(next));
    } catch {
      /* not kept */
    }
  };
  // The split applies to Waiting only; Snoozed and Done are short lists.
  const splitting = filter.view === 'waiting' && !filter.mailbox && !filter.chats && !filter.person;
  // The plain list and the grouped list read one page of the view from the server (the newest 100, then the
  // next 100), with the totals of the whole view. The map and focus mode need every message, so they read the
  // whole list as before.
  const paged = !mapping && !focus && !filter.mailbox && !filter.chats && !filter.person && !draftsView && !searchAll && filter.view !== 'tasks';
  const [pageNo, setPageNo] = useState(0);
  const pageQuery = {
    view: filter.view,
    source: filter.source,
    conn: filter.conn,
    folder: filter.folder,
    tab: splitting && split.tab !== 'all' ? split.tab : undefined,
    kind: splitting && split.tab === 'other' ? split.kind : undefined,
    // The search box reaches the whole view, not just the page that is loaded.
    q: debounced.length >= 2 || isStructured(debounced) ? debounced : undefined,
    offset: pageNo * INBOX_PAGE_SIZE,
    limit: INBOX_PAGE_SIZE,
  };
  const pagedKey = JSON.stringify({ ...pageQuery, offset: 0 });
  const lastPagedKey = useRef(pagedKey);
  if (lastPagedKey.current !== pagedKey) {
    lastPagedKey.current = pagedKey;
    if (pageNo !== 0) setPageNo(0);
  }
  const pageData = useInboxPage(pageQuery, paged, (inbox.data?.sources ?? []).some((x) => x.syncing));
  // The same counts the left bar reads (one shared answer): meetings, and the rules' hidden mail.
  const countsQ = useInboxCounts();
  // The map and focus mode need every message, so they alone read the whole list, and only while they are on.
  const needsWhole = mapping || !!focus;
  const wholeQ = useQuery({
    queryKey: ['inbox', 'whole'],
    queryFn: wholeInbox,
    enabled: needsWhole,
    refetchInterval: (q) => ((q.state.data?.sources ?? []).some((x) => x.syncing) ? 3_000 : 30_000),
  });
  const wholeItems = useMemo(() => (needsWhole && Array.isArray(wholeQ.data?.items) ? wholeQ.data.items : []), [needsWhole, wholeQ.data]);
  const base = useMemo(() => {
    // Gmail-style: from:, to:, subject:, in:, is:unread, newer_than:2d, -x.
    const q = query.trim();
    const now = Date.now();
    const focusPrefs = focus && filter.view === 'waiting' ? readNotifyPrefs() : null;
    return wholeItems.filter(
      (i) =>
        inView(i, filter.view) &&
        (!focusPrefs || passesFocus(focusPrefs, i)) &&
        (!filter.source || i.source === filter.source) &&
        (!filter.conn || (i.conn ?? i.source) === filter.conn) &&
        (!filter.folder || folderOf(i) === filter.folder) &&
        (!q || matchQuery(q, i, now)),
    );
  }, [wholeItems, filter.view, filter.source, filter.conn, filter.folder, query, focus]);
  // An older server does not send forYou: it is You and Mentions together.
  const counts = useMemo(() => {
    if (paged && pageData.data) {
      const t = pageData.data.tabs;
      return { ...t, forYou: t.forYou ?? t.you + t.mentions };
    }
    return splitCounts(base);
  }, [paged, pageData.data, base]);
  const items = useMemo(() => {
    if (filter.person) return personPage.data?.items ?? [];
    // The chats browser: every conversation, filtered by the search box
    // (names and the last line), the most recent first.
    if (filter.chats) {
      const q = query.trim().toLowerCase();
      const all = (chatList.data ?? []).filter((i) => (!q || `${i.title} ${i.summary} ${i.sender}`.toLowerCase().includes(q)));
      return q ? all : all.slice(0, chatsShown);
    }
    // A folder browsed live: its pages, filtered by the search box.
    if (filter.mailbox) {
      const q = query.trim();
      const now = Date.now();
      return (mailbox.data?.pages ?? []).flatMap((pg) => pg.items).filter((i) => (!q || matchQuery(q, i, now)));
    }
    // Drafts: read live from every mail account (the stored ones while it loads).
    if (draftsView && Array.isArray(drafts.data?.items)) {
      const q = query.trim();
      const now = Date.now();
      return drafts.data.items.filter(
        (i) => (!filter.source || i.source === filter.source) && (!filter.conn || (i.conn ?? i.source) === filter.conn) && (!q || matchQuery(q, i, now)),
      );
    }
    // A page of the view, from the server.
    if (paged) return pageData.data?.items ?? [];
    // Searching everything: the matches from all statuses, newest first.
    if (searchAll && everywhere.data) return everywhere.data.items;
    const list =
      !splitting || split.tab === 'all'
        ? base
        : base.filter((i) => (split.tab === 'you' ? !!i.addressed : split.tab === 'foryou' ? !!i.addressed || !!i.mentioned : split.tab === 'mentions' ? !!i.mentioned && !i.addressed : !i.mentioned && !i.addressed && (!split.kind || (i.kind ?? 'other') === split.kind)));
    // Waiting longest first: the ones to chase.
    return filter.view === 'awaiting' ? [...list].sort((a, b) => (a.awaitingSince ?? '').localeCompare(b.awaitingSince ?? '')) : list;
  }, [paged, pageData.data, base, split, splitting, filter.view, filter.source, filter.conn, searchAll, everywhere.data, filter.mailbox, mailbox.data, query, filter.chats, chatList.data, chatsShown, filter.person, personPage.data, draftsView, drafts.data]);

  // A meeting opened from anywhere (just started, ⌘J, a search) shows even
  // when the list is another view.
  // The grouped list's groups: only worked out when that layout is showing.
  const groups = useMemo(() => (grouping ? groupItems(items) : []), [grouping, items]);
  // The open message: on this page, in the whole list (map, focus), or asked of the server by its id (a message
  // opened from the pet, a banner, a task or a link that is on another page, or in another view).
  const onPage = items.find((i) => i.id === selectedId) ?? wholeItems.find((i) => i.id === selectedId) ?? null;
  const fetchedItem = useQuery({
    queryKey: ['inbox', 'item', selectedId],
    queryFn: () => loadInboxItem(selectedId!),
    enabled: !!selectedId && !onPage,
    staleTime: 30_000,
  });
  const selected =
    onPage ??
    (selectedId && fetchedItem.data?.id === selectedId ? fetchedItem.data : null) ??
    // The map opens whole: nothing is read until you pick.
    // The list opens its first row; the grouped list its first row AS DRAWN (not the newest message,
    // which may sit lower down under another group). In the drawer layout nothing opens by itself: the drawer is for what you pick.
    (mapping || drawer || readerClosed ? null : grouping ? (groups.flatMap((g) => g.items)[0] ?? null) : items[0]) ??
    null;
  // The drawer has no backdrop (the list stays usable beside it), so a click anywhere else in the app closes it. Left alone: the
  // drawer itself, a message row (it switches to that message), and anything that opens on top of the page (menus, dialogs,
  // the pickers: they are drawn outside #root, or are marked as a menu, dialog or list). The message list itself is NOT left alone: a
  // click on it away from a row (a heading, the gap between rows) closes the drawer, as it does anywhere else.
  const closeReaderRef = useRef(closeReader);
  closeReaderRef.current = closeReader;
  const drawerIsOpen = drawer && !!(selected || briefOpen || viewOpen);
  useEffect(() => {
    if (!drawerIsOpen) return;
    const onDown = (e: PointerEvent) => {
      const t = e.target;
      if (!(t instanceof Element) || e.button !== 0) return;
      if (!t.closest('#root')) return;
      if (t.closest('[data-testid=reader-drawer], [data-testid=inbox-row], [role=dialog], [role=menu], [role=listbox]:not([aria-label="Inbox items"]), [role=tooltip], [data-keeps-reader]')) return;
      closeReaderRef.current();
    };
    document.addEventListener('pointerdown', onDown, true);
    return () => document.removeEventListener('pointerdown', onDown, true);
  }, [drawerIsOpen]);
  // Only what is on screen can be picked: changing folder or filter drops the rest.
  const visibleIds = useMemo(() => new Set(items.map((i) => i.id)), [items]);
  const pickedIds = [...picked].filter((id) => visibleIds.has(id));
  const pickedItems = items.filter((i) => picked.has(i.id));
  // On the map, "next" and ranges follow the map (group, sub-group,
  // message), not the list's dates. Same query the map reads (cached).
  // The plain Waiting inbox draws the whole map (with its done toggle and
  // sorting); any other view, a search, a tab or Unread only draws exactly
  // the messages the list shows.
  const wholeMap =
    filter.view === 'waiting' && !filter.source && !filter.conn && !filter.folder && !filter.person && !filter.mailbox && !query.trim() && (!splitting || split.tab === 'all');
  // The map redraws from a deferred copy of the list: typing in the search
  // box stays instant on a big map, and the map catches up between keys.
  const mapItems = useDeferredValue(items);
  const mapQuery = useDeferredValue(query);
  const mapSpaces = useQuery({ queryKey: ['inbox', 'spaces'], queryFn: () => api.inboxSpaces(), enabled: mapping && wholeMap, refetchInterval: 60_000 });
  const order = useMemo(() => (!mapping ? [] : wholeMap ? mapOrder(mapSpaces.data?.spaces ?? []) : mapOrder(spacesFromItems(items), true)), [mapping, wholeMap, mapSpaces.data, items]);
  const pickMany = (ids: string[], range: boolean) => {
    setPicked((prev) => {
      const next = new Set(prev);
      if (range && anchor.current && ids.length === 1) {
        const a = order.findIndex((o) => o.id === anchor.current);
        const b = order.findIndex((o) => o.id === ids[0]);
        if (a >= 0 && b >= 0) for (const o of order.slice(Math.min(a, b), Math.max(a, b) + 1)) next.add(o.id);
        else ids.forEach((id) => next.add(id));
      } else if (ids.every((id) => next.has(id))) ids.forEach((id) => next.delete(id));
      else ids.forEach((id) => next.add(id));
      return next;
    });
    if (ids.length === 1) anchor.current = ids[0];
  };
  const togglePick = (id: string, range = false) => {
    setPicked((prev) => {
      const next = new Set(prev);
      if (range && anchor.current && visibleIds.has(anchor.current)) {
        const a = items.findIndex((i) => i.id === anchor.current);
        const b = items.findIndex((i) => i.id === id);
        for (const it of items.slice(Math.min(a, b), Math.max(a, b) + 1)) next.add(it.id);
      } else if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
    anchor.current = id;
  };
  const clearPicks = () => {
    setPicked(new Set());
    anchor.current = null;
  };

  // Opening an item reads it (and marks it read in Gmail).
  useEffect(() => {
    if (selected && !selected.read) {
      const t = window.setTimeout(() => patch.mutate({ id: selected.id, read: true, quiet: true }), 600);
      return () => window.clearTimeout(t);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected?.id]);

  // A note at the bottom after an action; with Undo when it can be undone.
  const [noticeUndo, setNoticeUndo] = useState(false);
  const noticeTimer = useRef<number | undefined>(undefined);
  const flash = (text: string, canUndo = false) => {
    setNotice(text);
    setNoticeUndo(canUndo);
    window.clearTimeout(noticeTimer.current);
    // Longer when it offers Undo: time to read it and change your mind.
    noticeTimer.current = window.setTimeout(() => setNotice((n) => (n === text ? null : n)), canUndo ? 6000 : 3500);
  };
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    void queryClient.invalidateQueries({ queryKey: ['inbox-mailbox'] });
  };
  // Every message that is loaded right now: the pages, the whole list when the map or focus mode holds it.
  const loadedItems = (): InboxItem[] => {
    const out: InboxItem[] = [];
    for (const [, page] of queryClient.getQueriesData<{ items?: InboxItem[] }>({ queryKey: ['inbox', 'page'] })) out.push(...(page?.items ?? []));
    for (const [, whole] of queryClient.getQueriesData<{ items?: InboxItem[] }>({ queryKey: ['inbox', 'whole'] })) out.push(...(whole?.items ?? []));
    return out;
  };
  // Change a message everywhere it is loaded, so the list answers at once (the exact figures come with the
  // refresh that follows). A page loses a message that no longer belongs in its view.
  const changeLoaded = (change: (i: InboxItem) => InboxItem) => {
    patchInboxPages(queryClient, change);
    queryClient.setQueriesData<{ items?: InboxItem[] }>({ queryKey: ['inbox', 'whole'] }, (d) => (d && Array.isArray(d.items) ? { ...d, items: d.items.map(change) } : d));
  };
  // How an item stood before an action, to put it back.
  const restore = async (before: InboxItem[]) => {
    for (const b of before) {
      await api.inboxPatch(b.id, b.status === 'snoozed' && b.snoozeUntil ? { status: 'snoozed', snoozeUntil: b.snoozeUntil } : { status: b.status });
    }
    // Put them back in every page and list that is loaded, then read the exact figures.
    changeLoaded((i) => before.find((b) => b.id === i.id) ?? i);
    refresh();
  };
  const record = (label: string, before: InboxItem[], redo: () => Promise<unknown>) => {
    pushUndo({ label, undo: () => restore(before), redo: async () => (await redo(), refresh()) });
  };
  // ⌘Z / ⇧⌘Z here (not while typing), and the Mac app's Edit menu.
  useEffect(
    () =>
      installUndoKeys((kind, e) => {
        flash(kind === 'undo' ? `Undone: ${e.label}` : `Redone: ${e.label}`);
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

  const patch = useMutation({
    mutationFn: ({ id, ...p }: { id: string; status?: InboxItem['status']; snoozeUntil?: string; read?: boolean; quiet?: boolean }) => {
      const { quiet: _quiet, ...body } = p;
      return api.inboxPatch(id, body);
    },
    onMutate: async ({ id, ...p }) => {
      await queryClient.cancelQueries({ queryKey: ['inbox'] });
      changeLoaded((i) => (i.id === id ? { ...i, ...p } : i));
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      // Done here completes the message's task (and back reopens it).
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
  });

  const toTask = useMutation({
    mutationFn: (item: InboxItem) => api.inboxToTask(item.id),
    onSuccess: (r, item) => {
      log(item, 'task');
      flash(`Task added: ${r.task.title}`);
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
  });

  const beforeOf = (ids: string[]) => loadedItems().filter((i) => ids.includes(i.id)).map((i) => ({ ...i }));
  const bulkBefore = useRef<InboxItem[]>([]);
  const bulkDone = useMutation({
    mutationFn: (ids: string[]) => {
      for (const id of ids) void api.inboxActivity({ itemId: id, action: 'done', via: 'bulk' });
      return api.inboxBulkDone(ids);
    },
    onMutate: async (ids) => {
      bulkBefore.current = beforeOf(ids);
      await queryClient.cancelQueries({ queryKey: ['inbox'] });
      changeLoaded((i) => (ids.includes(i.id) ? { ...i, status: 'done' as const } : i));
    },
    onSuccess: (r, ids) => {
      const label = `Marked ${r.done} done`;
      record(label, bulkBefore.current, () => api.inboxBulkDone(ids));
      flash(label, true);
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      // Done here completes the message's task (and back reopens it).
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
  });
  const bulk = useMutation({
    mutationFn: async ({ ids, action, until }: { ids: string[]; action: 'snooze' | 'read' | 'unread' | 'task' | 'reopen'; until?: Date }) => {
      bulkBefore.current = beforeOf(ids);
      for (const id of ids) {
        void api.inboxActivity({ itemId: id, action: action === 'snooze' ? 'snooze' : action, via: 'bulk' });
        if (action === 'task') await api.inboxToTask(id);
        else if (action === 'snooze') await api.inboxPatch(id, { status: 'snoozed', snoozeUntil: until!.toISOString() });
        else if (action === 'reopen') await api.inboxPatch(id, { status: 'pending' });
        else await api.inboxPatch(id, { read: action === 'read' });
      }
      return { n: ids.length, action, until };
    },
    onSuccess: ({ n, action, until }) => {
      const what = n === 1 ? '1 item' : `${n} items`;
      const label =
        action === 'task' ? `Made ${n} task${n === 1 ? '' : 's'}` : action === 'snooze' ? `Snoozed ${what} until ${until!.toLocaleString(undefined, { weekday: 'short', hour: 'numeric', minute: '2-digit' })}` : action === 'reopen' ? `Moved ${what} back to the inbox` : `Marked ${what} ${action}`;
      // Tasks made are real tasks (in Tasks, maybe with an agent): not undone from here.
      const undoable = action !== 'task';
      if (undoable) {
        const before = bulkBefore.current;
        if (action === 'read' || action === 'unread') {
          pushUndo({
            label,
            undo: async () => {
              for (const b of before) await api.inboxPatch(b.id, { read: !!b.read });
              refresh();
            },
            redo: async () => {
              for (const b of before) await api.inboxPatch(b.id, { read: action === 'read' });
              refresh();
            },
          });
        } else {
          record(label, before, async () => {
            for (const b of before) await api.inboxPatch(b.id, action === 'snooze' ? { status: 'snoozed', snoozeUntil: until!.toISOString() } : { status: 'pending' });
          });
        }
      }
      flash(label, undoable);
      clearPicks();
      if (action === 'task') void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      // Done here completes the message's task (and back reopens it).
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
  });
  // Always show someone under For you (or stop): their mail counts as yours. Undoable, and recorded like the rest.
  const always = useMutation({
    mutationFn: ({ id, on }: { id: string; on: boolean }) => api.inboxAlwaysForYou(id, on),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
    onSuccess: (r, v) => {
      const who = r.sender.replace(/^\w+:/, '');
      const label = v.on ? `Always showing ${who} in For you` : `${who} no longer always in For you`;
      pushUndo({
        label,
        undo: async () => (await api.inboxAlwaysForYou(v.id, !v.on), refresh()),
        redo: async () => (await api.inboxAlwaysForYou(v.id, v.on), refresh()),
      });
      flash(label, true);
    },
  });
  const mute = useMutation({
    mutationFn: ({ source, match }: { source: string; match: string }) => api.inboxMute(source, match),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
    onSuccess: (_r, v) => {
      const label = `Muted ${v.match}`;
      pushUndo({
        label,
        undo: async () => (await api.inboxUnmute(v.source, v.match), refresh()),
        redo: async () => (await api.inboxMute(v.source, v.match), refresh()),
      });
      flash(label, true);
    },
  });
  // A rule is kept per connector: saved on each one the filter matches in.
  const leaveOut = useMutation({
    mutationFn: async ({ sources, match }: { sources: string[]; match: string }) => {
      for (const source of sources) await api.inboxMute(source, match);
    },
    onSuccess: (_d, v) => {
      const label = `Leaving out ${v.match}`;
      pushUndo({
        label,
        undo: async () => {
          for (const c of v.sources) await api.inboxUnmute(c, v.match);
          refresh();
        },
        redo: async () => {
          for (const c of v.sources) await api.inboxMute(c, v.match);
          refresh();
        },
      });
      flash(label, true);
      setQuery('');
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      // Done here completes the message's task (and back reopens it).
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
  });

  /*
   * What the assistant sees and can do here. Context is compact (who, what,
   * where, status) so a whole inbox fits; the thread text goes in only for
   * the open item, which is the one "reply to this" means.
   */
  // What is loaded now: this page and, when the map or focus mode holds it, the whole list.
  const allItems = useMemo(() => [...items, ...wholeItems.filter((w) => !items.some((i) => i.id === w.id))], [items, wholeItems]);
  const byIds = (params: Record<string, unknown>) => {
    const ids = Array.isArray(params.ids) ? (params.ids as unknown[]).map(String) : typeof params.id === 'string' ? [params.id] : [];
    // Ids of messages on another page are real too (a card the pet showed, a banner): the server refuses one that is not.
    if (!ids.length) throw new Error('None of those items are in the inbox.');
    return ids;
  };
  // One path for the dialog and the assistant: start or message the expert,
  // then link it to the item so the reader shows its live state.
  const handOver = async (item: InboxItem, t: HandoverTarget): Promise<string> => {
    let id: string;
    if (t.kind === 'new') {
      const { kind: _k, ...input } = t;
      id = await onStartSession({ ...input, name: agentSessionName(item) });
    } else {
      // An existing expert gets it as its next message (queued if mid-turn).
      await api.sendMessage(t.sessionId, t.prompt);
      id = t.sessionId;
    }
    await api.inboxLinkSession(item.id, id).catch(() => undefined);
    log(item, 'handover', { sessionId: id, note: t.kind === 'new' ? 'new session' : 'existing session' });
    void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    void queryClient.invalidateQueries({ queryKey: ['sessions'] });
    flash(t.kind === 'new' ? 'Handed over to a new expert' : 'Handed over');
    return id;
  };

  const habits = useQuery({
    queryKey: ['inbox-habits'],
    queryFn: async () => summariseHabits((await api.inboxActivityList(60)).items),
    staleTime: 5 * 60_000,
  });

  // The triage agent (I2): reads what is on screen, suggests what to do.
  const [triageOn] = useState(triageEnabled);
  const triage = useTriage(filter.view === 'waiting' ? items : [], habits.data, triageOn && filter.view === 'waiting');
  const sessionsForTriage = useQuery({ queryKey: ['sessions', 'handover'], queryFn: () => api.sessions({ limit: 200 }), staleTime: 15_000, enabled: triageOn });
  const agentName = (id?: string) => {
    const s = id && Array.isArray(sessionsForTriage.data?.items) ? sessionsForTriage.data.items.find((x) => x.sessionId === id) : undefined;
    return s ? sessionLabel(s) : undefined;
  };
  // Doing what triage suggested: one click, recorded as accepted.
  const acceptTriage = async (item: InboxItem) => {
    const t = item.triage;
    if (!t) return;
    void api.inboxTriageDecide(item.id, 'accepted');
    switch (t.suggestion) {
      case 'done':
        done(item);
        break;
      case 'task':
        toTask.mutate(item);
        break;
      case 'wait':
        setSnoozing(true);
        break;
      case 'handover':
        if (t.sessionId && agentName(t.sessionId)) await handOver(item, { kind: 'existing', sessionId: t.sessionId, prompt: handoverBrief(item) });
        else setStarting(item);
        break;
    }
    void queryClient.invalidateQueries({ queryKey: ['inbox'] });
  };

  const refreshInbox = () => {
    void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    void queryClient.invalidateQueries({ queryKey: ['tasks'] });
  };
  useAssistantProvider({
    id: 'inbox',
    focus: () => (selected ? `${selected.sender ? `${selected.sender}: ` : ''}${selected.title}` : undefined),
    page: `Inbox${filter.folder ? ` · ${filter.folder}` : filter.source ? ` · ${SOURCE_META[filter.source].label}` : ''} (${filter.view})`,
    suggestions: [
      'Summarise what is waiting on me',
      'Which of these look urgent?',
      ...(selected ? [`Draft a reply to ${selected.sender ?? 'this'}`] : []),
    ],
    context: () => ({
      view: filter.view,
      // What the person usually does, by sender domain and kind (from their
      // recorded actions), so the assistant can suggest the same.
      habits: habits.data ?? [],
      showing: items.map((i) => i.id),
      open: selected
        ? { id: selected.id, source: selected.source, from: selected.sender, email: senderAddress(selected) || undefined, title: selected.title, channel: selected.channel, thread: (selected.fullContent || selected.summary).slice(0, 6000), group: selected.space?.space ? { space: selected.space.space, issue: selected.space.issue } : null }
        : null,
      items: allItems.slice(0, 300).map((i) => ({
        id: i.id,
        source: i.source,
        from: i.sender,
        email: senderAddress(i) || undefined,
        folder: folderOf(i),
        title: i.title.slice(0, 140),
        summary: i.summary.slice(0, 160),
        status: i.status,
        unread: !i.read,
        at: i.sourceTime,
      })),
    }),
    actions: [
      // These run the server's tools (MCP Phase 0): the same tools any MCP
      // client gets, calling the same routes as the buttons here.
      toolAction({
        type: 'inbox.done',
        tool: 'inbox_done',
        description: 'Mark inbox items done',
        params: { ids: 'item ids from context.items' },
        args: (p) => ({ ids: byIds(p) }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'inbox.snooze',
        tool: 'inbox_snooze',
        description: 'Snooze inbox items until a time',
        params: { ids: 'item ids', until: 'ISO 8601 time in the future' },
        args: (p) => {
          const until = new Date(String(p.until));
          if (Number.isNaN(until.getTime()) || until.getTime() < Date.now()) throw new Error('Needs a time in the future.');
          return { ids: byIds(p), until: until.toISOString().replace(/\.\d{3}Z$/, 'Z') };
        },
        after: refreshInbox,
      }),
      toolAction({
        type: 'inbox.task',
        tool: 'inbox_make_task',
        description: 'Make a task from each inbox item',
        params: { ids: 'item ids' },
        args: (p) => ({ ids: byIds(p) }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'inbox.reply',
        tool: 'inbox_reply',
        description:
          'Reply as the user: an email reply-all on the Gmail or Outlook thread, a message in the Slack or Teams conversation, or a reply on a Freshdesk ticket (note=true: a private note only agents see). Write the full text in the user\'s voice; it is shown as an editable draft and sent only when the user says so.',
        params: { id: 'the item id', text: 'the full reply', note: 'Freshdesk only: true for a private note' },
        args: (p) => {
          const text = String(p.text ?? '').trim();
          if (!text) throw new Error('The reply is empty.');
          return { id: byIds(p)[0], text, ...(p.note === true || p.note === 'true' ? { note: true } : {}) };
        },
        after: (p) => {
          // An open thread shows it at once and reads itself again.
          window.dispatchEvent(new CustomEvent(INBOX_SENT_EVENT, { detail: { id: byIds(p)[0], text: String(p.text ?? '').trim() } }));
          window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500);
        },
      }),
      toolAction({
        type: 'inbox.remindNoReply',
        tool: 'inbox_remind_no_reply',
        description: 'Remind the user about a conversation they wrote last in if nobody answers: it comes back to Waiting after N days (default 3) only if still unanswered; 0 clears',
        params: { id: 'the item id', days: 'days from now (default 3; 0 clears)' },
        confirm: false,
        args: (p) => ({ id: String(p.id ?? ''), days: String(p.days ?? '3') }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'github.connect',
        tool: 'github_connect',
        description: "Bring the user's GitHub notifications (review requests, mentions, comments on their pull requests) into the Inbox, using the GitHub CLI sign-in on this Mac",
        params: {},
        confirm: false,
        args: () => ({}),
        after: refreshInbox,
      }),
      toolAction({
        type: 'connectors.setup',
        tool: 'connectors_setup',
        description: "Which sign-in apps (Google, Slack, Microsoft) this Mac has, so Connect works. If one is missing, tell the user: Preferences → Connectors → Set up (a teammate's setup file, or the app's id and secret)",
        params: {},
        confirm: false,
        args: () => ({}),
      }),
      toolAction({
        type: 'connectors.freshdesk',
        tool: 'connect_freshdesk',
        description: "Connect a Freshdesk helpdesk: its open tickets (customer waiting) come into the Inbox. domain is yourcompany.freshdesk.com; key is an agent's API key (Freshdesk → Profile settings → View API key). Or open Preferences → Connectors → Freshdesk",
        params: { domain: 'the helpdesk address', key: "the agent's API key" },
        args: (p) => ({ domain: String(p.domain ?? ''), key: String(p.key ?? '') }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'connectors.import',
        tool: 'connectors_import',
        description: "Set up the sign-in apps from a Switchboard setup file (dispatch-setup.json from a teammate's Share setup) at a path on this Mac",
        params: { path: 'path to dispatch-setup.json' },
        args: (p) => ({ path: String(p.path ?? '') }),
        after: refreshInbox,
      }),
      {
        type: 'pet.news',
        description: 'Turn on or off the pet bringing new messages (it hops and shows a new message\'s summary with Reply, Done, Task, Snooze). on: true or false',
        params: { on: 'true or false' },
        confirm: false,
        run: async (p) => {
          const on = !(p.on === false || p.on === 'false' || p.on === 'off');
          setPetNews(on);
          return on ? 'The pet will bring new messages.' : 'The pet will stop bringing new messages.';
        },
      },
      {
        type: 'meeting.start',
        description: 'Start a recording at once (no questions): meeting notes or a voice note, told apart from what is said; speakers are told apart (you on the mic, the call as the other side). Optional template: general, one-on-one, client, standup, interview, sales, note',
        params: { kind: 'meeting or note', template: 'optional template' },
        confirm: false,
        run: async (p) => {
          setBriefOpen(false);
          setStartingMeeting({ kind: p.kind === 'note' ? 'note' : 'meeting', template: typeof p.template === 'string' && p.template ? p.template : undefined });
          return 'Recording started: listening now';
        },
      },
      toolAction({
        type: 'meeting.list',
        tool: 'meeting_list',
        description: "List the user's recorded meetings and voice notes with their summaries",
        params: {},
        confirm: false,
        args: () => ({}),
      }),
      toolAction({
        type: 'meeting.read',
        tool: 'meeting_read',
        description: 'Read one meeting in full (notes, transcript, summary, action items), to answer questions about it',
        params: { id: 'the meeting id' },
        confirm: false,
        args: (p) => ({ id: String(p.id ?? '').replace(/^meeting-/, '') }),
      }),
      toolAction({
        type: 'meeting.stop',
        tool: 'meeting_stop',
        description: 'End a meeting and write it up (notes, summary, decisions, action items)',
        params: { id: 'the meeting id' },
        confirm: false,
        args: (p) => ({ id: String(p.id ?? '').replace(/^meeting-/, '') }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'meeting.tasks',
        tool: 'meeting_tasks',
        description: "Turn a meeting's action items into tasks in the user's list",
        params: { id: 'the meeting id' },
        args: (p) => ({ id: String(p.id ?? '').replace(/^meeting-/, '') }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'meeting.suggest',
        tool: 'meeting_suggest',
        description: "Answer a question asked in a meeting from the user's own documents, meetings and messages (with sources); empty when they do not say",
        params: { id: 'the meeting id', question: 'optional: the question (default: the latest heard)' },
        confirm: false,
        args: (p) => ({ id: String(p.id ?? '').replace(/^meeting-/, ''), ...(p.question ? { question: String(p.question) } : {}) }),
      }),
      {
        type: 'brief.show',
        description: "Show today's brief in the reading pane: what is new since last evening, urgent, waiting on others 2+ days, and tasks that need the user",
        params: {},
        confirm: false,
        run: async () => (setBriefOpen(true), "Showing today's brief"),
      },
      {
        type: 'focus.set',
        description: 'Focus mode: for N hours show only people who always get through, mentions, DMs and urgent items (the rest is held, not lost). hours=0 ends it',
        params: { hours: 'how long (e.g. 1, 2); 0 ends focus' },
        confirm: false,
        run: async (p) => {
          const h = Number(p.hours ?? 1);
          if (!h) return (setFocus(null), 'Focus ended');
          setFocus(Date.now() + h * 3600_000);
          return `Focus on for ${h} hour${h === 1 ? '' : 's'}`;
        },
      },
      {
        type: 'notify.set',
        description: 'Change which new messages notify the user: add or remove a person who always gets through (vip / unvip), set an account to everything, mentions or nothing, or set quiet hours (from/to as HH:MM, or off)',
        params: { vip: 'optional: name or email to always notify', unvip: 'optional: remove that person', account: 'optional: account id like gmail or slack~2', level: 'optional: all | mentions | none', quietFrom: 'optional HH:MM', quietTo: 'optional HH:MM', quiet: 'optional: on | off' },
        run: async (p) => {
          const prefs = readNotifyPrefs();
          const said: string[] = [];
          if (p.vip) (prefs.vips = [...new Set([...prefs.vips, String(p.vip)])], said.push(`${p.vip} always notifies`));
          if (p.unvip) (prefs.vips = prefs.vips.filter((v) => v !== String(p.unvip)), said.push(`${p.unvip} removed`));
          if (p.account && p.level) (prefs.accounts[String(p.account)] = String(p.level) as 'all' | 'mentions' | 'none', said.push(`${p.account}: ${p.level}`));
          if (p.quietFrom || p.quietTo) (prefs.quiet = { ...prefs.quiet, on: true, from: String(p.quietFrom ?? prefs.quiet.from), to: String(p.quietTo ?? prefs.quiet.to) }, said.push(`quiet ${prefs.quiet.from}–${prefs.quiet.to}`));
          if (p.quiet === 'off' || p.quiet === 'on') (prefs.quiet = { ...prefs.quiet, on: p.quiet === 'on' }, said.push(`quiet hours ${p.quiet}`));
          writeNotifyPrefs(prefs);
          return said.length ? `Notifications: ${said.join(', ')}` : 'Nothing changed';
        },
      },
      {
        type: 'call.join',
        description: 'Join the call in an inbox item (Zoom, Google Meet, Teams, Webex or a Slack huddle): opens its meeting link in the app or browser',
        params: { id: 'the item id' },
        confirm: false,
        run: async (p) => {
          const id = String(p.id ?? '');
          const it = allItems.find((i) => i.id === id) ?? (await loadInboxItem(id));
          const full = await api.inboxFull(id).catch(() => null);
          const text = [it?.fullContent ?? '', it?.summary ?? '', ...(full?.messages ?? []).map((m) => `${m.text ?? ''} ${m.html ?? ''}`), ...(full?.slack ?? []).map((m) => m.text)].join('\n');
          const link = findCallLinks(text)[0];
          if (!link) throw new Error('No call link in that conversation.');
          window.open(link.url, '_blank', 'noopener,noreferrer');
          return `Opened the ${link.service} call`;
        },
      },
      toolAction({
        type: 'teams.message',
        tool: 'teams_message',
        description:
          'Send someone a Teams message as the user, in their one-to-one chat (opened if new). Needs their work email. Write the full message in the user\'s voice; shown for the user to check and sent only when they say so. To answer a Teams item already in the Inbox, use inbox.reply instead.',
        params: { to: 'their work email', text: 'the full message', account: 'optional: which Teams account (e.g. teams~2)' },
        args: (p) => {
          const to = String(p.to ?? '').trim();
          const text = String(p.text ?? '').trim();
          if (!to.includes('@')) throw new Error('Give their work email.');
          if (!text) throw new Error('The message is empty.');
          return { to, text, ...(p.account ? { account: String(p.account) } : {}) };
        },
        after: () => window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500),
      }),
      toolAction({
        type: 'slack.message',
        tool: 'slack_message',
        description:
          'Send someone a Slack direct message as the user, whether or not they have messaged before (for example "ask Saahil on Slack"). Use their email when known (it is exact), else their name. Write the full message in the user\'s voice; shown for the user to check and sent only when they say so. To answer a Slack item that is already in the Inbox, use inbox.reply instead.',
        params: { to: 'the person: email (best), name or Slack user id', text: 'the full message' },
        args: (p) => {
          const to = String(p.to ?? '').trim();
          const text = String(p.text ?? '').trim();
          if (!to) throw new Error('Say who to message.');
          if (!text) throw new Error('The message is empty.');
          return { to, text };
        },
        after: () => window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500),
      }),
      toolAction({
        type: 'inbox.forward',
        tool: 'inbox_forward',
        description:
          'Forward an email thread (Gmail) to one or more people, with a short note above it in the user\'s voice. The thread and its attachments go with it. Shown for the user to check, and sent only when they say so.',
        params: { id: 'the Gmail item id', to: 'email addresses, comma-separated', text: 'the note above the forwarded thread (may be empty)' },
        args: (p) => {
          const [id] = byIds(p);
          const item = allItems.find((i) => i.id === id);
          if (item && item.source !== 'gmail') throw new Error('Only Gmail threads can be forwarded from here.');
          const to = (Array.isArray(p.to) ? p.to : String(p.to ?? '').split(/[,;\s]+/))
            .map((a) => String(a).trim())
            .filter((a) => /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(a.replace(/^.*<|>$/g, '')));
          if (!to.length) throw new Error('Say who to forward it to (an email address).');
          return { id, to, text: String(p.text ?? '').trim() };
        },
        after: (p) => void api.inboxActivity({ itemId: byIds(p)[0], action: 'forward', via: 'assistant' }),
      }),
      toolAction({
        type: 'inbox.read',
        tool: 'inbox_mark_read',
        description: 'Mark inbox items read, or unread',
        params: { ids: 'item ids', read: 'true for read, false for unread' },
        confirm: false,
        args: (p) => ({ ids: byIds(p), read: p.read !== false && p.read !== 'false' }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'inbox.reopen',
        tool: 'inbox_reopen',
        description: 'Move done or snoozed items back to Waiting',
        params: { ids: 'item ids' },
        args: (p) => ({ ids: byIds(p) }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'inbox.leave_out',
        tool: 'inbox_leave_out',
        description:
          'Stop showing matching items from now on: a Gmail-style rule (from:x, subject:"y", in:#channel) or a sender address. Use for "mute", "ignore", "never show me".',
        params: { source: 'gmail, outlook, slack or teams', rule: 'the rule, e.g. from:noreply@acme.com' },
        args: (p) => {
          const rule = String(p.rule ?? '').trim();
          if (rule.length < 2) throw new Error('Needs a rule.');
          return { source: String(p.source ?? ''), rule };
        },
        after: refreshInbox,
      }),
      toolAction({
        type: 'mail.archive',
        tool: 'mail_archive',
        description: 'Archive emails in Gmail or Outlook (out of the inbox there and here, still searchable)',
        params: { ids: 'email item ids' },
        args: (p) => ({ ids: byIds(p) }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'mail.folders',
        tool: 'mail_folders',
        description: "List a mail account's folders and labels with their ids (for mail.move). account: gmail, outlook, or with a suffix like gmail~2",
        params: { account: 'account id' },
        args: (p) => ({ account: String(p.account ?? '') }),
      }),
      toolAction({
        type: 'mail.pin',
        tool: 'mail_pin_folder',
        description: 'Star a Gmail label or Outlook folder so it shows beside Inbox in the left bar (pin=false removes it). folder: an id from mail.folders',
        params: { account: 'account id', folder: 'label or folder id', name: 'its name', pin: 'true or false' },
        confirm: false,
        args: (p) => ({ account: String(p.account ?? ''), folder: String(p.folder ?? ''), name: String(p.name ?? ''), pin: String(p.pin ?? 'true') }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'mail.move',
        tool: 'mail_move',
        description: 'Move emails to a Gmail label or Outlook folder (as dragging them there). folder: an id from mail.folders (INBOX moves them back)',
        params: { ids: 'email item ids', folder: 'label or folder id', name: 'its name' },
        args: (p) => ({ ids: byIds(p), folder: String(p.folder ?? ''), name: String(p.name ?? '') }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'mail.trash',
        tool: 'mail_trash',
        description: 'Delete emails (to Trash in Gmail, Deleted Items in Outlook)',
        params: { ids: 'email item ids' },
        args: (p) => ({ ids: byIds(p) }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'mail.unsubscribe',
        tool: 'mail_unsubscribe',
        description: 'Unsubscribe from a mailing list (Gmail), the way its sender asked',
        params: { id: 'the email item id' },
        args: (p) => ({ id: String(p.id ?? '') }),
        after: refreshInbox,
      }),
      toolAction({
        type: 'mail.star',
        tool: 'mail_star',
        description: 'Star (Gmail) or flag (Outlook) emails',
        params: { ids: 'email item ids' },
        confirm: false,
        args: (p) => ({ ids: byIds(p) }),
        after: refreshInbox,
      }),
      {
        type: 'inbox.action_run',
        description:
          "Run one of the user's saved message actions on an email (ids from inbox.actions): opens the email with the reply (or forward) filled in, the action's people added and its message written. The user checks it and presses Send.",
        params: { id: 'the action id', item: 'the email item id' },
        confirm: false,
        run: async (p) => {
          const itemId = String(p.item ?? (Array.isArray(p.ids) ? p.ids[0] : '') ?? '');
          const r = await api.inboxActions();
          const a = r.actions.find((x) => x.id === String(p.id ?? '') || x.name.toLowerCase() === String(p.id ?? '').toLowerCase());
          if (!a) throw new Error('No such action.');
          if (!itemId) throw new Error('Which email?');
          setSelectedId(itemId);
          window.setTimeout(() => window.dispatchEvent(new CustomEvent(RUN_ACTION_EVENT, { detail: { id: itemId, action: a } })), 300);
          return `Opened "${a.name}" on the email, ready to check and send`;
        },
      },
      toolAction({
        type: 'inbox.actions',
        tool: 'inbox_actions',
        description: "List the user's saved message actions (reply all or forward adding the same people with the same ask), and suggestions for new ones. With item, which fit that email.",
        params: { item: 'optional email item id' },
        confirm: false,
        args: (p) => (p.item ? { item: String(p.item) } : {}),
      }),
      toolAction({
        type: 'inbox.action_save',
        tool: 'inbox_action_save',
        description:
          'Save a message action, e.g. "Document pendency": reply all, add a colleague in To and two others in Cc, generate a draft asking the colleague to check and respond, offered on emails mentioning "pendency". Pass id to change one.',
        params: {
          name: 'short name',
          mode: 'reply or forward',
          addTo: 'addresses for To, comma-separated',
          addCc: 'addresses for Cc, comma-separated',
          text: 'the message, or the instruction when generate is true',
          generate: 'true to draft fresh each time',
          keywords: 'words, comma-separated',
          id: 'optional: an action to change',
        },
        args: (p) => {
          const l = (v: unknown) => (Array.isArray(v) ? v.map(String) : String(v ?? '').split(/[,;]+/)).map((s) => s.trim()).filter(Boolean);
          return { id: p.id ? String(p.id) : '', name: String(p.name ?? ''), mode: String(p.mode ?? 'reply'), addTo: l(p.addTo), addCc: l(p.addCc), text: String(p.text ?? ''), generate: String(p.generate ?? 'false'), keywords: l(p.keywords) };
        },
        after: () => void queryClient.invalidateQueries({ queryKey: ['inbox-actions'] }),
      }),
      toolAction({
        type: 'inbox.action_delete',
        tool: 'inbox_action_delete',
        description: 'Delete a saved message action',
        params: { id: 'the action id' },
        args: (p) => ({ id: String(p.id ?? '') }),
        after: () => void queryClient.invalidateQueries({ queryKey: ['inbox-actions'] }),
      }),
      {
        type: 'mail.new',
        description: 'Write a new email (not a reply): opens the composer with the recipients and subject filled in, for the user to finish and send',
        params: { to: 'email addresses, comma-separated', subject: 'the subject' },
        confirm: false,
        run: async (p) => {
          const to = String(p.to ?? '').split(/[,;\s]+/).map((a) => a.trim()).filter(Boolean);
          window.dispatchEvent(new CustomEvent('inbox:reopen-new', { detail: { toList: to, subject: String(p.subject ?? '') } }));
          return 'Opened a new email';
        },
      },
      toolAction({
        type: 'inbox.spaces',
        tool: 'inbox_spaces',
        description: 'The Inbox grouped by what it is about: spaces (client, partner, team, project), the issues in each, and what is waiting. Use for "what is going on with HDFC", "group my inbox", "by client".',
        params: { space: 'optional: only this space' },
        confirm: false,
        args: (p) => (p.space ? { space: String(p.space) } : {}),
      }),
      {
        type: 'inbox.layout',
        description: 'Show the Inbox as a list, as a list grouped by space and issue, or as a map of spaces and issues',
        params: { layout: 'list, grouped or map' },
        confirm: false,
        run: async (p) => {
          const asked = String(p.layout ?? 'map').toLowerCase();
          const l: Layout = asked === 'list' ? 'list' : asked.startsWith('group') ? 'grouped' : 'map';
          if (filter.view !== 'waiting') onFilter({ view: 'waiting' });
          setLayout(l);
          return l === 'map' ? 'Showing the map' : l === 'grouped' ? 'Showing the grouped list' : 'Showing the list';
        },
      },
      toolAction({
        type: 'inbox.spaces_sort',
        tool: 'inbox_spaces_sort',
        description: 'Sort Inbox items that have no space yet into spaces and issues',
        params: {},
        confirm: false,
        args: () => ({}),
        after: () => void queryClient.invalidateQueries({ queryKey: ['inbox', 'spaces'] }),
      }),
      toolAction({
        type: 'inbox.file',
        tool: 'inbox_file',
        description: 'Put an Inbox message in a group and sub-group (new names are created), or take it out of its group (space empty). Use for "move this to HDFC", "file under BGV", "remove from this group". context.open.group says where the open one is.',
        params: { id: 'item id (default: the open one)', space: 'the group; empty to remove from its group', issue: 'optional sub-group' },
        args: (p) => ({ id: byIds(p)[0] ?? selected?.id ?? '', space: String(p.space ?? ''), issue: String(p.issue ?? '') }),
        after: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
      }),
      toolAction({
        type: 'inbox.space_rename',
        tool: 'inbox_space_rename',
        description: 'Rename a space, or one issue in it, everywhere',
        params: { space: 'the space now', issue: 'optional: the issue to rename', name: 'the new name' },
        args: (p) => ({ space: String(p.space ?? ''), issue: String(p.issue ?? ''), name: String(p.name ?? '') }),
        after: () => void queryClient.invalidateQueries({ queryKey: ['inbox', 'spaces'] }),
      }),
      toolAction({
        type: 'slack.react',
        tool: 'slack_react',
        description: 'React to a Slack item with an emoji',
        params: { id: 'a Slack item id', emoji: 'emoji name like white_check_mark, eyes, +1' },
        args: (p) => ({ id: byIds(p)[0], emoji: String(p.emoji ?? 'white_check_mark') }),
        after: () => window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500),
      }),
      {
        type: 'inbox.handover',
        description:
          'Hand an item over to an expert (an agent session) to do the work: a new session, or one the user already has. The user picks which in the chat; you only propose it, with an optional instruction.',
        params: {
          id: 'item id',
          instruction: 'what the expert should do (write it in full: the expert has not seen the conversation)',
          sessionId: 'optional: the id of an existing agent session that should take it (from sessions_list). Leave out to start a new expert.',
        },
        run: async (p) => {
          const [id] = byIds(p);
          const item = allItems.find((i) => i.id === id) ?? (await loadInboxItem(id));
          if (!item) throw new Error('None of those items are in the inbox. Open it in the Inbox and hand it over from there.');
          // Chosen on the card (the in-window form), or decided by the pet: an agent it named, else a new one.
          let target = p.target as HandoverTarget | undefined;
          if (!target) {
            const brief = composeHandover(item, String(p.instruction ?? ''));
            const sid = String(p.sessionId ?? '').trim();
            if (sid) target = { kind: 'existing', sessionId: sid, prompt: brief };
            else {
              // No folder: the server chooses where a new expert runs (Preferences → Agents, else the Switchboard
              // home). The page used to guess, with the folder picker's root, and that became "/" once the desktop
              // app could browse the whole Mac.
              target = { kind: 'new', prompt: brief, runtime: 'jcode', workingDir: '', groupId: null };
            }
          }
          const sessionId = await handOver(item, target);
          // The pet's own hand over is followed in its Sent tab. A failure to note it never undoes it.
          void api.petSentAdd(sessionId, String(p.instruction ?? '').trim() || `Hand over: ${item.title}`).then(() => queryClient.invalidateQueries({ queryKey: ['pet-sent'] })).catch(() => undefined);
          return target.kind === 'new' ? 'Handed over to a new expert' : 'Handed over';
        },
        form: ({ params, busy, submit }) => {
          const id = String(params.id ?? (Array.isArray(params.ids) ? params.ids[0] : ''));
          const item = allItems.find((i) => i.id === id) ?? null;
          if (!item) return <p className="text-[12px] text-danger">That item is not in the list any more.</p>;
          return <ExpertPicker compact item={item} context={handoverContext(item)} initialInstruction={String(params.instruction ?? '')} busy={busy} onPick={(target) => submit({ ...params, target })} />;
        },
      },
      {
        type: 'inbox.drafts',
        description: 'Show the Drafts list: unsent drafts from every Gmail and Outlook account, newest first. Returns them too.',
        params: {},
        confirm: false,
        run: async () => {
          onFilter({ view: 'drafts' });
          const r = await queryClient.fetchQuery({ queryKey: ['inbox-drafts'], queryFn: api.inboxDrafts, staleTime: 60_000 });
          const items = r.items ?? [];
          if (!items.length) return 'No drafts waiting to be sent';
          return `${items.length} draft(s): ` + items.slice(0, 10).map((i) => `${i.title} (${i.id})`).join('; ');
        },
      },
      {
        type: 'inbox.open',
        description: 'Show one item in the reading pane',
        params: { id: 'item id' },
        confirm: false,
        run: async (p) => {
          const [id] = byIds(p);
          setSelectedId(id);
          return 'Opened';
        },
      },
      {
        type: 'inbox.search',
        description: 'Filter the visible list by a search phrase',
        params: { query: 'text to search for' },
        confirm: false,
        run: async (p) => {
          setQuery(String(p.query ?? ''));
          return `Filtered for “${p.query}”`;
        },
      },
    ],
  });

  // One list row, the same in the plain and the grouped list.
  const renderRow = (item: InboxItem) => (
    <ItemRow
      key={item.id}
      item={item}
      // While the brief shows, no email is highlighted as open.
      selected={!briefOpen && selected?.id === item.id}
      picked={picked.has(item.id)}
      picking={pickedIds.length > 0}
      onSelect={(e) => {
        // ⌘/Ctrl-click picks, shift-click picks a range; a plain click reads.
        if (e.metaKey || e.ctrlKey || e.shiftKey) togglePick(item.id, e.shiftKey);
        else setSelectedId(item.id);
      }}
      onPick={(range) => togglePick(item.id, range)}
      // Emails drag to a folder of their account; picked ones go together.
      dragIds={isMailSource(item.source) ? (picked.has(item.id) ? pickedIds.filter((id) => items.find((i) => i.id === id && (i.conn ?? i.source) === (item.conn ?? item.source))) : [item.id]) : undefined}
    />
  );

  // Moving on after an action keeps the hands on the keyboard.
  const advance = (id: string) => {
    // On the map: the next message in the same sub-group, then the group.
    if (mapping) {
      const n = nextOnMap(order, id);
      // Nothing left on the map: close the reader, show the whole map.
      return n ? setSelectedId(n) : setSelectedIdState(null);
    }
    // In the grouped list: the next row as drawn (the one below, else the one above).
    if (grouping) {
      const seq = groupedOrder(groups, folded);
      const pos = seq.indexOf(id);
      return setSelectedId(seq[pos + 1] ?? seq[pos - 1] ?? null);
    }
    const at = items.findIndex((i) => i.id === id);
    const next = items[at + 1] ?? items[at - 1] ?? null;
    setSelectedId(next?.id ?? null);
  };
  const done = (item: InboxItem) => {
    log(item, item.status === 'done' ? 'reopen' : 'done');
    advance(item.id);
    const to = item.status === 'done' ? 'pending' : 'done';
    patch.mutate({ id: item.id, status: to });
    const label = item.status === 'done' ? 'Moved back to the inbox' : 'Marked done';
    const before = { ...item };
    pushUndo({
      label,
      undo: async () => {
        await restore([before]);
        // Recorded as taken back, so habits do not count it.
        void api.inboxActivity({ itemId: before.id, action: 'reopen', via: 'undo' });
        // Back where you were: the message open again.
        setSelectedId(before.id);
      },
      redo: async () => (await api.inboxPatch(before.id, { status: to }), refresh()),
    });
    flash(label, true);
  };
  // Archive, delete and star at the source (Inbox v2, B3), each undoable.
  const isMail = (item: InboxItem) => item.source === 'gmail' || item.source === 'outlook';
  const isChat = (item: InboxItem) => item.source === 'slack' || item.source === 'teams';
  const sourceAct = async (item: InboxItem, action: 'archive' | 'trash' | 'star' | 'unstar') => {
    if (!isMail(item) && !(isChat(item) && (action === 'star' || action === 'unstar'))) return;
    const back = action === 'archive' ? 'unarchive' : action === 'trash' ? 'untrash' : action === 'star' ? 'unstar' : 'star';
    const label = action === 'archive' ? 'Archived' : action === 'trash' ? 'Deleted' : action === 'star' ? (isChat(item) ? 'Saved' : 'Starred') : isChat(item) ? 'Removed from Saved' : 'Star removed';
    if (action === 'archive' || action === 'trash') advance(item.id);
    try {
      await api.inboxSourceAction(item.id, action);
    } catch (e) {
      flash((e as Error).message);
      return;
    }
    log(item, action === 'trash' ? 'done' : action === 'archive' ? 'done' : 'read', { note: action });
    refresh();
    pushUndo({
      label,
      undo: async () => {
        await api.inboxSourceAction(item.id, back);
        refresh();
        if (action === 'archive' || action === 'trash') setSelectedId(item.id);
      },
      redo: async () => (await api.inboxSourceAction(item.id, action), refresh()),
    });
    flash(label, true);
  };
  // Dropped on a folder in the rail (lib/mailDrag): moved there in Gmail or
  // Outlook, out of this list, undoable (back to the inbox).
  const moveTo = async (m: MoveRequest) => {
    const moving = m.ids.map((id) => allItems.find((i) => i.id === id)).filter((i): i is InboxItem => !!i);
    if (!moving.length) return;
    const back = moving[0].source === 'outlook' ? 'inbox' : 'INBOX';
    const label = `Moved ${moving.length > 1 ? `${moving.length} emails` : ''} to ${m.name}`.replace('Moved  to', 'Moved to');
    if (selected && m.ids.includes(selected.id)) advance(selected.id);
    setPicked(new Set());
    try {
      for (const it of moving) await api.inboxMove(it.id, m.to, m.name);
    } catch (e) {
      flash((e as Error).message);
      refresh();
      return;
    }
    for (const it of moving) log(it, 'done', { note: `moved to ${m.name}` });
    refresh();
    pushUndo({
      label,
      undo: async () => {
        for (const it of moving) await api.inboxMove(it.id, back, 'Inbox', m.to);
        refresh();
      },
      redo: async () => {
        for (const it of moving) await api.inboxMove(it.id, m.to, m.name);
        refresh();
      },
    });
    flash(label, true);
  };
  const moveRef = useRef(moveTo);
  moveRef.current = moveTo;
  useEffect(() => {
    const on = (e: Event) => void moveRef.current((e as CustomEvent<MoveRequest>).detail);
    window.addEventListener(MOVE_EVENT, on);
    return () => window.removeEventListener(MOVE_EVENT, on);
  }, []);
  const snooze = (item: InboxItem, until: Date) => {
    log(item, 'snooze', { note: `until ${until.toISOString()}` });
    advance(item.id);
    patch.mutate({ id: item.id, status: 'snoozed', snoozeUntil: until.toISOString() });
    setSnoozing(false);
    const label = `Snoozed until ${until.toLocaleString(undefined, { weekday: 'short', hour: 'numeric', minute: '2-digit' })}`;
    const before = { ...item };
    pushUndo({
      label,
      undo: async () => {
        await restore([before]);
        setSelectedId(before.id);
      },
      redo: async () => (await api.inboxPatch(before.id, { status: 'snoozed', snoozeUntil: until.toISOString() }), refresh()),
    });
    flash(label, true);
  };

  // How long the item has been open, recorded with each action (a quick
  // "done" is a signal; so is one read for minutes before a hand-over).
  const openedAt = useRef<{ id: string | null; at: number }>({ id: null, at: Date.now() });
  if (openedAt.current.id !== (selected?.id ?? null)) openedAt.current = { id: selected?.id ?? null, at: Date.now() };
  const log = (item: InboxItem, action: InboxAction, extra: Partial<InboxActivityInput> = {}) => {
    const secondsOpen = openedAt.current.id === item.id ? Math.round((Date.now() - openedAt.current.at) / 1000) : undefined;
    void api.inboxActivity({ itemId: item.id, action, via: 'button', secondsOpen, ...extra });
    onActivity?.({ item, action, secondsOpen, ...extra });
  };

  // Keyboard: j/k move, e done, s snooze, t task, a agent, o open, / search,
  // y archive, # delete, * star, c new email (the last four as in Gmail,
  // with y for archive because e is done here).
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return;
      if (starting || snoozing) return;
      // ⌘A / Ctrl-A: select every message in the list (the row of "select all" that used to sit above it is gone).
      // Not while typing (handled above), so in a text box it still selects the text.
      if ((event.metaKey || event.ctrlKey) && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'a' && !mapping && items.length > 0) {
        event.preventDefault();
        setPicked(new Set(items.map((i) => i.id)));
        return;
      }
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      const k = event.key;
      if (k === 'j' || k === 'ArrowDown' || k === 'k' || k === 'ArrowUp') {
        // On the map j/k walk it in its own order.
        const seq = mapping ? order.map((o) => o.id) : grouping ? groupedOrder(groups, folded) : items.map((i) => i.id);
        const pos = selected ? seq.indexOf(selected.id) : -1;
        const down = k === 'j' || k === 'ArrowDown';
        const to = seq[down ? Math.min(seq.length - 1, pos + 1) : Math.max(0, pos - 1)];
        if (to) setSelectedId(to);
      } else if (k === 'b' && !digestOff()) setBriefOpen((v) => !v);
      else if (k === 'n') (setBriefOpen(false), setStartingMeeting({}));
      else if (k === 'x' && selected) togglePick(selected.id, event.shiftKey);
      else if (k === 'Escape' && pickedIds.length) clearPicks();
      else if (k === 'Escape' && drawer && (selected || briefOpen || viewOpen)) closeReader();
      else if (k === 'e' && pickedIds.length) {
        bulkDone.mutate(pickedIds);
        clearPicks();
      } else if (k === 'e' && selected) done(selected);
      else if (k === 's' && (selected || pickedIds.length)) setSnoozing(true);
      else if (k === 't' && selected) toTask.mutate(selected);
      else if (k === 'y' && selected && isMail(selected)) void sourceAct(selected, 'archive');
      else if (k === '#' && selected && isMail(selected)) void sourceAct(selected, 'trash');
      else if (k === '*' && selected && (isMail(selected) || isChat(selected))) void sourceAct(selected, selected.starred ? 'unstar' : 'star');
      else if (k === 'c' && (inbox.data?.sources ?? []).some((x) => x.connected && ['gmail', 'outlook', 'slack', 'teams'].includes(x.source))) setComposingNew(true);
      else if ((k === 'h' || k === 'a') && selected) setStarting(selected);
      else if (k === 'o' && selected?.externalUrl) window.open(selected.externalUrl, '_blank', 'noopener');
      // Reply: the mail composer opens below the thread, or the chat box takes the cursor (the same as the pet's Reply).
      else if (k === 'r' && selected && selected.source !== 'whatsapp') window.dispatchEvent(new CustomEvent('inbox:then', { detail: { id: selected.id, then: 'reply' } }));
      else if (k === '/') document.getElementById('inbox-search')?.focus();
      else if (k === 'm' && canMap) setLayout(layout === 'list' ? 'grouped' : layout === 'grouped' ? 'map' : 'list');
      else return;
      event.preventDefault();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  useEffect(() => {
    const row = [...(listRef.current?.querySelectorAll<HTMLElement>('[data-item-id]') ?? [])].find((el) => el.dataset.itemId === selected?.id);
    row?.scrollIntoView?.({ block: 'nearest' });
  }, [selected?.id]);

  // The list/map width beside the reader, per layout (see the divider below).
  const [widths, setWidths] = useState<Record<string, number>>(() => {
    const out: Record<string, number> = {};
    for (const k of ['dispatch.inbox.map-w', 'dispatch.inbox.list-w']) {
      const v = Number(localStorage.getItem(k));
      if (v > 0) out[k] = v;
    }
    return out;
  });
  if (inbox.isLoading) {
    return (
      <div className="grid h-full place-items-center">
        <Spinner size="md" label="Reading your inbox" />
      </div>
    );
  }
  if (inbox.data && !inbox.data.available) {
    return (
      <Centered icon="solar:inbox-in-bold-duotone" title="The Inbox is in the desktop app">
        It reads your own Gmail and Slack, so it runs where those accounts are yours: the Switchboard app on your Mac.
      </Centered>
    );
  }
  const sources = inbox.data?.sources ?? [];
  const connected = sources.filter((s) => s.connected);
  // Meetings need no account: with some, the Inbox opens for them.
  if (connected.length === 0 && !(countsQ.data?.views?.meetings?.total ?? 0) && !startingMeeting) return <ConnectScreen sources={sources} shared={inbox.data?.shared} />;
  const mailAccounts = connected.filter((s) => s.source === 'gmail' || s.source === 'outlook');
  const chatAccounts = connected.filter((s) => s.source === 'slack' || s.source === 'teams');
  // Both panes show (list or map beside the reader): the divider between
  // them can be dragged. Saved per layout, in px.
  const splitOpen = !mapping || !!(selected || briefOpen || viewOpen || startingMeeting);
  const widthKey = mapping ? 'dispatch.inbox.map-w' : 'dispatch.inbox.list-w';
  const defaultListWidth = mapping ? Math.max(416, Math.round((typeof window !== 'undefined' ? window.innerWidth : 1400) * 0.42 - 260)) : 400;
  const listWidth = widths[widthKey] ?? defaultListWidth;
  const setListWidth = (px: number) => setWidths((w) => ({ ...w, [widthKey]: px }));
  const saveListWidth = (px: number) => {
    try {
      localStorage.setItem(widthKey, String(px));
    } catch {
      /* not kept */
    }
  };
  // What this list is (the header, and the map's root).
  const viewTitle = (filter.person && (personPage.data?.name || filter.person.name || filter.person.email)) || filter.chats?.name || filter.mailbox?.name || filter.folder || (filter.source ? SOURCE_META[filter.source].label : filter.view === 'waiting' ? 'Waiting on you' : filter.view === 'drafts' ? 'Drafts' : filter.view === 'snoozed' ? 'Snoozed' : filter.view === 'awaiting' ? 'Sent, awaiting reply' : filter.view === 'saved' ? 'Saved' : filter.view === 'meetings' ? 'Meetings & notes' : 'Done');
  // The header's "new" follows where you are.
  const composeKind: 'email' | 'message' | 'recording' | null =
    filter.view === 'meetings' ? 'recording'
      : filter.source === 'slack' || filter.source === 'teams' ? (chatAccounts.length ? 'message' : null)
        : filter.source === 'github' || filter.source === 'freshdesk' ? null
          : canCompose ? 'email' : chatAccounts.length ? 'message' : null;

  // The bar for picked messages: the same in the list and on the map.
  const bulkBar = (
          <div className="mx-3 mb-1.5 flex min-w-0 items-center gap-0.5 overflow-hidden rounded-lg border border-brand-500/30 bg-brand-500/10 px-1.5 py-1 text-[12px]" data-testid="bulk-bar" role="toolbar" aria-label="Selected items">
            <PickBox
              state={pickedIds.length === items.length ? 'all' : 'some'}
              label={pickedIds.length === items.length ? 'Clear selection' : paged && (pageData.data?.total ?? 0) > items.length ? `Select these ${items.length}` : 'Select all'}
              onClick={() => (pickedIds.length === items.length ? clearPicks() : setPicked(new Set(items.map((i) => i.id))))}
            />
            <span className="mr-1 shrink-0 whitespace-nowrap font-medium tabular-nums text-fg">{pickedIds.length} selected</span>
            <span className="min-w-0 flex-1" />
            {filter.view === 'waiting' ? (
              <BulkButton icon="solar:check-circle-linear" label="Done" k="e" onClick={() => (bulkDone.mutate(pickedIds), clearPicks())} />
            ) : (
              <BulkButton icon="solar:inbox-in-linear" label="Move to inbox" onClick={() => bulk.mutate({ ids: pickedIds, action: 'reopen' })} />
            )}
            <BulkButton icon="solar:alarm-sleep-linear" label="Snooze" k="s" onClick={() => setSnoozing(true)} />
            <BulkButton icon="solar:checklist-minimalistic-linear" label="Tasks" onClick={() => bulk.mutate({ ids: pickedIds, action: 'task' })} title="Make a task from each" />
            <BulkGroupButton ids={pickedIds} onDone={(label) => (flash(label, false), clearPicks())} />
            <BulkButton
              iconOnly
              icon={pickedItems.some((i) => !i.read) ? 'solar:letter-opened-linear' : 'solar:letter-linear'}
              label={pickedItems.some((i) => !i.read) ? 'Read' : 'Unread'}
              onClick={() => bulk.mutate({ ids: pickedIds, action: pickedItems.some((i) => !i.read) ? 'read' : 'unread' })}
              title={pickedItems.some((i) => !i.read) ? 'Mark read' : 'Mark unread'}
            />
            <button type="button" onClick={clearPicks} aria-label="Clear selection" title="Clear (Esc)" className="grid h-6 w-6 shrink-0 place-items-center rounded text-fg-muted hover:bg-bg-muted hover:text-fg">
              <UIcon name="solar:close-circle-linear" size={16} aria-hidden />
            </button>
          </div>
  );
  return (
    <div className="relative flex h-full min-h-0 overflow-hidden" data-testid="inbox-page" data-drawer={drawer ? 'true' : undefined}>
      {/* First time only: four cards pointing at the real controls. Waits until there is something in the list. */}
      <InboxGuide ready={items.length > 0 && !briefOpen && !viewOpen && !startingMeeting} />
      {(composingNew || messaging) && (
        <Compose
          accounts={[...mailAccounts, ...chatAccounts]}
          preferred={filter.conn ?? filter.source ?? (messaging ? chatAccounts[0]?.conn ?? chatAccounts[0]?.source : undefined)}
          initial={reopenNew ?? undefined}
          onClose={() => (setComposingNew(false), setMessaging(false), setReopenNew(null))}
          onSent={(t) => flash(t, false)}
        />
      )}
      {/* List */}
      <section
        className={`${compact ? (phoneReading || startingMeeting || briefOpen || viewOpen ? 'hidden' : 'flex') : !drawer && (briefOpen || viewOpen) ? 'hidden' : 'flex'} ${compact ? 'w-full' : drawer ? 'min-w-0 flex-1' : splitOpen ? 'min-w-[22rem] shrink-0' : 'min-w-0 flex-1'} flex-col`}
        // The list's width is yours: drag the divider (saved per layout).
        style={!compact && !drawer && splitOpen ? { width: listWidth } : undefined}
        aria-label="Messages"
        data-find-area="list"
        data-find-input="inbox-search"
        data-find-label="the list"
      >
        <header
          className="flex items-center gap-2 px-4 pb-2.5 pt-4 max-md:pt-[calc(0.5rem+var(--inset-top))]"
          data-rail-clear
          data-layout-row
          // While the message drawer is open, a click on this row closes it. In the Mac app the strip over the top of the
          // window turns a click on empty header space into a window drag, so the page never saw it: the row says it must
          // let clicks through (the shell reads this, see titlebarBridge).
          data-passthrough={drawerIsOpen ? '' : undefined}
        >
          <PhoneBack />
          <h1 className="min-w-0 truncate text-[15px] font-semibold text-fg">
            {viewTitle}
          </h1>
          {!simpleTabs && <span className="shrink-0 whitespace-nowrap text-[13px] tabular-nums text-fg-subtle" data-testid="list-count">{paged && pageData.data ? rangeText(pageNo, items.length, pageData.data.total) : items.length}</span>}
          <span className="flex-1" />
          {canMap && (!simpleTabs || !splitting) && <LayoutSwitch layout={layout} onLayout={setLayout} />}
          {composeKind && (
            // What "new" means here: an email in mail, a message in Slack or
            // Teams, a recording in Meetings & notes.
            <button
              type="button"
              onClick={() => (composeKind === 'recording' ? window.dispatchEvent(new CustomEvent(MEETING_EVENT, { detail: { kind: 'meeting' } })) : setComposingNew(true))}
              title={composeKind === 'recording' ? 'New recording (n)' : composeKind === 'message' ? 'New message (c)' : 'New email or message (c)'}
              aria-label={composeKind === 'recording' ? 'New recording' : composeKind === 'message' ? 'New message' : 'New email'}
              className="grid h-7 w-7 place-items-center rounded-md text-fg-muted hover:bg-bg-muted hover:text-fg"
              data-testid="compose-new"
              data-kind={composeKind}
            >
              <UIcon name={composeKind === 'recording' ? 'solar:microphone-3-linear' : composeKind === 'message' ? 'solar:chat-round-line-linear' : 'solar:pen-new-square-linear'} size={16} aria-hidden />
            </button>
          )}
          {simpleTabs ? (
            <>
              <UndoRedo />
              <ListMore sources={connected} focusable={filter.view === 'waiting' && !focus} />
            </>
          ) : (
            <>
              <UndoRedo />
              <SyncButton sources={connected} />
            </>
          )}
        </header>
        {mapping ? (
          <>
          {/* The same tabs and Focus as the list: All, You, Mentions and Other narrow the map too, and Focus holds back what is not urgent. */}
          {splitting && <SplitTabs split={split} onSplit={setSplit} counts={counts} trailing={simpleTabs && canMap ? <LayoutSwitch layout={layout} onLayout={setLayout} /> : undefined} />}
          {filter.view === 'waiting' && focus && <FocusBar until={focus} held={filter.view === 'waiting' && focus ? wholeItems.filter((i) => i.status === 'pending').length - base.length : 0} />}
          {/* The same search as the list: the map shows what matches, by group. */}
          <div className="px-4 pb-2">
            <div className="flex items-center gap-1.5">
            <div className="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-lg border border-border/70 bg-bg-subtle/50 px-2.5 focus-within:border-brand-500/50">
              <UIcon name="solar:magnifer-linear" size={14} className="text-fg-subtle" aria-hidden />
              <input
                id="inbox-search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => e.key === 'Escape' && (e.currentTarget.blur(), setQuery(''))}
                placeholder="Search the map, or filter: from:  subject:  is:unread"
                aria-label="Search the inbox"
                className="min-w-0 flex-1 bg-transparent text-[13px] text-fg placeholder:text-fg-subtle focus:outline-none"
                data-testid="map-search"
              />
              {query && (
                <span className="shrink-0 text-[11.5px] tabular-nums text-fg-subtle" data-testid="map-search-count">
                  {items.length} match{items.length === 1 ? '' : 'es'}
                </span>
              )}
              {query && (
                <button type="button" onClick={() => setQuery('')} aria-label="Clear the search" className="grid h-5 w-5 shrink-0 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
                  <UIcon name="solar:close-circle-linear" size={14} aria-hidden />
                </button>
              )}
              <QueryHelp onPick={(ex) => setQuery((q) => (q.trim() ? `${q.trim()} ${ex}` : ex))} />
              <Kbd size="sm">/</Kbd>
            </div>
            {filter.view === 'waiting' && !focus && !simpleTabs && <FocusButton />}
            </div>
          </div>
          {pickedIds.length > 0 ? bulkBar : (
            <p className="px-4 pb-1.5 text-[11.5px] text-fg-subtle" data-testid="map-pick-hint">Tick a group, sub-group or message to pick it (or ⌘-click); then Done, Snooze or Tasks.</p>
          )}
          {/* Clipped: a panned map must not spill under the reading pane,
              where it looked clickable but the reader took the clicks. */}
          <div className="relative min-h-0 min-w-0 flex-1 overflow-hidden border-t border-border/60">
            <InboxMap
              selectedId={selected?.id}
              onOpen={(id) => (setBriefOpen(false), setSelectedId(id), compact && setPhoneReading(true))}
              showDone={mapDone}
              onShowDone={setMapDone}
              picked={picked}
              onPick={pickMany}
              items={wholeMap ? undefined : mapItems}
              title={wholeMap ? 'Waiting on you' : viewTitle}
              filtered={!!query.trim()}
              search={mapQuery}
            />
          </div>
          </>
        ) : (<>
        {splitting && <SplitTabs split={split} onSplit={setSplit} counts={counts} trailing={simpleTabs && canMap ? <LayoutSwitch layout={layout} onLayout={setLayout} /> : undefined} />}
        {filter.view === 'waiting' && focus && <FocusBar until={focus} held={filter.view === 'waiting' && focus ? wholeItems.filter((i) => i.status === 'pending').length - base.length : 0} />}
        <div className="px-4 pb-2">
          <div className="flex items-center gap-1.5">
          <div className="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-lg border border-border/70 bg-bg-subtle/50 px-2.5 focus-within:border-brand-500/50">
            <UIcon name="solar:magnifer-linear" size={14} className="text-fg-subtle" aria-hidden />
            <input
              id="inbox-search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => e.key === 'Escape' && (e.currentTarget.blur(), setQuery(''))}
              placeholder="Search, or filter: from:  subject:  is:unread"
              aria-label="Search the inbox"
              className="min-w-0 flex-1 bg-transparent text-[13px] text-fg placeholder:text-fg-subtle focus:outline-none"
            />
            <QueryHelp onPick={(ex) => setQuery((q) => (q.trim() ? `${q.trim()} ${ex}` : ex))} />
            <Kbd size="sm">/</Kbd>
          </div>
          {filter.view === 'waiting' && !focus && !simpleTabs && <FocusButton />}
          </div>
          {query.trim().length >= 2 && !filter.person && (everywhere.data?.people?.length ?? 0) > 0 && (
            <div className="mt-1.5 flex flex-wrap items-center gap-1" data-testid="search-people" aria-label="People">
              <span className="px-1 text-[11px] uppercase tracking-wider text-fg-subtle">People</span>
              {everywhere.data!.people!.slice(0, 4).map((pp) => (
                <button key={pp.email} type="button" onClick={() => (setQuery(''), setSearchAll(false), onFilter({ ...filter, person: { name: pp.name || undefined, email: pp.email }, chats: undefined, mailbox: undefined, folder: undefined, source: undefined, conn: undefined }))}
                  title={pp.email} className="inline-flex items-center gap-1.5 rounded-full border border-border/70 px-2 py-0.5 text-[12px] text-fg hover:bg-bg-muted">
                  <Avatar name={pp.name || pp.email} size="xs" />
                  {pp.name || pp.email}
                </button>
              ))}
            </div>
          )}
          {filter.person && personPage.data && <PersonHeader page={personPage.data} onBack={() => onFilter({ ...filter, person: undefined })} />}
          {query.trim().length >= 2 && everywhere.data && (everywhere.data.total > base.length || searchAll) && (
            <button type="button" onClick={() => setSearchAll((v) => !v)} data-testid="search-everywhere"
              className="mt-1.5 flex w-full items-center gap-1.5 rounded-md px-1 py-0.5 text-left text-[12px] text-brand-400 hover:bg-bg-muted">
              <UIcon name={searchAll ? 'solar:alt-arrow-left-linear' : 'solar:magnifer-zoom-in-linear'} size={13} aria-hidden />
              {searchAll
                ? `Showing ${everywhere.data.items.length} of ${everywhere.data.total} in everything kept on this Mac · back to this list`
                : `${everywhere.data.total} in everything kept on this Mac (done, archived, older) · show`}
            </button>
          )}
          {isStructured(query) && !searchAll && (
            <div className="mt-1.5 flex items-center gap-2 text-[12px] text-fg-muted" data-testid="filter-bar">
              <span className="min-w-0 flex-1 truncate">
                {items.length} match{items.length === 1 ? '' : 'es'}
              </span>
              <button
                type="button"
                onClick={() => {
                  // Saved on each account the matches came from.
                  const sources = filter.conn ? [filter.conn] : [...new Set(items.map((i) => i.conn ?? i.source))];
                  if (sources.length) leaveOut.mutate({ sources, match: query.trim() });
                }}
                disabled={!items.length && !filter.source}
                title="Save this filter as a rule: matching items leave the Inbox now and in future syncs. Undo in Preferences → Connectors."
                className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 hover:bg-bg-muted hover:text-fg disabled:opacity-50"
                data-testid="leave-out"
              >
                <UIcon name="solar:filter-bold-duotone" size={13} aria-hidden />
                Always leave these out
              </button>
            </div>
          )}
        </div>
        {pickedIds.length > 0 ? (
          bulkBar
        ) : triage.running || triage.error ? (
        // Only when there is something to say. The "select all" box that used to sit here made a whole row for a thing
        // used now and then: picking starts from a row (⌘-click, shift-click, or x), and the bar below has Select all.
        <div className="flex items-center gap-1 px-4 pb-1.5 text-[12px]">
          {triage.running && (
            <span className="flex items-center gap-1 text-fg-subtle" data-testid="triage-running" title="The triage agent is reading new items">
              <Spinner size="sm" /> Reading {triage.waiting}…
            </span>
          )}
          {!triage.running && triage.error && (
            <span className="truncate text-warning" title={triage.error}>
              Triage paused
            </span>
          )}
        </div>
        ) : null}
        <div ref={listRef} role="listbox" aria-label="Inbox items" className="min-h-0 flex-1 overflow-y-auto">
          {filter.chats && chatList.isLoading ? (
            <div className="grid place-items-center py-10"><Spinner size="sm" label={`Reading ${filter.chats.name.toLowerCase()}`} /></div>
          ) : filter.chats && chatList.isError ? (
            <p className="px-4 py-8 text-center text-[13px] text-fg-muted" role="alert">Could not read them: {(chatList.error as Error).message}</p>
          ) : filter.chats && items.length === 0 ? (
            <p className="px-4 py-8 text-center text-[13px] text-fg-muted">{filter.chats.mode === 'threads' ? 'No threads in the last two weeks.' : 'No conversations.'}</p>
          ) : filter.mailbox && mailbox.isLoading ? (
            <div className="grid place-items-center py-10"><Spinner size="sm" label={`Reading ${filter.mailbox.name}`} /></div>
          ) : filter.mailbox && mailbox.isError ? (
            <p className="px-4 py-8 text-center text-[13px] text-fg-muted" role="alert">Could not read {filter.mailbox.name}: {(mailbox.error as Error).message}</p>
          ) : filter.mailbox && items.length === 0 ? (
            <p className="px-4 py-8 text-center text-[13px] text-fg-muted">Nothing in {filter.mailbox.name}.</p>
          ) : draftsView && drafts.isLoading && items.length === 0 ? (
            <div className="grid place-items-center py-10"><Spinner size="sm" label="Reading your drafts" /></div>
          ) : draftsView && items.length === 0 ? (
            <p className="px-4 py-8 text-center text-[13px] text-fg-muted" data-testid="drafts-empty">
              {drafts.isError ? `Could not read your drafts: ${(drafts.error as Error).message}` : 'No drafts waiting to be sent.'}
            </p>
          ) : items.length === 0 ? (
            <EmptyList
              view={filter.view}
              filtered={Boolean(query || filter.source)}
              // An empty tab because your rules keep its mail out: say so.
              hidden={splitting && split.tab !== 'all' && !filter.source && !query ? hiddenFor(pageData.data?.hidden ?? countsQ.data?.hidden, split.tab) : 0}
              onRules={onManageRules}
              // Simple: For you is empty but Other is not. Say where the rest is, so it never looks like nothing is waiting.
              elsewhere={simpleTabs && split.tab === 'foryou' && !filter.source && !query ? counts.other : 0}
              onElsewhere={() => setSplit({ tab: 'other' })}
            />
          ) : (
            grouping ? (
              groups.map((g) => {
                const closed = folded.has(g.name);
                return (
                  <div key={g.name} data-testid="group" data-space={g.name}>
                    <button
                      type="button"
                      onClick={() => toggleFold(g.name)}
                      aria-expanded={!closed}
                      className="sticky top-0 z-[2] flex h-8 w-full items-center gap-1.5 bg-bg px-3 text-left text-[11px] font-medium uppercase leading-none tracking-wider text-fg-subtle hover:text-fg"
                      data-testid="group-heading"
                    >
                      <UIcon name={closed ? 'solar:alt-arrow-right-linear' : 'solar:alt-arrow-down-linear'} size={12} aria-hidden />
                      <span className="min-w-0 flex-1 truncate">{g.name}</span>
                      {g.urgent > 0 && <span className="rounded bg-danger/12 px-1 text-[10px] font-semibold text-danger">{g.urgent} urgent</span>}
                      <span className="tabular-nums text-fg-subtle">{g.waiting > 0 && g.waiting !== g.total ? `${g.waiting}/${g.total}` : g.total}</span>
                    </button>
                    {!closed &&
                      g.issues.map((is) => {
                        const key = `${g.name}\u0000${is.name}`;
                        const heading = showsIssueHeading(g, is);
                        const issueClosed = heading && folded.has(key);
                        return (
                          <div key={key} data-testid="issue" data-issue={is.name}>
                            {heading && (
                              <button
                                type="button"
                                onClick={() => toggleFold(key)}
                                aria-expanded={!issueClosed}
                                className="flex h-7 w-full items-center gap-1.5 px-4 text-left text-[12px] font-medium text-fg-muted hover:text-fg"
                                data-testid="issue-heading"
                              >
                                <UIcon name={issueClosed ? 'solar:alt-arrow-right-linear' : 'solar:alt-arrow-down-linear'} size={11} aria-hidden />
                                <span className="min-w-0 flex-1 truncate">{is.name}</span>
                                <span className="tabular-nums text-[11px] text-fg-subtle">{is.items.length}</span>
                              </button>
                            )}
                            {!issueClosed && is.items.map((item) => renderRow(item))}
                          </div>
                        );
                      })}
                  </div>
                );
              })
            ) : (
            (searchAll || filter.person ? groupBySource(items) : groupByDay(items)).map(([day, dayItems]) => (
              <div key={day}>
                <p className="sticky top-0 z-[1] flex h-8 items-center gap-2 bg-bg px-4 text-[11px] font-medium uppercase leading-none tracking-wider text-fg-subtle">
                  <span className="min-w-0 flex-1 truncate">{day}</span>
                  {/* The day's total across the whole view, not just this page. */}
                  {paged && <span className="tabular-nums" data-testid="day-count">{dayTotal(pageData.data?.days, dayItems[0]?.sourceTime, dayItems.length)}</span>}
                </p>
                {dayItems.map((item) => renderRow(item))}
              </div>
            ))
            )
          )}
          {paged && (pageData.data?.total ?? 0) > INBOX_PAGE_SIZE && <PageBar page={pageNo} total={pageData.data!.total} shown={items.length} onPage={(n) => (setPageNo(n), listRef.current?.scrollTo?.({ top: 0 }))} busy={pageData.isFetching} />}
          {filter.chats && !query.trim() && (chatList.data?.length ?? 0) > chatsShown && (
            <div className="flex justify-center py-3">
              <Button size="sm" variant="ghost" onClick={() => setChatsShown((n) => n + 200)} data-testid="chats-more">
                Show more ({(chatList.data?.length ?? 0) - chatsShown} older)
              </Button>
            </div>
          )}
          {filter.mailbox && mailbox.hasNextPage && (
            <div className="flex justify-center py-3">
              <Button size="sm" variant="ghost" onClick={() => void mailbox.fetchNextPage()} disabled={mailbox.isFetchingNextPage} data-testid="mailbox-more">
                {mailbox.isFetchingNextPage ? 'Reading…' : 'Older'}
              </Button>
            </div>
          )}
        </div>
        </>)}
      </section>
      {!compact && !drawer && splitOpen && (
        <ResizeHandle
          value={listWidth}
          onChange={setListWidth}
          onCommit={saveListWidth}
          min={360}
          max={Math.max(360, (typeof window !== 'undefined' ? window.innerWidth : 1400) - 312 - 440)}
          defaultValue={defaultListWidth}
          label={mapping ? 'map' : 'message list'}
        />
      )}

      {/* Reading pane */}
      <section
        className={
          drawer
            ? // Two panels: the message slides in from the right, over the list.
              `${selected || briefOpen || viewOpen || startingMeeting ? 'flex' : 'hidden'} absolute inset-y-0 right-0 z-30 w-[max(26rem,min(54rem,calc(100%-20rem)))] min-w-[26rem] flex-col max-[56rem]:w-full max-[56rem]:min-w-0 border-l border-border bg-bg shadow-2xl`
            : `${compact && !(phoneReading || startingMeeting || briefOpen || viewOpen) ? 'hidden' : mapping && !compact && !selected && !briefOpen && !viewOpen && !startingMeeting ? 'hidden' : 'flex'} relative min-w-0 flex-1 flex-col ${compact ? '' : 'min-w-[26rem]'}`
        }
        aria-label="Conversation"
        data-testid={drawer ? 'reader-drawer' : undefined}
      >
        {!compact && (selected || briefOpen || viewOpen || startingMeeting) && (
          // Every view has a way out: the drawer closes, the map shows whole, the list is left with nothing open.
          <button
            type="button"
            onClick={closeReader}
            // Same box (32px) and same right edge as More in the action row below, so the two share one vertical axis. Centred on the
            // top row (h-7 under pt-2), so the facts, Refresh and Close share one middle.
            className="absolute right-8 top-1.5 z-20 grid h-8 w-8 place-items-center rounded-md bg-bg/80 text-fg-muted hover:bg-bg-muted hover:text-fg max-md:right-4"
            aria-label={mapping ? 'Close and show the whole map' : 'Close'}
            title={mapping ? 'Close (back to the map)' : 'Close (Esc)'}
            data-testid={mapping ? 'map-close-reader' : 'reader-close'}
          >
            <UIcon name="solar:close-circle-linear" size={16} aria-hidden />
          </button>
        )}
        {startingMeeting ? (
          <StartRecording
            key={JSON.stringify(startingMeeting)}
            request={startingMeeting}
            onCancel={() => setStartingMeeting(null)}
            onStarted={(m) => {
              setStartingMeeting(null);
              setLiveMeeting(m.id);
              void queryClient.invalidateQueries({ queryKey: ['inbox'] });
              setSelectedIdState(m.itemId);
              setBriefOpen(false);
              if (filter.view !== 'meetings') onFilter({ view: 'meetings' });
            }}
          />
        ) : viewOpen ? (
          <ViewPage key={viewOpen} id={viewOpen} onClose={() => setViewOpenState(null)} onOpenItem={(itemId) => (setSelectedId(itemId), compact && setPhoneReading(true))} />
        ) : !briefOpen && selected?.source === 'meetings' ? (
          <MeetingPage key={selected.id} id={selected.id} autoStart={liveMeeting === selected.id.replace(/^meeting-/, '')} onClose={() => advance(selected.id)} />
        ) : briefOpen ? (
          <Brief
            onOpen={(id) => setSelectedId(id)}
            onOff={() => (setDigestOff(true), setBriefOpen(false))}
            onTasks={() => (setBriefOpen(false), onFilter({ view: 'tasks' }))}
          />
        ) : selected ? (
          <Reader
            key={selected.id}
            item={selected}
            onDone={() => done(selected)}
            onSnooze={() => setSnoozing(true)}
            onSource={isMail(selected) || isChat(selected) ? (a) => void sourceAct(selected, a) : undefined}
            onTask={() => toTask.mutate(selected)}
            taskPending={toTask.isPending}
            onAgent={() => setStarting(selected)}
            onOpenSession={onOpenSession}
            onBack={compact ? () => (setPhoneReading(false), setBriefOpen(false), setStartingMeeting(null)) : undefined}
            agentName={agentName}
            onAcceptTriage={() => acceptTriage(selected)}
            onMute={(match) => {
              advance(selected.id);
              log(selected, 'mute', { note: match });
              mute.mutate({ source: selected.conn ?? selected.source, match });
            }}
            onAlways={(on) => always.mutate({ id: selected.id, on })}
          />
        ) : (
          <Centered icon="solar:inbox-in-bold-duotone" title="Nothing selected">
            Pick a conversation on the left, or press j.
          </Centered>
        )}
        {notice && (
          <div
            role="status"
            className={`absolute bottom-6 left-1/2 flex -translate-x-1/2 items-center gap-3 whitespace-nowrap rounded-full border border-border bg-bg-elevated py-1.5 pl-4 text-[12.5px] text-fg shadow-lg ${noticeUndo ? 'pr-1.5' : 'pointer-events-none pr-4'}`}
            data-testid="inbox-notice"
          >
            <span className="max-w-[18rem] truncate">{notice}</span>
            {noticeUndo && (
              <button
                type="button"
                onClick={() => {
                  setNotice(null);
                  void undoAction().then((e) => e && flash(`Undone: ${e.label}`));
                }}
                className="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 font-medium text-brand-300 hover:bg-brand-500/15"
                data-testid="notice-undo"
              >
                Undo
                <Kbd size="sm">⌘Z</Kbd>
              </button>
            )}
          </div>
        )}
        {(toTask.isError || patch.isError) && (
          <p className="border-t border-border/60 px-6 py-2 text-[12px] text-danger">
            {((toTask.error ?? patch.error) as Error)?.message}
          </p>
        )}
      </section>

      <ActionEditor />
      <SnoozeDialog
        open={snoozing && (!!selected || pickedIds.length > 0)}
        onClose={() => setSnoozing(false)}
        onPick={(d) => {
          if (pickedIds.length) {
            setSnoozing(false);
            bulk.mutate({ ids: pickedIds, action: 'snooze', until: d });
          } else if (selected) snooze(selected, d);
        }}
      />
      {starting && (
        <HandoverDialog
          item={starting}
          onClose={() => setStarting(null)}
          onHandover={async (t: HandoverTarget) => {
            await handOver(starting, t);
            setStarting(null);
          }}
        />
      )}
    </div>
  );
}

/* ─────────────────────────── pieces ─────────────────────────── */

function ItemRow({
  item,
  selected,
  picked,
  picking,
  onSelect,
  onPick,
  dragIds,
}: {
  item: InboxItem;
  selected: boolean;
  picked: boolean;
  picking: boolean;
  onSelect: (e: React.MouseEvent) => void;
  onPick: (range: boolean) => void;
  /** Set for emails: what dragging this row moves (it, or every picked one). */
  dragIds?: string[];
}) {
  const meta = SOURCE_META[item.source];
  const who = item.sender || meta.label;
  // A row from the chats browser: its kind line already says where.
  const chatRow = CHAT_ROWS.has(item);
  // A reply you started here and left (kept on this Mac).
  const replying = useHasReplyDraft(item.id);
  return (
    <div
      role="option"
      tabIndex={-1}
      aria-selected={selected}
      data-item-id={item.id}
      data-testid="inbox-row"
      data-picked={picked || undefined}
      onClick={onSelect}
      draggable={!!dragIds?.length}
      onDragStart={dragIds?.length ? (e) => startMailDrag(e, { ids: dragIds, conn: item.conn ?? item.source }, dragIds.length > 1 ? `${dragIds.length} emails` : item.title) : undefined}
      onDragEnd={dragIds?.length ? endMailDrag : undefined}
      className={[
        'group relative flex w-full cursor-default gap-3 px-4 py-2.5 text-left transition-colors',
        picked ? 'bg-brand-500/[0.14]' : selected ? 'bg-brand-500/[0.09]' : 'hover:bg-bg-subtle/60',
      ].join(' ')}
    >
      {/* The selection mark: a thin rule, not a filled row, so the list stays calm. */}
      {selected && <span aria-hidden className="absolute inset-y-1.5 left-0 w-[3px] rounded-r bg-brand-500" />}
      {/* A fixed box with room below the avatar, so the source badge sits
          inside it on every row instead of hanging into the next line. */}
      <span className="relative mt-0.5 h-[30px] w-7 shrink-0">
        {/* The avatar turns into a checkbox on hover, and stays one while
            anything is picked (Gmail's pattern), so selecting needs no mode. */}
        <button
          type="button"
          role="checkbox"
          aria-checked={picked}
          aria-label={picked ? `Deselect ${item.title}` : `Select ${item.title}`}
          onClick={(e) => {
            e.stopPropagation();
            onPick(e.shiftKey);
          }}
          className={[
            'absolute left-0 top-0 z-[1] grid h-7 w-7 place-items-center rounded-full transition-opacity',
            picked || picking ? 'opacity-100' : 'opacity-0 focus-visible:opacity-100 group-hover:opacity-100',
          ].join(' ')}
          data-testid="row-pick"
        >
          <span className={['grid h-[18px] w-[18px] place-items-center rounded-[5px] border', picked ? 'border-brand-500 bg-brand-500 text-bg' : 'border-fg-subtle/70 bg-bg'].join(' ')}>
            {picked && <UIcon name="solar:check-read-linear" size={13} aria-hidden />}
          </span>
        </button>
        <span className={picked || picking ? 'opacity-0' : 'group-hover:opacity-0'}>
          <Avatar name={who} size="sm" />
        </span>
        {ACTIVE_ROWS.has(item) && (
          <span className={`absolute left-0 top-0 h-2.5 w-2.5 rounded-full bg-success ring-2 ring-bg ${picked || picking ? 'opacity-0' : 'group-hover:opacity-0'}`} title="Active now" aria-label="Active now" data-testid="presence-dot" />
        )}
        <span className={`absolute bottom-0 right-0 grid h-4 w-4 place-items-center rounded-full bg-bg shadow-sm ring-1 ring-border/70 ${picked || picking ? 'opacity-0' : 'group-hover:opacity-0'}`}>
          <SourceIcon source={item.source} size={10} />
        </span>
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex items-baseline gap-2">
          <span className={`min-w-0 flex-1 truncate text-[13px] ${item.read ? 'text-fg-muted' : 'font-semibold text-fg'}`}>{who}</span>
          <time className="shrink-0 text-[11px] tabular-nums text-fg-subtle" dateTime={item.sourceTime}>
            {shortTime(item.sourceTime)}
          </time>
        </span>
        <span className={`mt-0.5 block truncate text-[12.5px] ${item.read ? 'text-fg-muted' : 'text-fg'}`}>{item.title}</span>
        <span className="mt-0.5 flex items-center gap-1.5">
          <span className="min-w-0 flex-1 truncate text-[12px] text-fg-subtle" title={item.triage && !item.triage.stale ? `AI read: ${item.triage.ask}` : undefined}>
            {item.triage && !item.triage.stale ? (
              <>
                <UIcon name="solar:stars-minimalistic-linear" size={11} className="-mt-0.5 mr-1 inline text-brand-400" aria-label="AI read" />
                {item.triage.ask}
              </>
            ) : (
              <>
                {item.channel && !chatRow ? `${item.channel} · ` : ''}
                {item.source === 'slack' ? slackPlain(emojify(item.summary)) : item.summary}
              </>
            )}
          </span>
          {item.triage && !item.triage.stale && item.triage.urgency === 'high' && <Tag tone="danger">Urgent</Tag>}
          {item.triage && !item.triage.stale && !item.triage.forMe && <Tag tone="neutral">FYI</Tag>}
          {item.priority === 'high' && item.source === 'slack' && <Tag tone="brand">@you</Tag>}
          {item.hasDraft && <Tag tone="warning">Draft</Tag>}
          {/* The label sits on a plain span: the icon inside loads its picture later, and the mark's name must not wait for it. */}
          {item.starred && (
            <span className="shrink-0 text-warning" role="img" aria-label={item.source === 'slack' || item.source === 'teams' ? 'Saved' : 'Starred'} data-testid="row-starred">
              <UIcon name="solar:star-bold" size={12} aria-hidden />
            </span>
          )}
          {replying && !item.hasDraft && (
            <span data-testid="row-reply-kept" title="A reply you started is kept here">
              <Tag tone="warning">Replying</Tag>
            </span>
          )}
          {item.awaitingSince && item.status === 'done' && <AwaitingTag since={item.awaitingSince} />}
          {item.remindIfNoReply && item.snoozeUntil && <Tag tone="brand">{`Remind ${shortTime(item.snoozeUntil)}`}</Tag>}
          {item.taskId && <UIcon name="solar:clipboard-check-bold-duotone" size={12} className="text-fg-subtle" aria-label="Has a task" />}
          {item.sessionId && <UIcon name="solar:user-hand-up-bold-duotone" size={12} className="text-brand-400" aria-label="Handed over to an expert" />}
        </span>
      </span>
      {!item.read && <span aria-label="Unread" className="mt-2 h-2 w-2 shrink-0 rounded-full bg-brand-500" />}
    </div>
  );
}

/**
 * Everything the simple reader leaves out of its header, in one menu: snooze, make a task, star, archive, delete, mute, open
 * in the source, everything with this person. Each does what its own button did, and shows its key, so nothing is lost by
 * having moved: the keys work whether or not the menu is open.
 */
function ReaderMore({
  item,
  phone,
  muteTarget,
  onTask,
  taskPending,
  onSource,
  onMute,
  onAlways,
  hasAi,
}: {
  item: InboxItem;
  phone: boolean;
  muteTarget: string | undefined;
  /** Always show (or stop showing) this sender under For you. Only for what is not already there. */
  onAlways?: (on: boolean) => void;
  onTask: () => void;
  taskPending: boolean;
  onSource?: (action: 'archive' | 'trash' | 'star' | 'unstar') => void;
  onMute: (match: string) => void;
  /** There is an AI panel on this message that can be hidden or shown. */
  hasAi: boolean;
}) {
  const aiShown = useAiPanelShown();
  const mail = isMailSource(item.source);
  const where = item.source === 'gmail' ? 'Gmail' : 'Outlook';
  type Row = { id: string; icon: string; label: string; key?: string; run?: () => void; href?: string; disabled?: boolean; tone?: 'danger' };
  const rows: Row[] = [
    item.taskId
      ? { id: 'task', icon: 'solar:clipboard-check-bold-duotone', label: 'Task added', disabled: true }
      : { id: 'task', icon: 'solar:clipboard-add-linear', label: 'Make it a task', key: 't', run: onTask, disabled: taskPending },
    ...(onSource
      ? [
          ...(mail
            ? [
                { id: 'archive', icon: 'solar:archive-down-minimlistic-linear', label: `Archive in ${where}`, key: 'y', run: () => onSource('archive') },
                { id: 'trash', icon: 'solar:trash-bin-minimalistic-linear', label: 'Delete', key: '#', run: () => onSource('trash'), tone: 'danger' as const },
              ]
            : []),
        ]
      : []),
    ...(onAlways && (item.alwaysForYou || (!item.addressed && !item.mentioned)) && item.sender && !item.sender.startsWith('#')
      ? [
          item.alwaysForYou
            ? { id: 'always', icon: 'solar:star-ring-linear', label: `Stop always showing ${item.sender.split(' ')[0]} in For you`, run: () => onAlways(false) }
            : { id: 'always', icon: 'solar:star-ring-linear', label: `Always show ${item.sender.split(' ')[0]} in For you`, run: () => onAlways(true) },
        ]
      : []),
    ...(item.sender && !item.sender.startsWith('#')
      ? [{ id: 'person', icon: 'solar:user-linear', label: `Everything with ${item.sender.split(' ')[0]}`, run: () => window.dispatchEvent(new CustomEvent('inbox:person', { detail: { name: item.sender, email: senderAddress(item) || undefined } })) }]
      : []),
    ...(muteTarget ? [{ id: 'mute', icon: 'solar:bell-off-linear', label: `Mute ${muteTarget}`, run: () => onMute(muteTarget) }] : []),
    // The AI panel (its read and what it suggests) is hidden from the panel itself and brought back here.
    ...(hasAi ? [{ id: 'ai-panel', icon: aiShown ? 'solar:eye-closed-linear' : 'solar:eye-linear', label: aiShown ? 'Hide the AI panel' : 'Show the AI panel', run: () => setAiPanelShown(!aiShown) }] : []),
  ];
  return (
    <Popover
      align="end"
      trigger={({ open, toggle, ref }) => (
        <button
          ref={ref as React.RefObject<HTMLButtonElement>}
          type="button"
          onClick={toggle}
          aria-expanded={open}
          aria-haspopup="menu"
          aria-label="More"
          title="More: task, archive, delete, mute, AI panel…"
          className="grid h-8 w-8 shrink-0 place-items-center rounded-md text-fg-muted hover:bg-bg-muted hover:text-fg"
          data-testid="act-more"
        >
          <VDots size={phone ? 18 : 16} />
        </button>
      )}
    >
      {(close) => (
        <div className="w-60 p-1" role="menu" aria-label="More actions" data-testid="reader-more">
          {rows.map((r) => {
            const inner = (
              <>
                <UIcon name={r.icon} size={15} className={r.tone === 'danger' ? 'text-danger' : 'text-fg-subtle'} aria-hidden />
                <span className={`min-w-0 flex-1 truncate ${r.tone === 'danger' ? 'text-danger' : ''}`}>{r.label}</span>
                {r.key && <Kbd size="sm">{r.key}</Kbd>}
              </>
            );
            const cls = 'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] text-fg hover:bg-bg-muted disabled:opacity-50';
            return r.href ? (
              <a key={r.id} role="menuitem" href={r.href} target="_blank" rel="noreferrer" onClick={close} className={cls} data-testid={`more-${r.id}`}>
                {inner}
              </a>
            ) : (
              <button key={r.id} type="button" role="menuitem" disabled={r.disabled} onClick={() => (close(), r.run?.())} className={cls} data-testid={`more-${r.id}`}>
                {inner}
              </button>
            );
          })}
        </div>
      )}
    </Popover>
  );
}

/** Under this panel width the reader's action buttons are icons. Wide enough for Reply, Done, Snooze and Hand to agent with their words. */
const READER_WORDS_MIN = 640;

function Reader({
  item,
  onDone,
  onSnooze,
  onSource,
  onTask,
  taskPending,
  onAgent,
  onOpenSession,
  onMute,
  onAlways,
  onBack,
  agentName,
  onAcceptTriage,
}: {
  item: InboxItem;
  /** Phone: back to the list, an icon in the subject row. */
  onBack?: () => void;
  agentName?: (id?: string) => string | undefined;
  onAcceptTriage?: () => void;
  onDone: () => void;
  onSnooze: () => void;
  /** Archive, delete or star at the source (email only). */
  onSource?: (action: 'archive' | 'trash' | 'star' | 'unstar') => void;
  onTask: () => void;
  taskPending: boolean;
  onAgent: () => void;
  onOpenSession: (id: string) => void;
  onMute: (match: string) => void;
  /** Always show (or stop showing) this sender under For you. */
  onAlways?: (on: boolean) => void;
}) {
  const muteTarget = item.channel?.startsWith('#') ? item.channel : senderAddress(item) || item.sender;
  // On a phone the buttons are icons (their words are the tooltip and the screen-reader label).
  const isPhone = useIsCompact();
  // The panel, not the window, decides: a drawer or a squeezed middle panel has no room for the words. Under this width the buttons
  // are icons too.
  const rootRef = useRef<HTMLDivElement>(null);
  const [panelNarrow, setPanelNarrow] = useState(false);
  useEffect(() => {
    const el = rootRef.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const measure = () => {
      const w = el.getBoundingClientRect().width;
      setPanelNarrow(w > 0 && w < READER_WORDS_MIN);
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const phone = isPhone || panelNarrow;
  // Simple: Reply, Done and Hand to agent in view, everything else under More (Preferences → General: Show everything).
  const simple = useInboxSimple();
  // The AI panel (read, suggestion, thread summary) can be hidden from itself and shown again from More.
  const aiShown = useAiPanelShown();
  // With several accounts of this kind, which one it came to.
  const inboxAll = useInbox();
  const kindConns = (inboxAll.data?.sources ?? []).filter((s) => s.source === item.source && s.connected);
  const account = kindConns.length > 1 ? kindConns.find((s) => (s.conn ?? s.source) === (item.conn ?? item.source))?.account : undefined;
  // AI off for this account (Preferences → Privacy): no AI read or summary here.
  const aiOff = !!kindConns.find((s) => (s.conn ?? s.source) === (item.conn ?? item.source))?.settings?.noAI;
  // The suggestion card shows (and carries the group and the thread summary).
  const showsCard = !!item.triage && !item.triage.stale && (!item.triage.decision || item.triage.decision === 'corrected') && !(item.triage.suggestion === 'handover' && item.sessionId);
  // Done, Drafts, Waiting on others: no new read is made (nothing to decide), but the one made earlier is kept, so it shows as it
  // was, read-only, and says if a newer message came after it.
  const showsPastRead = !!item.triage && !showsCard && (item.status !== 'pending' || !!item.awaitingSince || !!item.hasDraft);
  const meta = SOURCE_META[item.source];
  const [sent, setSent] = useState<ConversationMessage[]>([]);
  const queryClient = useQueryClient();
  // A reply sent from elsewhere (the assistant) to this item: shown as
  // "just now" until the source has it, as the composer's own replies are.
  useEffect(() => {
    const onSent = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; text: string }>).detail;
      if (!d || d.id !== item.id) return;
      setSent((all) => [...all, { who: 'You', when: 'just now', body: d.text, pending: true }]);
      for (const ms of [1500, 5000]) window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox-full', item.id] }), ms);
    };
    window.addEventListener(INBOX_SENT_EVENT, onSent);
    return () => window.removeEventListener(INBOX_SENT_EVENT, onSent);
  }, [item.id, queryClient]);
  // Reply / forward open a composer below the thread (email; Slack has its own box).
  // A reply left half-written on this message opens again as it was.
  const keptReply = useMemo(() => (isMailSource(item.source) ? readReplyDraft(item.id) : null), [item.id, item.source]);
  const [compose, setCompose] = useState<'reply' | 'forward' | null>(keptReply?.mode ?? null);
  // The pet's "Reply": the mail composer, or the chat box focused.
  useEffect(() => {
    const go = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; then?: string }>).detail;
      if (d?.then !== 'reply' || d.id !== item.id) return;
      if (item.source === 'gmail' || item.source === 'outlook') setCompose('reply');
      else document.querySelector<HTMLTextAreaElement>('[data-testid=slack-composer] textarea, [data-testid=teams-composer] textarea, [data-testid=github-composer] textarea, [data-testid=freshdesk-composer] textarea')?.focus();
    };
    window.addEventListener('inbox:then', go);
    return () => window.removeEventListener('inbox:then', go);
  }, [item.id, item.source]);
  // A saved action being run: the composer opens with its people and message.
  const [runAction, setRunAction] = useState<CustomAction | null>(null);
  const actionsQ = useCustomActions();
  const keptAction = actionsQ.data?.actions?.find((a) => a.id === keptReply?.actionId);
  // The kept box ran an action: wait for it before the box opens (else it
  // would open plain). An action since deleted: the box opens plain.
  const [actionGate, setActionGate] = useState(!!keptReply?.actionId);
  useEffect(() => {
    if (!actionGate) return;
    if (keptAction) {
      setRunAction(keptAction);
      setActionGate(false);
    } else if (actionsQ.data || actionsQ.isError) {
      writeReplyDraft(item.id, { actionId: undefined });
      lastBox.current = keptReply?.mode ? `${keptReply.mode}|` : null;
      setActionGate(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [keptAction, actionsQ.data, actionsQ.isError]);
  // Which box is open is kept with the message; changing box starts it
  // fresh, closing it (Discard, Send) forgets the draft.
  const actionKey = runAction?.id ?? '';
  const lastBox = useRef<string | null>(keptReply?.mode ? `${keptReply.mode}|${keptReply.actionId ?? ''}` : null);
  useEffect(() => {
    if (!isMailSource(item.source) || actionGate) return;
    const box = compose ? `${compose}|${actionKey}` : null;
    if (box === lastBox.current) return;
    lastBox.current = box;
    if (!compose) clearReplyDraft(item.id);
    else writeReplyDraft(item.id, { mode: compose, actionId: actionKey || undefined, html: undefined, to: undefined, cc: undefined, hint: undefined });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [compose, actionKey, actionGate]);
  useEffect(() => {
    const on = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; action: CustomAction }>).detail;
      if (!d || d.id !== item.id) return;
      setRestoreHtml(null);
      setRunAction(d.action);
      setCompose(d.action.mode);
    };
    window.addEventListener(RUN_ACTION_EVENT, on);
    return () => window.removeEventListener(RUN_ACTION_EVENT, on);
  }, [item.id]);
  // An undone send comes back here: the composer opens with its text, and
  // the "just now" copy goes.
  const [restoreHtml, setRestoreHtml] = useState<string | null>(null);
  useEffect(() => {
    const on = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; mode: 'reply' | 'forward'; html: string }>).detail;
      if (!d || d.id !== item.id) return;
      setSent((all) => all.filter((m) => !m.pending));
      setRestoreHtml(d.html);
      setCompose(d.mode);
    };
    window.addEventListener('inbox:reopen-reply', on);
    return () => window.removeEventListener('inbox:reopen-reply', on);
  }, [item.id]);
  // A sent or saved text that started as someone else's draft: what the edits say about how you write.
  const [learnFrom, setLearnFrom] = useState<{ before: string; after: string } | null>(null);
  // The summary is kept on the server: made once, shown again instantly,
  // correctable, and flagged when newer messages arrive.
  const [summaryOpen, setSummaryOpen] = useState(false);
  const kept = useQuery({ queryKey: ['inbox-summary', item.id], queryFn: () => api.inboxSummary(item.id), staleTime: 60_000 });
  const queryClientR = useQueryClient();
  const make = useMutation({
    mutationFn: (refresh: boolean) => api.inboxSummarize(item.id, refresh),
    onSuccess: (r) => queryClientR.setQueryData(['inbox-summary', item.id], { summary: r.summary }),
  });
  const summary: SummaryState = {
    busy: make.isPending,
    text: summaryOpen ? kept.data?.summary?.text ?? '' : '',
    error: summaryOpen ? (make.error as Error | null)?.message : undefined,
    open: summaryOpen,
    kept: kept.data?.summary ?? null,
  };
  const toggleSummary = () => {
    if (summaryOpen) return setSummaryOpen(false);
    setSummaryOpen(true);
    // Kept already: just show it. Otherwise make it (once).
    if (!kept.data?.summary && !make.isPending) {
      void api.inboxActivity({ itemId: item.id, action: 'summary', via: 'button' });
      make.mutate(false);
    }
  };
  // Gmail is read in full on open (HTML and all); the synced digest is the
  // fallback while it loads or if Gmail cannot be reached.
  const full = useQuery({
    queryKey: ['inbox-full', item.id],
    queryFn: () => api.inboxFull(item.id),
    // Slack is read live too: the reply you just sent and the images people
    // post are there, which the synced text digest cannot show.
    // A thread with a draft is read fresh each time: Gmail gives a draft a new
    // message id whenever it changes (an agent rewriting it, a save here), and
    // an old id is "gone from Gmail" for Edit, Send and Discard.
    staleTime: (q) => (item.source === 'slack' || (q.state.data as { messages?: { draft?: boolean }[] } | undefined)?.messages?.some((m) => m.draft) ? 0 : 5 * 60_000),
    refetchInterval: item.source === 'slack' ? 20_000 : false,
    retry: 1,
  });
  /**
   * The list says this thread has a draft, but the thread as read does not show one: the thread was read before
   * the draft was saved (an agent or the pet made it, or it was made in Gmail), and its kept copy is good for 5
   * minutes. Read it again, once for each time the list changes its mind, so the draft, and its Edit, Send and
   * Discard, appear instead of the row saying "Draft" over a thread that shows none. Not in a loop: Gmail can
   * genuinely not return it (a draft deleted a moment ago), so it asks again only when the flag goes on again.
   */
  // The refresh icon beside "Open in ...": read the whole conversation again from where it lives, now (a draft an agent just
  // rewrote, a reply that came in). At the conversation, not on each message.
  const [refreshing, setRefreshing] = useState(false);
  const [refreshError, setRefreshError] = useState('');
  const refreshThread = async () => {
    if (refreshing) return;
    setRefreshing(true);
    setRefreshError('');
    try {
      queryClient.setQueryData(['inbox-full', item.id], await api.inboxFull(item.id, true));
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
    } catch (e) {
      setRefreshError((e as Error).message || 'Could not refresh');
    } finally {
      setRefreshing(false);
    }
  };
  const gmailMessages = full.data?.messages;
  const listSaysDraft = isMailSource(item.source) && !!item.hasDraft;
  const threadShowsDraft = !!gmailMessages?.some((m) => m.draft);
  // When this thread last re-read because of the flag, and what the flag said then. Once per "off to on" change,
  // and again only after a minute, so a draft Gmail really does not return costs one extra read, not a loop.
  const rereadAt = useRef(0);
  const sawDraftFlag = useRef(false);
  useEffect(() => {
    if (!listSaysDraft) {
      sawDraftFlag.current = false;
      return;
    }
    if (threadShowsDraft || !gmailMessages || full.isFetching) return;
    const fresh = Date.now() - rereadAt.current > 60_000;
    if (sawDraftFlag.current && !fresh) return;
    sawDraftFlag.current = true;
    rereadAt.current = Date.now();
    void queryClient.invalidateQueries({ queryKey: ['inbox-full', item.id] });
  }, [listSaysDraft, threadShowsDraft, gmailMessages, full.isFetching, item.id, queryClient]);
  // A mailing list that says how to leave it gets an Unsubscribe button (B4).
  const canUnsubscribe = (full.data?.messages ?? []).some((m) => !m.sent && m.unsubscribe);
  // Phishing hints for email (E6): only when something looks off.
  const safety = useQuery({
    queryKey: ['inbox-safety', item.id],
    queryFn: () => api.inboxSafety(item.id),
    enabled: isMailSource(item.source),
    staleTime: 10 * 60_000,
    retry: 0,
  });
  // Slack DMs: whether they are around right now (C6).
  const presence = useQuery({
    queryKey: ['inbox-presence', item.id],
    queryFn: () => api.inboxPresence(item.id),
    enabled: item.source === 'slack' && item.id.startsWith('slack-dm-D'),
    staleTime: 60_000,
    refetchInterval: 120_000,
    retry: 0,
  });
  // A meeting link anywhere in the conversation: one Join button (C8).
  const callLinks = useMemo(() => {
    const texts = [
      item.fullContent ?? '',
      item.summary ?? '',
      ...(full.data?.messages ?? []).map((m) => `${m.text ?? ''} ${m.html ?? ''}`),
      ...(full.data?.slack ?? []).map((m) => m.text),
    ];
    return findCallLinks(texts.join('\n'));
  }, [item.fullContent, item.summary, full.data]);
  // Every file in the thread, for the paperclip panel (B9). Images shown
  // inside a mail are left out, as under each message.
  const threadFiles = useMemo(
    () =>
      (full.data?.messages ?? []).flatMap((m) =>
        (m.attachments ?? [])
          .filter((a) => !(a.contentId && m.html && m.html.toLowerCase().includes(`cid:${a.contentId.toLowerCase()}`)))
          .map((a) => ({ ...a, messageId: m.id, from: m.from, date: m.date, conn: item.source === 'outlook' ? item.conn ?? 'outlook' : undefined })),
      ),
    [full.data, item.source, item.conn],
  );
  const messages = useMemo((): ConversationMessage[] => {
    if (Array.isArray(full.data?.slack) && full.data.slack.length) {
      return full.data.slack.map((m) => ({
        chatId: m.ts,
        mine: m.mine,
        who: m.who,
        when: new Date(m.time).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' }),
        body: emojify(m.text),
        files: m.files,
      }));
    }
    if (Array.isArray(full.data?.messages) && full.data.messages.length) {
      return full.data.messages.map((m) => ({
        who: m.sent || m.draft ? 'You' : nameOnly(m.from) || m.from,
        email: addressOf(m.from),
        draft: m.draft,
        when: shortDate(m.date),
        meta: [m.to && `To: ${m.to}`, m.cc && `Cc: ${m.cc}`].filter(Boolean).join(' · ') || undefined,
        to: m.to,
        cc: m.cc,
        body: (m.text || htmlToText(m.html ?? '')).trim(),
        html: m.html,
        // Gmail ids power attachments and draft editing, which are Gmail's;
        // an Outlook message has neither here (yet).
        messageId: item.source === 'gmail' || (item.source === 'outlook' && m.draft) ? m.id : undefined,
        attachments: item.source === 'gmail' || item.source === 'outlook' ? m.attachments : undefined,
        // Outlook's files download from Outlook (which account: the item's), not from Gmail.
        fileMessageId: item.source === 'outlook' ? m.id : undefined,
        fileConn: item.source === 'outlook' ? item.conn ?? 'outlook' : undefined,
        invite: item.source === 'outlook' ? m.invite : undefined,
        inviteItem: item.id,
      }));
    }
    const parsed = parseConversation(item);
    return item.source === 'slack' ? parsed.map((m) => ({ ...m, body: emojify(m.body) })) : parsed;
  }, [item, full.data]);
  return (
    <div ref={rootRef} className="flex min-h-0 flex-1 flex-col" data-testid="inbox-reader" data-panel-narrow={panelNarrow ? 'true' : undefined} data-find-area="reader" data-find-label="this message">
      <header className="border-b border-border/60 px-8 pb-4 pt-2 max-md:px-4 max-md:pt-[calc(0.75rem+var(--inset-top))]">
        {/* One line of facts and the quiet actions that go with them: where it
            came from (the mark alone, named for screen readers), when, and
            mute / open at the far end, out of the way of the main actions. */}
        <div className="flex h-7 min-w-0 items-center gap-2 text-[12px] leading-none text-fg-subtle md:pr-10 [&>*]:shrink-0" data-testid="reader-top-row">
          <span title={meta.label} className="flex shrink-0 items-center">
            <SourceIcon source={item.source} size={14} />
            <span className="sr-only">{meta.label}</span>
          </span>
          {presence.data?.presence === 'active' && (
            <span className="inline-flex shrink-0 items-center gap-1 text-success" data-testid="presence-active">
              <span className="h-2 w-2 rounded-full bg-success" aria-hidden />
              Active now
            </span>
          )}
          {account && (
            <>
              <span className="min-w-0 truncate text-fg-muted" data-testid="item-account" title="The account this came to (replies go from it)">
                {account}
              </span>
              <span>·</span>
            </>
          )}
          {item.channel && (
            <>
              <span className="min-w-0 truncate">{item.channel}</span>
              <span>·</span>
            </>
          )}
          <time className="shrink-0" dateTime={item.sourceTime}>
            {new Date(item.sourceTime).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}
          </time>
          {item.awaitingSince && item.status === 'done' && <RemindNoReply item={item} />}
          {item.status === 'snoozed' && item.snoozeUntil && (
            <span title={item.source === 'gmail' || item.source === 'outlook' ? `Snoozed in Switchboard. ${item.source === 'gmail' ? 'Gmail' : 'Outlook'} has no snooze to sync with, so it stays in its inbox there.` : 'Snoozed in Switchboard'}>
              <Tag tone="neutral">Back {new Date(item.snoozeUntil).toLocaleString(undefined, { weekday: 'short', hour: 'numeric', minute: '2-digit' })}</Tag>
            </span>
          )}
          <span className="flex-1" />
          {!simple && item.sender && !item.sender.startsWith('#') && (
            <button
              type="button"
              onClick={() => window.dispatchEvent(new CustomEvent('inbox:person', { detail: { name: item.sender, email: senderAddress(item) || undefined } }))}
              title={`Everything with ${item.sender}, across mail and chats`}
              aria-label={phone ? `Everything with ${item.sender}` : undefined}
              className="inline-flex min-w-0 max-w-[12rem] items-center gap-1 rounded-md px-1.5 py-0.5 text-fg-subtle hover:bg-bg-muted hover:text-fg"
              data-testid="open-person"
            >
              <UIcon name="solar:user-linear" size={phone ? 16 : 13} aria-hidden className="shrink-0" />
              {!phone && <span className="truncate">All with {item.sender.split(' ')[0]}</span>}
            </button>
          )}
          {!simple && muteTarget && (
            <button
              type="button"
              onClick={() => onMute(muteTarget)}
              title={`Stop showing items from ${muteTarget}. Undo in Preferences → Connectors.`}
              aria-label={phone ? `Mute ${muteTarget}` : undefined}
              className="inline-flex min-w-0 max-w-[16rem] items-center gap-1 rounded-md px-1.5 py-0.5 text-fg-subtle hover:bg-bg-muted hover:text-fg"
              data-testid="mute-sender"
            >
              <UIcon name="solar:bell-off-linear" size={phone ? 16 : 13} aria-hidden className="shrink-0" />
              {!phone && <span className="truncate">Mute {muteTarget}</span>}
            </button>
          )}
          {simple && onSource && (
            // Star (or Save, for a chat) belongs with the facts about the message, beside where it came from.
            <button
              type="button"
              onClick={() => onSource(item.starred ? 'unstar' : 'star')}
              title={isMailSource(item.source) ? (item.starred ? 'Remove star (*)' : 'Star (*)') : item.starred ? 'Remove from Saved (*)' : 'Save for later (*)'}
              aria-label={isMailSource(item.source) ? (item.starred ? 'Remove star' : 'Star') : item.starred ? 'Remove from Saved' : 'Save for later'}
              aria-pressed={!!item.starred}
              className={`grid h-6 w-6 shrink-0 place-items-center rounded-md hover:bg-bg-muted ${item.starred ? 'text-warning' : 'text-fg-subtle hover:text-fg'}`}
              data-testid="top-star"
            >
              <UIcon name={item.starred ? 'solar:star-bold' : 'solar:star-linear'} size={15} aria-hidden />
            </button>
          )}
          {item.externalUrl && (
            <a
              href={item.externalUrl}
              target="_blank"
              rel="noreferrer"
              aria-label={phone ? `Open in ${meta.label}` : undefined}
              title={`Open in ${meta.label}`}
              className="inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-1.5 text-fg-subtle hover:bg-bg-muted hover:text-fg"
              data-testid="open-external"
            >
              {!phone && `Open in ${meta.label}`}
              <UIcon name="solar:arrow-right-up-linear" size={phone ? 16 : 12} aria-hidden />
            </a>
          )}
          {refreshError && <span className="text-danger" role="status" data-testid="refresh-error" title={refreshError}>Could not refresh</span>}
          <button
            type="button"
            onClick={() => void refreshThread()}
            disabled={refreshing}
            aria-label="Refresh this conversation"
            title={refreshError ? `Could not refresh: ${refreshError}. Try again.` : 'Refresh: read this conversation again from the source'}
            className="grid h-6 w-6 shrink-0 place-items-center rounded-md text-fg-subtle hover:bg-bg-muted hover:text-fg disabled:opacity-60"
            data-testid="reader-refresh"
          >
            <UIcon name="solar:refresh-linear" size={phone ? 16 : 14} aria-hidden className={refreshing ? 'animate-spin' : refreshError ? 'text-danger' : ''} />
          </button>
        </div>
        <div className="mt-2 flex items-start gap-2" data-testid="reader-subject-row">
          {onBack && <PhoneBack back={{ label: 'Back to the list', run: onBack }} className="mt-1.5" />}
          <div className="min-w-0 flex-1"><Subject title={CHAT_ROWS.has(item) && !THREAD_ROWS.has(item) ? item.sender ?? item.title : item.title} /></div>
          {/* Whatever sits beside the subject is centred on its first line (the subject is 26px a line), so a 28px button and a
              text count line up with the title's middle and not with its top or its baseline. */}
          <div className="flex h-[26px] shrink-0 items-center gap-1.5 [&>*]:!mt-0" data-testid="subject-tools">
          {callLinks.length > 0 && <JoinCall links={callLinks} />}
          {canUnsubscribe && <UnsubscribeButton itemId={item.id} sender={item.sender} />}
          {threadFiles.length > 0 && <AttachmentsPanel itemId={item.id} files={threadFiles} />}
          </div>
          {!simple && onSource && (
            <div className="flex h-[26px] shrink-0 items-center gap-0.5" role="toolbar" aria-label={isMailSource(item.source) ? `In ${item.source === 'gmail' ? 'Gmail' : 'Outlook'}` : 'Save'}>
              {(isMailSource(item.source)
                ? ([
                    ['star', item.starred ? 'solar:star-bold' : 'solar:star-linear', item.starred ? 'Remove star (*)' : 'Star (*)'],
                    ['archive', 'solar:archive-down-minimlistic-linear', `Archive in ${item.source === 'gmail' ? 'Gmail' : 'Outlook'} (y)`],
                    ['trash', 'solar:trash-bin-minimalistic-linear', 'Delete (#)'],
                  ] as const)
                : ([['star', item.starred ? 'solar:star-bold' : 'solar:star-linear', item.starred ? 'Remove from Saved (*)' : 'Save for later (*)']] as const)
              ).map(([a, icon, tip]) => (
                <button key={a} type="button" title={tip} aria-label={tip} data-testid={`source-${a}`}
                  onClick={() => onSource(a === 'star' && item.starred ? 'unstar' : a)}
                  className={`grid h-7 w-7 place-items-center rounded-md hover:bg-bg-muted ${a === 'star' && item.starred ? 'text-warning' : 'text-fg-subtle hover:text-fg'}`}>
                  <UIcon name={icon} size={16} aria-hidden />
                </button>
              ))}
            </div>
          )}
        </div>
        <div className="mt-4 flex items-center gap-2 [&>button]:shrink-0" role="toolbar" aria-label="Actions" data-simple={simple ? 'true' : undefined}>
          {/* On a phone each is an icon (the words stay as its label and tooltip), so
              all of them fit, the Agent button included. */}
          {simple && isMailSource(item.source) && (
            // Reply is the first thing to do with mail: it opens the composer below, as the thread's own Reply does.
            <Button size="sm" variant="primary" onClick={() => setCompose('reply')} aria-label={phone ? 'Reply' : undefined} title="Reply to everyone on the thread (r)" data-testid="act-reply">
              <UIcon name="solar:reply-linear" size={phone ? 18 : 15} aria-hidden />
              {!phone && 'Reply'}
            </Button>
          )}
          <Button size="sm" variant="outline" onClick={onDone} aria-label={phone ? (item.status === 'done' ? 'Move to inbox' : 'Done') : undefined} title={item.status === 'done' ? 'Move to inbox (e)' : 'Done (e)'} data-testid="act-done">
            <UIcon name={item.status === 'done' ? 'solar:undo-left-linear' : 'solar:check-circle-linear'} size={phone ? 18 : 15} aria-hidden />
            {!phone && (item.status === 'done' ? 'Inbox' : 'Done')}
          </Button>
          {<Button size="sm" variant="outline" onClick={onSnooze} aria-label={phone ? 'Snooze' : undefined} title="Snooze (s)" data-testid="act-snooze">
            <UIcon name="solar:alarm-sleep-linear" size={phone ? 18 : 15} aria-hidden />
            {!phone && 'Snooze'}
          </Button>}
          {simple ? null : item.taskId ? (
            <Button size="sm" variant="ghost" disabled aria-label={phone ? 'Task added' : undefined} title="Task added" data-testid="act-task">
              <UIcon name="solar:clipboard-check-bold-duotone" size={phone ? 18 : 15} aria-hidden />
              {!phone && 'Task added'}
            </Button>
          ) : (
            <Button size="sm" variant="outline" onClick={onTask} disabled={taskPending} aria-label={phone ? 'Make it a task' : undefined} title="Make it a task (t)" data-testid="act-task">
              <UIcon name="solar:clipboard-add-linear" size={phone ? 18 : 15} aria-hidden />
              {!phone && 'Make it a task'}
            </Button>
          )}
          <span className="min-w-0 flex-1" />
          {/* The agent, at the far end of the row: the button to hand it over,
              or once handed over, that agent's live status in its place. */}
          {/* The agent control and More are one cluster: icon buttons sit 4px apart (the chip, its Reassign icon and More), where
              the text buttons on the left sit 8px apart. */}
          <div className={`flex min-w-0 shrink items-center ${item.sessionId ? 'gap-1' : 'gap-2'}`} data-testid="agent-cluster">
          {item.sessionId ? (
            <ExpertStatus compact={!phone} icon={phone} sessionId={item.sessionId} onOpen={() => onOpenSession(item.sessionId!)} onHandOverAgain={onAgent} />
          ) : (
            <Button size="sm" variant={simple && isMailSource(item.source) ? 'outline' : 'primary'} onClick={onAgent} aria-label={phone ? 'Agent' : undefined} title="Give this to an agent session to work on: a new one, or one you already have (h)" data-testid="act-agent">
              <UIcon name="solar:user-hand-up-bold-duotone" size={phone ? 18 : 15} aria-hidden />
              {!phone && (simple ? 'Hand to agent' : 'Agent')}
            </Button>
          )}
          {simple && (
            <ReaderMore
              item={item}
              phone={phone}
              muteTarget={muteTarget}
              onTask={onTask}
              taskPending={taskPending}
              onSource={onSource}
              onMute={onMute}
              onAlways={onAlways}
              hasAi={!aiOff && !!item.triage}
            />
          )}
          </div>
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {item.triage?.auto && aiShown && <RuleNote item={item} />}
        {aiShown && <RuleOfferCard item={item} />}
        {isMailSource(item.source) && <ActionSuggestionCard itemId={item.id} />}
        {!aiOff && aiShown && showsCard && item.triage && (
          <TriageCard
            itemId={item.id}
            item={item}
            triage={item.triage}
            agent={agentName?.(item.triage.sessionId)}
            canReply={item.source === 'gmail' || item.source === 'outlook'}
            onAccept={() => {
              if (item.triage!.suggestion === 'reply') {
                void api.inboxTriageDecide(item.id, 'accepted');
                if (item.source === 'gmail' || item.source === 'outlook') setCompose('reply');
                else document.querySelector<HTMLTextAreaElement>('[data-testid=slack-composer] textarea, [data-testid=teams-composer] textarea, [data-testid=github-composer] textarea')?.focus();
                return;
              }
              onAcceptTriage?.();
            }}
            // Only hides it: nothing is recorded and nothing is taught. More brings it back.
            onDismiss={() => setAiPanelShown(false)}
            summary={summary}
            onSummary={toggleSummary}
            onOpenSession={onOpenSession}
          />
        )}
        {!aiOff && aiShown && showsPastRead && item.triage && <PastRead triage={item.triage} />}
        {/* No suggestion card (none, dismissed, or acted on): the group still
            shows, so a message can always be filed or taken out. */}
        {!aiOff && aiShown && !showsCard && (
          <div className="mx-8 mt-3 max-md:mx-4" data-testid="group-row">
            <GroupChip item={item} />
          </div>
        )}
        {(safety.data?.hints?.length ?? 0) > 0 && (
          <div className="mx-8 max-md:mx-4 mt-4 flex items-start gap-2 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-[12.5px] text-fg" role="note" data-testid="safety-hints">
            <UIcon name="solar:shield-warning-bold-duotone" size={16} className="mt-0.5 shrink-0 text-warning" aria-hidden />
            <ul className="space-y-0.5">
              {safety.data!.hints.map((h) => (
                <li key={h.kind + h.text}>{h.text}</li>
              ))}
            </ul>
          </div>
        )}
        {isMailSource(item.source) && full.isError && (
          // Without the full email there is no HTML or images to show: say
          // why (Gmail's rate limit says until when) rather than hide them.
          <div className="mx-4 mb-2 flex items-center gap-2 rounded-lg bg-warning/10 px-3 py-2 text-[12.5px] text-fg" role="status" data-testid="full-unavailable">
            <UIcon name="solar:clock-circle-linear" size={14} className="shrink-0 text-warning" aria-hidden />
            <span className="min-w-0 flex-1">
              Showing the saved text. {(full.error as Error).message.replace(/^Could not read the message from Gmail: /, '')}
            </span>
            <button type="button" onClick={() => void full.refetch()} className="shrink-0 rounded px-1.5 py-0.5 text-[12px] font-medium text-brand-600 hover:bg-bg-muted dark:text-brand-400">
              Try again
            </button>
          </div>
        )}
        <Thread
          key={item.id}
          ownActions={(m) => <OwnMessageActions item={item} message={m} onChanged={() => void full.refetch()} />}
          mail={isMailSource(item.source) && !!full.data?.messages?.length}
          markdown={item.source === 'github'}
          slack={item.source === 'slack'}
          messages={[...messages, ...sent.filter((m) => !messages.some((x) => x.who === 'You' && sameText(x.body, m.body)))]}
          draftEditor={
            item.source === 'gmail' || item.source === 'outlook'
              ? (m, close) => (
                  <DraftEditor
                    item={item}
                    messageId={m.messageId!}
                    onClose={close}
                    onDone={(_sent, edit) => {
                      close();
                      if (edit) setLearnFrom(edit);
                      // Read back from Gmail: the saved draft, or the sent message.
                      window.setTimeout(() => void full.refetch(), 1200);
                    }}
                  />
                )
              : undefined
          }
          draftActions={
            item.source === 'gmail' || item.source === 'outlook'
              ? (m) => (
                  <DraftActions
                    item={item}
                    message={m}
                    onDone={() => {
                      // Read back from Gmail: the sent message, or the draft gone.
                      window.setTimeout(() => void full.refetch(), 1200);
                    }}
                  />
                )
              : undefined
          }
          tools={
            <ThreadTools
              item={item}
              aiOff={aiOff}
              compose={compose}
              action={runAction?.id}
              onAction={(a) => {
                setRestoreHtml(null);
                setRunAction(a);
                setCompose(a.mode);
              }}
              onCompose={(mode) => {
                setRunAction(null);
                setCompose((cur) => (cur === mode && !runAction ? null : mode));
              }}
              summary={summary}
              // The card above offers it when it shows; here only otherwise.
              onSummary={showsCard ? undefined : toggleSummary}
            />
          }
          summary={summary}
          composer={
            <>
        {/* What you changed in the draft, right under the Reply button where the reply box
            was (not at the bottom of the page): it is the first thing you see after sending. */}
        {learnFrom && <StyleCheck key={learnFrom.after} item={item} before={learnFrom.before} after={learnFrom.after} onClose={() => setLearnFrom(null)} />}
        {compose && !actionGate && (item.source === 'gmail' || item.source === 'outlook') && (
          <EmailComposer
            key={compose + (restoreHtml ? ':restored' : '') + (runAction ? `:${runAction.id}` : '')}
            item={item}
            mode={compose}
            preset={runAction ?? undefined}
            initialHtml={restoreHtml ?? undefined}
            // Gmail's files can be attached again by id; Outlook's not (yet).
            threadFiles={item.source === 'gmail' ? threadFilesOf(full.data?.messages) : []}
            onClose={() => (setCompose(null), setRestoreHtml(null), setRunAction(null))}
            onSent={(text, generatedText) => {
              setCompose(null);
              setRestoreHtml(null);
              setRunAction(null);
              if (generatedText) setLearnFrom({ before: generatedText, after: text });
              if (compose === 'reply') setSent((all) => [...all, { who: 'You', when: 'just now', body: text, pending: true }]);
              window.setTimeout(() => void full.refetch(), 1500);
            }}
          />
        )}
        {item.source === 'freshdesk' && (
          <FreshdeskComposer
            item={item}
            onSent={(text, generatedText, note) => {
              if (generatedText) setLearnFrom({ before: generatedText, after: text });
              setSent((all) => [...all, { who: 'You', when: 'just now', body: note ? `(private note) ${text}` : text, pending: true }]);
              window.setTimeout(() => void full.refetch(), 1500);
            }}
          />
        )}
        {item.source === 'github' && (
          <GitHubComposer
            item={item}
            onSent={(text, generatedText) => {
              if (generatedText) setLearnFrom({ before: generatedText, after: text });
              setSent((all) => [...all, { who: 'You', when: 'just now', body: text, pending: true }]);
              window.setTimeout(() => void full.refetch(), 1500);
            }}
          />
        )}
        {item.source === 'teams' && (
          <TeamsComposer
            item={item}
            onSent={(text, generatedText) => {
              if (generatedText) setLearnFrom({ before: generatedText, after: text });
              setSent((all) => [...all, { who: 'You', when: 'just now', body: text, pending: true }]);
              window.setTimeout(() => void full.refetch(), 1500);
            }}
          />
        )}
        {item.source === 'whatsapp' && <WhatsAppReadOnly item={item} />}
        {item.source === 'slack' && (
          <SlackComposer
            item={item}
            onSent={(text, generatedText) => {
              if (generatedText) setLearnFrom({ before: generatedText, after: text });
              // Shown at once as yours; the live read replaces it when Slack has it.
              setSent((all) => [...all, { who: 'You', when: 'just now', body: text, pending: true }]);
              window.setTimeout(() => void full.refetch(), 1200);
            }}
          />
        )}
            </>
          }
          summaryPanel={
            summaryOpen ? (
              <SummaryPanel
                itemId={item.id}
                kept={kept.data?.summary ?? null}
                busy={make.isPending || (kept.isLoading && !kept.data)}
                error={(make.error as Error | null)?.message}
                onRefresh={() => make.mutate(true)}
              />
            ) : null
          }
        />
      </div>
    </div>
  );
}

/**
 * A reply shown at once as "just now" is dropped when the real one arrives.
 * Gmail's copy differs in spacing (its text part rewraps lines, adds blank
 * ones, and may carry the quoted thread under it), so compare the words, and
 * accept the real one starting with the sent text.
 */
/** Fired when a reply to an inbox item was sent outside its composer. */
export const INBOX_SENT_EVENT = 'inbox:sent';

export function sameText(real: string, sent: string): boolean {
  const norm = (t: string) => t.replace(/\s+/g, ' ').trim().toLowerCase();
  const a = norm(real);
  const b = norm(sent);
  return !!b && (a === b || a.startsWith(b));
}

/**
 * Who a message went to, under its sender: one line, cut short, with "more"
 * when it does not fit; "more" opens every To and Cc, a name and address each.
 */
function Recipients({ meta, to, cc, from }: { meta: string; to?: string; cc?: string; from?: string }) {
  const [all, setAll] = useState(false);
  const [clipped, setClipped] = useState(false);
  const line = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const el = line.current;
    if (el) setClipped(el.scrollWidth > el.clientWidth + 1);
  });
  const split = (raw?: string) =>
    (raw ?? '')
      .split(/,(?=(?:[^"]*"[^"]*")*[^"]*$)/)
      .map((a) => a.trim())
      .filter(Boolean)
      .map((a) => {
        const m = /^\s*"?([^"<]*?)"?\s*<([^>]+)>\s*$/.exec(a);
        return m ? { name: m[1].trim(), email: m[2].trim() } : { name: '', email: a };
      });
  const fromList = split(from);
  const toList = split(to);
  const ccList = split(cc);
  const count = toList.length + ccList.length;
  if (all) {
    const row = (label: string, list: ReturnType<typeof split>) =>
      list.length > 0 && (
        <div className="flex gap-2">
          <span className="w-8 shrink-0 text-fg-subtle">{label}</span>
          <span className="min-w-0 flex-1">
            {list.map((a, i) => (
              <span key={i} className="mr-3 inline-block max-w-full truncate align-top" title={a.email}>
                {a.name ? (
                  <>
                    <span className="text-fg-muted">{a.name}</span> <span className="text-fg-subtle">{a.email}</span>
                  </>
                ) : (
                  <span className="text-fg-muted">{a.email}</span>
                )}
              </span>
            ))}
          </span>
        </div>
      );
    return (
      // Same place as "more": the list on the left, the toggle at the right
      // of the first line, so it does not move under the pointer.
      <div className="-mt-2 flex items-baseline gap-1.5 px-4 pb-1.5 pl-[3.25rem] text-[11px]" data-testid="recipients-all">
        <div className="min-w-0 flex-1 space-y-0.5">
          {row('From', fromList)}
          {row('To', toList)}
          {row('Cc', ccList)}
        </div>
        <button type="button" onClick={() => setAll(false)} className="shrink-0 font-medium text-brand-300 hover:text-brand-200" data-testid="recipients-less">
          less
        </button>
      </div>
    );
  }
  return (
    <div className="-mt-2 flex items-baseline gap-1.5 px-4 pb-1.5 pl-[3.25rem] text-[11px]">
      <span ref={line} className="min-w-0 flex-1 truncate text-fg-subtle">
        {meta}
      </span>
      {(clipped || count > 3) && (
        <button type="button" onClick={() => setAll(true)} className="shrink-0 font-medium text-brand-300 hover:text-brand-200" data-testid="recipients-more" title={`All ${count} recipients`}>
          more
        </button>
      )}
    </div>
  );
}

/**
 * The conversation, collapsible like a mail client's: the newest message is
 * open, the ones before it fold to a line each (who, when, first words), and
 * a long run of older ones folds further into "N earlier messages". Click a
 * line to open it; Expand all when you want to read the whole thing.
 */
type SummaryState = { busy: boolean; text: string; error?: string; open?: boolean; kept?: import('../lib/api').InboxSummary | null };

function Thread({
  messages,
  tools,
  summaryPanel,
  composer,
  ownActions,
  draftEditor,
  draftActions,
  mail,
  markdown,
  slack,
}: {
  /** A Slack thread: bodies carry Slack's own marks (*bold*, _italic_, ~strike~, code), drawn instead of shown. */
  slack?: boolean;
  /** An email thread (Gmail, Outlook): every message offers Load HTML. */
  mail?: boolean;
  /** Bodies are Markdown (GitHub): rendered, not shown as raw text. */
  markdown?: boolean;
  messages: ConversationMessage[];
  tools?: ReactNode;
  summary?: SummaryState;
  summaryPanel?: ReactNode;
  /** The reply box: under the tools and summary, above the messages. */
  composer?: ReactNode;
  /** The editor for a Gmail draft on the thread (opened by its Edit draft). */
  draftEditor?: (m: ConversationMessage, close: () => void) => ReactNode;
  /** Edit and delete on your own chat message (C4). */
  ownActions?: (m: ConversationMessage) => ReactNode;
  /** Send or discard a draft as it is, without opening it. */
  draftActions?: (m: ConversationMessage) => ReactNode;
}) {
  const last = messages.length - 1;
  // The draft being edited, by its message id.
  const [editing, setEditing] = useState<string | null>(null);
  // HTML by default (Preferences, Inbox and mail: or plain text, if that is how you read). Remote images load only when
  // asked, whichever it is. Turning to plain text by hand a few times asks whether plain text should be the default.
  const preferred = useMailView();
  const [richChoice, setRichChoice] = useState<boolean | null>(null);
  const rich = richChoice ?? preferred === 'html';
  const [askPlain, setAskPlain] = useState(false);
  const setRich = (on: boolean) => {
    setRichChoice(on);
    if (on) noteHtmlSwitch();
    else if (notePlainSwitch()) setAskPlain(true);
  };
  const [images, setImages] = useState(false);
  // Every message's attachments, so a reply's quoted pictures (cid:) resolve to the earlier message that carried them.
  const siblings = useMemo(
    () =>
      messages.flatMap((x) => {
        const id = x.messageId ?? x.fileMessageId;
        return id && x.attachments?.length ? [{ messageId: id, conn: x.fileConn, attachments: x.attachments }] : [];
      }),
    [messages],
  );
  // One message shown over the whole window: wide emails do not fit the side panel.
  const [fullscreen, setFullscreen] = useState<number | null>(null);
  // At the right end of a message's own toolbar row (Plain text, Load images, Copy), so it lines up with them. Email and
  // Markdown (GitHub) only: a chat line is never too wide for the panel.
  const fsButton = (i: number) =>
    mail || markdown ? (
      <button
        type="button"
        onClick={() => setFullscreen(i)}
        className="ml-auto inline-flex items-center gap-1 rounded-md bg-bg-muted px-2 py-0.5 text-[11.5px] text-fg-muted hover:text-fg"
        title="Show this message over the whole window (for wide emails)"
        aria-label="Show this message full screen"
        data-testid="message-fullscreen"
      >
        <UIcon name="solar:full-screen-linear" size={12} aria-hidden />
        Full screen
      </button>
    ) : null;
  useEffect(() => {
    if (fullscreen === null) return;
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && (e.stopPropagation(), setFullscreen(null));
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [fullscreen]);
  const [open, setOpen] = useState<Set<number>>(() => new Set([last]));
  // A message arriving (a reply you just sent, the full read replacing the
  // digest) is the newest one: open it, as a mail client does.
  const lastSeen = useRef(last);
  useEffect(() => {
    if (last !== lastSeen.current) {
      lastSeen.current = last;
      setOpen((prev) => new Set([...prev, last]));
    }
  }, [last]);
  const [showOlder, setShowOlder] = useState(messages.length <= 4);
  const allOpen = open.size === messages.length;
  const toggle = (i: number) =>
    setOpen((prev) => {
      const next = new Set(prev);
      if (next.has(i)) next.delete(i);
      else next.add(i);
      return next;
    });
  // With many messages: keep the first (what started it) and the last three.
  const hiddenFrom = 1;
  const hiddenTo = messages.length - 3;
  const folded = !showOlder && hiddenTo > hiddenFrom;

  return (
    <div className="px-8 py-5 max-md:px-3" data-testid="inbox-thread">
      {askPlain && (
        <div className="mb-3 flex flex-wrap items-center gap-2 rounded-lg border border-border/70 bg-bg-muted/40 px-3 py-2 text-[12.5px] text-fg" role="status" data-testid="ask-plain">
          <span className="min-w-0 flex-1">You often read mail as plain text. Open mail as plain text from now on?</span>
          <Button size="sm" variant="primary" onClick={() => (answerPlainQuestion(true), setAskPlain(false), setRichChoice(null))} data-testid="ask-plain-yes">
            Yes, plain text
          </Button>
          <Button size="sm" variant="ghost" onClick={() => (answerPlainQuestion(false), setAskPlain(false))} data-testid="ask-plain-no">
            No, keep HTML
          </Button>
        </div>
      )}
      {(messages.length > 1 || tools) && (
        <div className="mb-2 flex items-center justify-end gap-2 text-[11.5px] text-fg-subtle">
          {tools}
          <span className="flex-1" />
          {messages.length > 1 && <span>{messages.length} messages</span>}
          <button
            type="button"
            onClick={() => {
              if (allOpen) setOpen(new Set([last]));
              else {
                setShowOlder(true);
                setOpen(new Set(messages.map((_, i) => i)));
              }
            }}
            className={`rounded px-1.5 py-0.5 hover:bg-bg-muted hover:text-fg ${messages.length > 1 ? '' : 'hidden'}`}
          >
            {allOpen ? 'Collapse all' : 'Expand all'}
          </button>
        </div>
      )}
      {summaryPanel}
      {composer && <div className="mb-4 space-y-3 empty:hidden">{composer}</div>}
      <ol className="divide-y divide-border/50 overflow-hidden rounded-xl border border-border/60 bg-bg-subtle shadow-sm" data-testid="thread-card">
        {messages.map((m, i) => {
          if (folded && i >= hiddenFrom && i < hiddenTo) {
            if (i !== hiddenFrom) return null;
            return (
              <li key="older">
                <button
                  type="button"
                  onClick={() => setShowOlder(true)}
                  className="flex w-full items-center gap-3 px-4 py-2 text-left text-[12px] text-brand-400 hover:bg-bg-subtle/50"
                >
                  <span className="h-px flex-1 bg-border/70" />
                  {hiddenTo - hiddenFrom} earlier messages
                  <span className="h-px flex-1 bg-border/70" />
                </button>
              </li>
            );
          }
          const expanded = open.has(i);
          return (
            <li key={i} data-testid="thread-message" data-open={expanded} data-draft={m.draft || undefined} className={m.draft ? 'bg-warning/[0.05]' : undefined}>
              <button
                type="button"
                onClick={() => toggle(i)}
                aria-expanded={expanded}
                className={`flex w-full items-start gap-3 px-4 text-left hover:bg-bg-subtle/40 ${expanded ? 'py-2.5' : 'py-3'}`}
              >
                <Avatar name={m.who} size="sm" />
                <span className="min-w-0 flex-1">
                  <span className="flex items-baseline gap-2 text-[12.5px]">
                    {m.who === 'You' ? (
                      <span className="font-medium text-brand-400">{m.who}</span>
                    ) : (
                      <span
                        role="link"
                        tabIndex={-1}
                        onClick={(e) => (e.stopPropagation(), window.dispatchEvent(new CustomEvent('inbox:person', { detail: { name: m.who, email: m.email || undefined } })))}
                        className="font-medium text-fg hover:underline"
                        title={m.email ? `${m.who} <${m.email}>: everything with them` : `Everything with ${m.who}`}
                      >
                        {m.who}
                      </span>
                    )}
                    {/* The address, as a mail client shows it: on the open
                        message, beside the name (selectable, to copy). */}
                    {expanded && m.email && m.email !== m.who && (
                      <span className="min-w-0 truncate select-text text-[11.5px] text-fg-subtle" onClick={(e) => e.stopPropagation()} data-testid="msg-from-email">
                        &lt;{m.email}&gt;
                      </span>
                    )}
                    {m.draft && (
                      <span className="shrink-0 rounded border border-warning/40 bg-warning/10 px-1.5 py-px text-[10.5px] font-semibold uppercase tracking-wide text-warning" title="Saved as a draft, not sent">
                        Draft
                      </span>
                    )}
                    {!expanded && <span className="min-w-0 flex-1 truncate text-fg-muted">{m.body.split('\n').find((l) => /[\p{L}\p{N}]/u.test(l)) ?? ''}</span>}
                    {expanded && <span className="flex-1" />}
                    {m.when && <span className="shrink-0 text-[11px] text-fg-subtle">{m.when}</span>}
                  </span>
                </span>
              </button>
              {expanded && m.meta && <Recipients meta={m.meta} to={m.to} cc={m.cc} from={m.who !== 'You' && m.email ? (m.who && m.who !== m.email ? `${m.who} <${m.email}>` : m.email) : undefined} />}
              {expanded && m.invite && m.fileMessageId && m.inviteItem && <InviteBar itemId={m.inviteItem} messageId={m.fileMessageId} invite={m.invite} />}
              {expanded && m.draft && m.messageId && draftEditor && editing !== m.messageId && (
                <div className="-mt-1 flex flex-wrap items-center gap-1.5 px-4 pb-2 pl-[3.25rem]">
                  <button
                    type="button"
                    onClick={() => setEditing(m.messageId!)}
                    className="inline-flex items-center gap-1 rounded-md border border-warning/40 bg-warning/10 px-2 py-0.5 text-[11.5px] font-medium text-fg hover:bg-warning/20"
                    data-testid="edit-draft"
                    title="Change the text or recipients, then save it back or send it"
                  >
                    <UIcon name="solar:pen-linear" size={12} aria-hidden />
                    Edit draft
                  </button>
                  {draftActions?.(m)}
                </div>
              )}
              {expanded && m.draft && m.messageId && draftEditor && editing === m.messageId ? (
                <div className="px-4 pb-4 pl-[3.25rem]">{draftEditor(m, () => setEditing(null))}</div>
              ) : expanded &&
                // Your own draft shows as it will be sent: formatted, with its signature and pictures (they are yours, not a sender's tracking).
                (m.html && (rich || m.draft || !m.body.trim()) ? (
                  <div className="px-4 pb-3 pl-[3.25rem]">
                    {/* Attachments first, above the message. */}
                    {(m.messageId ?? m.fileMessageId) && m.attachments?.length ? <GmailAttachments messageId={(m.messageId ?? m.fileMessageId)!} conn={m.fileConn} attachments={m.attachments} html={m.html} /> : null}
                    <HtmlMessage
                      html={m.html}
                      messageId={m.messageId ?? m.fileMessageId}
                      conn={m.fileConn}
                      attachments={m.attachments}
                      siblings={siblings}
                      loadImages={images || !!m.draft}
                      onLoadImages={() => setImages(true)}
                      toolbarEnd={fsButton(i)}
                      toolbarStart={
                        m.body.trim() ? (
                          <button type="button" onClick={() => setRich(false)} className="inline-flex items-center gap-1 rounded-md bg-bg-muted px-2 py-0.5 text-[11.5px] text-fg-muted hover:text-fg" data-testid="show-plain">
                            <UIcon name="solar:text-linear" size={12} aria-hidden />
                            Plain text
                          </button>
                        ) : null
                      }
                    />
                  </div>
                ) : m.html ? (
                  // Plain by default: the text Gmail sent alongside the HTML.
                  // Load HTML for the designed version; Load images goes
                  // straight to it with pictures.
                  <div className="px-4 pb-4 pl-[3.25rem]" data-testid="plain-message">
                    <div className="mb-2 flex flex-wrap gap-1.5">
                      <button type="button" onClick={() => setRich(true)} className="inline-flex items-center gap-1 rounded-md bg-bg-muted px-2 py-0.5 text-[11.5px] text-fg-muted hover:text-fg" data-testid="load-html">
                        <UIcon name="solar:code-square-linear" size={12} aria-hidden />
                        Load HTML
                      </button>
                      {/<img[^>]+src=["']?https?:/i.test(m.html) && (
                        <button type="button" onClick={() => (setRich(true), setImages(true))} className="inline-flex items-center gap-1 rounded-md bg-bg-muted px-2 py-0.5 text-[11.5px] text-fg-muted hover:text-fg" data-testid="load-images">
                          <UIcon name="solar:gallery-linear" size={12} aria-hidden />
                          Load images
                        </button>
                      )}
                      {fsButton(i)}
                    </div>
                    {/* Images the HTML shows inline (signatures, logos) are not files. */}
                    {(m.messageId ?? m.fileMessageId) && m.attachments?.length ? <GmailAttachments messageId={(m.messageId ?? m.fileMessageId)!} conn={m.fileConn} attachments={m.attachments} html={m.html} /> : null}
                    <LongText>
                      <p className="max-w-[60rem] whitespace-pre-wrap break-words text-[13.5px] leading-relaxed text-fg [overflow-wrap:anywhere]"><CustomEmojiText text={m.body} slack={slack} /></p>
                    </LongText>
                  </div>
                ) : (
                  <div className={`px-4 pb-4 pl-[3.25rem] ${m.pending ? 'opacity-70' : ''}`}>
                    {/* Every email shows the same toolbar; a message sent as
                        plain text has no HTML to load, and says so. */}
                    {mail && !m.pending && (
                      <div className="mb-2 flex flex-wrap gap-1.5">
                        <button
                          type="button"
                          disabled
                          title="This message was sent as plain text: there is no HTML version"
                          className="inline-flex cursor-not-allowed items-center gap-1 rounded-md bg-bg-muted/60 px-2 py-0.5 text-[11.5px] text-fg-subtle"
                          data-testid="load-html-none"
                        >
                          <UIcon name="solar:code-square-linear" size={12} aria-hidden />
                          Load HTML
                        </button>
                        {fsButton(i)}
                      </div>
                    )}
                    {!mail && markdown && !m.pending && <div className="mb-1 flex">{fsButton(i)}</div>}
                    {(m.messageId ?? m.fileMessageId) && m.attachments?.length ? <GmailAttachments messageId={(m.messageId ?? m.fileMessageId)!} conn={m.fileConn} attachments={m.attachments} /> : null}
                    {m.files?.length ? <SlackFiles files={m.files} /> : null}
                    {m.photo ? <WhatsAppPhoto photo={m.photo} /> : null}
                    {m.body && markdown ? (
                      <div className="max-w-[60rem] break-words text-[13.5px] leading-relaxed text-fg [overflow-wrap:anywhere]" data-testid="markdown-body">
                        <MarkdownView source={m.body} className="md-transcript" />
                      </div>
                    ) : m.body && (
                      <LongText>
                        <p className="max-w-[60rem] whitespace-pre-wrap break-words text-[13.5px] leading-relaxed text-fg [overflow-wrap:anywhere]">
                          <CustomEmojiText text={m.body} slack={slack} />
                        </p>
                      </LongText>
                    )}
                    {m.pending && <p className="mt-1 text-[11px] text-fg-subtle">Sent</p>}
                    {m.mine && m.chatId && !m.pending && ownActions?.(m)}
                  </div>
                ))}
            </li>
          );
        })}
      </ol>
      {fullscreen !== null && messages[fullscreen] && (
        <FullscreenMessage
          message={messages[fullscreen]}
          rich={rich || !!messages[fullscreen].draft || !messages[fullscreen].body.trim()}
          images={images || !!messages[fullscreen].draft}
          onImages={() => setImages(true)}
          siblings={siblings}
          markdown={markdown}
          slack={slack}
          onClose={() => setFullscreen(null)}
        />
      )}
    </div>
  );
}

/** One message over the whole window, at the window's width: for emails too wide for the side panel. */
function FullscreenMessage({
  message: m,
  rich,
  images,
  onImages,
  siblings,
  markdown,
  slack,
  onClose,
}: {
  siblings?: { messageId: string; conn?: string; attachments: GmailAttachment[] }[];
  message: ConversationMessage;
  rich: boolean;
  images: boolean;
  onImages: () => void;
  markdown?: boolean;
  slack?: boolean;
  onClose: () => void;
}) {
  return createPortal(
    <div className="fixed inset-0 z-[70] flex flex-col bg-bg" role="dialog" aria-modal="true" aria-label="Message, full screen" data-testid="message-full">
      <header className="flex shrink-0 items-center gap-3 border-b border-border/60 px-4 py-2.5">
        <Avatar name={m.who} size="sm" />
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13px] font-medium text-fg">
            {m.who}
            {m.email && m.email !== m.who && <span className="ml-2 select-text text-[12px] font-normal text-fg-subtle">&lt;{m.email}&gt;</span>}
          </div>
          {m.when && <div className="text-[11.5px] text-fg-subtle">{m.when}</div>}
        </div>
        <button
          type="button"
          onClick={onClose}
          autoFocus
          className="inline-flex items-center gap-1.5 rounded-md bg-bg-muted px-2.5 py-1 text-[12px] font-medium text-fg hover:bg-bg-muted/70"
          aria-label="Close full screen"
          data-testid="message-full-close"
        >
          <UIcon name="solar:quit-full-screen-linear" size={14} aria-hidden />
          Close
        </button>
      </header>
      <div className="min-h-0 flex-1 overflow-auto px-4 py-4">
        {m.html && rich ? (
          <HtmlMessage html={m.html} messageId={m.messageId ?? m.fileMessageId} conn={m.fileConn} attachments={m.attachments} siblings={siblings} loadImages={images} onLoadImages={onImages} wide />
        ) : m.body && markdown ? (
          <div className="break-words text-[14px] leading-relaxed text-fg [overflow-wrap:anywhere]">
            <MarkdownView source={m.body} className="md-transcript" />
          </div>
        ) : (
          <p className="whitespace-pre-wrap break-words text-[14px] leading-relaxed text-fg [overflow-wrap:anywhere]">
            <CustomEmojiText text={m.body} slack={slack} />
          </p>
        )}
      </div>
    </div>,
    document.body,
  );
}

function SnoozeDialog({ open, onClose, onPick }: { open: boolean; onClose: () => void; onPick: (d: Date) => void }) {
  const options = snoozeOptions(new Date());
  return (
    <Modal open={open} onClose={onClose} title="Snooze until" size="sm">
      <ul className="space-y-1" data-testid="snooze-options">
        {options.map((o, i) => (
          <li key={o.label}>
            <button
              type="button"
              autoFocus={i === 0}
              onClick={() => onPick(o.at)}
              className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-[13px] text-fg hover:bg-bg-muted focus:bg-bg-muted focus:outline-none"
            >
              <span>{o.label}</span>
              <span className="text-[12px] text-fg-subtle">{o.at.toLocaleString(undefined, { weekday: 'short', hour: 'numeric', minute: '2-digit' })}</span>
            </button>
          </li>
        ))}
      </ul>
    </Modal>
  );
}

/**
 * Undo and redo, beside Sync in the list's header: always where the list is,
 * so a done or a mute from a minute ago can still be taken back after its
 * note has gone. Greyed when there is nothing to undo; the tooltip says what
 * it would undo.
 */
/** Undo and redo buttons (⌘Z, ⇧⌘Z), shared by Inbox and Tasks. */
export function UndoRedo() {
  const u = useUndo();
  const btn = 'grid h-7 w-7 place-items-center rounded-md text-fg-muted hover:bg-bg-muted hover:text-fg disabled:pointer-events-none disabled:opacity-35';
  return (
    <div className="flex items-center" role="group" aria-label="Undo and redo" data-testid="undo-redo">
      <button type="button" className={btn} disabled={!u.canUndo} onClick={() => void undoAction()} title={u.undoLabel ? `Undo: ${u.undoLabel} (⌘Z)` : 'Nothing to undo'} aria-label={u.undoLabel ? `Undo: ${u.undoLabel}` : 'Undo'} data-testid="undo">
        <UIcon name="solar:undo-left-round-linear" size={15} aria-hidden />
      </button>
      <button type="button" className={btn} disabled={!u.canRedo} onClick={() => void redoAction()} title={u.redoLabel ? `Redo: ${u.redoLabel} (⇧⌘Z)` : 'Nothing to redo'} aria-label={u.redoLabel ? `Redo: ${u.redoLabel}` : 'Redo'} data-testid="redo">
        <UIcon name="solar:undo-right-round-linear" size={15} aria-hidden />
      </button>
      {u.error && <span className="sr-only" role="alert">{u.error}</span>}
    </div>
  );
}

/**
 * List | Grouped | Map: the Inbox as rows, grouped by client, project and issue, or as a map. Shared by the header and the tab row.
 * Each is an icon and its word. If the words do not fit in the row they sit in (a list dragged thin, big counts beside the tabs)
 * it shows the icons alone, which keep their names as tooltips and labels. It decides by measuring: with the words on, does the
 * row overflow? If so it remembers how wide the row has to be, and brings the words back once it is.
 */
function LayoutSwitch({ layout, onLayout, className = '' }: { layout: Layout; onLayout: (l: Layout) => void; className?: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const [rowWidth, setRowWidth] = useState(0);
  // How wide the row must be for the words (0 until they have been seen not to fit).
  const [needs, setNeeds] = useState(0);
  const words = rowWidth === 0 || rowWidth >= needs;
  useEffect(() => {
    // The row it sits in: the tab row, or the list's header. (Its own parent can be a wrapper no wider than the switch.)
    const row = ref.current?.closest<HTMLElement>('[data-layout-row]') ?? ref.current?.parentElement;
    if (!row || typeof ResizeObserver === 'undefined') return;
    const measure = () => setRowWidth(row.getBoundingClientRect().width);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(row);
    return () => ro.disconnect();
  }, []);
  // With the words on, a row that overflows says how wide it needs to be. Checked on every render, not only when the row's width
  // changes: the counts beside the tabs arrive later and widen the content without moving the row's edges.
  useLayoutEffect(() => {
    const row = ref.current?.closest<HTMLElement>('[data-layout-row]') ?? ref.current?.parentElement;
    if (!row || !words) return;
    if (row.scrollWidth > row.clientWidth + 1 && row.scrollWidth !== needs) setNeeds(row.scrollWidth);
  });
  const meta = {
    list: { word: 'List', icon: 'solar:list-linear', tip: 'List (m)' },
    grouped: { word: 'Grouped', icon: 'solar:hamburger-menu-linear', tip: 'Grouped: by client, project and issue (m)' },
    map: { word: 'Map', icon: 'solar:routing-2-linear', tip: 'Map: by client, project and issue (m)' },
  } as const;
  return (
    <div ref={ref} className={`flex shrink-0 items-center rounded-md bg-bg-muted/60 p-0.5 ring-1 ring-border/60 ${className}`} role="tablist" aria-label="Layout" data-testid="layout-switch" data-words={words ? 'true' : 'false'}>
      {(['list', 'grouped', 'map'] as const).map((l) => (
        <button
          key={l}
          type="button"
          role="tab"
          aria-selected={layout === l}
          aria-label={meta[l].word}
          onClick={() => onLayout(l)}
          title={meta[l].tip}
          className={`inline-flex h-6 items-center justify-center gap-1 rounded text-[12px] ${words ? 'px-2' : 'w-7'} ${layout === l ? 'bg-bg text-fg shadow-sm' : 'text-fg-muted hover:text-fg'}`}
          data-testid={`layout-${l}`}
        >
          <UIcon name={meta[l].icon} size={14} aria-hidden />
          {words && <span>{meta[l].word}</span>}
        </button>
      ))}
    </div>
  );
}

/**
 * The list header's quiet tools, in one menu for the simple layout: sync and Focus. Undo and redo are buttons beside it
 * and the layout is in the tab row. In Show everything they are all separate buttons in the header, as before. A sync that failed still shows itself:
 * the menu button turns amber and says why.
 */
function ListMore({ sources, focusable }: { sources: InboxSourceState[]; focusable: boolean }) {
  const { sync, syncing, last, failed } = useInboxSyncNow(sources);
  const row = 'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] text-fg hover:bg-bg-muted disabled:pointer-events-none disabled:opacity-40';
  const head = 'px-2 pb-0.5 pt-1.5 text-[11px] font-medium uppercase tracking-wide text-fg-subtle';
  const warn = failed.length > 0 && !syncing;
  return (
    <Popover
      align="end"
      trigger={({ open, toggle, ref }) => (
        <button
          ref={ref as React.RefObject<HTMLButtonElement>}
          type="button"
          onClick={toggle}
          aria-expanded={open}
          aria-haspopup="menu"
          aria-label={warn ? 'More: sync failed' : 'More'}
          title={warn ? `Sync failed. ${failed.map((f) => `${SOURCE_META[f.source].label}: ${f.error}`).join('\n')}` : 'More: sync, focus'}
          className={`grid h-7 w-7 place-items-center rounded-md hover:bg-bg-muted hover:text-fg ${warn ? 'text-warning' : 'text-fg-muted'}`}
          data-testid="list-more"
        >
          <VDots size={16} />
        </button>
      )}
    >
      {(close) => (
        <div className="w-60 p-1" role="menu" aria-label="List options" data-testid="list-more-menu">
          <button type="button" role="menuitem" disabled={syncing || sync.isPending} onClick={() => (close(), sync.mutate())} className={row} data-testid="more-sync">
            <UIcon name="solar:refresh-linear" size={15} className={`text-fg-subtle ${syncing ? 'animate-spin' : ''}`} aria-hidden />
            <span className="min-w-0 flex-1 truncate">{syncing ? 'Syncing…' : warn ? 'Sync failed: sync now' : 'Sync now'}</span>
            <span className="shrink-0 text-[11.5px] text-fg-subtle">{!syncing && last ? relative(last) : ''}</span>
          </button>
          {focusable && (
            <>
              <div className={head}>Focus: only what matters</div>
              {([['30 minutes', 0.5], ['1 hour', 1], ['2 hours', 2], ['Until tomorrow', Math.max(1, 24 - new Date().getHours() + 8)]] as const).map(([label, h]) => (
                <button key={label} type="button" role="menuitem" onClick={() => (close(), setFocus(Date.now() + h * 3600_000))} className={row} data-testid={`more-focus-${h}`}>
                  <UIcon name="solar:target-linear" size={15} className="text-fg-subtle" aria-hidden />
                  <span className="min-w-0 flex-1 truncate">{label}</span>
                </button>
              ))}
            </>
          )}
        </div>
      )}
    </Popover>
  );
}

/** Sync now, and what it is doing: shared by the Sync button and the list's More menu. */
function useInboxSyncNow(sources: InboxSourceState[]) {
  const queryClient = useQueryClient();
  const syncing = sources.some((s) => s.syncing);
  const sync = useMutation({
    mutationFn: () => api.inboxSync(),
    onSuccess: () => window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 800),
  });
  const last = sources.map((s) => s.lastSyncAt).filter(Boolean).sort().at(-1);
  const failed = sources.filter((s) => s.status === 'error');
  return { sync, syncing, last, failed };
}

function SyncButton({ sources }: { sources: InboxSourceState[] }) {
  const { sync, syncing, last, failed } = useInboxSyncNow(sources);
  return (
    <button
      type="button"
      onClick={() => sync.mutate()}
      disabled={syncing || sync.isPending}
      // Icon only: when it last synced (or what failed) is in the tooltip.
      title={
        syncing
          ? 'Syncing…'
          : failed.length
            ? `Sync failed. ${failed.map((s) => `${SOURCE_META[s.source].label}: ${s.error}`).join('\n')}`
            : last
              ? `Synced ${relative(last)}. Syncs every 5 minutes; click to sync now.`
              : 'Sync now'
      }
      aria-label={syncing ? 'Syncing' : failed.length ? 'Sync failed: sync now' : 'Sync now'}
      data-testid="inbox-sync"
      className={`grid h-7 w-7 place-items-center rounded-md hover:bg-bg-muted hover:text-fg disabled:opacity-60 ${failed.length && !syncing ? 'text-warning' : 'text-fg-muted'}`}
    >
      <UIcon name="solar:refresh-linear" size={15} className={syncing ? 'animate-spin' : ''} aria-hidden />
    </button>
  );
}

function ConnectScreen({ sources, shared }: { sources: InboxSourceState[]; shared?: boolean }) {
  if (shared) {
    // The hosted Manager: the team's helpdesk, connected by an administrator.
    return (
      <div className="h-full overflow-y-auto">
        <div className="mx-auto max-w-2xl px-8 py-8 max-md:px-4 max-md:py-5" data-testid="inbox-connect-shared">
          <div className="flex items-center gap-2.5" data-testid="connect-title">
            <UIcon name="solar:inbox-in-bold-duotone" size={26} className="shrink-0 text-brand-400" aria-hidden />
            <h1 className="min-w-0 text-[22px] font-semibold tracking-[-0.01em] text-fg">Your team&apos;s support tickets</h1>
          </div>
          <p className="mt-2 max-w-xl text-[14px] leading-relaxed text-fg-muted">
            Open Freshdesk tickets where the customer is waiting, for everyone here to pick up and answer. An administrator connects the helpdesk once.
            Your own mail and chats stay in the desktop app.
          </p>
          <div className="mt-8 space-y-3">
            {sources.map((s) => (
              <SourceCard key={s.conn ?? s.source} state={s} />
            ))}
          </div>
        </div>
      </div>
    );
  }
  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-2xl px-8 py-8 max-md:px-4 max-md:py-5" data-testid="inbox-connect">
        <div className="flex items-center gap-2.5" data-testid="connect-title">
          <UIcon name="solar:inbox-in-bold-duotone" size={26} className="shrink-0 text-brand-400" aria-hidden />
          <h1 className="min-w-0 text-[22px] font-semibold tracking-[-0.01em] text-fg">What needs a reply, in one place</h1>
        </div>
        <p className="mt-2 max-w-xl text-[14px] leading-relaxed text-fg-muted">
          Gmail and Outlook threads, and Slack and Teams messages, that are waiting on you. Mail you already answered, bots, and threads you replied to stay out.
          Hand anything to an agent or make it a task.
        </p>
        <div className="mt-8 space-y-3">
          {sources.map((s) => (
            <SourceCard key={s.conn ?? s.source} state={s} />
          ))}
        </div>
        <p className="mt-6 text-[12px] leading-relaxed text-fg-subtle">
          Uses your organisation&apos;s Google, Slack and Microsoft sign-in apps (Set up asks once). Sign-in tokens are kept in your macOS
          keychain, and messages stay in this app&apos;s local database.
        </p>
      </div>
    </div>
  );
}

/**
 * One connection's card. With `addAnother`, a connected card also offers to
 * connect a second account of the same kind (your Gmail and support@).
 */
export function SourceCard({ state, addAnother }: { state: InboxSourceState; addAnother?: boolean }) {
  const queryClient = useQueryClient();
  const meta = SOURCE_META[state.source];
  const [waiting, setWaiting] = useState(false);
  const connect = useMutation({
    mutationFn: (opts: boolean | { org: string } = false) =>
      typeof opts === 'boolean' ? api.inboxConnect(state.conn ?? state.source, opts) : api.inboxConnect(state.conn ?? state.source, true, opts),
    onSuccess: ({ url }) => {
      if (!url) return void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      window.open(url, '_blank', 'noopener');
      setWaiting(true);
    },
  });
  const disconnect = useMutation({
    mutationFn: () => api.inboxDisconnect(state.conn ?? state.source),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
  });
  // While the browser is out signing in, look for the connection to land.
  useEffect(() => {
    if (!waiting || state.connected) {
      if (state.connected) setWaiting(false);
      return;
    }
    const t = window.setInterval(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2000);
    return () => window.clearInterval(t);
  }, [waiting, state.connected, queryClient]);

  const err = (connect.error ?? disconnect.error) as Error | null;
  const microsoft = state.source === 'outlook' || state.source === 'teams';
  const [addingMs, setAddingMs] = useState(false);
  return (
    <>
    {addingMs && (
      <AddMicrosoftAccount
        busy={connect.isPending}
        error={connect.error ? (connect.error as Error).message : null}
        onClose={() => setAddingMs(false)}
        onConnect={(app) =>
          connect.mutate(app ?? true, { onSuccess: () => setAddingMs(false) })
        }
      />
    )}
    <div className="flex items-center gap-4 rounded-xl border border-border/70 bg-bg-subtle/40 px-4 py-3.5" data-testid={`source-${state.source}`}>
      <SourceIcon source={state.source} size={24} />
      <div className="min-w-0 flex-1">
        <p className="text-[14px] font-medium text-fg">
          {meta.label}
          {state.connected && state.account ? <span className="font-normal text-fg-muted"> · {state.account}</span> : null}
        </p>
        <p className="truncate text-[12px] text-fg-muted">
          {state.connected
            ? `Connected${state.lastSyncAt ? ` · synced ${relative(state.lastSyncAt)}` : ''}${state.lastSyncCount ? ` · ${state.lastSyncCount} waiting` : ''}`
            : state.source === 'gmail'
              ? 'Threads in your inbox from the last 7 days that you have not answered'
              : state.source === 'outlook'
                ? 'Outlook conversations from the last 7 days where someone else wrote last (one Microsoft 365 sign-in with Teams)'
                : state.source === 'teams'
                  ? 'Teams chats from the last 7 days where someone else spoke last (one Microsoft 365 sign-in with Outlook)'
                  : state.source === 'github'
                    ? 'Review requests, mentions and comments on your pull requests (uses the GitHub CLI sign-in on this Mac)'
                    : state.source === 'freshdesk'
                      ? "Your team's open support tickets where the customer is waiting (connect in Preferences → Connectors)"
                    : state.source === 'whatsapp'
                      ? 'The chats you pick, read from WhatsApp Web in a window of this app (read only; connect in Preferences → Connectors)'
                    : 'Direct messages and @mentions from the last 7 days you have not replied to'}
        </p>
        {state.status === 'error' && <p className="mt-0.5 text-[12px] text-warning">{state.error}</p>}
        {err && <p className="mt-0.5 text-[12px] text-danger">{err.message}</p>}
        {waiting && !state.connected && <p className="mt-0.5 text-[12px] text-fg-muted">Finish signing in in your browser…</p>}
      </div>
      {state.connected && addAnother && (
        <Button
          size="sm"
          variant="outline"
          onClick={() => (microsoft ? setAddingMs(true) : connect.mutate(true))}
          disabled={connect.isPending}
          title={`Connect another ${microsoft ? 'Microsoft 365' : meta.label} account (for example a shared support mailbox)`}
          data-testid={`add-account-${state.source}`}
        >
          <UIcon name="solar:add-circle-linear" size={14} aria-hidden />
          Add account
        </Button>
      )}
      {state.connected ? (
        <Button
          size="sm"
          variant="ghost"
          onClick={() =>
            window.confirm(
              microsoft
                ? `Disconnect ${state.account || 'Microsoft 365'}? Outlook and Teams share one sign-in, so both stop, and their messages leave the Inbox.`
                : `Disconnect ${state.account || meta.label}? Its messages leave the Inbox.`,
            ) && disconnect.mutate()
          }
          disabled={disconnect.isPending}
        >
          Disconnect
        </Button>
      ) : state.source === 'freshdesk' ? (
        // Its address and API key are asked in Preferences → Connectors.
        <Button size="sm" variant="primary" onClick={() => window.dispatchEvent(new CustomEvent('wm-open-preferences', { detail: { section: 'connectors' } }))} data-testid="connect-freshdesk-open">
          Connect Freshdesk
        </Button>
      ) : state.hasCredentials ? (
        <Button size="sm" variant="primary" onClick={() => connect.mutate(false)} disabled={connect.isPending} title={microsoft ? 'One Microsoft 365 sign-in connects Outlook and Teams' : undefined}>
          {microsoft ? 'Connect Microsoft 365' : `Connect ${meta.label}`}
        </Button>
      ) : (
        <SetUpAppButton provider={state.source === 'gmail' ? 'google' : microsoft ? 'microsoft' : 'slack'} />
      )}
    </div>
    </>
  );
}

function EmptyList({ view, filtered, hidden = 0, onRules, elsewhere = 0, onElsewhere }: { view: InboxFilter['view']; filtered: boolean; hidden?: number; onRules?: () => void; elsewhere?: number; onElsewhere?: () => void }) {
  if (filtered) return <p className="px-4 py-10 text-center text-[13px] text-fg-muted">Nothing matches.</p>;
  if (view === 'waiting' && elsewhere > 0 && hidden === 0)
    return (
      <div className="px-6 py-8 text-center" data-testid="empty-foryou">
        <div className="flex items-center justify-center gap-2">
          <UIcon name="solar:check-circle-bold-duotone" size={22} className="shrink-0 text-success" aria-hidden />
          <p className="text-[14px] font-medium text-fg">Nothing for you right now</p>
        </div>
        <p className="mt-1 text-[12.5px] text-fg-muted">
          {elsewhere.toLocaleString()} {elsewhere === 1 ? 'message is' : 'messages are'} in Other: copied to you, lists and automated mail.
        </p>
        {onElsewhere && (
          <Button size="sm" variant="outline" className="mt-3" onClick={onElsewhere} data-testid="empty-foryou-other">
            Look in Other
          </Button>
        )}
      </div>
    );
  if (view === 'waiting' && hidden > 0)
    return (
      <div className="px-6 py-8 text-center" data-testid="empty-hidden">
        <div className="flex items-center justify-center gap-2">
          <UIcon name="solar:filter-bold-duotone" size={22} className="shrink-0 text-fg-subtle" aria-hidden />
          <p className="text-[14px] font-medium text-fg">Nothing here</p>
        </div>
        <p className="mt-1 text-[12.5px] text-fg-muted">
          Your leave-out rules keep {hidden.toLocaleString()} {hidden === 1 ? 'message' : 'messages'} out of this tab.
        </p>
        {onRules && (
          <Button size="sm" variant="outline" className="mt-3" onClick={onRules} data-testid="empty-hidden-rules">
            See leave-out rules
          </Button>
        )}
      </div>
    );
  if (view === 'waiting')
    return (
      <div className="px-6 py-8 text-center" data-testid="empty-waiting">
        <div className="flex items-center justify-center gap-2">
          <UIcon name="solar:check-circle-bold-duotone" size={22} className="shrink-0 text-success" aria-hidden />
          <p className="text-[14px] font-medium text-fg">Nothing is waiting on you</p>
        </div>
        <p className="mt-1 text-[12.5px] text-fg-muted">New mail and mentions arrive here as they come in.</p>
      </div>
    );
  return <p className="px-4 py-10 text-center text-[13px] text-fg-muted">{view === 'snoozed' ? 'Nothing snoozed.' : view === 'saved' ? 'Nothing saved. Star a message or chat (*) to keep it here.' : 'Nothing done in the last 7 days.'}</p>;
}

function Centered({ icon, title, children }: { icon: string; title: string; children: React.ReactNode }) {
  return (
    <div className="grid h-full place-items-center px-8">
      <div className="max-w-sm text-center">
        <div className="flex items-center justify-center gap-2" data-testid="centered-title">
          <UIcon name={icon} size={22} className="shrink-0 text-fg-subtle" aria-hidden />
          <p className="text-[14px] font-medium text-fg">{title}</p>
        </div>
        <p className="mt-1 text-[12.5px] leading-relaxed text-fg-muted">{children}</p>
      </div>
    </div>
  );
}

function Tag({ tone, children }: { tone: 'brand' | 'neutral' | 'warning' | 'danger'; children: React.ReactNode }) {
  return (
    <span
      className={`inline-flex shrink-0 items-center rounded px-1.5 py-px text-[10.5px] font-medium ${
        tone === 'brand'
          ? 'bg-brand-500/15 text-brand-400'
          : tone === 'warning'
            ? 'bg-warning/15 text-warning'
            : tone === 'danger'
              ? 'bg-danger/15 text-danger'
              : 'bg-bg-muted text-fg-muted'
      }`}
    >
      {children}
    </span>
  );
}


/* ─────────────────────────── logic ─────────────────────────── */

export function snoozeOptions(now: Date): { label: string; at: Date }[] {
  const at = (days: number, hour: number) => {
    const d = new Date(now);
    d.setDate(d.getDate() + days);
    d.setHours(hour, 0, 0, 0);
    return d;
  };
  const later = new Date(now.getTime() + 3 * 3600_000);
  const tonight = at(0, 18);
  const nextMonday = at(((8 - now.getDay()) % 7) || 7, 9);
  const out = [{ label: 'Later today', at: later }];
  if (tonight.getTime() - now.getTime() > 3600_000) out.push({ label: 'This evening', at: tonight });
  out.push({ label: 'Tomorrow morning', at: at(1, 9) });
  out.push({ label: 'Next week', at: nextMonday });
  return out;
}


function agentSessionName(item: InboxItem): string {
  const title = item.title.length > 48 ? `${item.title.slice(0, 48)}…` : item.title;
  return item.source === 'gmail' || item.source === 'outlook' ? `Mail: ${title}` : `${SOURCE_META[item.source].label}: ${item.sender ?? title}`;
}

interface ConversationMessage {
  who: string;
  /** The sender's email address (mail), shown beside the name. */
  email?: string;
  when?: string;
  meta?: string;
  /** The raw To / Cc, for the full list. */
  to?: string;
  cc?: string;
  /** The sender's HTML, shown sandboxed (Gmail, when read in full). */
  html?: string;
  /** Gmail message id, for downloading its attachments. */
  messageId?: string;
  attachments?: GmailAttachment[];
  /** Outlook: the message id and account its files are downloaded with (messageId is Gmail's, and turns on the Gmail draft editor). */
  fileMessageId?: string;
  fileConn?: string;
  /** A meeting request (Outlook): your answer so far. */
  invite?: import('../lib/api').GmailFullMessage['invite'];
  inviteItem?: string;
  /** Slack files (images shown inline). */
  files?: SlackFullMessage['files'];
  /** Just sent from here, not yet read back from Slack. */
  pending?: boolean;
  /** A Gmail draft: saved, not sent. */
  draft?: boolean;
  /** WhatsApp: the message had a photo. key is the preview Switchboard holds ('' when it was there but could not be read). */
  photo?: { key: string; chat: string };
  /** A chat message's own id (Slack ts, Teams id), and whether it is yours: edit and delete (C4). */
  chatId?: string;
  mine?: boolean;
  body: string;
}

/** Split the stored conversation text (as the connectors write it) back into messages. */
export function parseConversation(item: InboxItem): ConversationMessage[] {
  const text = item.fullContent?.trim();
  if (!text) return [{ who: item.sender || SOURCE_META[item.source].label, body: item.summary }];
  if (item.source === 'freshdesk') {
    // "From: Name <email>", "Ticket #12 · Open · High priority · Group", then the description.
    const lines = text.split('\n');
    const from = lines[0]?.startsWith('From: ') ? lines[0].slice(6) : '';
    return [{ who: nameOnly(from) || item.sender || 'Customer', email: addressOf(from), meta: lines[1], body: lines.slice(2).join('\n').trim() || item.summary }];
  }
  if (item.source === 'github') {
    // "From: who", "pull request #5 in org/repo · Review requested", then what they wrote.
    return [{ who: item.sender || 'GitHub', meta: text.split('\n')[1], body: text.split('\n').slice(2).join('\n').trim() || item.summary }];
  }
  if (item.source === 'gmail' || item.source === 'outlook') {
    return text.split(/\n\n(?=--- )/).map((block) => {
      const m = block.match(/^--- (.*?) ---\n([\s\S]*?)\n\n([\s\S]*)$/);
      if (!m) return { who: item.sender || 'Gmail', body: block };
      const headers = m[2].split('\n');
      const from = headers.find((h) => h.startsWith('From: '))?.slice(6) ?? '';
      const rest = headers.filter((h) => !h.startsWith('From: ')).join(' · ');
      return { who: nameOnly(from) || 'Unknown', email: addressOf(from), when: shortDate(m[1]), meta: rest || undefined, body: m[3].trim() };
    });
  }
  if (item.source === 'whatsapp') {
    // "[10:15 AM] Ravi: the line", one per message, then a note that this is only what Switchboard saw (not a message).
    const NOTE = /\n\n\(This is what Dispatch saw in WhatsApp Web\.[^)]*\)\s*$/;
    const msgs = text.replace(NOTE, '').split(/\n\n(?=\[)/).map((line) => {
      const m = line.match(/^\[(.*?)\] (.*?): ([\s\S]*)$/);
      const msg = m ? { who: m[2], when: m[1], body: m[3] } : { who: item.sender || 'WhatsApp', body: line };
      // A photo is a last line "[photo:<key>]" (its preview is held) or "[photo]" (it was there, but could not be read).
      const ph = msg.body.match(/(?:^|\n)\[photo(?::([0-9a-f]+))?\]\s*$/);
      if (!ph) return msg;
      return { ...msg, body: msg.body.slice(0, ph.index).trim(), photo: { key: ph[1] ?? '', chat: item.title } };
    });
    // The note is shown once, as the last line, so nobody takes what Switchboard saw for the whole history.
    return [...msgs, { who: 'Switchboard', meta: 'What Switchboard saw in WhatsApp Web. For older messages, use Load older messages below.', body: '' }];
  }
  return text.split(/\n\n(?=\[)/).map((line) => {
    const m = line.match(/^\[(.*?)\] (.*?): ([\s\S]*)$/);
    return m ? { who: m[2], when: m[1], body: m[3] } : { who: item.sender || 'Slack', body: line };
  });
}

/** The latest sender's email address in a Gmail thread, for muting precisely. */
export function senderAddress(item: InboxItem): string {
  if ((item.source !== 'gmail' && item.source !== 'outlook') || !item.fullContent) return '';
  const froms = [...item.fullContent.matchAll(/^From: .*?<([^>]+)>/gm)];
  return froms.length ? froms[froms.length - 1][1] : '';
}

/** The address in "Name <a@b.c>" (or a bare address); '' when there is none. */
export function addressOf(from?: string): string {
  if (!from) return '';
  const m = from.match(/<([^>]+@[^>]+)>/);
  if (m) return m[1].trim();
  const bare = from.trim();
  return /^[^\s@<>]+@[^\s@<>]+$/.test(bare) ? bare : '';
}

function nameOnly(from: string): string {
  const m = from.match(/^\s*"?([^"<]+?)"?\s*<.*>$/);
  return (m ? m[1] : from).trim();
}

function shortDate(raw: string): string {
  const d = new Date(raw);
  return Number.isNaN(d.getTime()) ? raw : d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

function shortTime(iso: string): string {
  const d = new Date(iso);
  const now = new Date();
  if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
  if (now.getTime() - d.getTime() < 6 * 86400_000) return d.toLocaleDateString(undefined, { weekday: 'short' });
  return d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
}

/** "1-100 / 228": where this page sits in the whole view. */
export function rangeText(page: number, shown: number, total: number): string {
  if (!total) return '0';
  const from = page * INBOX_PAGE_SIZE + 1;
  const to = page * INBOX_PAGE_SIZE + shown;
  return total <= INBOX_PAGE_SIZE && page === 0 ? String(total) : `${from}-${to} / ${total}`;
}

/** How many messages fall on the day of the first row shown (the whole view's count, else what is drawn). */
function dayTotal(days: { day: string; count: number }[] | undefined, iso: string | undefined, fallback: number): number {
  if (!days || !iso) return fallback;
  const d = new Date(iso);
  const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  return days.find((x) => x.day === key)?.count ?? fallback;
}

/** Previous / next page, with where you are in the whole view. */
function PageBar({ page, total, shown, onPage, busy }: { page: number; total: number; shown: number; onPage: (n: number) => void; busy?: boolean }) {
  const last = Math.ceil(total / INBOX_PAGE_SIZE) - 1;
  return (
    <div className="flex items-center justify-center gap-2 py-3 text-[12px] text-fg-muted" data-testid="page-bar">
      <Button size="sm" variant="ghost" onClick={() => onPage(page - 1)} disabled={page <= 0 || busy} data-testid="page-prev">
        Newer
      </Button>
      <span className="tabular-nums" data-testid="page-range">{rangeText(page, shown, total)}</span>
      <Button size="sm" variant="ghost" onClick={() => onPage(page + 1)} disabled={page >= last || busy} data-testid="page-next">
        Older
      </Button>
    </div>
  );
}

export function groupByDay(items: InboxItem[]): [string, InboxItem[]][] {
  const out = new Map<string, InboxItem[]>();
  const today = new Date();
  const yesterday = new Date(Date.now() - 86400_000);
  for (const item of items) {
    const d = new Date(item.sourceTime);
    const key =
      d.toDateString() === today.toDateString()
        ? 'Today'
        : d.toDateString() === yesterday.toDateString()
          ? 'Yesterday'
          : d.toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'short' });
    const list = out.get(key) ?? [];
    list.push(item);
    out.set(key, list);
  }
  return [...out.entries()];
}

function relative(iso: string): string {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

const QUICK_REACTIONS: { name: string; glyph: string }[] = [
  { name: 'white_check_mark', glyph: '✅' },
  { name: 'eyes', glyph: '👀' },
  { name: '+1', glyph: '👍' },
  { name: 'pray', glyph: '🙏' },
  { name: 'raised_hands', glyph: '🙌' },
  { name: 'heart', glyph: '❤️' },
];

/**
 * Answer a Slack item from here, as you: a reaction or a message in the same
 * DM or thread. Either one counts as a response, so the item leaves the
 * Inbox on the sync that follows.
 */
/** Slack's formatting, as mrkdwn: what Slack itself can show. */
const SLACK_FORMATS: { f: Mrkdwn; label: string; icon: string }[] = [
  { f: 'bold', label: 'Bold (⌘B)', icon: 'solar:text-bold-linear' },
  { f: 'italic', label: 'Italic (⌘I)', icon: 'solar:text-italic-linear' },
  { f: 'strike', label: 'Strikethrough (⌘⇧X)', icon: 'solar:text-cross-linear' },
  { f: 'link', label: 'Link', icon: 'solar:link-linear' },
  { f: 'numbers', label: 'Numbered list', icon: 'solar:list-arrow-down-linear' },
  { f: 'bullets', label: 'Bulleted list', icon: 'solar:list-linear' },
  { f: 'quote', label: 'Quote', icon: 'solar:chat-square-linear' },
  { f: 'code', label: 'Code', icon: 'solar:code-linear' },
  { f: 'codeblock', label: 'Code block', icon: 'solar:code-square-linear' },
];

/**
 * A message in a Teams chat, as you: plain text (Enter sends, Shift+Enter a
 * new line) and Generate, as in the Slack box. Teams formatting, @mentions
 * and files are not here yet.
 */
/** A chat or ticket reply the server is holding: the note with Undo, and the words back in the box if you undo. */
function holdForUndo(r: { outbox?: string; undoSeconds?: number }, item: InboxItem, text: string) {
  if (!r.outbox) return;
  trackOutbox(r.outbox, `Reply: ${item.title}`, r.undoSeconds ?? 10, () => restoreKeptText(item.id, text));
}

function TeamsComposer({ item, onSent }: { item: InboxItem; onSent?: (text: string, generatedText?: string) => void }) {
  const queryClient = useQueryClient();
  const [text, setText] = useKeptText(item.id);
  const [cursor, setCursor] = useState(0);
  const [hi, setHi] = useState(0);
  const boxRef = useRef<HTMLTextAreaElement>(null);
  // @ suggests the chat's people (C5); a picked name notifies them in Teams.
  const members = useQuery({ queryKey: ['teams-members', item.id], queryFn: () => api.inboxTeamsMembers(item.id), staleTime: 10 * 60_000, retry: 0 });
  const [picked, setPicked] = useState<TeamsMember[]>([]);
  const at = (() => {
    const upto = text.slice(0, cursor);
    const m = /(^|\s)@([^\s@]{0,30})$/.exec(upto);
    return m ? { start: upto.length - m[2].length - 1, query: m[2].toLowerCase() } : null;
  })();
  // Matched from the start of a name or surname, as Teams does.
  const options = at ? (members.data?.people ?? []).filter((p) => p.name.toLowerCase().split(/\s+/).some((w) => w.startsWith(at.query)) || p.name.toLowerCase().startsWith(at.query)).slice(0, 6) : [];
  const pick = (p: TeamsMember) => {
    if (!at) return;
    const ins = `@${p.name} `;
    setText(text.slice(0, at.start) + ins + text.slice(cursor));
    setPicked((cur) => [...cur.filter((x) => x.id !== p.id), p]);
    const pos = at.start + ins.length;
    setCursor(pos);
    window.requestAnimationFrame(() => (boxRef.current?.focus(), boxRef.current?.setSelectionRange(pos, pos)));
  };
  const format = (f: Mrkdwn) => {
    const el = boxRef.current;
    const st = el?.selectionStart ?? text.length;
    const en = el?.selectionEnd ?? text.length;
    let url: string | undefined;
    if (f === 'link') {
      url = window.prompt('Link to', 'https://') ?? undefined;
      if (!url || url === 'https://') return;
    }
    const next = applyMrkdwn(text, st, en, f, url);
    setText(next.text);
    window.requestAnimationFrame(() => (boxRef.current?.focus(), boxRef.current?.setSelectionRange(next.start, next.end)));
  };
  const [note, setNote] = useState<string | null>(null);
  // The wand: keeps writing when you look at another message; the text waits here.
  const wand = useInboxWand({ itemId: item.id, boxRef, text, setText });
  const generate = wand.generate;
  const reply = useMutation({
    mutationFn: (t: string) => {
      const mentions = picked.filter((p) => t.includes(`@${p.name}`));
      setText('');
      setPicked([]);
      return api.inboxReply(item.id, t, undefined, mentions.length ? { mentions } : undefined, true);
    },
    onError: (_e, t) => setText((cur) => cur || t),
    onSuccess: (r, t) => {
      setNote(null);
      holdForUndo(r, item, t);
      void api.inboxActivity({ itemId: item.id, action: 'reply', via: generate.data?.text === t ? 'generated' : 'typed' });
      onSent?.(t, generate.data?.text);
      window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500);
    },
  });
  const react = useMutation({
    mutationFn: (emoji: string) => api.inboxReact(item.id, emoji),
    onSuccess: (_r, emoji) => setNote(`Reacted ${QUICK_REACTIONS.find((q) => q.name === emoji)?.glyph ?? emoji}`),
  });
  const error = (reply.error ?? react.error ?? generate.error) as Error | null;
  const tool = 'grid h-7 w-7 place-items-center rounded-md text-fg-subtle hover:bg-bg-muted hover:text-fg';
  return (
    <div data-testid="teams-composer">
      <DropToAttach refuse="Files cannot be sent to Teams from here yet. Open the chat in Teams to share one." onFiles={() => undefined}>
      <div className="relative rounded-xl border border-border/70 bg-bg shadow-sm focus-within:border-brand-500/50">
        {options.length > 0 && (
          <ul className="absolute bottom-full left-2 z-10 mb-1 w-64 overflow-hidden rounded-lg border border-border/70 bg-bg py-1 shadow-lg" role="listbox" aria-label="People in this chat" data-testid="teams-mentions">
            {options.map((p, i) => (
              <li key={p.id}>
                <button
                  type="button"
                  role="option"
                  aria-selected={i === hi}
                  onMouseDown={(e) => (e.preventDefault(), pick(p))}
                  className={`flex w-full items-center gap-2 px-3 py-1.5 text-left text-[13px] ${i === hi ? 'bg-bg-muted' : ''}`}
                >
                  <Avatar name={p.name} size="xs" />
                  <span className="min-w-0 flex-1 truncate">{p.name}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
        <div className="absolute right-2 top-2 z-10">
          <TextWandButton wand={wand} testId="teams-generate" />
        </div>
        <textarea
          ref={boxRef}
          value={text}
          onChange={(e) => (setText(e.target.value), setCursor(e.target.selectionStart ?? e.target.value.length), setHi(0))}
          onSelect={(e) => setCursor(e.currentTarget.selectionStart ?? 0)}
          onKeyDown={(e) => {
            if (options.length) {
              if (e.key === 'ArrowDown') return e.preventDefault(), setHi((h) => (h + 1) % options.length);
              if (e.key === 'ArrowUp') return e.preventDefault(), setHi((h) => (h - 1 + options.length) % options.length);
              if (e.key === 'Enter' || e.key === 'Tab') return e.preventDefault(), pick(options[hi] ?? options[0]);
            }
            if ((e.metaKey || e.ctrlKey) && (e.key === 'b' || e.key === 'i')) return e.preventDefault(), format(e.key === 'b' ? 'bold' : 'italic');
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              if (text.trim() && !reply.isPending) reply.mutate(text.trim());
            }
          }}
          rows={2}
          placeholder={`Message ${item.channel?.startsWith('Group') || item.channel?.startsWith('Meeting') ? 'the chat' : (item.sender ?? 'the chat')} in Teams`}
          aria-label="Reply in Teams"
          className="block w-full resize-none bg-transparent py-3 pl-3.5 pr-11 text-[13.5px] text-fg placeholder:text-fg-subtle focus:outline-none"
        />
        <div className="flex items-center gap-0.5 px-2 pt-1" role="toolbar" aria-label="Formatting">
          <button type="button" className={tool} title="Bold (⌘B)" aria-label="Bold" onClick={() => format('bold')}><UIcon name="solar:text-bold-linear" size={15} aria-hidden /></button>
          <button type="button" className={tool} title="Italic (⌘I)" aria-label="Italic" onClick={() => format('italic')}><UIcon name="solar:text-italic-linear" size={15} aria-hidden /></button>
          <button type="button" className={tool} title="Strikethrough" aria-label="Strikethrough" onClick={() => format('strike')}><UIcon name="solar:text-cross-linear" size={15} aria-hidden /></button>
          <button type="button" className={tool} title="Link" aria-label="Link" onClick={() => format('link')}><UIcon name="solar:link-linear" size={15} aria-hidden /></button>
          <button type="button" className={tool} title="Code" aria-label="Code" onClick={() => format('code')}><UIcon name="solar:code-linear" size={15} aria-hidden /></button>
        </div>
        <div className="flex items-center gap-1 px-2 pb-2">
          {QUICK_REACTIONS.map((q) => (
            <button
              key={q.name}
              type="button"
              title={`React ${q.glyph}`}
              aria-label={`React ${q.name}`}
              disabled={react.isPending}
              onClick={() => react.mutate(q.name)}
              className="grid h-7 w-7 place-items-center rounded-md text-[15px] transition-transform hover:scale-110 hover:bg-bg-muted disabled:opacity-50"
              data-testid="teams-react"
            >
              {q.glyph}
            </button>
          ))}
          <span className="min-w-0 flex-1 truncate px-2 text-[11.5px] text-fg-subtle">
            {error ? <span className="text-danger">{error.message}</span> : note ?? 'Enter to send · Shift+Enter for a new line · @ to mention'}
          </span>
          <Button size="sm" variant="primary" disabled={!text.trim() || reply.isPending} onClick={() => reply.mutate(text.trim())} data-testid="teams-send">
            {reply.isPending ? 'Sending…' : 'Send'}
          </Button>
        </div>
      </div>
      </DropToAttach>
    </div>
  );
}

/**
 * A comment on the GitHub pull request or issue behind a notification.
 * Plain Markdown, as GitHub takes it; ⌘↵ sends.
 */
/**
 * A Freshdesk ticket: a reply the customer gets by email, or a private note
 * only agents see (the switch beside the button). Done resolves the ticket
 * there when the account's "done at the source" is on.
 */
function FreshdeskComposer({ item, onSent }: { item: InboxItem; onSent?: (text: string, generatedText?: string, note?: boolean) => void }) {
  const queryClient = useQueryClient();
  const [text, setText] = useKeptText(item.id);
  const [note, setNote] = useState(false);
  const boxRef = useRef<HTMLTextAreaElement>(null);
  const wand = useInboxWand({ itemId: item.id, boxRef, text, setText });
  const generate = wand.generate;
  const send = useMutation({
    mutationFn: (t: string) => (setText(''), api.inboxReply(item.id, t, undefined, undefined, true, note)),
    onError: (_e, t) => setText((cur) => cur || t),
    onSuccess: (r, t) => {
      holdForUndo(r, item, t);
      void api.inboxActivity({ itemId: item.id, action: 'reply', via: generate.data?.text === t ? 'generated' : 'typed' });
      onSent?.(t, generate.data?.text, note);
      window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500);
    },
  });
  const go = () => {
    const t = text.trim();
    if (t && !send.isPending) send.mutate(t);
  };
  return (
    <div className={`mt-4 rounded-xl border p-2 ${note ? 'border-warning/50 bg-warning/5' : 'border-border/70 bg-bg-subtle/40'}`} data-testid="freshdesk-composer">
      <DropToAttach refuse="Files cannot be attached to a Freshdesk reply from here yet." onFiles={() => undefined}>
      <div className="relative">
        <div className="absolute right-1 top-1 z-10">
          <TextWandButton wand={wand} testId="freshdesk-generate" />
        </div>
        <textarea
          ref={boxRef}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) (e.preventDefault(), go());
          }}
          rows={3}
          placeholder={note ? 'Private note (only agents see it)' : 'Reply to the customer (sent by email from Freshdesk)'}
          aria-label={note ? 'Private note on the ticket' : 'Reply on the ticket'}
          className="block w-full resize-y bg-transparent py-1.5 pl-2 pr-10 text-[13.5px] text-fg outline-none placeholder:text-fg-subtle"
        />
      </div>
      <div className="flex items-center gap-2 px-1 pt-1">
        <label className="inline-flex cursor-pointer items-center gap-1.5 text-[12px] text-fg-muted" title="A note only agents see, instead of a reply to the customer">
          <input type="checkbox" checked={note} onChange={(e) => setNote(e.target.checked)} data-testid="freshdesk-note" />
          Private note
        </label>
        <span className="flex-1 truncate text-[12px] text-danger">{((send.error ?? generate.error) as Error | null)?.message}</span>
        <Button size="sm" variant="primary" onClick={go} disabled={!text.trim() || send.isPending}>
          {send.isPending ? (note ? 'Adding…' : 'Replying…') : note ? 'Add note' : 'Reply'}
          <Kbd size="sm" className="ml-1 opacity-90">⌘↵</Kbd>
        </Button>
      </div>
      </DropToAttach>
    </div>
  );
}

function GitHubComposer({ item, onSent }: { item: InboxItem; onSent?: (text: string, generatedText?: string) => void }) {
  const queryClient = useQueryClient();
  const [text, setText] = useKeptText(item.id);
  const boxRef = useRef<HTMLTextAreaElement>(null);
  // The wand: keeps writing when you look at another message; the text waits here.
  const wand = useInboxWand({ itemId: item.id, boxRef, text, setText });
  const generate = wand.generate;
  const send = useMutation({
    mutationFn: (t: string) => (setText(''), api.inboxReply(item.id, t, undefined, undefined, true)),
    onError: (_e, t) => setText((cur) => cur || t),
    onSuccess: (r, t) => {
      holdForUndo(r, item, t);
      void api.inboxActivity({ itemId: item.id, action: 'reply', via: generate.data?.text === t ? 'generated' : 'typed' });
      onSent?.(t, generate.data?.text);
      window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500);
    },
  });
  const go = () => {
    const t = text.trim();
    if (t && !send.isPending) send.mutate(t);
  };
  return (
    <div className="mt-4 rounded-xl border border-border/70 bg-bg-subtle/40 p-2" data-testid="github-composer">
      <DropToAttach refuse="Files cannot be attached to a GitHub comment from here." onFiles={() => undefined}>
      <div className="relative">
        <div className="absolute right-1 top-1 z-10">
          <TextWandButton wand={wand} testId="github-generate" />
        </div>
        <textarea
          ref={boxRef}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) (e.preventDefault(), go());
          }}
          rows={3}
          placeholder="Comment on GitHub (Markdown)"
          aria-label="Comment on GitHub"
          className="block w-full resize-y bg-transparent py-1.5 pl-2 pr-10 text-[13.5px] text-fg outline-none placeholder:text-fg-subtle"
        />
      </div>
      <div className="flex items-center gap-2 px-1 pt-1">
        <span className="flex-1 truncate text-[12px] text-danger">{((send.error ?? generate.error) as Error | null)?.message}</span>
        <Button size="sm" variant="primary" onClick={go} disabled={!text.trim() || send.isPending}>
          {send.isPending ? 'Commenting…' : 'Comment'}
          <Kbd size="sm" className="ml-1 opacity-90">⌘↵</Kbd>
        </Button>
      </div>
      </DropToAttach>
    </div>
  );
}

function SlackComposer({ item, onSent }: { item: InboxItem; onSent?: (text: string, generatedText?: string) => void }) {
  const queryClient = useQueryClient();
  const [text, setText] = useKeptText(item.id);
  // @people, #channels, @here / @channel / @everyone: suggested as you type,
  // turned into Slack's markup when sent (so people are actually notified).
  const directory = useQuery({ queryKey: ['slack-directory'], queryFn: api.slackDirectory, staleTime: 30 * 60_000, retry: 0 });
  const [picked, setPicked] = useState<Picked[]>([]);
  const [cursor, setCursor] = useState(0);
  const [hi, setHi] = useState(0);
  const boxRef = useRef<HTMLTextAreaElement>(null);
  const at = mentionAt(text, cursor);
  const emo = at ? null : emojiAt(text, cursor);
  const emojiOptions = emo ? searchEmoji(emo.query, directory.data?.emoji) : [];
  const options = at ? suggest(at, directory.data?.people ?? [], directory.data?.channels ?? []) : [];
  const [files, setFiles] = useState<OutFile[]>([]);
  const [fileError, setFileError] = useState<string | null>(null);
  const pickFiles = useRef<HTMLInputElement>(null);
  const addFiles = async (list: File[]) => {
    setFileError(null);
    const next = [...files];
    let size = next.reduce((n, f) => n + f.size, 0);
    for (const f of list) {
      if (size + f.size > 50 * 1024 * 1024) {
        setFileError(`${f.name} is too large (50 MB at most together).`);
        continue;
      }
      size += f.size;
      next.push(await fileToOut(f.name ? f : new File([f], `pasted-${Date.now()}.png`, { type: f.type })));
    }
    setFiles(next);
  };
  // The selection to put back once the new text is in the box: in the same
  // commit (a frame later, fast typing would land in the old place).
  const pendingSel = useRef<[number, number] | null>(null);
  useLayoutEffect(() => {
    const sel = pendingSel.current;
    if (!sel || !boxRef.current) return;
    pendingSel.current = null;
    boxRef.current.focus();
    boxRef.current.setSelectionRange(sel[0], sel[1]);
  });
  const setSel = (start: number, end = start) => {
    setCursor(end);
    pendingSel.current = [start, end];
  };
  const format = (f: Mrkdwn) => {
    const el = boxRef.current;
    const st = el?.selectionStart ?? text.length;
    const en = el?.selectionEnd ?? text.length;
    let url: string | undefined;
    if (f === 'link') {
      url = window.prompt('Link to', 'https://') ?? undefined;
      if (!url || url === 'https://') return;
    }
    const next = applyMrkdwn(text, st, en, f, url);
    setText(next.text);
    setSel(next.start, next.end);
  };
  const pickEmoji = (name: string) => {
    if (!emo) return;
    const ins = `:${name}: `;
    setText(text.slice(0, emo.start) + ins + text.slice(cursor));
    setSel(emo.start + ins.length);
  };
  const pick = (o: (typeof options)[number]) => {
    if (!at) return;
    const next = text.slice(0, at.start) + o.insert + ' ' + text.slice(cursor);
    setText(next);
    setPicked((p) => [...p.filter((x) => x.text !== o.insert), { text: o.insert, markup: o.markup }]);
    const pos = at.start + o.insert.length + 1;
    setCursor(pos);
    window.requestAnimationFrame(() => boxRef.current?.setSelectionRange(pos, pos));
  };
  const outgoing = (t: string) => toSlackMarkup(t, picked, directory.data?.people, directory.data?.channels);
  const [sentNote, setSentNote] = useState<string | null>(null);
  const refresh = () => window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500);
  const reply = useMutation({
    mutationFn: (t: string) => {
      const sending = files;
      setText('');
      setPicked([]);
      setFiles([]);
      return api.inboxReply(item.id, outgoing(t), undefined, sending.length ? { files: sending } : undefined, true).catch((e) => {
        setFiles((cur) => (cur.length ? cur : sending));
        throw e;
      });
    },
    onError: (_e, t) => setText((cur) => cur || t),
    onSuccess: (r, t) => {
      setSentNote(null);
      holdForUndo(r, item, t);
      void api.inboxActivity({ itemId: item.id, action: 'reply', via: generate.data?.text === t ? 'generated' : 'typed' });
      onSent?.(t, generate.data?.text);
      refresh();
    },
  });
  const react = useMutation({
    mutationFn: (emoji: string) => api.inboxReact(item.id, emoji),
    onSuccess: (_r, emoji) => {
      setSentNote(`Reacted ${QUICK_REACTIONS.find((q) => q.name === emoji)?.glyph ?? `:${emoji}:`}`);
      refresh();
    },
  });
  // The wand: keeps writing when you look at another message; the text waits here.
  const wand = useInboxWand({ itemId: item.id, boxRef, text, setText });
  const generate = wand.generate;
  const error = (reply.error ?? react.error ?? generate.error) as Error | null;
  const where =
    item.channel === 'Direct message' ? item.sender ?? 'them' : item.channel?.startsWith('Group') ? `the group (${item.channel.replace(/^Group:\s*/, '')})` : item.id.startsWith('slack-ch-') ? item.channel ?? 'the channel' : `the thread in ${item.channel ?? 'Slack'}`;
  return (
    <div data-testid="slack-composer">
      <DropToAttach onFiles={(dropped) => void addFiles(dropped)}>
      <div className="rounded-xl border border-border/70 bg-bg shadow-sm focus-within:border-brand-500/50">
        {emojiOptions.length > 0 && (
          <ul role="listbox" aria-label="Emoji" className="flex flex-wrap gap-0.5 border-b border-border/50 p-1" data-testid="emoji-options">
            {emojiOptions.map((o, i) => (
              <li key={o.name}>
                <button
                  type="button"
                  role="option"
                  aria-selected={i === hi % emojiOptions.length}
                  onMouseDown={(e) => (e.preventDefault(), pickEmoji(o.name))}
                  className={`flex items-center gap-1.5 rounded-md px-2 py-1 text-[12px] ${i === hi % emojiOptions.length ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:bg-bg-muted'}`}
                >
                  {o.url ? <img src={o.url} alt="" className="h-4 w-4 object-contain" /> : <span className="text-[15px] leading-none">{o.glyph}</span>}
                  <span>:{o.name}:</span>
                </button>
              </li>
            ))}
          </ul>
        )}
        {options.length > 0 && (
          <ul role="listbox" aria-label="Mention" className="max-h-56 overflow-y-auto border-b border-border/50 p-1" data-testid="mention-options">
            {options.map((o, i) => (
              <li key={o.markup}>
                <button
                  type="button"
                  role="option"
                  aria-selected={i === hi % options.length}
                  onMouseDown={(e) => (e.preventDefault(), pick(o))}
                  className={`flex w-full items-baseline gap-2 rounded-md px-2.5 py-1 text-left text-[12.5px] ${i === hi % options.length ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:bg-bg-muted'}`}
                >
                  <span className="font-medium text-fg">{o.label}</span>
                  {o.hint && <span className="min-w-0 truncate text-[11.5px] text-fg-subtle">{o.hint}</span>}
                </button>
              </li>
            ))}
          </ul>
        )}
        <div className="absolute right-2 top-2 z-10">
          <TextWandButton wand={wand} testId="slack-generate" />
        </div>
        <textarea
          ref={boxRef}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setCursor(e.target.selectionStart ?? e.target.value.length);
            setHi(0);
          }}
          onSelect={(e) => setCursor(e.currentTarget.selectionStart ?? 0)}
          onPaste={(e) => {
            const pasted = Array.from(e.clipboardData.items)
              .filter((it) => it.kind === 'file')
              .map((it) => it.getAsFile())
              .filter((f): f is File => !!f);
            if (pasted.length) {
              e.preventDefault();
              void addFiles(pasted);
            }
          }}
          onKeyDown={(e) => {
            if (emojiOptions.length) {
              if (e.key === 'ArrowRight' || e.key === 'ArrowLeft' || e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault();
                const d = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : emojiOptions.length - 1;
                setHi((h) => (h + d) % emojiOptions.length);
                return;
              }
              if (e.key === 'Enter' || e.key === 'Tab') {
                e.preventDefault();
                pickEmoji(emojiOptions[hi % emojiOptions.length].name);
                return;
              }
            }
            // Slack's own shortcuts for marks.
            if ((e.metaKey || e.ctrlKey) && !e.altKey) {
              const k = e.key.toLowerCase();
              const f: Mrkdwn | null = k === 'b' ? 'bold' : k === 'i' ? 'italic' : e.shiftKey && k === 'x' ? 'strike' : null;
              if (f) {
                e.preventDefault();
                format(f);
                return;
              }
            }
            if (options.length) {
              if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault();
                setHi((h) => (h + (e.key === 'ArrowDown' ? 1 : options.length - 1)) % options.length);
                return;
              }
              if (e.key === 'Enter' || e.key === 'Tab') {
                e.preventDefault();
                pick(options[hi % options.length]);
                return;
              }
            }
            // Enter sends, Shift+Enter is a new line (Slack's own keys).
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              if (text.trim() || files.length) reply.mutate(text.trim());
            }
            if (e.key === 'Escape') e.currentTarget.blur();
          }}
          rows={2}
          placeholder={item.id.startsWith('slack-ch-') ? `Message ${where}` : `Reply to ${where}`}
          aria-label="Reply in Slack"
          className="block w-full resize-none bg-transparent py-3 pl-3.5 pr-11 text-[13.5px] text-fg placeholder:text-fg-subtle focus:outline-none"
        />
        {files.length > 0 && (
          <div className="flex flex-wrap gap-1.5 px-3 pb-1.5">
            {files.map((f, i) => (
              <span key={`${f.name}-${i}`} className="inline-flex max-w-[16rem] items-center gap-1.5 rounded-md border border-border/70 bg-bg-muted/40 py-0.5 pl-2 pr-1 text-[11.5px] text-fg" data-testid="slack-file">
                <UIcon name={f.mimetype.startsWith('image/') ? 'solar:gallery-linear' : 'solar:paperclip-linear'} size={12} className="shrink-0 text-fg-subtle" aria-hidden />
                <span className="truncate">{f.name}</span>
                <span className="shrink-0 text-fg-subtle">{fmtSize(f.size)}</span>
                <button type="button" onClick={() => setFiles(files.filter((_, j) => j !== i))} aria-label={`Remove ${f.name}`} className="grid h-4 w-4 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
                  <UIcon name="solar:close-circle-linear" size={12} aria-hidden />
                </button>
              </span>
            ))}
          </div>
        )}
        <div className="flex items-center gap-0.5 border-t border-border/40 px-2 py-1" role="toolbar" aria-label="Format" data-testid="slack-format">
          {SLACK_FORMATS.map((f) => (
            <button
              key={f.f}
              type="button"
              title={f.label}
              aria-label={f.label}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => format(f.f)}
              className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg"
            >
              <UIcon name={f.icon} size={14} aria-hidden />
            </button>
          ))}
          <span className="mx-1 h-4 w-px bg-border/60" aria-hidden />
          <button type="button" title="Attach files (or paste / drop them)" aria-label="Attach files" onClick={() => pickFiles.current?.click()} className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg" data-testid="slack-attach">
            <UIcon name="solar:paperclip-linear" size={14} aria-hidden />
          </button>
          <input
            ref={pickFiles}
            type="file"
            multiple
            className="sr-only"
            aria-label="Choose files"
            onChange={(e) => {
              if (e.target.files?.length) void addFiles(Array.from(e.target.files));
              e.currentTarget.value = '';
            }}
          />
          {fileError && <span className="ml-2 text-[11.5px] text-danger">{fileError}</span>}
        </div>
        <div className="flex items-center gap-1 px-2 pb-2">
          {QUICK_REACTIONS.map((q) => (
            <button
              key={q.name}
              type="button"
              title={`React :${q.name}:`}
              aria-label={`React ${q.name}`}
              disabled={react.isPending}
              onClick={() => react.mutate(q.name)}
              className="grid h-7 w-7 place-items-center rounded-md text-[15px] transition-transform hover:scale-110 hover:bg-bg-muted disabled:opacity-50"
            >
              {q.glyph}
            </button>
          ))}
          <span className="min-w-0 flex-1 truncate px-2 text-[11.5px] text-fg-subtle">
            {error ? <span className="text-danger">{error.message}</span> : sentNote ?? 'Enter to send · Shift+Enter for a new line · @ to mention · : for emoji'}
          </span>
          <Button size="sm" variant="primary" disabled={(!text.trim() && !files.length) || reply.isPending} onClick={() => reply.mutate(text.trim())}>
            {reply.isPending ? 'Sending…' : 'Send'}
          </Button>
        </div>
      </div>
      </DropToAttach>
    </div>
  );
}

/**
 * An email's own HTML, as the sender formatted it: tables, lists, links,
 * quoted replies. Mail is untrusted, so it renders in a sandboxed iframe with
 * no scripts, no forms and no access to this app; links open in a new tab.
 * Remote images are held back until you ask (they tell the sender you opened
 * it); inline ones show. The frame sizes itself to its content.
 */
export function HtmlMessage({
  html,
  messageId,
  conn,
  attachments,
  siblings,
  loadImages,
  onLoadImages,
  toolbarStart,
  toolbarEnd,
  wide,
}: {
  /** The other messages of the thread: a reply quotes pictures that are attachments of an earlier message. */
  siblings?: { messageId: string; conn?: string; attachments: GmailAttachment[] }[];
  /** Controls at the right end of the same row (Full screen). */
  toolbarEnd?: ReactNode;
  /** Fill the width it is given (the full-screen view) instead of stopping at a readable 60rem. */
  wide?: boolean;
  html: string;
  messageId?: string;
  /** Outlook: which account the files download from. */
  conn?: string;
  attachments?: GmailAttachment[];
  loadImages?: boolean;
  onLoadImages?: () => void;
  /** Controls shown on the same row as Load images (e.g. Plain text). */
  toolbarStart?: ReactNode;
}) {
  const [ownImages, setOwnImages] = useState(false);
  const images = loadImages ?? ownImages;
  const setImages = (v: boolean) => (onLoadImages && v ? onLoadImages() : setOwnImages(v));
  const [height, setHeight] = useState(120);
  const ref = useRef<HTMLIFrameElement>(null);
  const hasRemote = /<img[^>]+src=["']?https?:/i.test(html);
  const doc = useMemo(() => {
    let body = html.replace(/<script[\s\S]*?<\/script>/gi, '');
    // Inline images (cid:) are attachments of the same message: point them
    // at the Manager's download, so logos and pasted screenshots show.
    if ((messageId && attachments?.length) || siblings?.length) {
      body = body.replace(/src=(["']?)cid:([^"'\s>]+)\1/gi, (whole, q: string, cid: string) => {
        let want = cid;
        try {
          want = decodeURIComponent(cid);
        } catch {
          /* a stray % in the id: compare it as it is */
        }
        want = want.toLowerCase();
        const mine = messageId ? attachments?.find((x) => x.contentId && x.contentId.toLowerCase() === want) : undefined;
        if (mine && messageId) return `src=${q || '"'}${api.gmailAttachmentUrl(messageId, mine, false, conn)}${q || '"'}`;
        for (const sib of siblings ?? []) {
          const a = sib.attachments.find((x) => x.contentId && x.contentId.toLowerCase() === want);
          if (a) return `src=${q || '"'}${api.gmailAttachmentUrl(sib.messageId, a, false, sib.conn)}${q || '"'}`;
        }
        return whole;
      });
    }
    if (!images) body = body.replace(/(<img[^>]+)src=(["']?)(https?:)/gi, '$1data-blocked-src=$2$3');
    // Mail is designed on white: its own colours and backgrounds assume it.
    // Painting it on the app's dark surface made grey-on-white text vanish,
    // so every message renders on a light sheet, as Gmail and Mail do.
    return `<!doctype html><html><head><meta charset="utf-8"><base target="_blank">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data: cid: ${window.location.origin} ${images ? 'https: http:' : ''}; style-src 'unsafe-inline'; font-src data:">
<style>
  html,body{margin:0;padding:0;background:#ffffff}
  body{padding:8px 16px 10px;font:13.5px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;color:#1f2937;word-wrap:break-word;overflow-wrap:anywhere}
  a{color:#0f766e}
  img{max-width:100%;height:auto}
  table{max-width:100%}
  blockquote{margin:0 0 0 .6em;padding-left:.8em;border-left:2px solid #d1d5db;color:#6b7280}
  pre{white-space:pre-wrap}
</style></head><body>${body}</body></html>`;
  }, [html, images, messageId, attachments, siblings]);
  const fit = () => {
    const d = ref.current?.contentDocument;
    if (d?.body) setHeight(Math.min(20000, Math.max(40, d.documentElement.scrollHeight + 4)));
  };
  /**
   * Copying from the message. A selection made inside the frame is the browser's, but the Copy key goes to the page
   * that has keyboard focus, which is not the frame until it is clicked (and in the Mac app, not even then): the key
   * did nothing. So the frame hands its keys and its selection to the page, which puts the selected part, formatted,
   * on the clipboard. The Copy button does the same for the whole message.
   */
  const [copied, setCopied] = useState<'' | 'Copied' | 'Copied as text' | 'Could not copy'>('');
  const flash = (v: typeof copied) => {
    setCopied(v);
    window.setTimeout(() => setCopied(''), 1600);
  };
  const copyFrom = async (selectionOnly: boolean) => {
    const d = ref.current?.contentDocument;
    const w = ref.current?.contentWindow;
    if (!d || !w) return false;
    const sel = w.getSelection();
    let htmlOut = '';
    let textOut = '';
    if (selectionOnly && sel && !sel.isCollapsed && sel.rangeCount) {
      const box = d.createElement('div');
      for (let i = 0; i < sel.rangeCount; i++) box.appendChild(sel.getRangeAt(i).cloneContents());
      htmlOut = box.innerHTML;
      textOut = sel.toString();
    } else if (selectionOnly) {
      return false; // nothing selected: leave the key to the browser
    } else {
      htmlOut = d.body.innerHTML;
      // innerText keeps the line breaks the reader sees; where a frame has none (a test DOM), the text content does.
      textOut = d.body.innerText ?? d.body.textContent ?? '';
    }
    const r = await copyRich(copyableMailHtml(htmlOut), textOut.replace(/\n{3,}/g, '\n\n').trim());
    flash(r === 'rich' ? 'Copied' : r === 'plain' ? 'Copied as text' : 'Could not copy');
    return true;
  };
  // Cmd/Ctrl+C and +A, from wherever the key lands: inside the frame's document, or on the frame element in the page
  // (what happens when the frame is the page's focused element but its own document has not taken focus).
  const onKey = (e: KeyboardEvent) => {
    const k = e.key.toLowerCase();
    if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey) return;
    const w = ref.current?.contentWindow;
    const d = ref.current?.contentDocument;
    if (k === 'c') {
      if ((w?.getSelection()?.toString() ?? '') === '') return;
      e.preventDefault();
      void copyFrom(true);
    } else if (k === 'a' && w && d?.body) {
      // Select all inside the message, not the whole app.
      e.preventDefault();
      w.getSelection()?.selectAllChildren(d.body);
    }
  };
  const onKeyRef = useRef(onKey);
  onKeyRef.current = onKey;
  useEffect(() => {
    const onPageKey = (e: KeyboardEvent) => {
      if (document.activeElement === ref.current) onKeyRef.current(e);
    };
    // Capture phase, so it is seen however the key was sent (a key synthesised without bubbling included).
    window.addEventListener('keydown', onPageKey, true);
    return () => window.removeEventListener('keydown', onPageKey, true);
  }, []);
  const wire = () => {
    const d = ref.current?.contentDocument;
    if (!d || (d as unknown as { __wired?: boolean }).__wired) return;
    (d as unknown as { __wired?: boolean }).__wired = true;
    d.addEventListener('keydown', (e) => onKeyRef.current(e));
    // A real copy event (the Edit menu's Copy, a context-menu Copy) carries the formatted selection too.
    d.addEventListener('copy', (e) => {
      const w = ref.current?.contentWindow;
      const sel = w?.getSelection();
      if (!sel || sel.isCollapsed || !sel.rangeCount || !e.clipboardData) return;
      const box = d.createElement('div');
      for (let i = 0; i < sel.rangeCount; i++) box.appendChild(sel.getRangeAt(i).cloneContents());
      e.clipboardData.setData('text/html', copyableMailHtml(box.innerHTML));
      e.clipboardData.setData('text/plain', sel.toString());
      e.preventDefault();
    });
  };
  return (
    <div data-testid="html-message">
      <div className="mb-1.5 flex flex-wrap items-center gap-1.5">
          {toolbarStart}
          {hasRemote && !images && (
            <button
              type="button"
              onClick={() => setImages(true)}
              className="inline-flex items-center gap-1 rounded-md bg-bg-muted px-2 py-0.5 text-[11.5px] text-fg-muted hover:text-fg"
            >
              <UIcon name="solar:gallery-linear" size={12} aria-hidden />
              Load images
            </button>
          )}
          <button
            type="button"
            onClick={() => void copyFrom(false)}
            className="inline-flex items-center gap-1 rounded-md bg-bg-muted px-2 py-0.5 text-[11.5px] text-fg-muted hover:text-fg"
            title="Copy this message with its formatting, to paste into an email, a document or a chat"
            data-testid="copy-message"
          >
            <UIcon name="solar:copy-linear" size={12} aria-hidden />
            {copied || 'Copy'}
          </button>
          {toolbarEnd}
      </div>
      <iframe
        ref={ref}
        title="Message"
        // allow-same-origin only so the frame can be measured to size it;
        // without allow-scripts nothing inside can run.
        sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"
        srcDoc={doc}
        onLoad={() => {
          fit();
          window.setTimeout(fit, 300);
          wire();
        }}
        style={{ height }}
        className={`block w-full ${wide ? '' : 'max-w-[60rem]'} rounded-lg border border-border/40 bg-white shadow-sm`}
      />
    </div>
  );
}

/** Plain text from HTML, for messages with no text part (search, agents). */
export function htmlToText(html: string): string {
  if (!html) return '';
  const doc = new DOMParser().parseFromString(html.replace(/<(br|\/p|\/div|\/li|\/tr)[^>]*>/gi, '$&\n'), 'text/html');
  return (doc.body.textContent ?? '').replace(/\n{3,}/g, '\n\n');
}

/**
 * A long plain-text message folds to its first ~18 lines with a fade;
 * "more" shows all of it and "less" folds it again, both in the same spot
 * under the text. Short messages show as they are.
 */
const LONG_TEXT_PX = 420;

function LongText({ children }: { children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const [tall, setTall] = useState(false);
  const [open, setOpen] = useState(false);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const check = () => setTall(el.scrollHeight > LONG_TEXT_PX + 40);
    check();
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(check) : null;
    ro?.observe(el);
    return () => ro?.disconnect();
  }, [children]);
  const folded = tall && !open;
  return (
    <div data-testid="long-text" data-folded={folded ? 'true' : 'false'}>
      <div ref={box} className={`relative ${folded ? 'overflow-hidden' : ''}`} style={folded ? { maxHeight: LONG_TEXT_PX } : undefined}>
        {children}
        {folded && <div className="pointer-events-none absolute inset-x-0 bottom-0 h-16 bg-gradient-to-t from-bg-elevated to-transparent" aria-hidden />}
      </div>
      {tall && (
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          className="mt-1 text-[12px] font-medium text-brand-300 hover:text-brand-200"
          aria-expanded={open}
          data-testid="long-text-toggle"
        >
          {open ? 'less' : 'more'}
        </button>
      )}
    </div>
  );
}

/** Slack attachments: images inline (through the Manager, with your token), others as chips. */
function SlackFiles({ files }: { files: NonNullable<SlackFullMessage['files']> }) {
  return (
    <div className="mb-2 flex flex-wrap gap-2">
      {files.map((f) =>
        f.mimetype.startsWith('image/') ? (
          <SlackImage key={f.id} file={f} />
        ) : (
          <a
            key={f.id}
            href={f.url}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1.5 rounded-md border border-border/70 px-2 py-1 text-[12px] text-fg-muted hover:text-fg"
          >
            <UIcon name="solar:paperclip-bold-duotone" size={13} aria-hidden />
            {f.name}
          </a>
        ),
      )}
    </div>
  );
}

/**
 * A WhatsApp photo, as the small preview Switchboard kept when it read the chat (not the original). A photo that was there but could not
 * be read yet says so, so a gap in the thread is never silent.
 */
function WhatsAppPhoto({ photo }: { photo: { key: string; chat: string } }) {
  const [failed, setFailed] = useState(false);
  const [zoom, setZoom] = useState(false);
  if (!photo.key || failed) {
    return (
      <span className="mb-2 inline-flex items-center gap-1.5 rounded-md border border-dashed border-border px-2 py-1 text-[12px] text-fg-muted" data-testid="whatsapp-photo-missing">
        <UIcon name="solar:gallery-linear" size={13} aria-hidden />
        Photo (no preview kept)
      </span>
    );
  }
  const src = api.whatsappPhotoUrl(photo.chat, photo.key);
  return (
    <>
      <button type="button" onClick={() => setZoom(true)} className="mb-2 block overflow-hidden rounded-lg border border-border/60" title="Photo" data-testid="whatsapp-photo">
        <img src={src} alt="Photo" loading="lazy" onError={() => setFailed(true)} className="block max-h-72 max-w-[24rem] object-contain" />
      </button>
      {zoom && <ImageViewer src={src} name="Photo" downloadHref={src} onClose={() => setZoom(false)} />}
    </>
  );
}

export { WhatsAppPhoto as WhatsAppPhotoForTest };

function SlackImage({ file }: { file: NonNullable<SlackFullMessage['files']>[number] }) {
  const [failed, setFailed] = useState(false);
  const [zoom, setZoom] = useState(false);
  if (failed) {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-md border border-dashed border-border px-2 py-1 text-[12px] text-fg-muted" title="Reconnect Slack in Preferences → Connectors to allow files">
        <UIcon name="solar:gallery-linear" size={13} aria-hidden />
        {file.name}: reconnect Slack to show images
      </span>
    );
  }
  return (
    <>
      <button type="button" onClick={() => setZoom(true)} className="overflow-hidden rounded-lg border border-border/60" title={file.name}>
        <img
          src={api.slackFileUrl(file.thumb || file.url)}
          alt={file.name}
          loading="lazy"
          onError={() => setFailed(true)}
          className="block max-h-72 max-w-[24rem] object-contain"
        />
      </button>
      {zoom && <ImageViewer src={api.slackFileUrl(file.url)} name={file.name} downloadHref={api.slackFileUrl(file.url)} onClose={() => setZoom(false)} />}
    </>
  );
}

/**
 * A message's attachments: images as thumbnails (click to view), anything
 * else as a chip that downloads. Images the HTML already shows inline are
 * not repeated.
 */
function GmailAttachments({ messageId, attachments, html, conn }: { messageId: string; attachments: GmailAttachment[]; html?: string; conn?: string }) {
  const [view, setView] = useState<GmailAttachment | null>(null);
  const shown = attachments.filter((a) => !(a.contentId && html && html.toLowerCase().includes(`cid:${a.contentId.toLowerCase()}`)));
  if (!shown.length) return null;
  const size = (n: number) => (n > 1_000_000 ? `${(n / 1_000_000).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1000))} KB`);
  return (
    <div className="mb-3" data-testid="gmail-attachments">
      <p className="mb-1.5 text-[11.5px] text-fg-subtle">
        {shown.length} attachment{shown.length === 1 ? '' : 's'}
      </p>
      <div className="flex flex-wrap gap-2">
        {shown.map((a) =>
          a.mimetype.startsWith('image/') && a.mimetype !== 'image/svg+xml' ? (
            <button
              key={a.id}
              type="button"
              onClick={() => setView(a)}
              title={`${a.name} · ${size(a.size)}`}
              className="group overflow-hidden rounded-lg border border-border/70 bg-bg-subtle/40"
            >
              <img src={api.gmailAttachmentUrl(messageId, a, false, conn)} alt={a.name} loading="lazy" className="block h-28 w-40 object-cover transition-transform group-hover:scale-[1.02]" />
              <span className="block max-w-[10rem] truncate px-2 py-1 text-left text-[11px] text-fg-muted">{a.name}</span>
            </button>
          ) : (
            <a
              key={a.id}
              href={api.gmailAttachmentUrl(messageId, a, a.mimetype !== 'application/pdf', conn)}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-2 rounded-lg border border-border/70 bg-bg-subtle/40 px-3 py-2 text-[12px] text-fg hover:border-brand-500/40"
            >
              <UIcon name={a.mimetype === 'application/pdf' ? 'solar:document-text-linear' : 'solar:paperclip-bold-duotone'} size={15} className="text-fg-muted" aria-hidden />
              <span className="max-w-[14rem] truncate">{a.name}</span>
              <span className="text-[11px] text-fg-subtle">{size(a.size)}</span>
            </a>
          ),
        )}
      </div>
      {view && (
        <ImageViewer
          src={api.gmailAttachmentUrl(messageId, view, false, conn)}
          name={`${view.name} · ${size(view.size)}`}
          downloadHref={api.gmailAttachmentUrl(messageId, view, true, conn)}
          onClose={() => setView(null)}
        />
      )}
    </div>
  );
}

/** The filter words, as a small popover off the search box: click one to add it. */
function QueryHelp({ onPick }: { onPick: (example: string) => void }) {
  return (
    <Popover
      align="end"
      trigger={({ open, toggle, ref }) => (
        <button
          ref={ref as React.RefObject<HTMLButtonElement>}
          type="button"
          onClick={toggle}
          aria-expanded={open}
          aria-label="Filter help"
          title="Filter like Gmail: from:, subject:, is:unread…"
          className="grid h-5 w-5 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg"
        >
          <UIcon name="solar:tuning-2-linear" size={14} aria-hidden />
        </button>
      )}
    >
      {(close) => (
        <div className="w-72 p-2" data-testid="query-help">
          <p className="px-1.5 pb-1.5 text-[12px] text-fg-muted">Filter like Gmail. Combine them; click one to add it.</p>
          <ul>
            {QUERY_HELP.map((h) => (
              <li key={h.example}>
                <button
                  type="button"
                  onClick={() => {
                    onPick(h.example);
                    close();
                  }}
                  className="flex w-full items-baseline gap-2 rounded-md px-1.5 py-1 text-left hover:bg-bg-muted"
                >
                  <code className="shrink-0 font-mono text-[12px] text-brand-400">{h.example}</code>
                  <span className="min-w-0 truncate text-[11.5px] text-fg-subtle">{h.means}</span>
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Popover>
  );
}

function PickBox({ state, label, onClick }: { state: 'none' | 'some' | 'all'; label: string; onClick: () => void }) {
  return (
    <button type="button" role="checkbox" aria-checked={state === 'all' ? true : state === 'some' ? 'mixed' : false} aria-label={label} title={label} onClick={onClick} data-testid="pick-all" className="mr-1 grid h-6 w-6 place-items-center rounded hover:bg-bg-muted">
      <span className={['grid h-[16px] w-[16px] place-items-center rounded-[4px] border', state === 'none' ? 'border-fg-subtle/70' : 'border-brand-500 bg-brand-500 text-bg'].join(' ')}>
        {state === 'all' && <UIcon name="solar:check-read-linear" size={12} aria-hidden />}
        {state === 'some' && <span className="h-[2px] w-2 rounded bg-bg" />}
      </span>
    </button>
  );
}

function BulkButton({ icon, label, onClick, k, title, iconOnly }: { icon: string; label: string; onClick: () => void; k?: string; title?: string; iconOnly?: boolean }) {
  return (
    <button type="button" onClick={onClick} aria-label={iconOnly ? title ?? label : undefined} title={k ? `${title ?? label} (${k})` : title ?? label} className="inline-flex h-6 shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-1 text-fg-muted hover:bg-bg-muted hover:text-fg">
      <UIcon name={icon} size={14} aria-hidden />
      {!iconOnly && label}
    </button>
  );
}

/**
 * The subject, on one line; "more" shows the rest. The toggle appears only
 * when the line is actually cut off, measured rather than guessed.
 */
function Subject({ title }: { title: string }) {
  const [open, setOpen] = useState(false);
  const [cut, setCut] = useState(false);
  const ref = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => !open && setCut(el.scrollWidth > el.clientWidth + 1);
    measure();
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(measure) : null;
    ro?.observe(el);
    return () => ro?.disconnect();
  }, [title, open]);
  return (
    <div className="flex min-w-0 items-baseline gap-2" data-testid="reader-subject">
      <h2
        ref={ref}
        title={open ? undefined : title}
        className={`min-w-0 flex-1 text-[19px] font-semibold leading-snug tracking-[-0.01em] text-fg ${open ? 'break-words' : 'truncate'}`}
      >
        {title}
      </h2>
      {(cut || open) && (
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          className="shrink-0 rounded px-1.5 py-0.5 text-[12px] text-fg-subtle hover:bg-bg-muted hover:text-fg"
          data-testid="subject-more"
        >
          {open ? 'less' : 'more'}
        </button>
      )}
    </div>
  );
}

/** Summary, Reply, Forward: the left end of the thread's toolbar. */
function ThreadTools({
  item,
  compose,
  onCompose,
  action,
  onAction,
  summary,
  onSummary,
  aiOff,
}: {
  item: InboxItem;
  compose: 'reply' | 'forward' | null;
  onCompose: (mode: 'reply' | 'forward') => void;
  /** The saved action being run, if any. */
  action?: string;
  onAction?: (a: CustomAction) => void;
  summary: SummaryState;
  onSummary?: () => void;
  aiOff?: boolean;
}) {
  const phone = useIsCompact();
  const tool = (active: boolean) =>
    `inline-flex items-center gap-1 rounded-md ${phone ? 'h-8 w-9 justify-center' : 'px-2 py-1'} text-[12px] transition-colors ${active ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg'}`;
  const iconSize = phone ? 18 : 14;
  return (
    <div className="flex items-center gap-1" role="toolbar" aria-label="Thread">
      {!aiOff && onSummary && <button
        type="button"
        onClick={onSummary}
        className={tool(!!summary.open)}
        data-testid="tool-summary"
        title={summary.kept ? (summary.kept.stale ? 'Summary (new messages since)' : 'Show the kept summary') : 'A short summary of the whole thread'}
        aria-label={phone ? (summary.open ? 'Hide summary' : 'Summary') : undefined}
      >
        <UIcon name="solar:stars-minimalistic-linear" size={iconSize} aria-hidden />
        {!phone && (summary.open ? 'Hide summary' : 'Summary')}
        {!summary.open && summary.kept && <span className={`h-1.5 w-1.5 rounded-full ${summary.kept.stale ? 'bg-warning' : 'bg-brand-400'}`} aria-hidden />}
      </button>}
      {(item.source === 'gmail' || item.source === 'outlook') && (
        <>
          <button type="button" onClick={() => onCompose('reply')} className={tool(compose === 'reply' && !action)} data-testid="tool-reply" title="Reply to everyone on the thread" aria-label={phone ? 'Reply' : undefined}>
            <UIcon name="solar:reply-linear" size={iconSize} aria-hidden />
            {!phone && 'Reply'}
          </button>
          <button type="button" onClick={() => onCompose('forward')} className={tool(compose === 'forward' && !action)} data-testid="tool-forward" title="Forward the thread" aria-label={phone ? 'Forward' : undefined}>
            <UIcon name="solar:forward-linear" size={iconSize} aria-hidden />
            {!phone && 'Forward'}
          </button>
          {onAction && <ThreadActionButtons item={item} active={action} onRun={onAction} />}
        </>
      )}
    </div>
  );
}

/**
 * Reply (to all) or forward an email, below the thread. "Generate" writes a
 * draft in your voice from the thread (and your instructions, if any); you
 * edit it, then send. Nothing goes out until you press Send.
 */
/** The thread's files (not the pictures its HTML shows), newest message's copy, once each. */
export function threadFilesOf(messages?: import('../lib/api').GmailFullMessage[]): ThreadFile[] {
  const out: ThreadFile[] = [];
  const seen = new Set<string>();
  for (const m of [...(messages ?? [])].reverse()) {
    if (m.draft) continue;
    const html = (m.html ?? '').toLowerCase();
    for (const a of m.attachments ?? []) {
      if (a.contentId && (a.inline || html.includes(`cid:${a.contentId.toLowerCase()}`))) continue;
      const key = `${a.name}|${a.size}`;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({ messageId: m.id, attachmentId: a.id, name: a.name, mimetype: a.mimetype, size: a.size });
    }
  }
  return out;
}
type ThreadFile = { messageId: string; attachmentId: string; name: string; mimetype: string; size: number };

const addrOf = (a: string) => (/<([^>]+)>/.exec(a)?.[1] ?? a).trim().toLowerCase();

/**
 * The magic wand, at the top right of the message box. One control instead of a
 * Generate button and a "what to say" box: nothing typed has the thread read and
 * a reply written; typed text is rewritten the way you would answer; and if some
 * of it is selected, only the selection is. While it writes, the wand becomes a
 * stop button (the model is stopped too and what you had stays).
 */
function MagicWand({ busy, selection, hasText, onRun, onCancel }: { busy: boolean; selection?: string; hasText: boolean; onRun: () => void; onCancel: () => void }) {
  const word = busy ? 'Stop' : selection ? 'Rewrite selection' : hasText ? 'Rewrite' : 'Write';
  const what = selection ? 'Rewrite the selected text the way you would say it' : hasText ? 'Rewrite your message the way you would answer, from the thread' : 'Write a reply from the thread, the way you would';
  return (
    <button
      type="button"
      // Mouse down would take the focus (and the selection) from the editor first.
      onMouseDown={(e) => e.preventDefault()}
      onClick={busy ? onCancel : onRun}
      title={busy ? 'Stop writing' : what}
      aria-label={busy ? 'Stop writing' : selection ? 'Rewrite selection' : hasText ? 'Rewrite message' : 'Write a reply'}
      data-testid="compose-generate"
      data-mode={busy ? 'busy' : selection ? 'selection' : hasText ? 'message' : 'write'}
      // In the editor's formatting row: an icon and its word, the height of the buttons beside it.
      className={`inline-flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 text-[12.5px] font-medium transition-colors ${busy ? 'bg-brand-500/15 text-brand-400' : 'text-brand-400 hover:bg-brand-500/10'}`}
    >
      {busy ? <Spinner size="sm" /> : <UIcon name="solar:magic-stick-3-bold-duotone" size={15} aria-hidden />}
      <span>{word}</span>
    </button>
  );
}

function EmailComposer({
  item,
  mode,
  threadFiles = [],
  onClose,
  onSent,
  initialHtml,
  preset,
}: {
  item: InboxItem;
  mode: 'reply' | 'forward';
  /** Text to start with (an undone send coming back). */
  initialHtml?: string;
  /** A saved action being run: its people are added and its message filled in (or drafted). */
  preset?: CustomAction;
  /** Files already in the thread (offered when a reply adds someone new). */
  threadFiles?: ThreadFile[];
  onClose: () => void;
  onSent: (text: string, generatedText?: string) => void;
}) {
  const queryClient = useQueryClient();
  // The body as the editor holds it (HTML); the text part is made from it.
  // A reply starts with the account's signature below (B6).
  const composerSources = useInbox().data?.sources ?? [];
  // The signature starts as the one the MAIL PROVIDER has for this account (Gmail's own, with its logo); the app's own text
  // signature (Toolkit, Writing) is the fallback for an account whose provider has none to give (Outlook), or while it is read.
  const ownSig = signatureHtml(
    mode === 'reply' ? composerSources.find((x) => (x.conn ?? x.source) === (item.conn ?? item.source))?.settings?.signature : undefined,
  );
  const providerSig = useQuery({
    queryKey: ['inbox-signature', item.id],
    queryFn: () => api.inboxSignature(item.id),
    enabled: mode === 'reply' && item.source === 'gmail',
    staleTime: 10 * 60_000,
    retry: 0,
  });
  const providerHtml = providerSig.data?.html ? signatureFromProvider(providerSig.data.html) : '';
  // With the provider's signature the editor holds NO signature: it is shown under the editor as the provider has it (the editor
  // rewrites the markup it holds, and that is what made the logo and the spacing differ from Gmail's own). Without one (Outlook), the
  // app's own text signature is in the editor as before.
  const [sigOff, setSigOff] = useState(false);
  const replySig = providerHtml ? '' : ownSig;
  // What was written here before you looked at another message (kept per
  // message): the text, the people, the instruction.
  const resumed = useRef(initialHtml === undefined ? readReplyDraft(item.id) : null);
  const back = resumed.current && resumed.current.mode === mode ? resumed.current : null;
  const [html, setHtml] = useState(initialHtml ?? back?.html ?? replySig);
  // The signature as the editor holds it. The editor rewrites a signature's markup the moment it shows it (Gmail's HTML especially), so
  // "the box still ends with the signature" cannot be a match against what was fetched: while the box holds only the signature, what
  // the editor says it is becomes the tail. It follows a provider signature arriving after the box opened.
  const sigTailRef = useRef(replySig.replace(/^<p><\/p>/, ''));
  const onEditorChange = (h: string) => {
    if (!providerHtml && !hasWrittenText(h, replySig)) sigTailRef.current = h.replace(/^<p><\/p>/, '');
    setHtml(h);
  };
  // The editor has rewritten the signature by the time it is on screen, and may not say so until you type. So ask it: while the box
  // holds only the signature, what the editor holds is the tail, whether or not it has reported a change yet.
  const readTail = () => {
    const live = editorIn(editorBox.current)?.getHTML();
    if (!providerHtml && live && !hasWrittenText(live, replySig)) sigTailRef.current = live.replace(/^<p><\/p>/, '');
  };
  useEffect(() => {
    const t = window.setTimeout(readTail, 150);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const swapped = useRef(false);
  useEffect(() => {
    // The provider's signature arrived after the box opened (its first read): put it where the starting signature was, and leave
    // everything you have typed alone. Not when you came back to a reply you were writing, or the box was opened with text.
    if (swapped.current || !providerHtml || mode !== 'reply' || initialHtml !== undefined || back?.html) return;
    swapped.current = true;
    // The starting (own text) signature leaves the editor; the provider's is shown under it. What was typed stays.
    const now = htmlNow.current;
    const tail = sigTailRef.current;
    sigTailRef.current = '';
    if (!hasWrittenText(now, ownSig)) setHtml('');
    else if (tail && now.endsWith(tail)) setHtml(now.slice(0, now.length - tail.length));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [providerHtml]);
  const [files, setFiles] = useState<MailAttachment[]>([]);
  // The earlier emails go under a reply by default (clients lose the thread without them); switching them off is a choice.
  const [noTrail, setNoTrail] = useState(back?.noTrail ?? false);
  const text = editorText(html);
  // Recipients: a reply starts as reply-all (from the server, without you)
  // and is yours to edit; a forward starts empty.
  const [toList, setToList] = useState<string[]>(back?.to ?? []);
  const [ccList, setCcList] = useState<string[]>(back?.cc ?? []);
  const [showCc, setShowCc] = useState((back?.cc?.length ?? 0) > 0);
  // What to ask the writer for (an action's instruction, or yours).
  const [hint, setHint] = useState(back?.hint ?? '');
  // One quiet line by default ("To Priya · Cc Dan +2"); the chips on demand.
  const [editingRcpt, setEditingRcpt] = useState(mode === 'forward');
  const defaults = useQuery({
    queryKey: ['inbox-reply-to', item.id],
    queryFn: () => api.inboxReplyTo(item.id),
    enabled: mode === 'reply',
    staleTime: 60_000,
    retry: 1,
  });
  const seeded = useRef(false);
  useEffect(() => {
    if (seeded.current) return;
    if (mode === 'reply' && !defaults.data) return;
    seeded.current = true;
    // Coming back to a reply in progress: it is kept as it was (people,
    // text), not seeded again from reply-all or the action.
    if (back && (back.to || back.cc)) return;
    const [to0, cc0] = mode === 'reply' && defaults.data ? [defaults.data.to, defaults.data.cc] : [[], []];
    const [to, cc] = preset ? mergeAdded(to0, cc0, preset.addTo ?? [], preset.addCc ?? []) : [to0, cc0];
    setToList(to);
    setCcList(cc);
    setShowCc(cc.length > 0);
    if (!preset) return;
    // Show who the action added, not just the one-line summary.
    setEditingRcpt(true);
    const said = (preset.text ?? '').trim();
    if (preset.generate && said) {
      setHint(said);
      if (!back?.html) generate.mutate({ hint: said, to: to.join(', ') });
    } else if (said && !initialHtml && !back?.html) {
      setHtml(textToHtml(said) + replySig);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [defaults.data, mode, preset]);
  // Kept as you write (a moment after the last change), so another message
  // and back, or a reload, finds it as it was. Leaving the message saves at
  // once, so the last words typed are not lost.
  const latest = useRef<() => void>(() => {});
  const sentOrClosed = useRef(false);
  latest.current = () => {
    if (sentOrClosed.current || (!seeded.current && mode === 'reply')) return;
    writeReplyDraft(item.id, { mode, actionId: preset?.id, html: hasWrittenText(html, replySig) ? html : undefined, to: toList, cc: ccList, hint: hint || undefined, noTrail: noTrail || undefined, generated: generatedText.current });
  };
  useEffect(() => {
    const t = window.setTimeout(() => latest.current(), 300);
    return () => window.clearTimeout(t);
  }, [html, toList, ccList, hint, noTrail, mode, preset?.id]);
  useEffect(() => () => latest.current(), []);
  const to = toList.join(', ');
  // A reply that adds someone who was not on the thread: they have not seen
  // its files. Offer them (all ticked) once someone new is added; a forward
  // carries them anyway.
  const original = useRef<Set<string> | null>(null);
  if (mode === 'reply' && defaults.data && !original.current) original.current = new Set([...defaults.data.to, ...defaults.data.cc].map(addrOf));
  const added = mode === 'reply' && original.current ? [...toList, ...ccList].filter((a) => !original.current!.has(addrOf(a))) : [];
  const offerFiles = mode === 'reply' && added.length > 0 && threadFiles.length > 0;
  const [carry, setCarry] = useState<Set<string> | null>(null);
  const carried = carry ?? new Set(threadFiles.map((f) => f.attachmentId));
  const carryList = offerFiles ? threadFiles.filter((f) => carried.has(f.attachmentId)) : [];
  const [generated, setGenerated] = useState(!!back?.generated);
  const generatedText = useRef<string | undefined>(back?.generated);
  const opened = useRef(Date.now());
  // The magic wand: nothing typed writes a reply from the thread; typed text is
  // rewritten the way you would answer; a selection rewrites only that passage.
  // The signature is never sent to the writer or rewritten.
  const editorBox = useRef<HTMLDivElement>(null);
  const htmlNow = useRef(html);
  htmlNow.current = html;
  const sigTail = sigTailRef.current && html.endsWith(sigTailRef.current) ? sigTailRef.current : '';
  const bodyHtml = (h: string) => (sigTail && h.endsWith(sigTail) ? h.slice(0, h.length - sigTail.length) : h);
  const bodyText = editorText(bodyHtml(html));
  const [picked, setPicked] = useState<MailSelection | null>(null);
  useEffect(() => {
    const look = () => setPicked((was) => {
      const now = selectionOf(editorBox.current);
      return was?.from === now?.from && was?.to === now?.to && was?.text === now?.text ? was : now;
    });
    const t = window.setInterval(look, 250);
    return () => window.clearInterval(t);
  }, []);
  // What the running rewrite is about, captured when it starts and read when it
  // arrives (maybe after you looked at another message and came back). Never
  // cleared by the arrival itself: `keep` and `onText` both read it.
  const rewriting = useRef<{ selected: MailSelection | null; before: string; htmlAtStart: string } | null>(null);
  // The message as it should be once `t` has arrived.
  const applyRewrite = (t: string, current: string) => {
    const r = rewriting.current;
    if (!r) return { html: textToHtml(t) + sigTail, generated: t };
    if (!r.selected) return { html: textToHtml(t) + sigTail, generated: t };
    return { html: replaceInHtml(current, r.selected.text, t), generated: r.before.replace(r.selected.text, t) };
  };
  // Writes for the message, not the box: look at another message meanwhile
  // and the reply is waiting here when you come back.
  const generate = useGeneration(
    item.id,
    (signal, o?: { hint?: string; to?: string; selected?: MailSelection | null }) => {
      const typed = bodyText.trim();
      const sel = typed ? o?.selected ?? null : null;
      rewriting.current = typed ? { selected: sel, before: typed, htmlAtStart: htmlNow.current } : null;
      return api.inboxCompose(
        item.id,
        mode,
        {
          hint: (o?.hint ?? hint).trim() || undefined,
          to: (o?.to ?? to).trim() || undefined,
          current: typed || undefined,
          selection: sel ? sel.text : undefined,
        },
        signal,
      );
    },
    (t) => {
      // Kept for the message while you are elsewhere: the draft as it was, rewritten.
      const out = applyRewrite(t, rewriting.current?.htmlAtStart ?? htmlNow.current);
      return { mode, html: out.html, generated: out.generated };
    },
    (t) => {
      const r = rewriting.current;
      setGenerated(true);
      // A selection goes back in place in the editor when its words are still where they were.
      if (r?.selected && replacePicked(editorBox.current, r.selected, t)) {
        generatedText.current = r.before.replace(r.selected.text, t);
        return;
      }
      const out = applyRewrite(t, htmlNow.current);
      setHtml(out.html);
      generatedText.current = out.generated;
    },
  );
  const send = useMutation({
    mutationFn: async () => {
      const body = text.trim();
      if (!toList.length && !ccList.length) throw new Error('Add at least one recipient.');
      // The signature block the editor holds at the end of the message: the server puts the mail provider's own in its place.
      const sigHeld = sigTailRef.current && html.endsWith(sigTailRef.current) ? sigTailRef.current : '';
      const prov = providerHtml && !sigOff ? providerHtml : '';
      const rich = {
        // A message with a signature goes as HTML (the signature is formatted, with its logo), whatever the words are.
        html: prov ? html || '<p></p>' : hasFormatting(html) || sigHeld ? html : undefined,
        signature: prov || sigHeld || undefined,
        files: outFiles(files),
        thread: carryList.map(({ messageId, attachmentId, name, mimetype }) => ({ messageId, attachmentId, name, mimetype })),
        noTrail: mode === 'reply' && noTrail,
      };
      // Held for undo (B7): the server waits a few seconds before sending.
      if (mode === 'reply') return api.inboxReply(item.id, body, { to: toList, cc: ccList }, rich, true);
      return api.inboxForward(item.id, [...toList, ...ccList], body, rich, true);
    },
    onSuccess: (r) => {
      void api.inboxActivity({ itemId: item.id, action: mode, via: preset ? 'action' : generated ? 'generated' : 'typed', secondsOpen: Math.round((Date.now() - opened.current) / 1000) });
      if (preset) void api.inboxActionUsed(preset.id).then(() => queryClient.invalidateQueries({ queryKey: ['inbox-actions'] }));
      else {
        // Who you added by hand: the third time the same people are added,
        // the app offers to save it as an action.
        const people = changes();
        if (people.addTo.length + people.addCc.length > 0)
          void api.inboxActionObserve({ itemId: item.id, mode, ...people, text: text.trim().slice(0, 4000) }).then((o) => {
            if (o.suggestion) window.dispatchEvent(new CustomEvent(ACTION_SUGGESTION_EVENT, { detail: { itemId: item.id, suggestion: o.suggestion } }));
            void queryClient.invalidateQueries({ queryKey: ['inbox-actions'] });
          });
      }
      if (r.outbox) {
        const keptHtml = html;
        trackOutbox(r.outbox, `${mode === 'reply' ? 'Reply' : 'Forward'}: ${item.title}`, r.undoSeconds ?? 10, () => {
          // Undone: the composer opens again with the text as it was.
          writeReplyDraft(item.id, { noTrail: noTrail || undefined });
          window.dispatchEvent(new CustomEvent('inbox:reopen-reply', { detail: { id: item.id, mode, html: keptHtml } }));
        });
        window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), ((r.undoSeconds ?? 10) + 3) * 1000);
      } else {
        window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['inbox'] }), 2500);
      }
      // Sent: nothing left to come back to (an undo opens it again).
      sentOrClosed.current = true;
      dropGeneration(item.id);
      clearReplyDraft(item.id);
      onSent(text.trim(), generatedText.current);
    },
  });
  // Outside the organisation, or a long list: named before it goes (B10).
  const [warned, setWarned] = useState<string[] | null>(null);
  const inboxAccounts = composerSources;
  const trySend = () => {
    if (send.isPending || (!toList.length && !ccList.length)) return;
    const domains = [...new Set(inboxAccounts.filter((x) => x.connected).map((x) => (x.account ?? '').split('@')[1] ?? '').filter(Boolean))];
    // On a reply, only people you added count as new outsiders: those
    // already on the thread were there before. A long list counts either way.
    const everyone = [...toList, ...ccList];
    const fresh = [
      ...sendWarnings(mode === 'reply' ? added : everyone, domains).filter((w) => w.includes('outside')),
      ...sendWarnings(everyone, []).filter((w) => !w.includes('outside')),
    ];
    if (fresh.length && !warned) return setWarned(fresh);
    setWarned(null);
    send.mutate();
  };
  // People this message adds (reply: beyond reply-all; forward: everyone), by field.
  const changes = () => {
    const was = original.current ?? new Set<string>();
    const fresh = (l: string[]) => (mode === 'reply' ? l.filter((a) => !was.has(addrOf(a))) : l);
    return { addTo: fresh(toList), addCc: fresh(ccList) };
  };
  const canSaveAction = !preset && (mode === 'forward' ? toList.length + ccList.length > 0 : added.length > 0);
  const saveAsAction = () => {
    const people = changes();
    window.dispatchEvent(
      new CustomEvent(EDIT_ACTION_EVENT, {
        detail: { itemId: item.id, initial: { name: '', mode, ...people, text: text.trim(), generate: false, keywords: [] } },
      }),
    );
  };
  const error = (send.error ?? generate.error) as Error | null;
  return (
    <div data-testid="email-composer" data-mode={mode} data-action={preset?.id}>
      <div className="rounded-xl border border-border/70 bg-bg shadow-sm focus-within:border-brand-500/50">
        <div className="flex items-center gap-2 border-b border-border/50 px-3.5 py-2 text-[12.5px]">
          <UIcon name={preset ? 'solar:bolt-linear' : mode === 'reply' ? 'solar:reply-linear' : 'solar:forward-linear'} size={14} className={preset ? 'text-brand-400' : 'text-fg-subtle'} aria-hidden />
          <span className="min-w-0 flex-1 truncate text-fg-muted">
            {mode === 'reply' ? 'Reply' : 'Forward'}
            {preset && <span className="text-fg"> · {preset.name}</span>}
          </span>
          {!showCc && (
            <button type="button" onClick={() => (setEditingRcpt(true), setShowCc(true))} className="rounded px-1.5 py-0.5 text-[11.5px] text-fg-subtle hover:bg-bg-muted hover:text-fg">
              Cc
            </button>
          )}
          <button type="button" onClick={() => { sentOrClosed.current = true; dropGeneration(item.id); clearReplyDraft(item.id); onClose(); }} aria-label="Discard" title="Discard" className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
            <UIcon name="solar:close-circle-linear" size={15} aria-hidden />
          </button>
        </div>
        <div className="border-b border-border/50 px-3.5 py-1.5" data-testid="recipients">
          {!editingRcpt && (toList.length || ccList.length || (mode === 'reply' && defaults.isLoading)) ? (
            <RecipientLine to={toList} cc={ccList} loading={mode === 'reply' && defaults.isLoading} onEdit={() => (setEditingRcpt(true), ccList.length && setShowCc(true))} />
          ) : (
            <>
              <AddressField label="To" list={toList} onChange={setToList} loading={mode === 'reply' && defaults.isLoading} autoFocus={mode === 'forward' || editingRcpt} />
              {showCc && <AddressField label="Cc" list={ccList} onChange={setCcList} />}
            </>
          )}
          {defaults.error && <p className="py-1 text-[11.5px] text-warning">Could not read the thread's recipients: add them yourself.</p>}
        </div>
        {offerFiles && (
          <div className="border-b border-border/50 bg-brand-500/[0.05] px-3.5 py-2 text-[12.5px]" data-testid="thread-files-offer">
            <p className="text-fg">
              {added.length === 1 ? `${added[0].replace(/\s*<.*$/, '')} was not on this thread.` : `${added.length} people were not on this thread.`} Attach its files?
            </p>
            <div className="mt-1.5 flex flex-wrap gap-1.5">
              {threadFiles.map((f) => {
                const on = carried.has(f.attachmentId);
                return (
                  <button
                    key={f.attachmentId}
                    type="button"
                    role="checkbox"
                    aria-checked={on}
                    onClick={() => {
                      const next = new Set(carried);
                      if (on) next.delete(f.attachmentId);
                      else next.add(f.attachmentId);
                      setCarry(next);
                    }}
                    className={`inline-flex max-w-[16rem] items-center gap-1.5 rounded-md border px-2 py-0.5 text-[11.5px] ${on ? 'border-brand-500/60 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted line-through decoration-fg-subtle/60'}`}
                  >
                    <UIcon name={on ? 'solar:check-square-linear' : 'solar:paperclip-linear'} size={13} className="shrink-0" aria-hidden />
                    <span className="truncate">{f.name}</span>
                    <span className="shrink-0 text-fg-subtle">{fmtSize(f.size)}</span>
                  </button>
                );
              })}
              {threadFiles.length > 1 && (
                <button
                  type="button"
                  onClick={() => setCarry(carried.size ? new Set() : new Set(threadFiles.map((f) => f.attachmentId)))}
                  className="rounded px-1.5 text-[11.5px] text-fg-subtle hover:text-fg"
                >
                  {carried.size ? 'None' : 'All'}
                </button>
              )}
            </div>
          </div>
        )}
        <MailEditor
          html={html}
          onChange={onEditorChange}
          files={files}
          onFiles={setFiles}
          autoFocus={mode === 'reply'}
          label={mode === 'reply' ? 'Reply' : 'Forward note'}
          placeholder={mode === 'reply' ? 'Write your reply, or tap the wand to have one written' : 'Add a note above the forwarded thread, or tap the wand'}
          onSend={() => (text.trim() || files.length) && trySend()}
          editorRef={editorBox}
          footer={providerHtml && !sigOff ? <ProviderSignature html={providerHtml} onRemove={() => setSigOff(true)} /> : undefined}
          wand={
            <MagicWand
              busy={generate.isPending}
              selection={picked?.text}
              hasText={!!bodyText.trim()}
              onCancel={generate.cancel}
              // Read live at the press, never the last poll: deselecting a moment ago means the whole message.
              onRun={() => generate.mutate({ selected: selectionOf(editorBox.current) })}
            />
          }
        />
        {mode === 'reply' && <MailTrail itemId={item.id} include={!noTrail} onInclude={(on) => setNoTrail(!on)} testId="reply-trail" />}
        <div className="flex flex-wrap items-center gap-2 border-t border-border/50 px-2.5 py-2">
          <span className="min-w-0 text-[11.5px] text-danger">{error?.message}</span>
          {warned && (
            <div className="basis-full rounded-md border border-warning/40 bg-warning/[0.06] px-2.5 py-1.5 text-[12.5px]" role="alert" data-testid="send-warning">
              {warned.map((w) => <p key={w} className="text-fg">{w}</p>)}
              <div className="mt-1 flex gap-2">
                <Button size="sm" variant="primary" onClick={trySend} data-testid="send-anyway">Send anyway</Button>
                <Button size="sm" variant="ghost" onClick={() => setWarned(null)}>Go back</Button>
              </div>
            </div>
          )}
          {canSaveAction && (
            <button type="button" onClick={saveAsAction} className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11.5px] text-fg-subtle hover:bg-bg-muted hover:text-fg" title="Save who you added and what you wrote as an action, to do it again in one click" data-testid="compose-save-action">
              <UIcon name="solar:bolt-linear" size={12} aria-hidden />
              Save as action
            </button>
          )}
          <Button size="sm" variant="primary" onClick={trySend} disabled={(!text.trim() && !files.length) || send.isPending || (!toList.length && !ccList.length)} data-testid="compose-send">
            {send.isPending ? 'Sending…' : mode === 'reply' ? 'Send reply' : 'Forward'}
            <Kbd size="sm" className="ml-1 border-white/40 bg-white/20 text-white shadow-none">⇧↵</Kbd>
          </Button>
        </div>
      </div>
    </div>
  );
}

/* ─────────────── New email (Inbox v2, B1) ─────────────── */

/** The domains that count as "inside" for the outside-recipients warning. */
function ownDomains(accounts: InboxSourceState[]): string[] {
  return [...new Set(accounts.map((a) => (a.account ?? '').split('@')[1] ?? '').filter(Boolean))];
}

/**
 * A new email: the same address fields, editor and keys as a reply, in a
 * window over the Inbox. From is one of the connected mail accounts. Sending
 * goes through the outbox (Undo for a few seconds); people outside your
 * organisation, or a long list, are named first.
 */
/* ─────────────── New: one composer for every account ─────────────── */

/**
 * "New" writes from any connected account: pick it in the "Send with" row
 * (opens on the one you are looking at). Email accounts get To/Cc, a
 * subject and the rich editor; Slack and Teams get a person and a message.
 */
function Compose({ accounts, preferred, initial, onClose, onSent }: { accounts: InboxSourceState[]; preferred?: string; initial?: Partial<NewEmailDraft>; onClose: () => void; onSent: (text: string) => void }) {
  const id = (a: InboxSourceState) => a.conn ?? a.source;
  const start = (initial?.from && accounts.find((a) => id(a) === initial.from)) || accounts.find((a) => id(a) === preferred) || accounts.find((a) => a.source === preferred) || accounts[0];
  const [via, setVia] = useState(start ? id(start) : '');
  const acct = accounts.find((a) => id(a) === via);
  const mail = acct?.source === 'gmail' || acct?.source === 'outlook';
  const kind = (a: InboxSourceState) => (a.source === 'gmail' ? 'Gmail' : a.source === 'outlook' ? 'Outlook' : a.source === 'slack' ? 'Slack' : 'Teams');
  const services = [...new Set(accounts.map((a) => a.source))];
  // The Slack directory takes a moment: start reading it as the composer opens.
  useQuery({ queryKey: ['slack-directory'], queryFn: api.slackDirectory, enabled: services.includes('slack'), staleTime: 10 * 60_000 });
  // Switching service and back keeps the account you had picked there.
  const [lastOf, setLastOf] = useState<Record<string, string>>({});
  useEffect(() => {
    if (acct) setLastOf((m) => (m[acct.source] === via ? m : { ...m, [acct.source]: via }));
  }, [acct, via]);
  return (
    <Modal open onClose={onClose} title={mail ? 'New email' : 'New message'} size={mail ? 'lg' : 'md'}>
      <div data-testid="compose">
        {accounts.length > 1 && (
          // One choice per service (Gmail, Outlook, Slack, Teams); which
          // account only when a service has more than one.
          <div className="mb-3 flex flex-wrap items-center gap-2" data-testid="compose-via">
            <div className="flex gap-0.5 rounded-xl bg-bg-muted/60 p-1 ring-1 ring-border/60" role="radiogroup" aria-label="Send with">
              {services.map((svc) => {
                const on = acct?.source === svc;
                const first = accounts.find((a) => a.source === svc)!;
                return (
                  <button
                    key={svc}
                    type="button"
                    role="radio"
                    aria-checked={on}
                    onClick={() => !on && setVia(lastOf[svc] ?? id(first))}
                    className={`flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-[12.5px] transition-colors ${on ? 'bg-bg-elevated text-fg shadow-sm ring-1 ring-brand-500/50' : 'text-fg-muted hover:text-fg'}`}
                    data-testid={`compose-via-${svc}`}
                  >
                    <SourceIcon source={svc} size={14} />
                    {kind(first)}
                  </button>
                );
              })}
            </div>
            {acct && accounts.filter((a) => a.source === acct.source).length > 1 && (
              <select
                value={via}
                onChange={(e) => setVia(e.target.value)}
                aria-label={`Which ${kind(acct)} account`}
                className="h-8 rounded-lg border border-border bg-bg-subtle/60 px-2 text-[12.5px] text-fg"
                data-testid="compose-account"
              >
                {accounts.filter((a) => a.source === acct.source).map((a) => (
                  <option key={id(a)} value={id(a)}>{a.account || kind(a)}</option>
                ))}
              </select>
            )}
          </div>
        )}
        {mail ? (
          <NewEmail key="mail" accounts={accounts.filter((a) => a.source === 'gmail' || a.source === 'outlook')} from={via} initial={initial} onClose={onClose} />
        ) : (
          <NewMessage key={via} conn={via} onClose={onClose} onSent={onSent} />
        )}
      </div>
    </Modal>
  );
}

/* ─────────────── New message (Slack, Teams) ─────────────── */

function NewMessage({ conn, onClose, onSent }: { conn: string; onClose: () => void; onSent: (text: string) => void }) {
  const [to, setTo] = useState('');
  const [text, setText] = useState('');
  const textRef = useRef<HTMLTextAreaElement>(null);
  // The wand: rewrites what you typed the way you would say it, or only the selected part. With
  // nothing typed there is no thread to go on, so it asks for a few words (or use Generate below).
  const wand = useTextWand({
    boxRef: textRef,
    value: text,
    setValue: setText,
    ask: async ({ current, selection, signal }) => {
      if (!current.trim()) throw new Error('Type a few words first and tap the wand to write them out, or use Generate below to have it written from an idea.');
      return (await api.inboxComposeDraft({ conn, kind: 'message', to: picked ? picked.realName || picked.name : to, current, selection, mode: 'rewrite' }, signal)).text;
    },
  });
  // A Slack person picked from the workspace: sent by id, so a name that
  // matches several people (or an email Slack does not share) still works.
  const [picked, setPicked] = useState<SlackPersonRef | null>(null);
  const teams = conn.startsWith('teams');
  const people = useQuery({ queryKey: ['slack-directory'], queryFn: api.slackDirectory, enabled: !teams, staleTime: 10 * 60_000 });
  const q = to.trim().toLowerCase();
  const matches = !teams && !picked && q.length >= 1
    ? (people.data?.people ?? []).filter((p) => [p.realName, p.name, p.handle].some((f) => f?.toLowerCase().includes(q))).slice(0, 6)
    : [];
  // Files for a Slack message: dropped on the box or picked. Teams cannot send them from here (the drop says so).
  const [files, setFiles] = useState<OutFile[]>([]);
  const [fileError, setFileError] = useState<string | null>(null);
  const pickFiles = useRef<HTMLInputElement>(null);
  const addFiles = async (list: File[]) => {
    setFileError(null);
    const next = [...files];
    let size = next.reduce((n, f) => n + f.size, 0);
    for (const f of list) {
      if (size + f.size > 50 * 1024 * 1024) {
        setFileError(`${f.name} is too large (50 MB at most together).`);
        continue;
      }
      size += f.size;
      next.push(await fileToOut(f));
    }
    setFiles(next);
  };
  const send = useMutation({
    mutationFn: () => api.chatMessage(conn, picked?.id ?? to.trim(), text.trim(), files.length ? files.map((f) => ({ name: f.name, mimetype: f.mimetype, data: f.data })) : undefined),
    onSuccess: () => (onSent(`Sent to ${picked ? (picked.realName || picked.name) : to.trim()}`), onClose()),
  });
  // Slack needs a picked person (names are ambiguous, emails often hidden).
  // Files alone are a message too (as in a Slack reply), but a person still has to be chosen.
  const ready = (teams ? !!to.trim() && !!text.trim() : !!picked && (!!text.trim() || files.length > 0)) && !send.isPending;
  return (
      <DropToAttach
        onFiles={(dropped) => void addFiles(dropped)}
        refuse={teams ? 'Files cannot be sent to Teams from here yet. Open the chat in Teams to share one.' : undefined}
      >
      <div data-testid="new-message" className="space-y-3">
        {picked ? (
          <div className="flex h-9 items-center gap-2 rounded-lg border border-border bg-bg-subtle/60 px-3 text-[13.5px] text-fg" data-testid="new-message-picked">
            <span className="flex-1 truncate">To: {picked.realName || picked.name}{picked.handle ? <span className="text-fg-subtle"> @{picked.handle}</span> : null}</span>
            <button type="button" aria-label="Change" onClick={() => (setPicked(null), setTo(''))} className="text-fg-subtle hover:text-fg">
              <UIcon name="solar:close-circle-linear" size={14} aria-hidden />
            </button>
          </div>
        ) : (
          <div className="relative">
            <input
              autoFocus
              value={to}
              onChange={(e) => setTo(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && matches.length > 0 && (e.preventDefault(), setPicked(matches[0]))}
              placeholder={teams ? 'To: their work email' : 'To: a name'}
              aria-label="To"
              className="h-9 w-full rounded-lg border border-border bg-bg-subtle/60 px-3 text-[13.5px] text-fg"
              data-testid="new-message-to"
            />
            {!teams && q && people.isLoading && (
              <p className="absolute inset-x-0 top-10 z-10 rounded-lg border border-border bg-bg-elevated px-3 py-2 text-[12.5px] text-fg-muted shadow-xl">Finding people…</p>
            )}
            {!teams && q && !people.isLoading && matches.length === 0 && (
              <p className="absolute inset-x-0 top-10 z-10 rounded-lg border border-border bg-bg-elevated px-3 py-2 text-[12.5px] text-fg-muted shadow-xl" data-testid="new-message-nobody">No one called “{to.trim()}” in Slack</p>
            )}
            {matches.length > 0 && (
              <ul className="absolute inset-x-0 top-10 z-10 max-h-56 overflow-y-auto rounded-lg border border-border bg-bg-elevated p-1 shadow-xl" role="listbox" data-testid="new-message-people">
                {matches.map((p) => (
                  <li key={p.id}>
                    <button type="button" role="option" aria-selected={false} onClick={() => setPicked(p)} className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] text-fg hover:bg-bg-muted">
                      <span className="truncate">{p.realName || p.name}</span>
                      {p.handle && <span className="truncate text-fg-subtle">@{p.handle}</span>}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
        <div className="relative">
          <div className="absolute right-2 top-2 z-10">
            <TextWandButton wand={wand} testId="new-message-wand" />
          </div>
          <textarea
            ref={textRef}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && (e.metaKey || e.ctrlKey) && ready && send.mutate()}
            placeholder="Message"
            aria-label="Message"
            rows={5}
            className="w-full resize-none rounded-lg border border-border bg-bg-subtle/60 py-2 pl-3 pr-11 text-[13.5px] text-fg"
            data-testid="new-message-text"
          />
        </div>
        {(files.length > 0 || !teams) && (
          <div className="flex flex-wrap items-center gap-1.5" data-testid="new-message-files">
            {files.map((f, i) => (
              <span key={`${f.name}-${i}`} className="inline-flex max-w-[16rem] items-center gap-1.5 rounded-md border border-border/70 bg-bg-muted/40 py-0.5 pl-2 pr-1 text-[11.5px] text-fg" data-testid="new-message-file">
                <UIcon name="solar:paperclip-linear" size={12} className="shrink-0 text-fg-subtle" aria-hidden />
                <span className="truncate">{f.name}</span>
                <span className="shrink-0 text-fg-subtle">{fmtSize(f.size)}</span>
                <button type="button" onClick={() => setFiles(files.filter((_, j) => j !== i))} aria-label={`Remove ${f.name}`} className="grid h-4 w-4 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
                  <UIcon name="solar:close-circle-linear" size={12} aria-hidden />
                </button>
              </span>
            ))}
            {!teams && (
              <button type="button" onClick={() => pickFiles.current?.click()} className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11.5px] text-fg-subtle hover:bg-bg-muted hover:text-fg" data-testid="new-message-attach">
                <UIcon name="solar:paperclip-linear" size={13} aria-hidden />
                Attach files
              </button>
            )}
            {fileError && <span className="text-[11.5px] text-danger">{fileError}</span>}
            <input
              ref={pickFiles}
              type="file"
              multiple
              className="sr-only"
              aria-label="Choose files"
              onChange={(e) => {
                if (e.target.files?.length) void addFiles(Array.from(e.target.files));
                e.currentTarget.value = '';
              }}
            />
          </div>
        )}
        <WandError error={wand.error} />
        {send.error && <p className="text-[12.5px] text-danger" role="alert">{(send.error as Error).message}</p>}
        <GenerateNew
          conn={conn}
          kind="message"
          to={picked ? (picked.realName || picked.name) : to}
          current={text}
          onWrite={(t, mode) => setText((old) => (mode === 'append' && old.trim() ? `${old.trimEnd()}\n\n${t}` : t))}
        />
        <div className="flex items-center justify-end gap-2">
          <span className="mr-auto text-[11.5px] text-fg-subtle">Sent as you, in your direct chat with them</span>
          <Button size="sm" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button size="sm" variant="primary" disabled={!ready} onClick={() => send.mutate()} data-testid="new-message-send">
            {send.isPending ? 'Sending…' : 'Send'}
          </Button>
        </div>
      </div>
      </DropToAttach>
  );
}

type NewEmailDraft = { from: string; toList: string[]; ccList: string[]; bccList: string[]; subject: string; html: string; files: MailAttachment[] };

function NewEmail({ accounts, onClose, initial, from: fromProp }: { accounts: InboxSourceState[]; onClose: () => void; initial?: Partial<NewEmailDraft>; from?: string }) {
  const [from, setFrom] = useState(fromProp ?? initial?.from ?? accounts[0]?.conn ?? accounts[0]?.source ?? '');
  // The account is chosen in the composer's "Send with" row.
  useEffect(() => {
    if (fromProp && fromProp !== from) pickFrom(fromProp);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fromProp]);
  const [toList, setToList] = useState<string[]>(initial?.toList ?? []);
  const [ccList, setCcList] = useState<string[]>(initial?.ccList ?? []);
  const [bccList, setBccList] = useState<string[]>(initial?.bccList ?? []);
  const [showCc, setShowCc] = useState(!!(initial?.ccList?.length || initial?.bccList?.length));
  const [subject, setSubject] = useState(initial?.subject ?? '');
  // The signature starts as the one the MAIL PROVIDER has for the account (Gmail's own, with its logo); the app's own text signature
  // is the fallback while it is read, and for an account whose provider has none to give (Outlook).
  const gmailConns = accounts.filter((a) => a.source === 'gmail').map((a) => a.conn ?? a.source);
  const provs = useQueries({
    queries: gmailConns.map((c) => ({ queryKey: ['account-signature', c], queryFn: () => api.accountSignature(c), staleTime: 10 * 60_000, retry: 0 })),
  });
  const provMap: Record<string, string> = {};
  gmailConns.forEach((c, i) => {
    const h = provs[i]?.data?.html;
    if (h) provMap[c] = signatureFromProvider(h);
  });
  const ownOf = (conn: string) => signatureHtml(accounts.find((a) => (a.conn ?? a.source) === conn)?.settings?.signature);
  // Where the provider has a signature the editor holds none (it is shown under the editor, as the provider has it).
  const sigFor = (conn: string) => (provMap[conn] ? '' : ownOf(conn));
  const [sigOffNew, setSigOffNew] = useState(false);
  const [html, setHtml] = useState(initial?.html ?? sigFor(initial?.from ?? accounts[0]?.conn ?? accounts[0]?.source ?? ''));
  const [files, setFiles] = useState<MailAttachment[]>(initial?.files ?? []);
  const [confirming, setConfirming] = useState<string[] | null>(null);
  const pickFrom = (conn: string) => {
    // A signature not yet edited follows the account.
    if (!hasWrittenText(html, sigFor(from)) || !editorText(html).trim()) setHtml(sigFor(conn));
    setFrom(conn);
    setSigOffNew(false);
  };
  const text = editorText(html);
  const everyone = [...toList, ...ccList, ...bccList];
  const onlySignature = !hasWrittenText(html, sigFor(from));
  // The wand (top right of the body): rewrites what you typed the way you would send it, or only
  // the selected part. The signature is never sent to the writer, and stays after the body.
  const mailBox = useRef<HTMLDivElement>(null);
  const htmlNow = useRef(html);
  htmlNow.current = html;
  const fromNow = useRef(from);
  fromNow.current = from;
  const swappedFor = useRef<Record<string, boolean>>({});
  useEffect(() => {
    // The provider's signature arrived after the box opened: the starting own text signature leaves the editor, typed text stays.
    const p = provMap[from];
    if (!p || swappedFor.current[from]) return;
    swappedFor.current[from] = true;
    if (initial?.html !== undefined) return;
    const cur = htmlNow.current;
    const own = ownOf(from);
    if (!hasWrittenText(cur, own)) setHtml('');
    else if (own && cur.endsWith(own)) setHtml(cur.slice(0, cur.length - own.length));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [provMap[from]]);
  // The signature the box still ends with (the account's provider signature, or the app's own text one, or none).
  const sigHeldNew = () => {
    const sig = sigFor(fromNow.current);
    return sig && html.endsWith(sig) ? sig : '';
  };
  const bodyOf = (h: string) => {
    const sig = sigFor(fromNow.current);
    return editorText(sig && h.endsWith(sig) ? h.slice(0, h.length - sig.length) : h);
  };
  const wand = useRichWand({
    editorBox: mailBox,
    body: () => (htmlNow.current === sigFor(fromNow.current) ? '' : bodyOf(htmlNow.current)),
    putBody: (t) => setHtml(textToHtml(t) + sigFor(fromNow.current)),
    ask: async ({ current, selection, signal }) => {
      // A selection in the signature is not part of the message: it is not sent to the writer.
      if (selection && !current.includes(selection.trim()) && editorText(sigFor(fromNow.current)).includes(selection.trim())) throw new Error('That is your signature. Select a part of the message to rewrite.');
      if (!current.trim() && !subject.trim()) throw new Error('Type a few words, or a subject, first and tap the wand to write it out, or use Generate below to have it written from an idea.');
      return (await api.inboxComposeDraft({ conn: from, kind: 'email', to: toList.join(', '), cc: ccList.join(', ') || undefined, subject, current: current.trim() || subject, selection, mode: 'rewrite' }, signal)).text;
    },
  });
  const send = useMutation({
    mutationFn: () =>
      api.inboxComposeNew(
        { from, to: toList, cc: ccList, bcc: bccList, subject, text: text.trim() },
        // The signature block the box ends with: the server puts the mail provider's own in its place, as Gmail stores it.
        { html: provMap[from] && !sigOffNew ? html || '<p></p>' : hasFormatting(html) || sigHeldNew() ? html : undefined, signature: provMap[from] && !sigOffNew ? provMap[from] : undefined, files: outFiles(files) },
      ),
    onSuccess: (r) => {
      // Kept, so Undo can put it back exactly as it was.
      const kept: NewEmailDraft = { from, toList, ccList, bccList, subject, html, files };
      trackOutbox(r.outbox, `To ${toList.join(', ') || ccList.join(', ')}`, r.undoSeconds, () => {
        window.dispatchEvent(new CustomEvent('inbox:reopen-new', { detail: kept }));
      });
      onClose();
    },
  });
  const trySend = () => {
    if (!everyone.length || send.isPending) return;
    const warn = sendWarnings(everyone, ownDomains(accounts));
    if (warn.length && !confirming) return setConfirming(warn);
    setConfirming(null);
    send.mutate();
  };
  return (
      <div data-testid="new-email" className="space-y-0">
        <div className="rounded-xl border border-border/70 bg-bg">
          <div className="relative border-b border-border/50 px-3.5 py-1.5">
            {!showCc && (
              <button type="button" onClick={() => setShowCc(true)} className="absolute right-2 top-2 z-10 rounded px-1.5 py-0.5 text-[11.5px] text-fg-subtle hover:bg-bg-muted hover:text-fg">Cc Bcc</button>
            )}
            <AddressField label="To" list={toList} onChange={setToList} autoFocus />
            {showCc && <AddressField label="Cc" list={ccList} onChange={setCcList} />}
            {showCc && <AddressField label="Bcc" list={bccList} onChange={setBccList} />}
          </div>
          <input value={subject} onChange={(e) => setSubject(e.target.value)} placeholder="Subject" aria-label="Subject"
            className="w-full border-b border-border/50 bg-transparent px-3.5 py-2 text-[13.5px] text-fg placeholder:text-fg-subtle focus:outline-none" />
          <MailEditor
            html={html}
            onChange={setHtml}
            files={files}
            onFiles={setFiles}
            label="Message"
            placeholder="Write your email"
            onSend={trySend}
            editorRef={mailBox}
            footer={provMap[from] && !sigOffNew ? <ProviderSignature html={provMap[from]} onRemove={() => setSigOffNew(true)} /> : undefined}
            wand={<TextWandButton wand={wand} testId="new-email-wand" inline />}
          />
          <WandError error={wand.error} />
          {confirming && (
            <div className="border-t border-warning/40 bg-warning/[0.06] px-3.5 py-2 text-[12.5px]" role="alert" data-testid="send-warning">
              {confirming.map((w) => <p key={w} className="text-fg">{w}</p>)}
              <div className="mt-1.5 flex gap-2">
                <Button size="sm" variant="primary" onClick={trySend} data-testid="send-anyway">Send anyway</Button>
                <Button size="sm" variant="ghost" onClick={() => setConfirming(null)}>Go back</Button>
              </div>
            </div>
          )}
          <div className="border-t border-border/50 px-2.5 py-2">
            <GenerateNew
              conn={from}
              kind="email"
              to={toList.join(', ')}
              cc={ccList.join(', ')}
              subject={subject}
              // The body without the signature: the signature is added back after, never sent to the model.
              current={onlySignature ? '' : editorText(sigFor(from) && html.endsWith(sigFor(from)) ? html.slice(0, html.length - sigFor(from).length) : html)}
              onWrite={(t, mode) =>
                setHtml((old) => {
                  // The signature stays at the end: new text goes in before it.
                  const sig = sigFor(from);
                  const body = sig && old.endsWith(sig) ? old.slice(0, old.length - sig.length) : old;
                  const had = editorText(body).trim();
                  return (mode === 'append' && had ? body + textToHtml(t) : textToHtml(t)) + sig;
                })
              }
            />
          </div>
          <div className="flex items-center gap-2 border-t border-border/50 px-2.5 py-2">
            <span className="min-w-0 flex-1 text-[11.5px] text-danger">{(send.error as Error | null)?.message}</span>
            <Button size="sm" variant="ghost" onClick={onClose}>Discard</Button>
            <Button size="sm" variant="primary" onClick={trySend} disabled={!everyone.length || ((!text.trim() || onlySignature) && !subject.trim() && !files.length) || send.isPending} data-testid="new-email-send">
              {send.isPending ? 'Sending…' : 'Send'}
              <Kbd size="sm" className="ml-1 border-white/40 bg-white/20 text-white shadow-none">⇧↵</Kbd>
            </Button>
          </div>
        </div>
        <p className="mt-2 text-[11.5px] text-fg-subtle">Sent from this Mac straight to {from.startsWith('gmail') ? 'Gmail' : 'Outlook'}. You can undo for a few seconds after pressing Send.</p>
      </div>
  );
}

/* ─────────────── Mentions / Other ─────────────── */

/** How many messages the leave-out rules keep out of a tab. An older server sends no foryou: it is You and Mentions together. */
function hiddenFor(h: { mentions: number; other: number; you?: number; foryou?: number } | undefined, tab: Split['tab']): number {
  if (!h || tab === 'all') return 0;
  if (tab === 'foryou') return h.foryou ?? (h.you ?? 0) + h.mentions;
  return h[tab] ?? 0;
}

/** The simple layout's tab for a kept one: For you, or Other (with its kind chip). */
export function simpleSplit(s: Split): Split {
  return s.tab === 'other' ? s : { tab: 'foryou' };
}

type Split = { tab: 'you' | 'mentions' | 'foryou' | 'other' | 'all'; kind?: string };
const SPLIT_KEY = 'jcode-manager.inbox-split';
function readSplit(): Split {
  try {
    const v = JSON.parse(window.localStorage.getItem(SPLIT_KEY) ?? 'null');
    if (v && ['you', 'mentions', 'foryou', 'other', 'all'].includes(v.tab)) return v;
  } catch {
    /* default */
  }
  return { tab: 'all' };
}

export const KIND_META: Record<string, { label: string; icon: string }> = {
  client: { label: 'Clients', icon: 'solar:case-round-linear' },
  team: { label: 'Team', icon: 'solar:users-group-rounded-linear' },
  announcement: { label: '@here', icon: 'solar:mention-circle-linear' },
  automated: { label: 'Automated', icon: 'solar:bolt-linear' },
  calendar: { label: 'Calendar', icon: 'solar:calendar-linear' },
  newsletter: { label: 'Newsletters', icon: 'solar:letter-linear' },
  code: { label: 'Code', icon: 'solar:code-square-linear' },
  meeting: { label: 'Meetings', icon: 'solar:microphone-3-linear' },
  other: { label: 'Other', icon: 'solar:inbox-linear' },
};


function SplitTabs({ split, onSplit, counts, trailing }: { split: Split; onSplit: (s: Split) => void; counts: ReturnType<typeof splitCounts>; trailing?: React.ReactNode }) {
  const tab = (id: Split['tab'], label: string, n: number, hint: string) => (
    <button
      type="button"
      role="tab"
      aria-selected={split.tab === id}
      onClick={() => onSplit({ tab: id })}
      title={hint}
      data-testid={`split-${id}`}
      className={[
        'inline-flex items-center gap-1.5 border-b-2 px-1 pb-1.5 text-[12.5px] transition-colors',
        split.tab === id ? 'border-brand-500 text-fg' : 'border-transparent text-fg-muted hover:text-fg',
      ].join(' ')}
    >
      {label}
      <span className="tabular-nums text-fg-subtle">{n}</span>
    </button>
  );
  const kinds = Object.entries(counts.kinds).sort((a, b) => b[1] - a[1]);
  const simple = useInboxSimple();
  return (
    <div className="px-4">
      <div role="tablist" aria-label="Split" className="flex items-center gap-4 border-b border-border/60" data-layout-row data-simple={simple ? 'true' : undefined}>
        {simple ? (
          <>
            {tab('foryou', 'For you', counts.forYou ?? counts.you + counts.mentions, 'Mail and messages that name you or were written to you: by name, in To, a DM or an @mention')}
            {tab('other', 'Other', counts.other, 'Everything else: copied to you, lists, automated mail, announcements. Nothing is hidden or lost.')}
          </>
        ) : (
          <>
        {tab('all', 'All', counts.all, 'Everything waiting on you')}
        {tab('you', 'You', counts.you, 'The sender spoke to you by name in what they wrote: "Hi Bhargava,", @you, or your name starting a line')}
        {tab('mentions', 'Mentions', counts.mentions, 'You are in To, or named further down (not where the sender greets you: that is You); Slack DMs and @mentions')}
        {tab('other', 'Other', counts.other, 'Copied, lists, automated mail, announcements')}
          </>
        )}
        {trailing && <span className="ml-auto flex items-center pb-1">{trailing}</span>}
      </div>
      {split.tab === 'other' && kinds.length > 1 && (
        <div className="flex flex-wrap gap-1 pt-2" data-testid="kind-chips">
          <KindChip active={!split.kind} label="All" onClick={() => onSplit({ tab: 'other' })} />
          {kinds.map(([k, n]) => (
            <KindChip key={k} active={split.kind === k} icon={KIND_META[k]?.icon} label={`${KIND_META[k]?.label ?? k} ${n}`} onClick={() => onSplit({ tab: 'other', kind: split.kind === k ? undefined : k })} />
          ))}
        </div>
      )}
      <div className="h-2" />
    </div>
  );
}

function KindChip({ active, label, icon, onClick }: { active: boolean; label: string; icon?: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11.5px] ${active ? 'border-brand-500/50 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted hover:text-fg'}`}
    >
      {icon && <UIcon name={icon} size={12} aria-hidden />}
      {label}
    </button>
  );
}

/**
 * The activity, folded into habits: per sender domain and kind, what is
 * usually done (and how fast), which sessions take it, and the person's own
 * reasons. Small enough to hand the assistant every time.
 */
export function summariseHabits(acts: import('../lib/api').InboxActivity[]) {
  const by = new Map<string, { from: string; kind: string; n: number; actions: Record<string, number>; fastDone: number; sessions: Record<string, number>; reasons: string[] }>();
  for (const a of acts) {
    const from = a.senderDomain || a.sender || '?';
    const key = `${from}|${a.category ?? ''}`;
    const h = by.get(key) ?? { from, kind: a.category ?? '', n: 0, actions: {}, fastDone: 0, sessions: {}, reasons: [] };
    if (a.action === 'why') {
      if (a.note && h.reasons.length < 3) h.reasons.push(a.note.slice(0, 160));
    } else {
      h.n++;
      h.actions[a.action] = (h.actions[a.action] ?? 0) + 1;
      if (a.action === 'done' && (a.secondsOpen ?? 99) <= 8) h.fastDone++;
      if (a.action === 'handover' && a.sessionId) h.sessions[a.sessionId] = (h.sessions[a.sessionId] ?? 0) + 1;
    }
    by.set(key, h);
  }
  return [...by.values()].sort((a, b) => b.n - a.n).slice(0, 40);
}

/**
 * The kept summary: shown at once (no model call), with who made it and when,
 * Edit to correct it (kept as yours), and Refresh when newer messages came in
 * or you want a fresh take.
 */
function SummaryPanel({ itemId, kept, busy, error, onRefresh }: { itemId: string; kept: import('../lib/api').InboxSummary | null; busy: boolean; error?: string; onRefresh: () => void }) {
  const queryClient = useQueryClient();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState('');
  const save = useMutation({
    mutationFn: (text: string) => api.inboxSummaryEdit(itemId, text),
    onSuccess: (r) => {
      queryClient.setQueryData(['inbox-summary', itemId], { summary: r.summary });
      setEditing(false);
    },
  });
  const when = kept ? new Date(kept.updatedAt).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' }) : '';
  return (
    <div className="mb-3 rounded-xl border border-brand-500/25 bg-brand-500/[0.06] px-4 py-3" data-testid="thread-summary" aria-live="polite">
      <div className="mb-1 flex items-center gap-1.5 text-[11px]">
        <UIcon name="solar:stars-minimalistic-bold-duotone" size={13} className="text-brand-400" aria-hidden />
        <span className="font-medium uppercase tracking-wider text-brand-400">Summary</span>
        {kept && !busy && (
          <span className="text-fg-subtle" data-testid="summary-meta">
            · {kept.edited ? 'corrected by you' : 'by AI'} · {when}
          </span>
        )}
        <span className="flex-1" />
        {kept && !busy && !editing && (
          <>
            <button type="button" onClick={() => (setDraft(kept.text), setEditing(true))} className="rounded px-1.5 py-0.5 text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="summary-edit">
              Edit
            </button>
            <button
              type="button"
              onClick={() => (!kept.edited || window.confirm('Replace your corrected summary with a new one?')) && onRefresh()}
              className="rounded px-1.5 py-0.5 text-fg-muted hover:bg-bg-muted hover:text-fg"
              title="Summarise again"
              data-testid="summary-refresh"
            >
              Refresh
            </button>
          </>
        )}
      </div>
      {kept?.stale && !busy && !editing && (
        <p className="mb-1.5 flex items-center gap-1.5 text-[12px] text-warning" data-testid="summary-stale">
          <UIcon name="solar:info-circle-linear" size={13} aria-hidden />
          New messages since this summary.
          <button type="button" onClick={onRefresh} className="underline underline-offset-2 hover:text-fg">
            Refresh
          </button>
        </p>
      )}
      {busy ? (
        <Spinner size="sm" label="Reading the thread" />
      ) : error ? (
        <p className="text-[12.5px] text-danger">{error}</p>
      ) : editing ? (
        <div>
          <textarea
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            rows={Math.min(10, Math.max(3, draft.split('\n').length + 1))}
            autoFocus
            aria-label="Correct the summary"
            className="w-full resize-y rounded-lg border border-border/70 bg-bg px-3 py-2 text-[13px] leading-relaxed text-fg focus:border-brand-500/50 focus:outline-none"
          />
          <div className="mt-1.5 flex items-center gap-2">
            <Button size="sm" variant="primary" onClick={() => save.mutate(draft)} disabled={!draft.trim() || save.isPending}>
              {save.isPending ? 'Saving…' : 'Save'}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setEditing(false)}>
              Cancel
            </Button>
            {save.error && <span className="text-[12px] text-danger">{(save.error as Error).message}</span>}
          </div>
        </div>
      ) : (
        // The summary is Markdown (bold, lists, links), like the assistant's answers.
        <MarkdownView source={kept?.text ?? ''} className="md-compact text-[13px] leading-relaxed text-fg" />
      )}
    </div>
  );
}

/**
 * A list of addresses as chips: remove one with its ×, add by typing and
 * pressing Enter, comma or Tab (or pasting a list). Backspace in an empty box
 * takes the last one back to edit.
 */
function AddressField({ label, list, onChange, loading, autoFocus }: { label: string; list: string[]; onChange: (l: string[]) => void; loading?: boolean; autoFocus?: boolean }) {
  const [draft, setDraft] = useState('');
  const [bad, setBad] = useState(false);
  // Suggestions from the addresses in your mail, as you type.
  const [hi, setHi] = useState(0);
  const [focused, setFocused] = useState(false);
  const q = draft.trim();
  const [debounced, setDebounced] = useState('');
  useEffect(() => {
    const t = window.setTimeout(() => setDebounced(q), 120);
    return () => window.clearTimeout(t);
  }, [q]);
  const suggestions = useQuery({
    queryKey: ['contacts', debounced],
    queryFn: () => api.contacts(debounced, 8),
    enabled: focused && debounced.length >= 1 && !/[,;]/.test(debounced),
    staleTime: 60_000,
    retry: 0,
  });
  const taken = new Set(list.map((a) => (/<([^>]+)>/.exec(a)?.[1] ?? a).trim().toLowerCase()));
  const options = focused && q && q === debounced ? (suggestions.data?.items ?? []).filter((c) => !taken.has(c.email)) : [];
  const pick = (c: import('../lib/api').Contact) => {
    onChange([...list, c.name ? `${c.name} <${c.email}>` : c.email]);
    setDraft('');
    setHi(0);
    setBad(false);
  };
  const commit = (raw: string) => {
    const parts = raw.split(/[,;\n]+/).map((p) => p.trim()).filter(Boolean);
    if (!parts.length) return true;
    const good = parts.filter((p) => /[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+/.test(p));
    const known = new Set(list.map((a) => (/<([^>]+)>/.exec(a)?.[1] ?? a).toLowerCase()));
    const add = good.filter((p) => !known.has((/<([^>]+)>/.exec(p)?.[1] ?? p).toLowerCase()));
    if (add.length) onChange([...list, ...add]);
    const ok = good.length === parts.length;
    setBad(!ok);
    return ok;
  };
  const display = (a: string) => {
    const m = /^\s*"?([^"<]+?)"?\s*<([^>]+)>\s*$/.exec(a);
    return m ? { name: m[1], email: m[2] } : { name: '', email: a };
  };
  return (
    <div className="flex flex-wrap items-center gap-1 py-1 text-[12.5px]" data-testid={`field-${label.toLowerCase()}`}>
      <span className="w-7 shrink-0 text-fg-subtle">{label}</span>
      {loading && <Spinner size="sm" label="Reading the thread" />}
      {list.map((a) => {
        const d = display(a);
        return (
          <span key={a} title={d.email} className="inline-flex max-w-[16rem] items-center gap-1 rounded-full bg-bg-muted py-0.5 pl-2 pr-1 text-fg">
            <span className="truncate">{d.name || d.email}</span>
            {d.name && <span className="truncate text-[11px] text-fg-subtle">{d.email}</span>}
            <button type="button" aria-label={`Remove ${d.email}`} onClick={() => onChange(list.filter((x) => x !== a))} className="grid h-4 w-4 shrink-0 place-items-center rounded-full text-fg-subtle hover:text-fg">
              <UIcon name="solar:close-circle-linear" size={12} aria-hidden />
            </button>
          </span>
        );
      })}
      <input
        value={draft}
        autoFocus={autoFocus}
        onChange={(e) => {
          setBad(false);
          setDraft(e.target.value);
          setHi(0);
          setFocused(true);
        }}
        onFocus={() => setFocused(true)}
        onKeyDown={(e) => {
          if (options.length) {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
              e.preventDefault();
              setHi((h) => (h + (e.key === 'ArrowDown' ? 1 : options.length - 1)) % options.length);
              return;
            }
            if (e.key === 'Enter' || e.key === 'Tab') {
              e.preventDefault();
              pick(options[hi % options.length]);
              return;
            }
            if (e.key === 'Escape') {
              e.preventDefault();
              setFocused(false);
              return;
            }
          }
          if ((e.key === 'Enter' || e.key === ',' || e.key === 'Tab' || e.key === ';') && draft.trim()) {
            e.preventDefault();
            if (commit(draft)) setDraft('');
          } else if (e.key === 'Backspace' && !draft && list.length) {
            setDraft(list[list.length - 1]);
            onChange(list.slice(0, -1));
          }
        }}
        onPaste={(e) => {
          const t = e.clipboardData.getData('text');
          if (/[,;\n]/.test(t)) {
            e.preventDefault();
            if (commit(t)) setDraft('');
          }
        }}
        onBlur={() => {
          setFocused(false);
          if (draft.trim() && commit(draft)) setDraft('');
        }}
        placeholder={list.length ? '' : 'Name or address'}
        aria-label={`${label} recipients`}
        aria-invalid={bad || undefined}
        aria-autocomplete="list"
        aria-expanded={options.length > 0}
        className={`h-6 min-w-[8rem] flex-1 bg-transparent px-1 text-fg placeholder:text-fg-subtle focus:outline-none ${bad ? 'text-danger' : ''}`}
      />
      {options.length > 0 && (
        <ul role="listbox" aria-label={`${label} suggestions`} className="mt-1 w-full overflow-hidden rounded-lg border border-border/70 bg-bg-elevated py-1 shadow-lg" data-testid={`suggest-${label.toLowerCase()}`}>
          {options.map((c, i) => (
            <li key={c.email}>
              <button
                type="button"
                role="option"
                aria-selected={i === hi % options.length}
                // Before the input's blur, which would commit the half-typed text.
                onMouseDown={(e) => (e.preventDefault(), pick(c))}
                className={`flex w-full items-center gap-2.5 px-3 py-1.5 text-left ${i === hi % options.length ? 'bg-brand-500/15' : 'hover:bg-bg-muted'}`}
              >
                <span className="grid h-6 w-6 shrink-0 place-items-center rounded-full bg-brand-500/15 text-[11px] font-semibold uppercase text-brand-300">{(c.name || c.email)[0]}</span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[12.5px] text-fg">{c.name || c.email}</span>
                  {c.name && <span className="block truncate text-[11.5px] text-fg-subtle">{c.email}</span>}
                </span>
                {c.sentTo > 0 && <span className="shrink-0 text-[10.5px] text-fg-subtle">you wrote</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/**
 * Recipients as one line: names, not addresses, the first few of each list
 * and "+N" for the rest. Click it (or Edit) to change them.
 */
function RecipientLine({ to, cc, loading, onEdit }: { to: string[]; cc: string[]; loading?: boolean; onEdit: () => void }) {
  const name = (a: string) => /^\s*"?([^"<]+?)"?\s*</.exec(a)?.[1] ?? (/<([^>]+)>/.exec(a)?.[1] ?? a);
  const part = (list: string[], max: number) => (list.length <= max ? list.map(name).join(', ') : `${list.slice(0, max).map(name).join(', ')} +${list.length - max}`);
  const all = [...to, ...cc].join('\n');
  return (
    <button
      type="button"
      onClick={onEdit}
      title={all}
      className="group flex w-full min-w-0 items-center gap-1.5 py-1 text-left text-[12.5px]"
      data-testid="recipient-line"
    >
      {loading ? (
        <Spinner size="sm" label="Reading the thread" />
      ) : (
        <span className="min-w-0 flex-1 truncate">
          <span className="text-fg-subtle">To </span>
          <span className="text-fg">{part(to, 2) || '—'}</span>
          {cc.length > 0 && (
            <>
              <span className="text-fg-subtle"> · Cc </span>
              <span className="text-fg-muted">{part(cc, 1)}</span>
            </>
          )}
        </span>
      )}
      <span className="shrink-0 rounded px-1.5 py-0.5 text-[11.5px] text-fg-subtle group-hover:bg-bg-muted group-hover:text-fg">Edit</span>
    </button>
  );
}

/**
 * Send or Discard on a Gmail draft, as it is: for one that already says what
 * you want (often written by an agent), without opening the editor. Both ask
 * first, naming who it goes to; the draft is sent or deleted in Gmail.
 */
function DraftActions({ item, message, onDone }: { item: InboxItem; message: ConversationMessage; onDone: () => void }) {
  const queryClient = useQueryClient();
  const who = [message.to, message.cc].filter(Boolean).join(', ');
  // "Send" asks first; the question carries the choice about the earlier emails (default: they go under it).
  const [asking, setAsking] = useState(false);
  const [noTrail, setNoTrail] = useState(false);
  const send = useMutation({
    mutationFn: () => api.inboxDraftSend(item.id, message.messageId!, { noTrail }),
    onSuccess: () => {
      void api.inboxActivity({ itemId: item.id, action: 'reply', via: 'draft' });
      window.setTimeout(() => (void queryClient.invalidateQueries({ queryKey: ['inbox'] }), void queryClient.invalidateQueries({ queryKey: ['inbox-drafts'] })), 2500);
      void queryClient.invalidateQueries({ queryKey: ['inbox-full', item.id] });
      onDone();
    },
  });
  const discard = useMutation({
    mutationFn: () => api.inboxDraftDiscard(item.id, message.messageId!),
    onSuccess: () => {
      window.setTimeout(() => (void queryClient.invalidateQueries({ queryKey: ['inbox'] }), void queryClient.invalidateQueries({ queryKey: ['inbox-drafts'] })), 2500);
      void queryClient.invalidateQueries({ queryKey: ['inbox-full', item.id] });
      onDone();
    },
  });
  const busy = send.isPending || discard.isPending;
  const error = (send.error ?? discard.error) as Error | null;
  if (send.isSuccess) return <span className="text-[11.5px] text-success" data-testid="draft-sent">Sent</span>;
  if (discard.isSuccess) return <span className="text-[11.5px] text-fg-subtle">Discarded</span>;
  return (
    <>
      <button
        type="button"
        disabled={busy || !who}
        onClick={() => setAsking((v) => !v)}
        className="inline-flex items-center gap-1 rounded-md bg-brand-500 px-2 py-0.5 text-[11.5px] font-medium text-white hover:bg-brand-600 disabled:opacity-50"
        title={who ? `Send as it is, to ${who}` : 'The draft has no recipients: edit it to add some'}
        data-testid="draft-send-now"
      >
        <UIcon name="solar:plain-linear" size={12} aria-hidden />
        {send.isPending ? 'Sending…' : 'Send'}
      </button>
      <button
        type="button"
        disabled={busy}
        onClick={() => window.confirm(`Discard this draft? It is deleted in ${item.source === 'outlook' ? 'Outlook' : 'Gmail'} too.`) && discard.mutate()}
        className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11.5px] text-fg-muted hover:bg-bg-muted hover:text-danger disabled:opacity-50"
        data-testid="draft-discard-now"
      >
        <UIcon name="solar:trash-bin-minimalistic-linear" size={12} aria-hidden />
        {discard.isPending ? 'Discarding…' : 'Discard'}
      </button>
      {asking && !busy && (
        <div className="basis-full rounded-md border border-border/70 bg-bg-muted/30 text-[12.5px]" data-testid="draft-send-ask">
          <p className="px-3.5 pt-2 text-fg">Send this draft as it is{who ? ` to ${who}` : ''}?</p>
          {item.source !== 'outlook' && <MailTrail itemId={item.id} include={!noTrail} onInclude={(on) => setNoTrail(!on)} compact testId="draft-send-trail" />}
          <div className="flex gap-2 border-t border-border/50 px-3 py-2">
            <Button size="sm" variant="primary" onClick={() => send.mutate()} data-testid="draft-send-confirm">Send</Button>
            <Button size="sm" variant="ghost" onClick={() => setAsking(false)}>Cancel</Button>
          </div>
        </div>
      )}
      {error && <span className="text-[11.5px] text-danger">{error.message}</span>}
    </>
  );
}

/**
 * A draft's HTML as the editor can hold it: just its body (Gmail wraps it in
 * <div dir="ltr"> and adds a signature block and a quoted thread, which stay
 * as they are, as editable text).
 */
function draftHtml(raw: string): string {
  const doc = new DOMParser().parseFromString(raw, 'text/html');
  doc.querySelectorAll('script,style,meta,title').forEach((n) => n.remove());
  return doc.body.innerHTML.trim();
}

/**
 * A Gmail draft, opened for editing where it sits in the thread: its
 * recipients and text as saved. Save draft puts it back in Gmail (still a
 * draft, still a reply on the thread); Send sends it as it now is.
 */
function DraftEditor({
  item,
  messageId,
  onClose,
  onDone,
}: {
  item: InboxItem;
  messageId: string;
  onClose: () => void;
  /** edit: the draft as opened and as saved/sent, when you changed it. */
  onDone: (sent: boolean, edit?: { before: string; after: string }) => void;
}) {
  const queryClient = useQueryClient();
  const draft = useQuery({
    queryKey: ['inbox-draft', item.id, messageId],
    queryFn: () => api.inboxDraft(item.id, messageId),
    staleTime: 0,
    retry: 1,
  });
  const [html, setHtml] = useState<string | null>(null);
  const [files, setFiles] = useState<MailAttachment[]>([]);
  const text = html === null ? null : editorText(html);
  const [toList, setToList] = useState<string[]>([]);
  const [ccList, setCcList] = useState<string[]>([]);
  useEffect(() => {
    if (draft.data && html === null) {
      // Its own HTML when it has one (pictures shown by cid are left as they
      // are and kept on save), otherwise its text.
      setHtml(draft.data.html ? draftHtml(draft.data.html) : textToHtml(draft.data.text));
      // Files, not the pictures its HTML shows (those stay in the body).
      const shown = (draft.data.html ?? '').toLowerCase();
      setFiles(
        (draft.data.files ?? [])
          .filter((f) => !(f.contentId && (f.inline || shown.includes(`cid:${f.contentId.toLowerCase()}`))))
          .map((f) => ({ name: f.name, mimetype: f.mimetype, size: f.size, kept: true as const })),
      );
      setToList(draft.data.to);
      setCcList(draft.data.cc);
    }
  }, [draft.data, html]);
  // The earlier emails go under a draft when it is sent (a saved draft is kept short); leaving them out is a choice.
  const [noTrail, setNoTrail] = useState(false);
  const save = useMutation({
    mutationFn: (send: boolean) =>
      api.inboxDraftSave(
        item.id,
        messageId,
        { text: text ?? '', to: toList, cc: ccList, send },
        { html: html && hasFormatting(html) ? html : undefined, files: outFiles(files), keep: keptNames(files), noTrail: noTrail || undefined },
      ),
    onSuccess: (_r, send) => {
      if (send) void api.inboxActivity({ itemId: item.id, action: 'reply', via: 'draft' });
      window.setTimeout(() => (void queryClient.invalidateQueries({ queryKey: ['inbox'] }), void queryClient.invalidateQueries({ queryKey: ['inbox-drafts'] })), 2500);
      void queryClient.invalidateQueries({ queryKey: ['inbox-full', item.id] });
      const before = draft.data?.text ?? '';
      const after = (text ?? '').trim();
      onDone(send, before.trim() && after && before.trim() !== after ? { before, after } : undefined);
    },
  });
  const discard = useMutation({
    mutationFn: () => api.inboxDraftDiscard(item.id, messageId),
    onSuccess: () => {
      window.setTimeout(() => (void queryClient.invalidateQueries({ queryKey: ['inbox'] }), void queryClient.invalidateQueries({ queryKey: ['inbox-drafts'] })), 2500);
      void queryClient.invalidateQueries({ queryKey: ['inbox-full', item.id] });
      onDone(false);
    },
  });
  const busy = save.isPending || discard.isPending;
  const ready = text !== null;
  const canSend = ready && !!text.trim() && toList.length + ccList.length > 0 && !save.isPending && !discard.isPending;
  return (
    <div className="rounded-xl border border-warning/40 bg-bg shadow-sm focus-within:border-brand-500/50" data-testid="draft-editor">
      <div className="flex items-center gap-2 border-b border-border/50 px-3.5 py-2 text-[12.5px]">
        <UIcon name="solar:pen-linear" size={14} className="text-fg-subtle" aria-hidden />
        <span className="min-w-0 flex-1 truncate text-fg-muted">Editing draft{draft.data?.subject ? ` · ${draft.data.subject}` : ''}</span>
        <button type="button" onClick={onClose} aria-label="Stop editing" title="Stop editing (the draft stays as it was)" className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
          <UIcon name="solar:close-circle-linear" size={15} aria-hidden />
        </button>
      </div>
      {draft.isLoading ? (
        <p className="flex items-center gap-2 px-3.5 py-4 text-[12.5px] text-fg-subtle">
          <Spinner size="sm" /> Opening the draft from {item.source === 'outlook' ? 'Outlook' : 'Gmail'}…
        </p>
      ) : draft.error ? (
        <p className="px-3.5 py-4 text-[12.5px] text-danger">{(draft.error as Error).message}</p>
      ) : (
        <>
          <div className="border-b border-border/50 px-3.5 py-1.5" data-testid="recipients">
            <AddressField label="To" list={toList} onChange={setToList} />
            <AddressField label="Cc" list={ccList} onChange={setCcList} />
          </div>
          <MailEditor html={html ?? ''} onChange={setHtml} files={files} onFiles={setFiles} autoFocus label="Draft" onSend={() => canSend && save.mutate(true)} />
          {/* An Outlook draft already holds the earlier emails in its own text: nothing to include or leave out. */}
          {item.source !== 'outlook' && <MailTrail itemId={item.id} include={!noTrail} onInclude={(on) => setNoTrail(!on)} testId="draft-trail" />}
          <div className="flex flex-wrap items-center gap-2 border-t border-border/50 px-2.5 py-2">
            <Button
              size="sm"
              variant="ghost"
              onClick={() => window.confirm(`Discard this draft? It is deleted in ${item.source === 'outlook' ? 'Outlook' : 'Gmail'} too.`) && discard.mutate()}
              disabled={busy}
              className="text-fg-muted hover:text-danger"
              data-testid="draft-discard"
            >
              <UIcon name="solar:trash-bin-minimalistic-linear" size={14} aria-hidden />
              {discard.isPending ? 'Discarding…' : 'Discard'}
            </Button>
            <span className="min-w-0 flex-1 text-[11.5px] text-danger">{((save.error ?? discard.error) as Error | null)?.message}</span>
            <Button size="sm" variant="outline" onClick={() => save.mutate(false)} disabled={!ready || busy} data-testid="draft-save">
              {save.isPending && !save.variables ? 'Saving…' : 'Save draft'}
            </Button>
            <Button size="sm" variant="primary" onClick={() => save.mutate(true)} disabled={!canSend} data-testid="draft-send">
              {save.isPending && save.variables ? 'Sending…' : 'Send'}
              <Kbd size="sm" className="ml-1 border-white/40 bg-white/20 text-white shadow-none">⇧↵</Kbd>
            </Button>
          </div>
        </>
      )}
    </div>
  );
}

/**
 * After you send or save a text you changed from a draft (the model's, or one
 * waiting in Gmail): what the changes say about how you write, and one to
 * three questions to confirm it. Each answer is a rule for later drafts
 * (kept in Toolkit → Writing, and in the assistant's memory); "just this
 * once" keeps nothing. It is a card under the thread, never in the way:
 * close it and nothing is learned.
 */
export function StyleCheck({ item, before, after, onClose }: { item: InboxItem; before: string; after: string; onClose: () => void }) {
  const look = useQuery({ queryKey: ['inbox-learn', item.id, after], queryFn: () => api.inboxLearn(item.id, before, after), staleTime: Infinity, retry: 0 });
  const [picked, setPicked] = useState<Record<number, number>>({});
  const save = useMutation({
    mutationFn: (rules: { text: string; source?: string }[]) => api.inboxStyleAdd(rules),
  });
  const qs = look.data?.questions ?? [];
  // Nothing worth asking: say nothing.
  if (look.data && (!look.data.changed || qs.length === 0)) return null;
  if (look.error) return null;
  const all = qs.length > 0 && qs.every((_, i) => picked[i] !== undefined);
  const rules = qs
    .map((q, i) => q.options[picked[i] ?? -1])
    .filter((o): o is NonNullable<typeof o> => !!o && !!o.rule.trim())
    .map((o) => ({ text: o.rule.trim(), source: o.source || undefined }));
  return (
    <div data-testid="style-check">
      <div className="rounded-xl border border-brand-500/30 bg-brand-500/[0.06] px-4 py-3">
        <div className="flex items-center gap-2">
          <UIcon name="solar:pen-new-square-linear" size={15} className="text-brand-400" aria-hidden />
          <p className="min-w-0 flex-1 text-[12.5px] font-medium text-fg">{save.isSuccess ? 'Got it' : 'You changed the draft. Should later drafts do the same?'}</p>
          <button type="button" onClick={onClose} aria-label="Close" title="Close (nothing is learned)" className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
            <UIcon name="solar:close-circle-linear" size={15} aria-hidden />
          </button>
        </div>
        {look.isLoading ? (
          <p className="mt-2 flex items-center gap-2 text-[12px] text-fg-subtle">
            <Spinner size="sm" /> Looking at what you changed…
          </p>
        ) : save.isSuccess ? (
          <p className="mt-1.5 text-[12px] text-fg-muted" data-testid="style-saved">
            {rules.length ? `Later drafts will: ${rules.map((r) => r.text).join('; ')}.` : 'Nothing kept: just this once.'} Edit in Toolkit → Writing.
          </p>
        ) : (
          <>
            {look.data!.observations.length > 0 && <p className="mt-1 text-[12px] text-fg-muted">{look.data!.observations.join(' · ')}</p>}
            <div className="mt-2.5 space-y-2.5">
              {qs.map((q, i) => (
                <div key={i}>
                  <p className="text-[12.5px] text-fg">{q.q}</p>
                  <div className="mt-1 flex flex-wrap gap-1.5" role="radiogroup" aria-label={q.q}>
                    {q.options.map((o, j) => (
                      <button
                        key={j}
                        type="button"
                        role="radio"
                        aria-checked={picked[i] === j}
                        onClick={() => setPicked((p) => ({ ...p, [i]: j }))}
                        className={[
                          'rounded-full border px-2.5 py-0.5 text-[12px] transition-colors',
                          picked[i] === j ? 'border-brand-500 bg-brand-500/20 text-fg' : 'border-border/70 text-fg-muted hover:border-brand-500/50 hover:text-fg',
                        ].join(' ')}
                      >
                        {o.label}
                      </button>
                    ))}
                  </div>
                </div>
              ))}
            </div>
            <div className="mt-3 flex items-center gap-2">
              <span className="min-w-0 flex-1 text-[11.5px] text-danger">{(save.error as Error | null)?.message}</span>
              <Button size="sm" variant="ghost" onClick={onClose}>
                Not now
              </Button>
              <Button size="sm" variant="primary" disabled={!all || save.isPending} onClick={() => save.mutate(rules)} data-testid="style-save">
                {save.isPending ? 'Saving…' : 'Remember'}
              </Button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}

/**
 * What the triage agent suggests for this item, above the thread: the ask in
 * one line, the suggestion as a button that does it, and why. Dismiss hides
 * it; both are remembered, so it learns what you take and what you do not.
 */
function TriageCard({
  itemId,
  item,
  triage,
  agent,
  canReply,
  onAccept,
  onDismiss,
  summary,
  onSummary,
  onOpenSession,
}: {
  itemId: string;
  /** The message, to rank which agents fit it. */
  item?: InboxItem;
  triage: import('../lib/api').InboxTriage;
  agent?: string;
  canReply: boolean;
  onAccept: () => void;
  onDismiss: () => void;
  /** The thread's summary, opened from the card (no separate button). */
  summary?: SummaryState;
  onSummary?: () => void;
  /** Opens the agent session (or loop) a routine handed this message to. */
  onOpenSession?: (id: string) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [learned, setLearned] = useState<string[] | null>(null);
  const meta = SUGGESTION_META[triage.suggestion];
  const label =
    triage.suggestion === 'handover' ? (agent ? `Hand to ${agent}` : 'Hand to an agent') : triage.suggestion === 'reply' && !canReply ? 'Reply below' : meta.label;
  if (editing) return <TriageEdit itemId={itemId} item={item} triage={triage} onClose={() => setEditing(false)} onSaved={(l) => (setEditing(false), setLearned(l))} />;
  const corrected = triage.decision === 'corrected';
  return (
    // Two rows, full width each: who it is from (left) and what to do
    // (right) on top, then the read itself under them. A long agent name
    // wraps inside its button rather than squeezing the text.
    <div className="mx-8 mt-4 rounded-xl border border-brand-500/25 bg-brand-500/[0.06] px-4 py-3 max-md:mx-4" data-testid="triage-card" data-suggestion={triage.suggestion}>
      <div className="flex items-start gap-x-3">
        <div className="flex min-w-[5rem] flex-1 items-center gap-2 pt-1.5">
          <UIcon name={corrected ? 'solar:pen-new-square-linear' : 'solar:stars-minimalistic-bold-duotone'} size={16} className="shrink-0 text-brand-400" aria-hidden />
          <span className="min-w-0 truncate text-[13px] font-medium text-fg" data-testid="triage-from">
            {item?.sender || (corrected ? 'Your correction' : 'Suggested')}
          </span>
        </div>
        <div className="ml-auto flex min-w-0 max-w-[75%] items-start gap-1.5" data-testid="triage-actions">
          {/* A long agent name wraps (three lines at most) in a narrower button, the same as the agent chip in the reader's actions. */}
          <Button size="sm" variant="outline" onClick={onAccept} data-testid="triage-accept" title={label} className="h-auto min-h-8 min-w-0 max-w-[14rem] py-1.5 text-left">
            <UIcon name={meta.icon} size={14} aria-hidden className="shrink-0" />
            <span className="line-clamp-3 min-w-0 whitespace-normal break-words leading-snug" data-testid="triage-accept-label">{label}</span>
          </Button>
          <button
            type="button"
            onClick={() => setEditing(true)}
            className="grid h-8 w-8 shrink-0 place-items-center rounded-md text-fg-muted hover:bg-bg-muted hover:text-fg"
            title="Edit: correct what is asked, how urgent, what to do. It learns from your version."
            aria-label="Edit the suggestion"
            data-testid="triage-edit"
          >
            <UIcon name="solar:pen-linear" size={16} aria-hidden />
          </button>
          <button
            type="button"
            onClick={onDismiss}
            className="grid h-8 w-8 shrink-0 place-items-center rounded-md text-fg-muted hover:bg-bg-muted hover:text-fg"
            title="Hide the AI panel. Bring it back from More."
            aria-label="Hide the AI panel"
            data-testid="triage-dismiss"
          >
            <UIcon name="solar:eye-closed-linear" size={16} aria-hidden />
          </button>
        </div>
      </div>
      <div className="mt-1.5 min-w-0">
        <p className="text-[13px] text-fg">{triage.ask}</p>
        <p className="mt-0.5 text-[11.5px] text-fg-subtle">
          {corrected && <span className="font-medium text-brand-300">Your correction · </span>}
          {triage.urgency === 'high' ? <span className="font-medium text-danger">Urgent · </span> : triage.urgency === 'low' ? 'Low priority · ' : ''}
          {!triage.forMe ? 'Not really for you · ' : ''}
          {corrected ? 'Next step' : 'Suggested'}: {label.toLowerCase()}
          {triage.reason ? ` (${triage.reason})` : ''}
        </p>
        {item && <RoutineLine item={item} onOpenSession={onOpenSession} />}
        {item && (
          <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
            <GroupChip item={item} />
            {onSummary && (
              <button
                type="button"
                onClick={onSummary}
                className={`inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11.5px] ${summary?.open ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg'}`}
                title={summary?.kept ? (summary.kept.stale ? 'Summary of the thread (new messages since)' : 'Summary of the whole thread') : 'A short summary of the whole thread'}
                data-testid="tool-summary"
              >
                <UIcon name="solar:document-text-linear" size={12} aria-hidden />
                {summary?.open ? 'Hide thread summary' : 'Thread summary'}
                {!summary?.open && summary?.kept && <span className={`h-1.5 w-1.5 rounded-full ${summary.kept.stale ? 'bg-warning' : 'bg-brand-400'}`} aria-hidden />}
              </button>
            )}
          </div>
        )}
        {learned && (
          <p className="mt-1 text-[11.5px] text-fg-muted" data-testid="triage-learned">
            {learned.length ? `Learned: ${learned.join('; ')}. Later reads of mail like this follow it.` : 'Saved. Later reads of mail like this follow it.'}
          </p>
        )}
      </div>
    </div>
  );
}

/** The AI read made earlier, kept for a message that is done, drafted or waiting on someone else. Nothing to click: it is a record. */
function PastRead({ triage }: { triage: import('../lib/api').InboxTriage }) {
  const done = triage.decision === 'accepted' ? ' You did it.' : triage.decision === 'dismissed' ? ' You dismissed it.' : '';
  return (
    <div className="mx-8 mt-4 rounded-xl border border-border/60 bg-bg-muted/40 px-4 py-3 max-md:mx-4" data-testid="past-read">
      <div className="flex items-center gap-2">
        <UIcon name="solar:stars-minimalistic-bold-duotone" size={16} className="shrink-0 text-fg-subtle" aria-hidden />
        <span className="text-[13px] font-medium text-fg">{triage.stale ? 'AI read of an earlier message' : 'AI read'}</span>
      </div>
      <p className="mt-1.5 text-[13px] text-fg">{triage.ask}</p>
      <p className="mt-0.5 text-[12px] text-fg-subtle">
        {triage.urgency === 'high' ? 'Urgent · ' : triage.urgency === 'low' ? 'Low priority · ' : ''}
        {!triage.forMe ? 'Not really for you · ' : ''}
        Suggested: {SUGGESTION_META[triage.suggestion].label.toLowerCase()}
        {triage.reason ? ` (${triage.reason})` : ''}.{done}
        {triage.stale ? ' A newer message came after this read.' : ''}
      </p>
    </div>
  );
}

const URGENCY_OPTIONS: { value: import('../lib/api').InboxTriage['urgency']; label: string }[] = [
  { value: 'high', label: 'Urgent' },
  { value: 'normal', label: 'Normal' },
  { value: 'low', label: 'Low' },
];

/**
 * Which agent a "hand to agent" goes to, optional: the sessions ranked as the
 * handover dialog ranks them (already on it, works in this project, working
 * now), searchable, and "Choose when handing over" for none.
 */
function AgentChoice({ item, value, onChange }: { item: InboxItem | null; value?: string; onChange: (id?: string) => void }) {
  return (
    <div className="min-w-0" data-testid="triage-agent">
      <AgentList item={item} value={value} onChange={onChange} none="Choose when handing over" compact testId="triage-agent-list" />
    </div>
  );
}

/**
 * Correcting the triage's read, in place: the ask, urgency, whether it is
 * for you, the next step, and an optional note on why ("only RH21415 is
 * ours"). Saved as your read, and as a lesson for later ones (and the
 * assistant's memory).
 */
function TriageEdit({
  itemId,
  item,
  triage,
  onClose,
  onSaved,
}: {
  itemId: string;
  item?: InboxItem;
  triage: import('../lib/api').InboxTriage;
  onClose: () => void;
  onSaved: (learned: string[]) => void;
}) {
  const queryClient = useQueryClient();
  const [ask, setAsk] = useState(triage.ask);
  const [urgency, setUrgency] = useState(triage.urgency);
  const [forMe, setForMe] = useState(triage.forMe);
  const [suggestion, setSuggestion] = useState(triage.suggestion);
  const [note, setNote] = useState(triage.correction ?? '');
  // Hand to agent: which one (optional; none means you choose when you hand it over).
  const [agentId, setAgentId] = useState<string | undefined>(triage.suggestion === 'handover' ? triage.sessionId : undefined);
  const save = useMutation({
    mutationFn: () =>
      api.inboxTriageCorrect(itemId, {
        ask: ask.trim(),
        urgency,
        forMe,
        suggestion,
        sessionId: suggestion === 'handover' ? agentId : undefined,
        reason: note.trim() ? note.trim().slice(0, 300) : suggestion === triage.suggestion ? triage.reason : undefined,
        note: note.trim() || undefined,
      }),
    onSuccess: (r) => {
      // Their corrected read, in every page and list that is loaded.
      const corrected = (i: InboxItem): InboxItem => (i.id === itemId ? { ...i, triage: { ...i.triage!, ...r.triage, decision: 'corrected' as const } } : i);
      patchInboxPages(queryClient, corrected);
      queryClient.setQueriesData<{ items?: InboxItem[] }>({ queryKey: ['inbox', 'whole'] }, (d) => (d && Array.isArray(d.items) ? { ...d, items: d.items.map(corrected) } : d));
      queryClient.setQueriesData<InboxItem | null>({ queryKey: ['inbox', 'item', itemId] }, (d) => (d ? corrected(d) : d));
      onSaved(r.learned);
    },
  });
  const pill = (on: boolean) =>
    `rounded-full border px-2.5 py-0.5 text-[12px] transition-colors ${on ? 'border-brand-500 bg-brand-500/20 text-fg' : 'border-border/70 text-fg-muted hover:border-brand-500/50 hover:text-fg'}`;
  return (
    <div className="mx-8 mt-4 rounded-xl border border-brand-500/40 bg-brand-500/[0.06] px-4 py-3 max-md:mx-4" data-testid="triage-edit-form">
      <p className="mb-2 flex items-center gap-2 text-[12.5px] font-medium text-fg">
        <UIcon name="solar:pen-new-square-linear" size={14} className="text-brand-400" aria-hidden />
        Correct the suggestion
        <span className="font-normal text-fg-subtle">· it learns from your version</span>
      </p>
      <label className="block text-[11.5px] text-fg-muted">
        What is asked
        <textarea
          value={ask}
          onChange={(e) => setAsk(e.target.value)}
          rows={2}
          autoFocus
          className="mt-1 block w-full resize-y rounded-md border border-border/60 bg-bg/60 px-2.5 py-1.5 text-[13px] text-fg focus:border-brand-500/50 focus:outline-none"
          aria-label="What is asked"
        />
      </label>
      <div className="mt-2.5 grid gap-2.5 sm:grid-cols-[auto_1fr]">
        <span className="pt-0.5 text-[11.5px] text-fg-muted">Next step</span>
        <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label="Next step">
          {(Object.keys(SUGGESTION_META) as (keyof typeof SUGGESTION_META)[]).map((k) => (
            <button key={k} type="button" role="radio" aria-checked={suggestion === k} onClick={() => setSuggestion(k)} className={pill(suggestion === k)}>
              {SUGGESTION_META[k].label}
            </button>
          ))}
        </div>
        {suggestion === 'handover' && (
          <>
            <span className="pt-1 text-[11.5px] text-fg-muted">Agent</span>
            <AgentChoice item={item ?? null} value={agentId} onChange={setAgentId} />
          </>
        )}
        <span className="pt-0.5 text-[11.5px] text-fg-muted">Urgency</span>
        <div className="flex flex-wrap items-center gap-1.5" role="radiogroup" aria-label="Urgency">
          {URGENCY_OPTIONS.map((o) => (
            <button key={o.value} type="button" role="radio" aria-checked={urgency === o.value} onClick={() => setUrgency(o.value)} className={pill(urgency === o.value)}>
              {o.label}
            </button>
          ))}
          <span className="mx-1 h-4 w-px bg-border/60" aria-hidden />
          <button type="button" role="switch" aria-checked={!forMe} onClick={() => setForMe(!forMe)} className={pill(!forMe)}>
            Not really for me
          </button>
        </div>
      </div>
      <label className="mt-2.5 block text-[11.5px] text-fg-muted">
        Why (optional, it remembers this)
        <input
          value={note}
          onChange={(e) => setNote(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && ask.trim() && !save.isPending && save.mutate()}
          placeholder="e.g. HDFC escalation lists: only the items for Equal matter; a reply, not a task"
          className="mt-1 h-8 w-full rounded-md border border-border/60 bg-bg/60 px-2.5 text-[12.5px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          aria-label="Why"
        />
      </label>
      <div className="mt-3 flex items-center gap-2">
        <span className="min-w-0 flex-1 text-[11.5px] text-danger">{(save.error as Error | null)?.message}</span>
        <Button size="sm" variant="ghost" onClick={onClose}>
          Cancel
        </Button>
        <Button size="sm" variant="primary" onClick={() => save.mutate()} disabled={!ask.trim() || save.isPending} data-testid="triage-save">
          {save.isPending ? 'Saving…' : 'Save and learn'}
        </Button>
      </div>
    </div>
  );
}

/**
 * A routine acted on this message by itself (done, ignore, snooze, task): say which, with Undo (back to the
 * inbox).
 */
function RuleNote({ item }: { item: InboxItem }) {
  const queryClient = useQueryClient();
  const undo = useMutation({
    mutationFn: () => api.inboxPatch(item.id, { status: 'pending' }),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    },
  });
  return (
    <div className="mx-8 mt-4 flex items-center gap-2 rounded-xl border border-border/60 bg-bg-muted/40 px-4 py-2 text-[12.5px] max-md:mx-4" data-testid="rule-note">
      <UIcon name="solar:bolt-linear" size={14} className="shrink-0 text-brand-400" aria-hidden />
      <span className="min-w-0 flex-1 text-fg">{item.triage?.auto}</span>
      {(item.status === 'done' || item.status === 'snoozed') && (
        <button type="button" onClick={() => undo.mutate()} className="rounded-md px-2 py-0.5 text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="rule-undo">
          Undo
        </button>
      )}
    </div>
  );
}

/**
 * The offer to make a pattern a rule: shown on a message from a sender you
 * have taken the same suggestion for three times. One click makes the rule;
 * "Not now" hides the offer for this session of the app.
 */
function RuleOfferCard({ item }: { item: InboxItem }) {
  const queryClient = useQueryClient();
  const state = useQuery({ queryKey: ['triage-rules'], queryFn: api.triageRules, staleTime: 30_000, retry: 0 });
  const sessionsList = useQuery({ queryKey: ['sessions', 'handover'], queryFn: () => api.sessions({ limit: 200 }), staleTime: 15_000 });
  const [hidden, setHidden] = useState(false);
  const offer = (state.data?.offers ?? []).find((o) => ruleMatches(o.match, item));
  const add = useMutation({
    mutationFn: () => {
      const s = offer?.sessionId && Array.isArray(sessionsList.data?.items) ? sessionsList.data.items.find((x) => x.sessionId === offer.sessionId) : undefined;
      return api.addTriageRule({ match: offer!.match, action: offer!.action, sessionId: offer!.sessionId, label: s ? sessionLabel(s) : undefined });
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['triage-rules'] });
      void queryClient.invalidateQueries({ queryKey: ['routines'] });
    },
  });
  if (!offer || hidden || offerHidden.has(offer.match + offer.action)) return null;
  const agent = offer.sessionId && Array.isArray(sessionsList.data?.items) ? sessionsList.data.items.find((x) => x.sessionId === offer.sessionId) : undefined;
  const what = offer.action === 'done' ? 'mark them done' : offer.action === 'task' ? 'make them tasks' : `hand them to ${agent ? sessionLabel(agent) : 'the same agent'}`;
  return (
    <div className="mx-8 mt-4 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-brand-500/30 bg-brand-500/[0.05] px-4 py-2.5 max-md:mx-4" data-testid="rule-offer">
      <UIcon name="solar:bolt-bold-duotone" size={16} className="shrink-0 text-brand-400" aria-hidden />
      <p className="min-w-0 flex-1 basis-48 text-[12.5px] text-fg">
        You have done this {offer.count} times for <code className="font-mono">{offer.match}</code>. Always {what}?
        <span className="block text-[11.5px] text-fg-subtle">This makes a routine. It will act on new messages as they arrive, and say so on each one. Pause or remove it any time in Toolkit → Routines.</span>
      </p>
      <Button size="sm" variant="outline" onClick={() => add.mutate()} disabled={add.isPending} data-testid="rule-offer-accept">
        Make it a routine
      </Button>
      <button
        type="button"
        onClick={() => {
          offerHidden.add(offer.match + offer.action);
          setHidden(true);
        }}
        className="rounded-md px-2 py-1 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg"
      >
        Not now
      </button>
    </div>
  );
}

// Offers put off with "Not now", until the app reloads.
const offerHidden = new Set<string>();

function ruleMatches(match: string, item: InboxItem) {
  return matchQuery(match, item, Date.now());
}

/**
 * Adding a Microsoft 365 account: pick the organisation (MoneyOne,
 * OneMoney, …) and sign in. Each organisation's app is known; its secret is
 * entered once per Mac, the first time, and kept in the keychain.
 */
export function AddMicrosoftAccount({
  busy,
  error,
  onClose,
  onConnect,
}: {
  busy: boolean;
  error: string | null;
  onClose: () => void;
  onConnect: (app: { org: string }) => void;
}) {
  const queryClient = useQueryClient();
  const orgs = useQuery({ queryKey: ['microsoft-orgs'], queryFn: api.microsoftOrgs });
  const [chosen, setChosen] = useState<string | null>(null);
  const [secret, setSecret] = useState('');
  const save = useMutation({
    mutationFn: () => api.microsoftOrgSecret(chosen!, secret.trim()),
    onSuccess: (d) => {
      queryClient.setQueryData(['microsoft-orgs'], d);
      setSecret('');
      onConnect({ org: chosen! });
    },
  });
  const list = Array.isArray(orgs.data?.items) ? orgs.data.items : [];
  const pick = chosen ?? list.find((o) => o.ready)?.domain ?? list[0]?.domain ?? null;
  const current = list.find((o) => o.domain === pick);
  const needsSecret = current && !current.ready;
  return (
    <Modal
      open
      onClose={onClose}
      title="Add a Microsoft 365 account"
      size="sm"
      footer={
        <div className="flex w-full items-center gap-2">
          <span className="min-w-0 flex-1 text-[12px] text-danger">{(save.error as Error | null)?.message ?? error}</span>
          <Button size="sm" variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button
            size="sm"
            variant="primary"
            disabled={!pick || busy || save.isPending || (needsSecret && !secret.trim())}
            onClick={() => (needsSecret ? (setChosen(pick), save.mutate()) : onConnect({ org: pick! }))}
            data-testid="ms-add-connect"
          >
            {busy || save.isPending ? 'Opening…' : 'Sign in'}
          </Button>
        </div>
      }
    >
      <div className="space-y-2" data-testid="ms-add">
        <p className="text-[12.5px] text-fg-muted">Which organisation is the account in?</p>
        {orgs.isLoading && <Spinner size="sm" label="Reading organisations" />}
        {list.map((o) => (
          <button
            key={o.domain}
            type="button"
            role="radio"
            aria-checked={pick === o.domain}
            onClick={() => (setChosen(o.domain), setSecret(''))}
            className={`flex w-full items-center gap-3 rounded-lg border px-3 py-2.5 text-left ${pick === o.domain ? 'border-brand-500/60 bg-brand-500/10' : 'border-border hover:bg-bg-muted/40'}`}
            data-testid={`ms-org-${o.domain}`}
          >
            <UIcon name="solar:buildings-2-linear" size={16} className="shrink-0 text-fg-muted" aria-hidden />
            <span className="min-w-0 flex-1">
              <span className="block text-[13px] font-medium text-fg">{o.label}</span>
              <span className="block text-[12px] text-fg-muted">@{o.domain}</span>
            </span>
            {!o.ready && <span className="shrink-0 text-[11px] text-fg-subtle">first time: needs its app secret</span>}
          </button>
        ))}
        {needsSecret && (
          <label className="block pt-1 text-[12px] text-fg-muted">
            {current!.label}&apos;s app secret, once on this Mac (Azure → App registrations → its app → Certificates &amp; secrets → the Value)
            <input
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
              type="password"
              autoFocus
              aria-label="Client secret"
              className="mt-1 h-9 w-full rounded-lg border border-border bg-bg-subtle/60 px-3 font-mono text-[12.5px] text-fg focus:border-brand-500/50 focus:outline-none"
            />
          </label>
        )}
      </div>
    </Modal>
  );
}

/**
 * Text with the Slack workspace's own emoji (:cool-doge:) drawn as their
 * images, at text size. Standard ones were already turned into emoji; a name
 * the workspace does not have stays as written.
 */
function CustomEmojiText({ text, slack = false }: { text: string; slack?: boolean }) {
  const dir = useQuery({ queryKey: ['slack-directory'], queryFn: api.slackDirectory, staleTime: 30 * 60_000, retry: 0, enabled: text.includes(':') });
  const emoji = dir.data?.emoji ?? {};
  // Links first (an address can hold ":"), then emoji in the text between.
  const withEmoji = (chunk: string, key: string): ReactNode[] => {
    if (!chunk.includes(':') || !Object.keys(emoji).length) return [chunk];
    const out: ReactNode[] = [];
    let last = 0;
    for (const m of chunk.matchAll(/:([a-z0-9_+'-]+):/gi)) {
      const url = emoji[m[1].toLowerCase()];
      if (!url) continue;
      out.push(chunk.slice(last, m.index));
      out.push(
        <img key={`${key}-${m.index}`} src={api.slackFileUrl(url)} alt={`:${m[1]}:`} title={`:${m[1]}:`} className="inline-block h-[1.35em] w-auto align-[-0.3em]" loading="lazy" />,
      );
      last = (m.index ?? 0) + m[0].length;
    }
    out.push(chunk.slice(last));
    return out;
  };
  // Links and custom emoji in a run of plain text.
  const run = (chunk: string, key: string): ReactNode =>
    linkParts(chunk).map((p, i) =>
      p.href ? (
        <a key={`${key}-${i}`} href={p.href} target="_blank" rel="noreferrer noopener" className="text-brand-400 underline decoration-brand-400/40 underline-offset-2 hover:decoration-brand-400" title={p.href} data-testid="body-link">
          {p.text}
        </a>
      ) : (
        <Fragment key={`${key}-${i}`}>{withEmoji(p.text, `${key}-${i}`)}</Fragment>
      ),
    );
  // A Slack message carries its own marks (*bold*, _italic_, ~strike~, code), drawn here as Slack draws them.
  const draw = (tokens: SlackToken[], key: string): ReactNode =>
    tokens.map((t, i) => {
      const k = `${key}.${i}`;
      switch (t.kind) {
        case 'text':
          return <Fragment key={k}>{run(t.text, k)}</Fragment>;
        case 'bold':
          return <strong key={k} className="font-semibold">{draw(t.children, k)}</strong>;
        case 'italic':
          return <em key={k}>{draw(t.children, k)}</em>;
        case 'strike':
          return <s key={k} className="opacity-80">{draw(t.children, k)}</s>;
        case 'code':
          return <code key={k} className="rounded bg-bg-muted/70 px-1 py-px font-mono text-[0.92em] text-fg-muted">{t.text}</code>;
        case 'block':
          return <code key={k} className="my-1 block overflow-x-auto whitespace-pre rounded-md bg-bg-muted/70 px-2.5 py-1.5 font-mono text-[0.92em] text-fg-muted">{t.text}</code>;
      }
    });
  return <>{slack ? draw(slackTokens(text), 'm') : run(text, 'm')}</>;
}

/**
 * Text cut into plain runs and links: "[label](https://…)" (how the
 * connectors keep a labelled link) and bare http(s) or www. addresses.
 * Trailing punctuation stays text. Only http(s) and mailto become links.
 */
export function linkParts(text: string): { text: string; href?: string }[] {
  const out: { text: string; href?: string }[] = [];
  const re = /\[([^\]\n]{1,300})\]\(((?:https?:\/\/|mailto:)[^\s)]+)\)|\b((?:https?:\/\/|www\.)[^\s<>"']+)/gi;
  let last = 0;
  for (const m of text.matchAll(re)) {
    const at = m.index ?? 0;
    if (at > last) out.push({ text: text.slice(last, at) });
    if (m[1]) {
      out.push({ text: m[1], href: m[2] });
      last = at + m[0].length;
      continue;
    }
    let url = m[3];
    // "see https://x.com/a." or "(https://x.com/a)": the stop is not the address.
    let trail = '';
    while (/[.,;:!?)\]}'"]$/.test(url)) {
      if (url.endsWith(')') && (url.match(/\(/g)?.length ?? 0) >= (url.match(/\)/g)?.length ?? 0)) break;
      trail = url.slice(-1) + trail;
      url = url.slice(0, -1);
    }
    out.push({ text: url, href: url.toLowerCase().startsWith('www.') ? `https://${url}` : url });
    if (trail) out.push({ text: trail });
    last = at + m[0].length;
  }
  if (last < text.length) out.push({ text: text.slice(last) });
  return out.length ? out : [{ text }];
}

/**
 * A meeting request in an Outlook thread: Accept, Maybe, Decline. Each tells the organizer (Outlook sends the reply), so the first
 * click says so and the answer given is shown. A cancelled meeting has nothing to answer.
 */
const INVITE_WORDS = { accepted: 'You accepted', tentative: 'You answered maybe', declined: 'You declined' } as const;
export function InviteBar({ itemId, messageId, invite }: { itemId: string; messageId: string; invite: NonNullable<import('../lib/api').GmailFullMessage['invite']> }) {
  const [given, setGiven] = useState<'accepted' | 'tentative' | 'declined' | null>(invite.response === 'none' ? null : invite.response);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState('');
  const send = async (answer: 'accept' | 'tentative' | 'decline', as: 'accepted' | 'tentative' | 'declined') => {
    setBusy(true);
    setNote('');
    try {
      const r = await api.inboxInviteRespond(itemId, messageId, answer);
      if (r.reconnect) setNote('Reconnect this Outlook account in Preferences, Connectors, to let Switchboard answer invites.');
      else setGiven(as);
    } catch (e) {
      setNote(e instanceof Error ? e.message : 'Could not send your answer');
    } finally {
      setBusy(false);
    }
  };
  if (invite.cancelled) return <p className="px-4 pb-2 pl-[3.25rem] text-[12px] text-fg-muted" data-testid="invite-cancelled">This meeting was cancelled.</p>;
  const btn = (label: string, answer: 'accept' | 'tentative' | 'decline', as: 'accepted' | 'tentative' | 'declined') => (
    <Button size="sm" variant={given === as ? 'primary' : 'ghost'} disabled={busy} onClick={() => void send(answer, as)} data-testid={`invite-${answer}`} aria-pressed={given === as}>
      {label}
    </Button>
  );
  return (
    <div className="flex flex-wrap items-center gap-1.5 px-4 pb-2 pl-[3.25rem]" role="group" aria-label="Answer this invite" data-testid="invite-bar">
      {btn('Accept', 'accept', 'accepted')}
      {btn('Maybe', 'tentative', 'tentative')}
      {btn('Decline', 'decline', 'declined')}
      <span className="text-[12px] text-fg-muted" role="status">{note || (given ? `${INVITE_WORDS[given]}. The organizer was told.` : 'Your answer is sent to the organizer.')}</span>
    </div>
  );
}

/**
 * Unsubscribe (Inbox v2, B4): leaves a mailing list the way its sender asked.
 * One-click lists are left at once; others get an unsubscribe email from the
 * same account; a plain web link is opened for the person to finish.
 */
function UnsubscribeButton({ itemId, sender }: { itemId: string; sender?: string }) {
  const [state, setState] = useState<'idle' | 'confirm' | 'busy' | 'done' | 'error'>('idle');
  const [msg, setMsg] = useState('');
  const go = async () => {
    setState('busy');
    try {
      const r = await api.inboxUnsubscribe(itemId);
      if (r.how === 'link' && r.link) {
        window.open(r.link, '_blank', 'noopener,noreferrer');
        setMsg('Opened the sender\'s page to finish');
      } else {
        setMsg(r.how === 'email' ? 'Unsubscribe email sent' : 'Unsubscribed');
      }
      setState('done');
    } catch (e) {
      setMsg(e instanceof Error ? e.message : 'Could not unsubscribe');
      setState('error');
    }
  };
  if (state === 'done' || state === 'error') {
    return <span className={`mt-1.5 shrink-0 text-[12px] ${state === 'error' ? 'text-danger' : 'text-fg-muted'}`} role="status">{msg}</span>;
  }
  if (state === 'confirm') {
    return (
      <span className="mt-0.5 flex shrink-0 items-center gap-1.5 text-[12px] text-fg-muted" role="group" data-testid="unsubscribe-confirm">
        Stop mail from {sender || 'this sender'}?
        <Button size="sm" variant="primary" onClick={() => void go()}>Unsubscribe</Button>
        <Button size="sm" variant="ghost" onClick={() => setState('idle')}>Cancel</Button>
      </span>
    );
  }
  return (
    <Button size="sm" variant="ghost" className="mt-0.5 shrink-0" onClick={() => setState('confirm')} disabled={state === 'busy'} data-testid="unsubscribe">
      Unsubscribe
    </Button>
  );
}

/**
 * Attachments panel (Inbox v2, B9): a paperclip in the thread header lists
 * every file in the conversation, newest last, each opening or downloading
 * as it does under its message, and "Download all" as one zip.
 */
function AttachmentsPanel({ itemId, files }: { itemId: string; files: (GmailAttachment & { messageId: string; from: string; date: string; conn?: string })[] }) {
  const size = (n: number) => (n > 1_000_000 ? `${(n / 1_000_000).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1000))} KB`);
  const label = `${files.length} file${files.length === 1 ? '' : 's'} in this conversation`;
  return (
    <Popover
      align="end"
      trigger={({ open, toggle, ref }) => (
        <button
          ref={ref as React.RefObject<HTMLButtonElement>}
          type="button"
          onClick={toggle}
          aria-expanded={open}
          aria-label={label}
          title={label}
          data-testid="attachments-panel"
          className="mt-0.5 inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-1.5 text-[12px] text-fg-subtle hover:bg-bg-muted hover:text-fg"
        >
          <UIcon name="solar:paperclip-linear" size={16} aria-hidden />
          {files.length}
        </button>
      )}
    >
      <div className="w-80 p-2" data-testid="attachments-list">
        <div className="mb-1.5 flex items-center justify-between px-1">
          <span className="text-[12px] text-fg-muted">{label}</span>
          {files.length > 1 && (
            <a href={api.inboxAttachmentsZipUrl(itemId)} download className="text-[12px] text-brand-600 hover:underline" data-testid="attachments-download-all">
              Download all
            </a>
          )}
        </div>
        <ul className="max-h-80 overflow-y-auto">
          {files.map((a) => {
            const viewable = a.mimetype.startsWith('image/') && a.mimetype !== 'image/svg+xml' || a.mimetype === 'application/pdf';
            return (
              <li key={`${a.messageId}-${a.id}`} className="flex items-center gap-2 rounded-md px-1 py-1.5 hover:bg-bg-muted">
                {a.mimetype.startsWith('image/') && a.mimetype !== 'image/svg+xml' ? (
                  <img src={api.gmailAttachmentUrl(a.messageId, a, false, a.conn)} alt="" loading="lazy" className="h-8 w-8 shrink-0 rounded object-cover" />
                ) : (
                  <UIcon name={a.mimetype === 'application/pdf' ? 'solar:document-text-linear' : 'solar:file-linear'} size={18} className="shrink-0 text-fg-muted" aria-hidden />
                )}
                <a href={api.gmailAttachmentUrl(a.messageId, a, !viewable, a.conn)} target="_blank" rel="noreferrer" className="min-w-0 flex-1">
                  <span className="block truncate text-[12.5px] text-fg">{a.name}</span>
                  <span className="block truncate text-[11px] text-fg-subtle">{size(a.size)} · {a.from.replace(/<.*>/, '').trim()}</span>
                </a>
                <a href={api.gmailAttachmentUrl(a.messageId, a, true, a.conn)} download aria-label={`Download ${a.name}`} title="Download" className="grid h-6 w-6 shrink-0 place-items-center rounded text-fg-subtle hover:text-fg">
                  <UIcon name="solar:download-minimalistic-linear" size={14} aria-hidden />
                </a>
              </li>
            );
          })}
        </ul>
      </div>
    </Popover>
  );
}

/**
 * More folders (Inbox v2, B2): under a mail account, collapsed until asked
 * (U3). Opening it lists Starred, Sent, Drafts, All mail, Spam, Trash and the
 * account's own labels or folders, read from the service; picking one
 * browses it live.
 */
function MoreFolders({
  conn,
  source,
  several,
  filter,
  onFilter,
  row,
  pinned = [],
}: {
  conn: string;
  source: InboxSource;
  several: boolean;
  filter: InboxFilter;
  onFilter: (f: InboxFilter) => void;
  row: (selected: boolean, depth?: number) => string;
  /** Starred folders (shown beside Inbox); the star here adds or removes one. */
  pinned?: string[];
}) {
  const openConnector = openConnectorWith(onFilter);
  const inThis = filter.mailbox?.conn === conn;
  const [open, setOpen] = useState(inThis);
  const queryClient = useQueryClient();
  const pin = useMutation({
    mutationFn: (b: { id: string; name: string; on: boolean }) => api.inboxPinFolder(conn, b.id, b.name, b.on),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
  });
  const boxes = useQuery({ queryKey: ['inbox-mailboxes', conn], queryFn: () => api.inboxMailboxes(conn), enabled: open, staleTime: 10 * 60_000 });
  const icon = (b: { id: string; name: string; system?: boolean }) =>
    !b.system ? 'solar:tag-linear'
      : /star|flag/i.test(b.name) ? 'solar:star-linear'
      : /sent/i.test(b.name) ? 'solar:plain-2-linear'
      : /draft/i.test(b.name) ? 'solar:pen-linear'
      : /spam|junk/i.test(b.name) ? 'solar:danger-circle-linear'
      : /trash|deleted/i.test(b.name) ? 'solar:trash-bin-minimalistic-linear'
      : 'solar:archive-linear';
  return (
    <div data-testid={`more-folders-${conn}`}>
      <button type="button" className={`${row(false, 1)} !text-[12px]`} onClick={() => setOpen(!open)} aria-expanded={open}>
        <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={12} aria-hidden className="shrink-0" />
        <span className="flex-1">More folders</span>
      </button>
      {open && (
        <ul className="space-y-0.5">
          {boxes.isLoading && <li className="pl-8 py-1"><Spinner size="sm" label="Reading folders" /></li>}
          {boxes.isError && <li className="pl-8 py-1 text-[12px] text-fg-subtle">Could not read the folders</li>}
          {(boxes.data?.folders ?? []).map((b) => (
            <li key={b.id} className="group/folder relative">
              <button
                type="button"
                {...(source !== 'github' && !/^(SENT|DRAFT|SPAM)$/.test(b.id) && !/^(Sent Items|Drafts|Junk Email)$/.test(b.name) ? dropProps(conn, b.id, b.name) : {})}
                className={`${row(inThis && filter.mailbox?.id === b.id, 1)} pr-7`}
                onClick={() => openConnector({ ...filter, source, conn: several ? conn : undefined, folder: undefined, chats: undefined, person: undefined, mailbox: { conn, id: b.id, name: b.name } })}
              >
                <UIcon name={icon(b)} size={14} aria-hidden className="shrink-0" />
                <span className="min-w-0 flex-1 truncate">{b.name}</span>
              </button>
              {(() => {
                const on = pinned.includes(b.id);
                return (
                  <button
                    type="button"
                    onClick={() => pin.mutate({ id: b.id, name: b.name, on: !on })}
                    disabled={pin.isPending}
                    aria-label={on ? `Unstar ${b.name}` : `Star ${b.name}: show it beside Inbox`}
                    title={on ? 'Starred: shown beside Inbox. Click to remove' : 'Star: show it beside Inbox'}
                    aria-pressed={on}
                    className={`absolute right-1 top-1/2 grid h-6 w-6 -translate-y-1/2 place-items-center rounded-md hover:bg-bg-muted ${on ? 'text-warning' : 'text-fg-subtle opacity-0 focus:opacity-100 group-hover/folder:opacity-100'}`}
                    data-testid={`star-folder-${b.id}`}
                  >
                    <UIcon name={on ? 'solar:star-bold' : 'solar:star-linear'} size={13} aria-hidden />
                  </button>
                );
              })()}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/**
 * A rail folder that takes emails dragged from the list (same account only):
 * highlighted while one hovers over it, moved there on drop.
 */
function dropProps(conn: string, to: string, name: string) {
  const over = (e: React.DragEvent<HTMLElement>, on: boolean) => e.currentTarget.toggleAttribute('data-drop-over', on);
  return {
    'data-drop-folder': to,
    onDragOver: (e: React.DragEvent<HTMLElement>) => {
      if (!dragFor(conn)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
      over(e, true);
    },
    onDragLeave: (e: React.DragEvent<HTMLElement>) => over(e, false),
    onDrop: (e: React.DragEvent<HTMLElement>) => {
      over(e, false);
      const d = readDrop(e);
      endMailDrag();
      if (!d || d.conn !== conn) return;
      e.preventDefault();
      requestMove({ ...d, to, name });
    },
  };
}

/** A conversation from the chats browser, shown as a row and read as an item. */
function chatAsItem(conn: string, c: ChatSummary): InboxItem {
  const source = conn.split('~')[0] as InboxSource;
  const channel = c.kind === 'dm' ? 'Direct message' : c.kind === 'group' ? `Group: ${c.name}` : c.kind === 'meeting' ? `Meeting: ${c.name}` : c.name;
  // A chat row reads like Slack's: the name, then the last line said.
  const last = c.preview ? (c.lastFrom && c.kind !== 'dm' ? `${c.lastFrom}: ${c.preview}` : c.preview) : '';
  const row = {
    id: c.itemId,
    source,
    conn,
    // Apps' posts are not in Slack search, so a quiet line may still be busy:
    // the kind of conversation stands in, never a wrong "no messages".
    title: last || kindLabel(c.kind, c.private),
    summary: last ? kindLabel(c.kind, c.private) : '',
    sender: c.name,
    channel,
    folder: c.kind === 'dm' ? 'Direct messages' : c.kind === 'meeting' ? 'Meeting chats' : 'Chats',
    priority: 'medium',
    status: 'done',
    read: !c.unread,
    sourceTime: c.last ?? new Date(0).toISOString(),
  } as InboxItem;
  CHAT_ROWS.add(row);
  if (c.presence === 'active') ACTIVE_ROWS.add(row);
  return row;
}

// Rows made by the chats browser (identity, not id: the same conversation
// on the waiting list keeps its usual row).
const CHAT_ROWS = new WeakSet<InboxItem>();
// Active now, for Slack DM rows in the chats browser (C6).
const ACTIVE_ROWS = new WeakSet<InboxItem>();
const THREAD_ROWS = new WeakSet<InboxItem>();

function kindLabel(kind: ChatSummary['kind'], priv?: boolean): string {
  return kind === 'dm' ? 'Direct message' : kind === 'group' ? 'Group chat' : kind === 'meeting' ? 'Meeting chat' : priv ? 'Private channel' : 'Channel';
}

/** A Slack thread you are in, as a row: unread when someone answered after you. */
function threadAsItem(conn: string, t: ChatThreadSummary): InboxItem {
  const row = {
    ...chatAsItem(conn, { itemId: t.itemId, name: t.channel, kind: 'channel', last: t.last }),
    title: t.title,
    summary: `${t.replies} repl${t.replies === 1 ? 'y' : 'ies'}${t.lastFrom ? ` · last from ${t.lastFrom}` : ''}`,
    sender: t.channel,
    channel: '',
    read: !t.new,
  };
  CHAT_ROWS.add(row);
  THREAD_ROWS.add(row);
  return row;
}

/** Back from a row to what the server needs to keep it. */
function itemAsChat(i: InboxItem): ChatSummary {
  return {
    itemId: i.id,
    name: i.sender ?? i.title,
    kind: i.channel === 'Direct message' ? 'dm' : i.channel?.startsWith('Group:') ? 'group' : i.channel?.startsWith('Meeting:') ? 'meeting' : 'channel',
    last: i.sourceTime,
    preview: i.title,
    unread: i.read ? 0 : 1,
  };
}

/**
 * Chats and Threads under a Slack or Teams account (C1, C2): one quiet row
 * each, opening the full list of conversations (or Slack threads you are in)
 * in the middle column. Nothing is read until one is opened.
 */
function ChatEntries({
  conn,
  source,
  several,
  filter,
  onFilter,
  row,
}: {
  conn: string;
  source: InboxSource;
  several: boolean;
  filter: InboxFilter;
  onFilter: (f: InboxFilter) => void;
  row: (selected: boolean, depth?: number) => string;
}) {
  const openConnector = openConnectorWith(onFilter);
  const entries: { mode: 'chats' | 'threads'; name: string; icon: string }[] = [
    { mode: 'chats', name: source === 'slack' ? 'All conversations' : 'All chats', icon: 'solar:chat-round-dots-linear' },
    ...(source === 'slack' ? [{ mode: 'threads' as const, name: 'Threads', icon: 'solar:chat-line-linear' }] : []),
  ];
  return (
    <ul className="space-y-0.5" data-testid={`chat-entries-${conn}`}>
      {entries.map((e) => (
        <li key={e.mode}>
          <button
            type="button"
            className={row(filter.chats?.conn === conn && filter.chats.mode === e.mode, 1)}
            onClick={() => openConnector({ ...filter, source, conn: several ? conn : undefined, folder: undefined, mailbox: undefined, person: undefined, chats: { conn, mode: e.mode, name: e.name } })}
          >
            <UIcon name={e.icon} size={14} aria-hidden className="shrink-0" />
            <span className="min-w-0 flex-1 truncate">{e.name}</span>
          </button>
        </li>
      ))}
    </ul>
  );
}

/**
 * Edit and delete your own chat message (Inbox v2, C4), under it, quiet
 * until hovered. Edit opens the text in place; Delete asks once, since
 * Slack and Teams cannot bring a message back.
 */
function OwnMessageActions({ item, message, onChanged }: { item: InboxItem; message: ConversationMessage; onChanged: () => void }) {
  const [mode, setMode] = useState<'idle' | 'edit' | 'confirm'>('idle');
  const [text, setText] = useState(message.body);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setError('');
    try {
      await fn();
      setMode('idle');
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'That did not work');
    } finally {
      setBusy(false);
    }
  };
  if (mode === 'edit') {
    return (
      <div className="mt-2 max-w-[60rem]" data-testid="own-edit">
        <textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Escape') setMode('idle');
            if (e.key === 'Enter' && !e.shiftKey && text.trim()) (e.preventDefault(), void run(() => api.inboxChatEdit(item.id, message.chatId!, text.trim())));
          }}
          autoFocus
          rows={Math.min(8, Math.max(2, text.split('\n').length))}
          className="w-full rounded-lg border border-border/70 bg-bg px-3 py-2 text-[13.5px] text-fg focus:border-brand-500/50 focus:outline-none"
          aria-label="Edit your message"
        />
        <div className="mt-1.5 flex items-center gap-2">
          <Button size="sm" variant="primary" disabled={busy || !text.trim() || text.trim() === message.body.trim()} onClick={() => void run(() => api.inboxChatEdit(item.id, message.chatId!, text.trim()))}>Save</Button>
          <Button size="sm" variant="ghost" onClick={() => (setMode('idle'), setText(message.body))}>Cancel</Button>
          {error && <span className="text-[12px] text-danger" role="alert">{error}</span>}
        </div>
      </div>
    );
  }
  return (
    <div className="mt-1 flex items-center gap-1 text-[11.5px] text-fg-subtle" data-testid="own-actions">
      {mode === 'confirm' ? (
        <>
          <span>Delete this message for everyone?</span>
          <Button size="sm" variant="danger" disabled={busy} onClick={() => void run(() => api.inboxChatDelete(item.id, message.chatId!))}>Delete</Button>
          <Button size="sm" variant="ghost" onClick={() => setMode('idle')}>Cancel</Button>
        </>
      ) : (
        <>
          <button type="button" className="rounded px-1.5 py-0.5 hover:bg-bg-muted hover:text-fg" onClick={() => setMode('edit')} data-testid="own-edit-open">Edit</button>
          <button type="button" className="rounded px-1.5 py-0.5 hover:bg-bg-muted hover:text-danger" onClick={() => setMode('confirm')} data-testid="own-delete">Delete</button>
        </>
      )}
      {error && <span className="text-danger" role="alert">{error}</span>}
    </div>
  );
}

/** The same browser row, read (kept a chat row). */
function markRead(r: InboxItem): InboxItem {
  const next = { ...r, read: true };
  CHAT_ROWS.add(next);
  if (ACTIVE_ROWS.has(r)) ACTIVE_ROWS.add(next);
  if (THREAD_ROWS.has(r)) THREAD_ROWS.add(next);
  return next;
}

/** Join (C8): opens the call in its own app or the browser. One link, one button; several, a short menu. */
function JoinCall({ links }: { links: { service: string; url: string }[] }) {
  const open = (url: string) => window.open(url, '_blank', 'noopener,noreferrer');
  if (links.length === 1) {
    return (
      <Button size="sm" variant="outline" className="mt-0.5 shrink-0" onClick={() => open(links[0].url)} title={`Join on ${links[0].service}`} data-testid="join-call">
        <UIcon name="solar:videocamera-record-linear" size={15} aria-hidden />
        Join
      </Button>
    );
  }
  return (
    <Popover
      align="end"
      trigger={({ toggle, ref }) => (
        <Button ref={ref as React.RefObject<HTMLButtonElement>} size="sm" variant="outline" className="mt-0.5 shrink-0" onClick={toggle} data-testid="join-call">
          <UIcon name="solar:videocamera-record-linear" size={15} aria-hidden />
          Join
        </Button>
      )}
    >
      <ul className="w-48 p-1">
        {links.map((l) => (
          <li key={l.url}>
            <button type="button" onClick={() => open(l.url)} className="w-full rounded-md px-2.5 py-1.5 text-left text-[13px] hover:bg-bg-muted">
              {l.service}
            </button>
          </li>
        ))}
      </ul>
    </Popover>
  );
}

/** Search everything and person pages read better by kind than by day (D1). */
function groupBySource(items: InboxItem[]): [string, InboxItem[]][] {
  const mail = items.filter((i) => i.source === 'gmail' || i.source === 'outlook');
  const chats = items.filter((i) => i.source !== 'gmail' && i.source !== 'outlook');
  return ([['Mail', mail], ['Chats', chats]] as [string, InboxItem[]][]).filter(([, l]) => l.length);
}

/** The top of a person's page (D2): who, how much, and Write to them on their usual channel. */
function PersonHeader({ page, onBack }: { page: PersonPage; onBack: () => void }) {
  const where = Object.entries(page.sources).map(([k, n]) => `${n} ${SOURCE_META[k as InboxSource]?.label ?? k}`).join(' · ');
  const write = () => {
    if (page.usual === 'gmail' || page.usual === 'outlook' || (!page.usual && page.email)) {
      window.dispatchEvent(new CustomEvent('inbox:reopen-new', { detail: { toList: page.email ? [page.email] : [], subject: '' } }));
      return;
    }
    // A chat: their latest conversation, ready to answer.
    const latest = page.items.find((i) => i.source === page.usual);
    if (latest) window.dispatchEvent(new CustomEvent('inbox:open-item', { detail: { id: latest.id } }));
  };
  return (
    <div className="mt-2 rounded-lg border border-border/60 bg-bg-subtle/40 px-3 py-2.5" data-testid="person-header">
      <div className="flex items-center gap-2.5">
        <Avatar name={page.name || page.email || '?'} size="md" />
        <div className="min-w-0 flex-1">
          <p className="truncate text-[13.5px] font-medium text-fg">{page.name || page.email}</p>
          <p className="truncate text-[11.5px] text-fg-subtle">{page.email && page.name ? `${page.email} · ` : ''}{where || 'Nothing kept on this Mac yet'}</p>
        </div>
        <button type="button" onClick={onBack} aria-label="Close" title="Close" className="grid h-6 w-6 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
          <UIcon name="solar:close-circle-linear" size={15} aria-hidden />
        </button>
      </div>
      <div className="mt-2 flex items-center gap-2 text-[12px] text-fg-muted">
        {page.waiting > 0 && <span>{page.waiting} waiting on you</span>}
        {page.awaiting > 0 && <span>{page.awaiting} awaiting their reply</span>}
        <span className="flex-1" />
        {(page.email || page.usual) && (
          <Button size="sm" variant="outline" onClick={write} data-testid="person-write">
            <UIcon name="solar:pen-new-square-linear" size={14} aria-hidden />
            {page.usual === 'slack' || page.usual === 'teams' ? `Write on ${SOURCE_META[page.usual].label}` : 'Write to them'}
          </Button>
        )}
      </div>
    </div>
  );
}

/**
 * The day's brief (D4), in the reading pane: what came in since last
 * evening, what is urgent, who has owed you a reply for 2+ days, and tasks
 * that need you. Each section lists its items in full (a click opens one;
 * the sun button or b brings the brief back), so nothing hides behind
 * "and 25 more", and the list beside it stays a list.
 */
/** "2:24 PM" for today, "Yesterday", else "Oct 16". */
function briefWhen(iso: string): string {
  const t = new Date(iso);
  const days = Math.round((new Date().setHours(0, 0, 0, 0) - new Date(t).setHours(0, 0, 0, 0)) / 86_400_000);
  if (days <= 0) return t.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
  if (days === 1) return 'Yesterday';
  return t.toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
}

/**
 * Today's brief is made by rules, not by a prompt, so there is no prompt to hand back. This shows what the rules amount to, in the
 * prompt's own words, and offers to make that a view of your own: the same words, ready to change, written by the pet from then on.
 * The built-in brief stays as it is (it needs no model and costs nothing), so nothing is lost by trying.
 */
function BriefPrompt({ onClose }: { onClose: () => void }) {
  const [prompt, setPrompt] = useState(BRIEF_PROMPT);
  const [making, setMaking] = useState(false);
  const qc = useQueryClient();
  const make = useMutation({
    mutationFn: () => api.viewCreate({ title: "My brief", brief: prompt.trim(), sources: ['mail', 'chat', 'meetings', 'calendar', 'tasks'], schedule: 'daily', atTime: '08:00', dayOfWeek: 1, dayOfMonth: 1 }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['views'] });
      onClose();
      window.dispatchEvent(new CustomEvent('dispatch:view-open', { detail: res.view.id }));
    },
  });
  return (
    <Modal open onClose={onClose} title="Today's brief" size="xl">
      <div className="space-y-3" data-testid="brief-prompt">
        <p className="text-[12.5px] text-fg-muted">
          The brief is built by fixed rules, so it is instant and costs nothing. In words, they are the prompt below. Change it and make it your own view:
          the pet will then write it from your words, every morning, and the built-in brief stays as it is.
        </p>
        <label className="block space-y-1.5">
          <span className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">The prompt</span>
          <textarea value={prompt} onChange={(e) => setPrompt(e.target.value)} rows={9} maxLength={4000} className="w-full rounded-lg border border-border/70 bg-bg px-2.5 py-1.5 text-[12.5px] focus:border-brand-500/50 focus:outline-none" aria-label="The prompt behind the brief" data-testid="brief-prompt-text" />
        </label>
        {make.error && <p className="text-[12px] text-danger" role="alert">{(make.error as Error).message}</p>}
        <div className="flex items-center justify-end gap-2">
          <Button size="sm" variant="ghost" onClick={onClose} data-testid="brief-prompt-close">Close</Button>
          <Button size="sm" variant="primary" disabled={!prompt.trim() || make.isPending || making} onClick={() => (setMaking(true), make.mutate(undefined, { onSettled: () => setMaking(false) }))} data-testid="brief-prompt-make">
            Make it my view
          </Button>
        </div>
      </div>
    </Modal>
  );
}

function Brief({ onOpen, onOff, onTasks }: { onOpen: (id: string) => void; onOff: () => void; onTasks: () => void }) {
  const inbox = useInbox();
  const [editing, setEditing] = useState(false);
  // Two tabs: the brief (what needs you) and Plan my day (the calendar and your tasks laid out).
  const [tab, setTab] = useState<'brief' | 'plan'>(() => (sessionStorage.getItem('dispatch.brief-tab') === 'plan' ? 'plan' : 'brief'));
  const pickTab = (t: 'brief' | 'plan') => (setTab(t), sessionStorage.setItem('dispatch.brief-tab', t));
  const tasks = useQuery({ queryKey: ['tasks', 'digest'], queryFn: () => api.tasks({ status: 'open', source: 'manual' }), staleTime: 60_000 });
  const cal = useQuery({ queryKey: ['calendar', 'brief'], queryFn: () => api.calendar(1), staleTime: 120_000, retry: false });
  // What the brief lists is worked out on the server (arrived since 6 pm, urgent, waiting on others).
  const brief = useQuery({ queryKey: ['inbox', 'brief'], queryFn: loadInboxBrief, refetchInterval: 60_000, staleTime: 20_000 });
  if (!inbox.data || !brief.data) return null;
  const d: Digest = { ...brief.data, tasks: (tasks.data?.items ?? []).filter((t) => t.status === 'open' && t.needsYou && t.source === 'manual') };
  const empty = !d.overnight.length && !d.urgent.length && !d.waitingOnOthers.length && !d.tasks.length;
  const hour = new Date().getHours();
  const hello = hour < 12 ? 'Good morning' : hour < 17 ? 'Good afternoon' : 'Good evening';
  const today = new Date().toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' });
  const meetings = (cal.data?.events ?? []).filter((e) => new Date(e.end).getTime() > Date.now()).sort((a, b) => a.start.localeCompare(b.start));
  const time = (iso: string) => new Date(iso).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
  const row = (i: InboxItem, bySubject = false) => (
    <li key={i.id}>
      <button type="button" onClick={() => onOpen(i.id)} className="flex w-full items-start gap-2.5 rounded-lg px-2 py-1.5 text-left hover:bg-bg-muted" data-testid="brief-item">
        <span className="mt-0.5"><SourceIcon source={i.source} size={14} /></span>
        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-2">
            <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-fg">{bySubject ? awaitedFrom(i) : i.sender || SOURCE_META[i.source].label}</span>
            <span className="shrink-0 text-[11px] tabular-nums text-fg-subtle">{briefWhen(bySubject && i.awaitingSince ? i.awaitingSince : i.sourceTime)}</span>
          </span>
          <span className="block truncate text-[12.5px] text-fg-muted">{i.title}</span>
        </span>
      </button>
    </li>
  );
  const stats = [
    { id: 'urgent', n: d.urgent.length, label: 'urgent', tone: 'text-danger' },
    { id: 'new', n: d.overnight.length, label: 'new', tone: 'text-info' },
    { id: 'waiting', n: d.waitingOnOthers.length, label: 'waiting on others', tone: 'text-warning' },
    { id: 'tasks', n: d.tasks.length, label: d.tasks.length === 1 ? 'task' : 'tasks', tone: 'text-success' },
  ].filter((x) => x.n > 0);
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="morning-digest" role="region" aria-label="Today's brief">
      <header className="flex items-center gap-4 border-b border-border/60 px-8 pb-4 pt-5">
        <span className="grid h-12 w-12 shrink-0 place-items-center rounded-full bg-warning/15">
          <UIcon name="solar:sun-bold-duotone" size={26} className="text-warning" aria-hidden />
        </span>
        <div className="min-w-0 flex-1">
          <h2 className="text-[20px] font-semibold leading-tight text-fg">{hello}</h2>
          <p className="text-[12.5px] text-fg-muted">
            {today}. {empty ? 'Nothing needs you right now.' : d.urgent.length ? `${d.urgent.length} thing${d.urgent.length === 1 ? '' : 's'} need you first.` : 'Nothing urgent. A calm start.'}
          </p>
        </div>
        <div className={`${tab === 'brief' ? 'hidden lg:flex' : 'hidden'} items-center gap-2`}>
          {stats.map((x) => (
            <button
              key={x.id}
              type="button"
              onClick={() => document.querySelector(`[data-testid="brief-${x.id}"]`)?.scrollIntoView({ behavior: 'smooth', block: 'center' })}
              className="flex items-baseline gap-1.5 rounded-full border border-border/70 px-3 py-1 text-[12px] text-fg-muted hover:bg-bg-muted"
            >
              <span className={`text-[15px] font-semibold tabular-nums ${x.tone}`}>{x.n}</span>
              {x.label}
            </button>
          ))}
        </div>
        <div className="flex items-center rounded-lg bg-bg-muted/60 p-0.5 ring-1 ring-border/60" role="tablist" aria-label="Today" data-testid="brief-tabs">
          {([['brief', 'Brief', 'solar:sun-linear'], ['plan', 'Plan my day', 'solar:calendar-mark-linear']] as const).map(([id, label, icon]) => (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={tab === id}
              onClick={() => pickTab(id)}
              className={`flex items-center gap-1.5 rounded-md px-2.5 py-1 text-[12.5px] ${tab === id ? 'bg-bg text-fg shadow-sm' : 'text-fg-muted hover:text-fg'}`}
              data-testid={`brief-tab-${id}`}
            >
              <UIcon name={icon} size={14} aria-hidden />
              <span className="max-md:sr-only">{label}</span>
            </button>
          ))}
        </div>
        {/* Edit: the brief is made by rules, so this shows them as the prompt they amount to, to read and to start your own view from.
            There is no Close here: the panel's X (top right) closes it, as it does every other view. */}
        <Button size="sm" variant="outline" onClick={() => setEditing(true)} data-testid="brief-edit" title="See what this brief is made from, and change it">
          <UIcon name="solar:pen-linear" size={14} aria-hidden />
          <span className="max-md:sr-only">Edit</span>
        </Button>
      </header>
      {editing && <BriefPrompt onClose={() => setEditing(false)} />}
      <div className="min-h-0 flex-1 overflow-y-auto px-8 py-5 max-md:px-4">
        {tab === 'plan' ? (
          <PlanDay onOpenTasks={onTasks} />
        ) : empty && meetings.length === 0 ? (
          <div className="py-8 text-center" data-testid="brief-caught-up">
            <div className="flex items-center justify-center gap-2">
              <UIcon name="solar:check-circle-bold-duotone" size={24} className="shrink-0 text-success" aria-hidden />
              <p className="text-[15px] font-medium text-fg">You are all caught up</p>
            </div>
            <p className="mt-1 text-[12.5px] text-fg-muted">Nothing is waiting on you. Enjoy the quiet.</p>
          </div>
        ) : (
          <div className="grid gap-4 [grid-template-columns:repeat(auto-fit,minmax(340px,1fr))]">
            <BriefSection id="urgent" icon="solar:danger-triangle-bold-duotone" label="Urgent" hint="Needs you first" count={d.urgent.length} color="danger">
              {d.urgent.map((i) => row(i))}
            </BriefSection>
            <BriefSection id="meetings" icon="solar:calendar-bold-duotone" label="Meetings today" hint="Still to come" count={meetings.length} color="accent">
              {meetings.map((e) => (
                <li key={e.account + e.id} className="flex items-center gap-2.5 px-2 py-1.5 text-[13px]" data-testid="brief-meeting">
                  <span className="w-16 shrink-0 text-[12px] tabular-nums text-fg-subtle">{time(e.start)}</span>
                  <span className="min-w-0 flex-1 truncate text-fg">{e.title}</span>
                  {e.joinUrl && (
                    <a href={e.joinUrl} target="_blank" rel="noreferrer" className="shrink-0 text-[12px] text-accent hover:underline">
                      Join
                    </a>
                  )}
                </li>
              ))}
            </BriefSection>
            <BriefSection id="new" icon="solar:inbox-bold-duotone" label="New since last evening" hint="Fresh arrivals" count={d.overnight.length} color="info">
              {d.overnight.map((i) => row(i))}
            </BriefSection>
            <BriefSection id="waiting" icon="solar:hourglass-bold-duotone" label="Waiting on others" hint="2+ days without a reply" count={d.waitingOnOthers.length} color="warning">
              {d.waitingOnOthers.map((i) => row(i, true))}
            </BriefSection>
            <BriefSection id="tasks" icon="solar:clipboard-list-bold-duotone" label="Your tasks" hint="Open, added by you" count={d.tasks.length} color="success">
              {d.tasks.map((t) => (
                <li key={t.id}>
                  <button type="button" onClick={onTasks} className="flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left text-[13px] text-fg-muted hover:bg-bg-muted" data-testid="brief-task">
                    <span className="min-w-0 flex-1 truncate">{t.title}</span>
                  </button>
                </li>
              ))}
            </BriefSection>
          </div>
        )}
        <button type="button" onClick={onOff} className="mt-5 px-1 text-[11.5px] text-fg-subtle hover:text-fg">
          Don't show the brief
        </button>
      </div>
    </div>
  );
}

/**
 * Who you are waiting on, for a conversation where you wrote last: the To of
 * your last email (names only), else the chat or repository; never you.
 */
export function awaitedFrom(i: InboxItem): string {
  const text = i.fullContent ?? '';
  const blocks = text.split(/\n\n(?=--- )/);
  for (let n = blocks.length - 1; n >= 0; n--) {
    const to = blocks[n].match(/^To: (.+)$/m)?.[1];
    if (to) {
      // Commas inside "Last, First" or <...> are not separators.
      const parts: string[] = [];
      let cur = '', quoted = false, angled = false;
      for (const ch of to) {
        if (ch === '"') quoted = !quoted;
        else if (ch === '<') angled = true;
        else if (ch === '>') angled = false;
        if (ch === ',' && !quoted && !angled) (parts.push(cur), (cur = ''));
        else cur += ch;
      }
      parts.push(cur);
      const names = parts.map((x) => (nameOnly(x.trim()) || x.trim()).replace(/^"|"$/g, '')).filter(Boolean);
      if (names.length) return names.length > 2 ? `${names.slice(0, 2).join(', ')} +${names.length - 2}` : names.join(', ');
    }
  }
  if (i.source !== 'gmail' && i.source !== 'outlook' && i.channel) return i.channel;
  return SOURCE_META[i.source].label;
}

const BRIEF_TONES: Record<string, { badge: string; ring: string; text: string }> = {
  danger: { badge: 'bg-danger/15', ring: 'border-danger/30', text: 'text-danger' },
  accent: { badge: 'bg-accent/15', ring: 'border-accent/30', text: 'text-accent' },
  info: { badge: 'bg-info/15', ring: 'border-info/30', text: 'text-info' },
  warning: { badge: 'bg-warning/15', ring: 'border-warning/30', text: 'text-warning' },
  success: { badge: 'bg-success/15', ring: 'border-success/30', text: 'text-success' },
};

/** One brief card: a coloured badge and count, the first 5 items, the rest on a click. Empty ones stay out of the way. */
function BriefSection({ id, icon, label, hint, count, color, children }: { id: string; icon: string; label: string; hint: string; count: number; color: string; children: React.ReactNode[] }) {
  const [all, setAll] = useState(false);
  if (count === 0) return null;
  const tone = BRIEF_TONES[color];
  const shown = all ? children : children.slice(0, 5);
  return (
    <section className={`rounded-2xl border ${tone.ring} bg-bg-subtle/40 p-3`} data-testid={`brief-${id}`}>
      <h3 className="mb-2 flex items-center gap-3 px-1">
        <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-full ${tone.badge}`}>
          <UIcon name={icon} size={20} className={tone.text} aria-hidden />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13.5px] font-semibold text-fg">{label}</span>
          <span className="block truncate text-[11.5px] font-normal text-fg-subtle">{hint}</span>
        </span>
        <span className={`text-[22px] font-semibold tabular-nums ${tone.text}`}>{count}</span>
      </h3>
      <ul>{shown}</ul>
      {children.length > 5 && (
        <button type="button" onClick={() => setAll((v) => !v)} className="px-2 pt-1 text-[12px] text-fg-muted hover:text-fg">
          {all ? 'Show fewer' : `Show all ${children.length}`}
        </button>
      )}
    </section>
  );
}

/**
 * New-message banners (D5), mounted once by the app: watches the Inbox for
 * items that were not there before and notifies per Preferences →
 * Notifications. The first load only learns what is there.
 */
export function InboxNotifier({ onOpen }: { onOpen: (id: string) => void }) {
  const inbox = useNewestWaiting();
  const seen = useRef<Set<string> | null>(null);
  useEffect(() => {
    const items = inbox.data?.items;
    if (!items) return;
    if (!seen.current) {
      seen.current = new Set(items.map((i) => i.id));
      return;
    }
    const fresh = items.filter((i) => !seen.current!.has(i.id));
    // One messenger: while the pet is up and brings new messages, it is the only one that does (no banner beside it).
    const petBrings = petNewsOn() && petIsAlive();
    // The person's switch for "a new message arrives" (Preferences, Notifications): off, no banner and no toast either.
    const wanted = interruptOn('news');
    const shown = notifyNewItems(items, seen.current, { enabled: wanted && notificationsEnabled() && !petBrings, permitted: currentPermission() === 'granted', onOpen });
    // Where system banners are not possible (a phone over plain http, or
    // banners not allowed), a toast inside the app says the same, per the
    // same rules.
    // ...unless the pet brings it (lib/petNews.ts): one messenger, not two.
    if (wanted && !shown && document.visibilityState === 'visible' && !petNewsOn()) {
      const prefs = readNotifyPrefs();
      const worth = fresh.filter((i) => shouldNotify(prefs, i));
      if (worth.length) setToast({ id: worth[0].id, text: worth.length === 1 ? `${worth[0].sender || 'New message'}: ${worth[0].title}` : `${worth.length} new messages for you` });
    }
  }, [inbox.data, onOpen]);
  const [toast, setToast] = useState<{ id: string; text: string } | null>(null);
  useEffect(() => {
    if (!toast) return;
    const t = window.setTimeout(() => setToast(null), 6000);
    return () => window.clearTimeout(t);
  }, [toast]);
  if (!toast) return null;
  return (
    <button
      type="button"
      onClick={() => (onOpen(toast.id), setToast(null))}
      className="fixed inset-x-3 top-[calc(0.75rem+var(--inset-top))] z-50 mx-auto flex max-w-md items-center gap-2.5 rounded-xl border border-border/70 bg-bg-elevated px-3.5 py-2.5 text-left text-[13px] text-fg shadow-xl"
      data-testid="inbox-toast"
      role="status"
    >
      <UIcon name="solar:bell-bing-bold-duotone" size={18} className="shrink-0 text-brand-400" aria-hidden />
      <span className="min-w-0 flex-1 truncate">{toast.text}</span>
    </button>
  );
}

/**
 * Remind me if no reply (Inbox v2, E1): on a conversation you wrote last in,
 * bring it back to Waiting on a day you pick, only if they still have not
 * answered by then. One quiet chip; the time shows on the row too.
 */
function RemindNoReply({ item }: { item: InboxItem }) {
  const queryClient = useQueryClient();
  const at = (days: number) => {
    const d = new Date();
    d.setDate(d.getDate() + days);
    d.setHours(9, 0, 0, 0);
    return d.toISOString();
  };
  const set = useMutation({
    mutationFn: (when: string) => api.inboxRemind(item.id, when),
    onSuccess: (when) => {
      void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      pushUndo({
        label: when.remindIfNoReply ? 'Reminder set' : 'Reminder cleared',
        undo: async () => (await api.inboxRemind(item.id, item.remindIfNoReply && item.snoozeUntil ? item.snoozeUntil : ''), void queryClient.invalidateQueries({ queryKey: ['inbox'] })),
        redo: async () => (await api.inboxRemind(item.id, when.remindIfNoReply && when.snoozeUntil ? when.snoozeUntil : ''), void queryClient.invalidateQueries({ queryKey: ['inbox'] })),
      });
    },
  });
  if (item.remindIfNoReply && item.snoozeUntil) {
    return (
      <span className="inline-flex h-6 shrink-0 items-center gap-1 rounded-md bg-brand-500/10 px-1.5 text-brand-400" data-testid="remind-set">
        <UIcon name="solar:bell-linear" size={12} aria-hidden />
        Back {new Date(item.snoozeUntil).toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })} if no reply
        <button type="button" onClick={() => set.mutate('')} aria-label="Clear reminder" title="Clear" className="ml-0.5 hover:text-fg">
          <UIcon name="solar:close-circle-linear" size={12} aria-hidden />
        </button>
      </span>
    );
  }
  return (
    <Popover
      align="start"
      trigger={({ toggle, ref }) => (
        <button ref={ref as React.RefObject<HTMLButtonElement>} type="button" onClick={toggle} className="inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-1.5 text-fg-subtle hover:bg-bg-muted hover:text-fg" data-testid="remind-open" title="Bring this back if they do not answer">
          <UIcon name="solar:bell-linear" size={12} aria-hidden />
          Remind if no reply
        </button>
      )}
    >
      <ul className="w-48 p-1 text-[13px]" data-testid="remind-options">
        {[
          ['Tomorrow', 1],
          ['In 3 days', 3],
          ['In a week', 7],
          ['In 2 weeks', 14],
        ].map(([label, days]) => (
          <li key={label as string}>
            <button type="button" onClick={() => set.mutate(at(days as number))} className="w-full rounded-md px-2.5 py-1.5 text-left hover:bg-bg-muted">
              {label}
            </button>
          </li>
        ))}
      </ul>
    </Popover>
  );
}

/**
 * Focus mode (E5): one quiet "Focus" control above the list. On, it shows
 * until when and how many are held back, with End.
 */
function FocusBar({ until, held }: { until: number | null; held: number }) {
  if (until) {
    return (
      <div className="mx-4 mb-2 flex items-center gap-2 rounded-lg bg-brand-500/10 px-3 py-1.5 text-[12px] text-fg" data-testid="focus-on" role="status">
        <UIcon name="solar:target-bold-duotone" size={15} className="text-brand-400" aria-hidden />
        <span className="flex-1">
          Focus until {new Date(until).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })}: only people who always get through, mentions, DMs and urgent.
          {held > 0 ? ` ${held} held back.` : ''}
        </span>
        <button type="button" onClick={() => setFocus(null)} className="rounded px-1.5 py-0.5 text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="focus-end">
          End
        </button>
      </div>
    );
  }
  return null;
}

/** Focus, beside the search box: for a while, only what matters. */
function FocusButton() {
  const start = (hours: number) => setFocus(Date.now() + hours * 3600_000);
  return (
    <div className="shrink-0">
      <Popover
        align="end"
        trigger={({ toggle, ref }) => (
          <button ref={ref as React.RefObject<HTMLButtonElement>} type="button" onClick={toggle} className="inline-flex h-8 items-center gap-1 rounded-lg px-2 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="focus-start" title="Focus: for a while, only what matters">
            <UIcon name="solar:target-linear" size={14} aria-hidden />
            Focus
          </button>
        )}
      >
        <ul className="w-44 p-1 text-[13px]" data-testid="focus-options">
          {[
            ['30 minutes', 0.5],
            ['1 hour', 1],
            ['2 hours', 2],
            ['Until tomorrow', Math.max(1, 24 - new Date().getHours() + 8)],
          ].map(([label, h]) => (
            <li key={label as string}>
              <button type="button" onClick={() => start(h as number)} className="w-full rounded-md px-2.5 py-1.5 text-left hover:bg-bg-muted">
                {label}
              </button>
            </li>
          ))}
        </ul>
      </Popover>
    </div>
  );
}


/**
 * Where the composer is for a WhatsApp chat: there is none. WhatsApp is read only here, on purpose. Switchboard looks at
 * WhatsApp Web the way you would and never sends from your number, so it cannot put it at risk. Answer in WhatsApp.
 */
function WhatsAppReadOnly({ item }: { item: InboxItem }) {
  const inApp = canUseWhatsApp();
  const queryClient = useQueryClient();
  const status = useQuery({ queryKey: ['whatsapp-state'], queryFn: api.whatsappState, refetchInterval: 15_000, retry: 0, enabled: inApp });
  // The window is on the sign-in page (or never got past loading): nothing new can arrive until the code is scanned. Said here,
  // on the chat itself, because that is where "why is it not updating" is asked.
  const signedOut = inApp && status.data?.state === 'qr';
  const [count, setCount] = useState(10);
  const [asking, setAsking] = useState(false);
  const [progress, setProgress] = useState<HistoryProgress | null>(null);
  const [error, setError] = useState('');
  useEffect(
    () =>
      onWhatsAppHistory((p) => {
        setProgress(p);
        if (p.state !== 'running') {
          // What it brought in is in the thread now.
          void queryClient.invalidateQueries({ queryKey: ['inbox'] });
          void queryClient.invalidateQueries({ queryKey: ['inbox-full', item.id] });
        }
      }),
    [queryClient, item.id],
  );
  const running = progress?.state === 'running';
  const start = async () => {
    setError('');
    try {
      await api.whatsappHistory(item.title, count);
      setAsking(false);
      setProgress({ state: 'running', reason: '' });
      if (!loadOlderMessages(item.title, count)) setError('Open Switchboard on your Mac to load older messages.');
    } catch (e) {
      setError((e as Error).message || 'Could not start.');
    }
  };
  const result =
    progress?.state === 'done'
      ? {
          reached: progress.kept ? `Loaded the messages you asked for (${progress.kept} kept${progress.asked ? `, you asked for ${progress.asked}` : ''}).` : 'Loaded the messages you asked for.',
          phone: `WhatsApp only has ${progress.kept ?? 'a few'} message${progress.kept === 1 ? '' : 's'} of this chat on this Mac. The rest is on your phone: in the WhatsApp window, click "get older messages from your phone" (keep the phone unlocked and online), then load again.`,
          start: `That is the start of the chat: nothing older to load${progress.kept ? ` (${progress.kept} message${progress.kept === 1 ? '' : 's'} kept)` : ''}.`,
          limit: 'Stopped at the safety limit before it had all you asked for. Run it again to go further back.',
          nolist: 'The WhatsApp window is not showing its chat list. Open WhatsApp and make sure it is signed in.',
          notfound: 'This chat is not in the visible part of the WhatsApp chat list. Scroll the list to it in the WhatsApp window, then try again.',
          noopen: 'Switchboard pressed the chat but WhatsApp did not open it. Open WhatsApp and try again.',
          nochat: 'Could not find this chat in the WhatsApp window.',
          noread: 'The chat opened, but Switchboard could not read its messages (WhatsApp may have changed its page). Nothing was scrolled.',
          noscroll: 'The chat opened but its messages could not be scrolled (WhatsApp may have changed its page).',
        }[progress.reason] ?? 'Done.'
      : progress?.state === 'stopped'
        ? 'Stopped. What was loaded is kept.'
        : '';
  return (
    <div className="border-t border-border/60 bg-bg-subtle/40 px-4 py-3 text-[12.5px] text-fg-muted" data-testid="whatsapp-readonly">
      {signedOut && (
        <div className="mb-2 flex items-center justify-between gap-3 rounded-lg bg-warning/10 px-3 py-2 text-fg" role="status" data-testid="whatsapp-signedout">
          <span>
            WhatsApp is signed out, so nothing new is coming in. Scan the code with your phone (WhatsApp → Linked devices).
          </span>
          <Button size="sm" variant="outline" onClick={() => whatsappWindow('show')} data-testid="whatsapp-signin">
            Show the code
          </Button>
        </div>
      )}
      <div className="flex items-center justify-between gap-3">
        <span>
          Read only. Answer <span className="text-fg">{item.title}</span> in WhatsApp: Switchboard never sends from your number.
        </span>
        <span className="flex shrink-0 items-center gap-1.5">
          {inApp && !running && (
            <Button size="sm" variant="ghost" onClick={() => setAsking((v) => !v)} aria-expanded={asking} disabled={signedOut} data-testid="whatsapp-older">
              <UIcon name="solar:history-linear" size={14} aria-hidden />
              Load older messages
            </Button>
          )}
          {running && (
            <Button size="sm" variant="outline" onClick={() => cancelOlderMessages()} data-testid="whatsapp-older-stop">
              Stop
            </Button>
          )}
          {inApp && (
            <Button size="sm" variant="ghost" onClick={() => whatsappWindow('show')} data-testid="whatsapp-open">
              Open WhatsApp
            </Button>
          )}
        </span>
      </div>
      {asking && !running && (
        <div className="mt-2 rounded-lg border border-border/70 bg-bg px-3 py-2.5 text-fg" data-testid="whatsapp-older-panel">
          <p className="text-[12.5px]">
            Switchboard will open this chat in the WhatsApp window, in the background, and read its latest messages, scrolling up slowly only if it needs more. You can stop it any time.
          </p>
          <p className="mt-1 text-fg-muted">
            Opening the chat marks it as read in WhatsApp, as opening it yourself does. This is the only thing Switchboard ever does in WhatsApp, and WhatsApp may not like automated scrolling on a personal number, so use it when you need it.
          </p>
          <div className="mt-2 flex flex-wrap items-center gap-1.5">
            <span className="text-fg-muted">Load the last</span>
            {[5, 10, 30].map((n) => (
              <button
                key={n}
                type="button"
                onClick={() => setCount(n)}
                aria-pressed={count === n}
                className={`rounded-md px-2 py-1 text-[12px] ${count === n ? 'bg-brand-500/15 text-fg' : 'bg-bg-muted text-fg-muted hover:text-fg'}`}
                data-testid={`whatsapp-count-${n}`}
              >
                {n} messages
              </button>
            ))}
            <span className="flex-1" />
            <Button size="sm" variant="primary" onClick={() => void start()} data-testid="whatsapp-older-go">
              Load
            </Button>
          </div>
        </div>
      )}
      {running && (
        <p className="mt-2 text-fg" role="status" data-testid="whatsapp-older-progress">
          Loading older messages… {progress?.steps ? `${progress.steps} steps` : ''}
        </p>
      )}
      {!running && result && (
        <p className="mt-2 text-fg" role="status" data-testid="whatsapp-older-result">
          {result}
          {progress?.detail ? (
            // What the WhatsApp page looked like (structure only, no message text): the thing to send when it keeps failing.
            <span className="mt-1 block select-text text-[12px] text-fg-muted" data-testid="whatsapp-older-detail">
              Page: {progress.detail}
            </span>
          ) : null}
        </p>
      )}
      {error && (
        <p className="mt-2 text-danger" role="alert" data-testid="whatsapp-older-error">
          {error}
        </p>
      )}
    </div>
  );
}
