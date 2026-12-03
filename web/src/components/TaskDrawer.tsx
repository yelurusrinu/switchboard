import { Button, Drawer, RichTextEditor, Spinner, UIcon } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { api, type InboxItem, type Task, type TaskStatus } from '../lib/api';
import { parseConversation } from './Inbox';
import { loadInboxItem, loadInboxItemOfTask } from '../lib/inboxLoad';
import { SourceIcon } from './SourceIcon';
import { StateIndicator } from './StateIndicator';
import { useUndoableTaskStatus } from './Tasks';

/**
 * A task, in full: what it is, where it came from, and what you can do with
 * it. For a task made from an Inbox message, the message itself: who wrote,
 * what they said, and the way back to it (in the Inbox, or in Gmail/Slack).
 */
export function TaskDrawer({
  task,
  onClose,
  onOpenSession,
  onOpenInboxItem,
  sessionTitle,
}: {
  task: Task | null;
  onClose: () => void;
  onOpenSession: (sessionId: string) => void;
  onOpenInboxItem: (item: InboxItem) => void;
  sessionTitle?: string;
}) {
  // The message a task came from: linked by the item's taskId, or (for an item that was handed to an agent)
  // filed under that item's id. Asked of the server by the task, not found in a downloaded list.
  const fromTask = useQuery({
    queryKey: ['inbox', 'of-task', task?.id, task?.sessionId],
    queryFn: async () => (task!.sessionId.startsWith('inbox:') ? await loadInboxItem(task!.sessionId.slice(6)) : null) ?? (await loadInboxItemOfTask(task!.id)),
    enabled: !!task,
    staleTime: 30_000,
  });
  const item: InboxItem | null = task ? (fromTask.data ?? null) : null;
  const fromInbox = !!task && (task.project === 'Inbox' || task.sessionId.startsWith('inbox:') || !!item);
  const session = task && !task.sessionId.startsWith('inbox:') ? task.sessionId : item?.sessionId;
  const running = task?.status === 'in_progress';
  const finished = task?.status === 'done' || task?.status === 'closed';
  const change = useUndoableTaskStatus();
  const set = (status: 'open' | 'done' | 'closed') => task && change([task], status);

  return (
    <Drawer
      open={!!task}
      onClose={onClose}
      side="right"
      size="lg"
      title={task ? 'Task' : ''}
      footer={
        task && (
          <div className="flex w-full items-center gap-2">
            {running ? (
              <span className="text-[12px] text-fg-muted">The agent is working on this now.</span>
            ) : finished ? (
              <Button size="sm" variant="secondary" onClick={() => set('open')}>
                Reopen
              </Button>
            ) : (
              <>
                <Button size="sm" variant="primary" onClick={() => set('done')}>
                  <UIcon name="solar:check-circle-linear" size={15} aria-hidden />
                  Complete
                </Button>
                <Button size="sm" variant="ghost" onClick={() => set('closed')}>
                  Close (won't do)
                </Button>
              </>
            )}
          </div>
        )
      }
    >
      {task && (
        <div className="space-y-5" data-testid="task-drawer">
          <div>
            <div className="flex items-start gap-2">
              <span className="mt-1 grid h-4 w-4 shrink-0 place-items-center">
                {running ? (
                  <StateIndicator kind="running" size={14} />
                ) : (
                  <span className={`h-3.5 w-3.5 rounded-full border ${task.status === 'done' ? 'border-success bg-success/30' : 'border-fg-subtle/60'}`} />
                )}
              </span>
              <h2 className={`min-w-0 flex-1 break-words text-[16px] font-semibold leading-snug ${finished ? 'text-fg-muted line-through' : 'text-fg'}`}>{task.title}</h2>
            </div>
            <dl className="mt-3 grid grid-cols-[6.5rem_1fr] gap-x-3 gap-y-1.5 text-[12.5px]">
              <dt className="text-fg-subtle">Status</dt>
              <dd className="text-fg">{STATUS_WORDS[task.status] ?? task.status}{task.needsYou && !finished ? ' · needs you' : ''}</dd>
              <dt className="text-fg-subtle">From</dt>
              <dd className="text-fg">{fromInbox ? 'An Inbox message' : SOURCE_WORDS[task.source] ?? task.source}</dd>
              {task.project && task.project !== 'Inbox' && (
                <>
                  <dt className="text-fg-subtle">Project</dt>
                  <dd className="truncate text-fg">{task.project.split('/').pop()}</dd>
                </>
              )}
              {task.owner && (
                <>
                  <dt className="text-fg-subtle">Owner</dt>
                  <dd className="text-fg">{task.owner === 'local-trust' ? 'You' : task.owner}</dd>
                </>
              )}
              <dt className="text-fg-subtle">Created</dt>
              <dd className="text-fg">{when(task.createdAt)}</dd>
              {task.updatedAt !== task.createdAt && (
                <>
                  <dt className="text-fg-subtle">Updated</dt>
                  <dd className="text-fg">{when(task.updatedAt)}</dd>
                </>
              )}
              {task.closedBy && finished && (
                <>
                  <dt className="text-fg-subtle">{task.status === 'done' ? 'Completed by' : 'Closed by'}</dt>
                  <dd className="text-fg">{task.closedBy === 'agent' ? 'The agent' : 'You'}</dd>
                </>
              )}
            </dl>
          </div>

          {fromInbox ? (
            <MessageCard item={item} loading={fromTask.isLoading} fallback={task.detail} onOpen={onOpenInboxItem} />
          ) : (
            task.detail && (
              <section>
                <h3 className="mb-1.5 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Details</h3>
                {/^\s*</.test(task.detail) ? (
                  // A description written with formatting (New task): shown
                  // through the same editor, read-only, which keeps only what
                  // it understands (no scripts, no unknown tags).
                  <div className="text-[13px] text-fg-muted [&_.card]:border-0 [&_.card]:bg-transparent [&_.card]:p-0 [&_.card]:shadow-none" data-testid="task-description">
                    <RichTextEditor value={task.detail} onChange={() => undefined} readOnly hideToolbar minHeight={0} />
                  </div>
                ) : (
                  <p className="whitespace-pre-wrap break-words text-[13px] leading-relaxed text-fg-muted">{task.detail}</p>
                )}
              </section>
            )
          )}

          {session && (
            <section>
              <h3 className="mb-1.5 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">{fromInbox ? 'Handed over to' : 'Session'}</h3>
              <button
                type="button"
                onClick={() => onOpenSession(session)}
                className="flex w-full items-center gap-2 rounded-lg border border-border/70 px-3 py-2 text-left text-[13px] text-fg hover:bg-bg-muted"
                data-testid="task-drawer-session"
              >
                <UIcon name="solar:programming-bold-duotone" size={16} className="text-brand-400" aria-hidden />
                <span className="min-w-0 flex-1 truncate">{sessionTitle || task.sessionTitle || 'Open session'}</span>
                <UIcon name="solar:arrow-right-up-linear" size={14} className="text-fg-subtle" aria-hidden />
              </button>
            </section>
          )}
        </div>
      )}
    </Drawer>
  );
}

export function MessageCard({ item, loading, fallback, onOpen }: { item: InboxItem | null; loading: boolean; fallback?: string; onOpen: (item: InboxItem) => void }) {
  const full = useQuery({
    queryKey: ['inbox-full', item?.id],
    queryFn: () => api.inboxFull(item!.id),
    enabled: !!item,
    staleTime: 5 * 60_000,
    retry: 1,
  });
  if (loading) return <Spinner size="sm" label="Finding the message" />;
  if (!item) {
    // The item left the Inbox window (older than the look-back, or cleared):
    // what the task kept is all there is, and the link inside it still works.
    return (
      <section data-testid="task-drawer-message">
        <h3 className="mb-1.5 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Message</h3>
        <p className="whitespace-pre-wrap break-words text-[13px] text-fg-muted">{fallback || 'The message is no longer in the Inbox.'}</p>
      </section>
    );
  }
  const messages =
    full.data?.messages?.map((m) => ({ who: m.sent ? 'You' : m.from.replace(/\s*<.*>$/, '').replace(/"/g, ''), body: (m.text || '').trim(), when: m.date })) ??
    full.data?.slack?.map((m) => ({ who: m.who, body: m.text, when: m.time })) ??
    parseConversation(item).map((m) => ({ who: m.who, body: m.body, when: '' }));
  const last = messages[messages.length - 1];
  const where = { gmail: 'Gmail', slack: 'Slack', outlook: 'Outlook', teams: 'Teams', github: 'GitHub', freshdesk: 'Freshdesk', whatsapp: 'WhatsApp', meetings: 'Meetings' }[item.source];
  return (
    <section data-testid="task-drawer-message">
      <h3 className="mb-1.5 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Message</h3>
      <div className="rounded-xl border border-border/70 bg-bg-subtle/40">
        <div className="flex items-start gap-2.5 border-b border-border/50 px-3.5 py-3">
          <SourceIcon source={item.source} size={16} />
          <div className="min-w-0 flex-1">
            <p className="break-words text-[13.5px] font-medium leading-snug text-fg">{item.title}</p>
            <p className="mt-0.5 truncate text-[12px] text-fg-subtle">
              {item.sender}
              {item.channel ? ` · ${item.channel}` : ''} · {when(item.sourceTime)}
            </p>
          </div>
          <span className={`shrink-0 rounded-md px-1.5 py-0.5 text-[11px] ${item.status === 'pending' ? 'bg-brand-500/15 text-brand-400' : 'bg-bg-muted text-fg-muted'}`}>
            {item.status === 'pending' ? 'Waiting on you' : item.status === 'snoozed' ? 'Snoozed' : 'Done'}
          </span>
        </div>
        <div className="max-h-72 overflow-y-auto px-3.5 py-3">
          {messages.length > 1 && <p className="mb-2 text-[11.5px] text-fg-subtle">Latest of {messages.length} messages</p>}
          {last ? (
            <>
              <p className="mb-1 text-[12px] font-medium text-fg">{last.who}</p>
              <p className="whitespace-pre-wrap break-words text-[13px] leading-relaxed text-fg-muted">{last.body.slice(0, 2400)}</p>
            </>
          ) : (
            <p className="text-[13px] text-fg-muted">{item.summary}</p>
          )}
        </div>
        <div className="flex flex-wrap gap-2 border-t border-border/50 px-3.5 py-2.5">
          <Button size="sm" variant="primary" onClick={() => onOpen(item)} data-testid="task-open-in-inbox">
            <UIcon name="solar:inbox-in-bold-duotone" size={15} aria-hidden />
            Open in Inbox
          </Button>
          {item.externalUrl && (
            <a
              href={item.externalUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex h-8 items-center gap-1.5 rounded-md px-2.5 text-[12.5px] text-fg-muted hover:bg-bg-muted hover:text-fg"
            >
              Open in {where}
              <UIcon name="solar:arrow-right-up-linear" size={13} aria-hidden />
            </a>
          )}
        </div>
      </div>
    </section>
  );
}

const STATUS_WORDS: Partial<Record<TaskStatus, string>> = {
  open: 'Open',
  in_progress: 'In progress',
  waiting: 'Waiting',
  done: 'Done',
  closed: "Closed (won't do)",
};
const SOURCE_WORDS: Record<string, string> = { plan: "An agent's plan", pending: 'A pending page', manual: 'Added by you' };

function when(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleString(undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
}
