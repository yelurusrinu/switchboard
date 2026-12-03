import { useMemo } from 'react';
import { KanbanBoard, KanbanSwimlanes, UIcon } from '@equal-work/ui';
import type { Task, TaskStatus } from '../lib/api';
import { useUndoableTaskStatus } from './Tasks';

/**
 * The Tasks page as a board (columns by state) or as swimlanes (the same
 * columns, one row per project).
 *
 * Columns are the questions the list answers one filter at a time: what is
 * waiting on me, what is an agent on right now, what is stuck, what is done.
 * Dragging a card is the same action as its buttons (complete, close,
 * reopen); the agent's own states (working, waiting, blocked) are the
 * agent's to set, so those columns take no drops, and a card the agent is
 * working on cannot be dragged (the server refuses that change too).
 */
type ColumnId = 'open' | 'in_progress' | 'stuck' | 'done' | 'closed';

const COLUMNS: { id: ColumnId; title: string; tone: 'warning' | 'brand' | 'danger' | 'success' | 'neutral'; acceptDrop: boolean; hint: string }[] = [
  { id: 'open', title: 'Needs you', tone: 'warning', acceptDrop: true, hint: 'Nothing waiting on you.' },
  { id: 'in_progress', title: 'Agent working', tone: 'brand', acceptDrop: false, hint: 'No agent is on a task right now.' },
  { id: 'stuck', title: 'Waiting or blocked', tone: 'danger', acceptDrop: false, hint: 'Nothing stuck.' },
  { id: 'done', title: 'Done', tone: 'success', acceptDrop: true, hint: 'Drop here to complete.' },
  { id: 'closed', title: 'Closed', tone: 'neutral', acceptDrop: true, hint: 'Drop here to close.' },
];

export function columnFor(status: TaskStatus): ColumnId {
  if (status === 'waiting' || status === 'blocked') return 'stuck';
  return status;
}

/** What a drop into a column asks the server for, or null if it is not a change a person makes. */
export function dropAction(from: TaskStatus, to: string): 'done' | 'closed' | 'open' | null {
  if (from === 'in_progress') return null;
  if (to === 'done' && from !== 'done') return 'done';
  if (to === 'closed' && from !== 'closed') return 'closed';
  if (to === 'open' && (from === 'done' || from === 'closed')) return 'open';
  return null;
}

type Card = Task & { columnId: ColumnId; swimlaneId: string };

export function TaskBoard({
  tasks,
  mode,
  onOpenSession,
  onOpenTask,
  titleOf,
  projectLabel,
}: {
  tasks: Task[];
  mode: 'board' | 'lanes';
  onOpenSession: (sessionId: string) => void;
  /** Open the task's details. */
  onOpenTask?: (task: Task) => void;
  titleOf?: (sessionId: string) => string | undefined;
  projectLabel: (project: string) => string;
}) {
  const change = useUndoableTaskStatus();
  const cards: Card[] = useMemo(
    () => tasks.map((t) => ({ ...t, columnId: columnFor(t.status), swimlaneId: t.project || '(none)' })),
    [tasks],
  );
  const onMove = (id: string, to: string) => {
    const card = cards.find((c) => c.id === id);
    if (!card) return;
    const action = dropAction(card.status, to);
    if (action) change([card], action);
  };

  const columns = COLUMNS.map((c) => ({
    id: c.id,
    title: c.title,
    tone: c.tone,
    acceptDrop: c.acceptDrop,
    hint: c.hint,
  }));

  const renderCard = (card: Card) => (
    <div
      className={`min-w-0 overflow-hidden rounded-lg border border-border/60 bg-bg/70 p-2.5 text-[12.5px] ${card.status === 'in_progress' ? 'cursor-not-allowed' : onOpenTask ? 'cursor-pointer hover:border-border' : ''}`}
      data-testid="task-card"
      data-status={card.status}
      onClick={(e) => {
        // A click (not the end of a drag, not the session link) opens the details.
        if ((e.target as HTMLElement).closest('button')) return;
        onOpenTask?.(card);
      }}
    >
      {/* Agents write long items with unbroken identifiers; clamp and allow
          breaks anywhere so a card never spills out of its column. */}
      <p
        title={card.title}
        className={`line-clamp-4 break-words leading-snug [overflow-wrap:anywhere] ${card.status === 'done' || card.status === 'closed' ? 'text-fg-muted line-through' : 'text-fg'}`}
      >
        {card.title}
      </p>
      <button
        type="button"
        onClick={() => onOpenSession(card.sessionId)}
        className="mt-1.5 flex max-w-full items-center gap-1 text-[11px] text-fg-subtle hover:text-fg"
        title="Open session"
      >
        {card.status === 'in_progress' && <UIcon name="solar:refresh-linear" size={11} className="state-spin" aria-hidden />}
        <span className="truncate">
          {mode === 'board' && card.project ? `${projectLabel(card.project)} · ` : ''}
          {titleOf?.(card.sessionId) || card.sessionTitle || 'Session'}
        </span>
      </button>
    </div>
  );

  if (mode === 'lanes') {
    // Where is work waiting, per project: the unfinished columns only, and
    // the project with the most waiting on you first. Finished work is the
    // board's (and the list's) business; here it buried the open rows.
    const live = cards.filter((c) => c.columnId !== 'done' && c.columnId !== 'closed');
    const waiting = (id: string) => live.filter((c) => c.swimlaneId === id && c.columnId === 'open').length;
    const lanes = [...new Set(live.map((c) => c.swimlaneId))]
      .sort((a, b) => waiting(b) - waiting(a) || a.localeCompare(b))
      .map((id) => ({
        id,
        title: projectLabel(id === '(none)' ? '' : id),
        description: `${waiting(id)} need you`,
        noAdd: true,
      }));
    return (
      <div data-testid="task-lanes" className="h-full">
        <KanbanSwimlanes
          columns={columns.filter((c) => c.id !== 'done' && c.id !== 'closed')}
          swimlanes={lanes}
          items={live}
          renderCard={renderCard}
          onMove={(id, to) => onMove(id, to)}
          columnWidth={230}
          collapsibleLanes
        />
      </div>
    );
  }
  return (
    <div data-testid="task-board" className="h-full">
      <KanbanBoard
        columns={columns}
        items={cards}
        renderCard={renderCard}
        onMove={(id, to) => onMove(id, to)}
        emptyHint={(col) => COLUMNS.find((c) => c.id === col)?.hint}
        fitColumns
      />
    </div>
  );
}
