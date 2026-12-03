import { memo, useState, type ReactNode } from 'react';
import { ResizeHandle, Spinner, UIcon } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { MemoryRow } from './MemoryRow';
import { MemoryReview } from './MemoryReview';
import { GitChanges } from './GitChanges';
import { SessionFiles } from './SessionFiles';
import { ProseSummary } from './ProseSummary';
import { DocsSection } from './Docs';
import { SessionTasks, useSessionTasks } from './Tasks';
import { SessionInfo } from './SessionInfo';
import type { PageKind } from '../lib/tabs';
import {
  api,
  type Memory,
  type SessionContext,
  type SessionSnapshot,
} from '../lib/api';

/**
 * The session side panel.
 *
 * The transcript answers "what did the agent say". This answers the questions
 * you otherwise have to leave the app for: how full is the context, what is the
 * agent actually working on, what does it remember about this project, and how
 * much provider allowance is left.
 *
 * Every section degrades to absence rather than to an error. None of this comes
 * from the harness protocol, so any of it can be missing on a given machine, and
 * a missing section must never stop you reading the conversation.
 */

interface Props {
  sessionId: string;
  snapshot?: SessionSnapshot;
  /** Bumped by the caller when a turn ends, so counts refresh when they change. */
  refreshKey?: number;
  onClose: () => void;
  /** Open a long section as a full-width tab tied to this session (T3). */
  onOpenPage?: (page: PageKind) => void;
}

/**
 * Memoised so the composer's per-keystroke re-render of the session screen
 * does not also rebuild this panel, which is read-only while typing.
 */
/** The details column's width: 19rem until you drag it, then what you chose, kept for every session. */
const PANEL_WIDTH_KEY = 'dispatch.session-panel-w';
const PANEL_DEFAULT = 304;
const PANEL_MIN = 240;
/** At most about half the window, so the transcript is never squeezed out. */
const panelMax = () => Math.max(PANEL_MIN, Math.round((typeof window !== 'undefined' ? window.innerWidth : 1400) * 0.55));

function usePanelWidth(): [number, (px: number) => void, (px: number) => void] {
  const [w, setW] = useState(() => {
    try {
      const n = Number(localStorage.getItem(PANEL_WIDTH_KEY));
      return Number.isFinite(n) && n >= PANEL_MIN ? Math.min(n, panelMax()) : PANEL_DEFAULT;
    } catch {
      return PANEL_DEFAULT;
    }
  });
  const save = (px: number) => {
    try {
      localStorage.setItem(PANEL_WIDTH_KEY, String(px));
    } catch {
      /* not kept */
    }
  };
  return [w, setW, save];
}

type PanelTab = 'tasks' | 'docs' | 'files' | 'info' | 'memory' | 'changes';

/** Which optional tabs are on. Kept on this Mac, for every session. */
const PANEL_SHOW_KEY = 'dispatch.session-panel-show';
type PanelShow = { memory: boolean; changes: boolean };
function usePanelShow(): [PanelShow, (next: PanelShow) => void] {
  const [show, setShowState] = useState<PanelShow>(() => {
    try {
      const raw = JSON.parse(localStorage.getItem(PANEL_SHOW_KEY) ?? '{}') as Partial<PanelShow>;
      return { memory: raw.memory === true, changes: raw.changes === true };
    } catch {
      return { memory: false, changes: false };
    }
  });
  const setShow = (next: PanelShow) => {
    setShowState(next);
    try {
      localStorage.setItem(PANEL_SHOW_KEY, JSON.stringify(next));
    } catch {
      /* not kept */
    }
  };
  return [show, setShow];
}

function SettingSwitch({ label, hint, on, onChange }: { label: string; hint: string; on: boolean; onChange: (v: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      onClick={() => onChange(!on)}
      className="flex w-full items-start gap-2 rounded-md px-1 py-1 text-left hover:bg-bg-muted"
    >
      <span className={['mt-0.5 grid h-4 w-7 shrink-0 items-center rounded-full px-0.5 transition-colors', on ? 'bg-brand-500' : 'bg-border'].join(' ')} aria-hidden>
        <span className={['h-3 w-3 rounded-full bg-white transition-transform', on ? 'translate-x-3' : ''].join(' ')} />
      </span>
      <span className="min-w-0">
        <span className="block text-[12.5px] text-fg">{label}</span>
        <span className="block text-[12px] text-fg-muted">{hint}</span>
      </span>
    </button>
  );
}

export const SessionPanel = memo(function SessionPanel({
  sessionId,
  snapshot,
  refreshKey = 0,
  onClose,
}: Props) {
  const [panelWidth, setPanelWidth, savePanelWidth] = usePanelWidth();
  const sessionTasks = useSessionTasks(sessionId);
  const openTaskCount = (sessionTasks.data?.items ?? []).filter((t) => t.status === 'open').length;
  const insights = useQuery({
    queryKey: ['insights', sessionId, refreshKey],
    queryFn: () => api.insights(sessionId),
    // Files on disk, not a live stream: polling slowly is honest and cheap.
    refetchInterval: 15_000,
  });

  // Shares its cache entry with the Docs tab, so the badge and the list never disagree.
  const docList = useQuery({ queryKey: ['docs', 'session', sessionId], queryFn: () => api.sessionDocs(sessionId), refetchInterval: 8_000, retry: false });
  const docCount = docList.data?.items?.length ?? 0;

  const todos = insights.data?.todos;
  const memory = insights.data?.memory;

  // Memory and Changes are off until you turn them on, and the choice is kept for every session on this Mac.
  const [show, setShow] = usePanelShow();
  const [settingsOpen, setSettingsOpen] = useState(false);
  const tabs: { id: PanelTab; label: string; badge?: string }[] = [
    { id: 'tasks', label: 'Tasks', badge: openTaskCount > 0 ? String(openTaskCount) : undefined },
    { id: 'docs', label: 'Docs', badge: docCount > 0 ? String(docCount) : undefined },
    { id: 'files', label: 'Files' },
    { id: 'info', label: 'Info', badge: undefined },
    ...(show.memory ? [{ id: 'memory' as const, label: 'Memory', badge: memory && memory.total > 0 ? String(memory.total) : undefined }] : []),
    ...(show.changes ? [{ id: 'changes' as const, label: 'Changes' }] : []),
  ];
  const [chosen, setTab] = useState<PanelTab>('tasks');
  // A tab that was switched off in the settings while open falls back to Tasks.
  const tab: PanelTab = tabs.some((t) => t.id === chosen) ? chosen : 'tasks';

  /**
   * Prefer whichever source reports more context.
   *
   * The server reads jcode's session file, which covers finished sessions; the
   * snapshot carries live token_usage events, which are more current during a
   * turn. Taking the snapshot unconditionally was wrong: a session with 477K
   * tokens on disk would drop to a few hundred the moment a fresh turn reported
   * its first event, because those counts describe one turn rather than the
   * whole context.
   */
  const context: SessionContext | undefined = (() => {
    const fromServer = insights.data?.context;
    const live = snapshot?.usage
      ? snapshot.usage.input + snapshot.usage.cacheReadInput
      : 0;
    if (!fromServer) return undefined;
    if (live <= fromServer.usedTokens) return fromServer;
    return {
      ...fromServer,
      usedTokens: live,
      inputTokens: snapshot?.usage.input ?? fromServer.inputTokens,
      outputTokens: snapshot?.usage.output ?? fromServer.outputTokens,
      cacheReadTokens: snapshot?.usage.cacheReadInput ?? fromServer.cacheReadTokens,
      windowTokens: Math.max(fromServer.windowTokens, live),
      live: true,
    };
  })();

  return (
    <>
    {/* Beside the transcript only: the phone's sheet covers it and has nothing to drag. */}
    <ResizeHandle
      value={panelWidth}
      onChange={setPanelWidth}
      onCommit={savePanelWidth}
      min={PANEL_MIN}
      max={panelMax()}
      grow="left"
      defaultValue={PANEL_DEFAULT}
      label="session details"
      className="hidden md:block"
    />
    <aside
      aria-label="Session details"
      data-testid="session-panel"
      style={{ ['--panel-w' as string]: `${panelWidth}px` }}
      // A column beside the transcript when there is room for one, and a sheet
      // over it when there is not. 19rem of a 360px phone would leave about
      // sixty pixels of transcript, so the two cannot share the width and the
      // panel has to cover rather than displace.
      className={[
        'flex h-full flex-col border-border/70',
        // No fill beside the transcript, which is transparent now: a tinted
        // column next to an untinted one is a seam, and the left border already
        // says where the panel starts.
        'md:relative md:inset-auto md:z-auto md:w-[var(--panel-w)] md:shrink-0 md:bg-transparent',
        // Opaque while it floats, which is the phone case and unchanged: a
        // translucent sheet over a transcript is unreadable.
        'absolute inset-0 z-20 w-full bg-bg',
      ].join(' ')}
    >
      {/* Four things, as tabs: Tasks, Docs, Files, Info (context, limits, session facts). Memory and Changes are there when you turn
          them on in the settings (the gear). The long stack of folding sections is gone: Instructions and Notes are not here, and
          Limits, Context and Session came back as the one Info tab, so Tasks stays about what the agent is doing. */}
      <header className="flex items-center gap-1 border-b border-border/70 px-2 py-1.5">
        <div role="tablist" aria-label="Session details" className="flex min-w-0 flex-1 items-center gap-0.5">
          {tabs.map((t) => (
            <button
              key={t.id}
              type="button"
              role="tab"
              id={`panel-tab-${t.id}`}
              aria-selected={tab === t.id}
              aria-controls="panel-tabpanel"
              onClick={() => setTab(t.id)}
              className={[
                'flex items-center gap-1 rounded-md px-2 py-1 text-[12.5px] transition-colors',
                tab === t.id ? 'bg-bg-muted font-medium text-fg' : 'text-fg-muted hover:bg-bg-subtle hover:text-fg',
              ].join(' ')}
            >
              {t.label}
              {t.badge && <span className="font-mono text-[12px] text-fg-muted">{t.badge}</span>}
            </button>
          ))}
        </div>
        <button
          type="button"
          onClick={() => setSettingsOpen((v) => !v)}
          aria-label="Details settings"
          aria-expanded={settingsOpen}
          title="Details settings"
          className={['rounded p-1 hover:bg-bg-subtle hover:text-fg', settingsOpen ? 'bg-bg-subtle text-fg' : 'text-fg-muted'].join(' ')}
        >
          <UIcon name="solar:settings-linear" size={15} aria-hidden />
        </button>
        <button
          type="button"
          onClick={onClose}
          aria-label="Hide details"
          title="Hide details"
          className="rounded p-1 text-fg-muted hover:bg-bg-subtle hover:text-fg"
        >
          <UIcon name="solar:alt-arrow-right-linear" size={16} aria-hidden />
        </button>
      </header>

      {settingsOpen && (
        <div className="space-y-1 border-b border-border/70 bg-bg-subtle/40 px-3 py-2" data-testid="panel-settings">
          <p className="text-[12px] text-fg-muted">Also show in this pane</p>
          <SettingSwitch label="Memory" hint="What the agent remembers about this project." on={show.memory} onChange={(v) => setShow({ ...show, memory: v })} />
          <SettingSwitch label="Changes" hint="What it changed in the folder (git)." on={show.changes} onChange={(v) => setShow({ ...show, changes: v })} />
        </div>
      )}

      {/* relative so absolutely positioned sr-only text resolves against this scroller rather than the page. */}
      <div id="panel-tabpanel" role="tabpanel" aria-labelledby={`panel-tab-${tab}`} className="relative flex-1 overflow-y-auto p-3">
        {tab === 'tasks' && (
          <>
            {/* The agent's account of what it was asked to do, above its tasks. */}
            {todos?.plan?.userIntention && (
              <ProseSummary
                text={todos.plan.userIntention}
                className="mb-2 rounded bg-bg-subtle/60 px-2 py-1.5 text-[12px] leading-snug text-fg-muted"
              />
            )}
            <SessionTasks sessionId={sessionId} />
          </>
        )}
        {tab === 'docs' && <DocsSection sessionId={sessionId} />}
        {tab === 'files' && <SessionFiles root={snapshot?.workingDir} sessionId={sessionId} runtime={snapshot?.runtime} />}
        {tab === 'info' && <SessionInfo sessionId={sessionId} snapshot={snapshot} context={context} contextLoading={insights.isLoading} refreshKey={refreshKey} />}
        {tab === 'memory' && (
          <MemorySection memories={memory?.items ?? []} total={memory?.total ?? 0} loading={insights.isLoading} />
        )}
        {tab === 'changes' && <GitChanges sessionId={sessionId} />}
      </div>
    </aside>
    </>
  );
});

function Empty({ children }: { children: ReactNode }) {
  return <p className="py-1 text-[12px] text-fg-muted">{children}</p>;
}


/** Current work first, then upcoming, then finished. */
export function MemorySection({
  memories,
  total,
  loading,
}: {
  memories: Memory[];
  total: number;
  loading: boolean;
}) {
  /*
   * The review pass is opt-in and closed by default.
   *
   * It scans every project store, which is not free, and the panel's usual job
   * is to show what this project remembers rather than to audit the machine.
   */
  const [reviewing, setReviewing] = useState(false);

  if (loading) return <Spinner size="sm" label="Loading memory" />;
  if (memories.length === 0) return <Empty>Nothing remembered for this project yet.</Empty>;

  if (reviewing) {
    return (
      <div className="space-y-2">
        <button
          type="button"
          onClick={() => setReviewing(false)}
          className="flex items-center gap-1 text-[12px] text-fg-muted transition-colors hover:text-fg"
        >
          <UIcon name="solar:alt-arrow-left-linear" size={13} aria-hidden />
          Back to this project
        </button>
        <MemoryReview onClose={() => setReviewing(false)} />
      </div>
    );
  }

  // Grouped by category rather than listed flat. A run of paragraphs each
  // prefixed with a small grey word was a wall of text: the category was
  // repeated on every line and the eye had nowhere to rest. Kinds of knowledge
  // are what a reader actually navigates by, so they become the structure.
  const groups = groupByCategory(memories);

  return (
    <div className="space-y-2">
      {groups.map((group) => (
        <MemoryGroup key={group.category} group={group} />
      ))}
      {total > memories.length && (
        <p className="text-[12px] text-fg-subtle">
          Showing {memories.length} of {total}.
        </p>
      )}
      {/* A store nobody has ever looked at is the normal case, so the way in
          has to be visible rather than hidden behind a menu. */}
      <button
        type="button"
        onClick={() => setReviewing(true)}
        className="flex w-full items-center gap-1.5 rounded border border-border/40 px-2 py-1 text-[12px] text-fg-muted transition-colors hover:bg-bg-subtle/50 hover:text-fg"
      >
        <UIcon name="solar:magnifer-bold-duotone" size={13} aria-hidden />
        Review what is remembered
      </button>
    </div>
  );
}

interface MemoryGroupData {
  category: string;
  items: Memory[];
}

/**
 * Categories in the order they are worth reading.
 *
 * A correction is the most valuable thing in the store: it is something the
 * agent got wrong and was told about, so it explains behaviour that would
 * otherwise look arbitrary. Preferences come next because they are about the
 * person. Facts are the bulk and the least surprising.
 */
const CATEGORY_ORDER = ['correction', 'preference', 'entity', 'fact'];

const CATEGORY_STYLE: Record<string, { icon: string; tone: string; label: string }> = {
  correction: {
    icon: 'solar:danger-triangle-bold-duotone',
    tone: 'text-warning',
    label: 'Corrections',
  },
  preference: {
    icon: 'solar:star-bold-duotone',
    tone: 'text-brand-400',
    label: 'Preferences',
  },
  entity: { icon: 'solar:box-bold-duotone', tone: 'text-info', label: 'Things' },
  fact: { icon: 'solar:lightbulb-bolt-bold-duotone', tone: 'text-fg-muted', label: 'Facts' },
};

function categoryStyle(category: string) {
  return (
    CATEGORY_STYLE[category] ?? {
      icon: 'solar:notebook-bold-duotone',
      tone: 'text-fg-muted',
      label: category || 'Other',
    }
  );
}

function groupByCategory(memories: Memory[]): MemoryGroupData[] {
  const byCategory = new Map<string, Memory[]>();
  for (const memory of memories) {
    const key = memory.category || 'other';
    const existing = byCategory.get(key);
    if (existing) existing.push(memory);
    else byCategory.set(key, [memory]);
  }
  return [...byCategory.entries()]
    .map(([category, items]) => ({ category, items }))
    .sort((a, b) => {
      const ai = CATEGORY_ORDER.indexOf(a.category);
      const bi = CATEGORY_ORDER.indexOf(b.category);
      // Unknown categories keep their arrival order, after the known ones.
      return (ai < 0 ? CATEGORY_ORDER.length : ai) - (bi < 0 ? CATEGORY_ORDER.length : bi);
    });
}

/** One category, collapsible so a store of 162 facts does not bury 68 corrections. */
function MemoryGroup({ group }: { group: MemoryGroupData }) {
  const [open, setOpen] = useState(false);
  const style = categoryStyle(group.category);
  const shown = open ? group.items : group.items.slice(0, 3);

  return (
    <div className="rounded border border-border/40 bg-bg/30">
      <div className="flex items-center gap-1.5 px-2 py-1">
        <UIcon name={style.icon} size={13} className={style.tone} aria-hidden />
        <span className="flex-1 text-[12px] font-medium text-fg">{style.label}</span>
        <span className="font-mono text-[12px] text-fg-subtle">{group.items.length}</span>
      </div>
      <ul className="space-y-1.5 border-t border-border/30 px-2 py-1.5">
        {shown.map((memory) => (
          <MemoryRow key={memory.id} memory={memory} />
        ))}
      </ul>
      {group.items.length > 3 && (
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          className="w-full border-t border-border/30 px-2 py-1 text-left text-[12px] text-fg-muted hover:bg-bg-subtle/50 hover:text-fg"
        >
          {open ? 'Show fewer' : `Show all ${group.items.length}`}
        </button>
      )}
    </div>
  );
}
