import { useEffect } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Spinner, UIcon } from '@equal-work/ui';
import { api, type PetSentItem } from '../lib/api';

/**
 * The pet's Sent tab: what it sent to agents for you, newest first, and where each one stands
 * now. Working (the agent is on it), waiting (it is asking you something), answered (with what
 * it said, shortly), or just sent (no answer yet). Tap one to open its session in the main window.
 * Refreshes by itself while the tab is open, quicker while something is still being worked on.
 */

/** What to say about one send. */
export function sentStatus(i: PetSentItem): { key: 'gone' | 'working' | 'waiting' | 'replied' | 'sent'; label: string } {
  if (i.gone) return { key: 'gone', label: 'The session is gone' };
  if (i.working) return { key: 'working', label: 'Working on it' };
  if (i.waiting) return { key: 'waiting', label: 'Waiting for you' };
  if (i.replied) return { key: 'replied', label: 'Answered' };
  return { key: 'sent', label: 'Sent, no answer yet' };
}

const ICON: Record<string, { name: string; tone: string }> = {
  working: { name: 'solar:refresh-circle-linear', tone: 'text-brand-500' },
  waiting: { name: 'solar:chat-round-dots-linear', tone: 'text-warning' },
  replied: { name: 'solar:check-circle-linear', tone: 'text-success' },
  sent: { name: 'solar:plain-2-linear', tone: 'text-fg-muted' },
  gone: { name: 'solar:close-circle-linear', tone: 'text-fg-subtle' },
};

function ago(iso: string): string {
  const m = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 60000));
  if (m < 1) return 'just now';
  if (m < 60) return `${m} min ago`;
  if (m < 60 * 24) return `${Math.round(m / 60)} h ago`;
  return `${Math.round(m / 1440)} d ago`;
}

/** The send count the tab shows: the ones still being worked on or waiting on you. */
export function useSent(enabled = true) {
  return useQuery({
    queryKey: ['pet-sent'],
    // An older server has no such route: that is an empty list, not a crash.
    queryFn: () => api.petSent().then((r) => ({ items: Array.isArray(r?.items) ? r.items : [] })),
    enabled,
    refetchInterval: (q) => (q.state.data?.items?.some((i) => i.working || i.waiting) ? 4000 : 15000),
  });
}

export function SentTab({ onOpen, onSeen }: { onOpen: (sessionId: string) => void; onSeen?: () => void }) {
  const sent = useSent();
  useEffect(() => onSeen?.(), [onSeen, sent.dataUpdatedAt]);
  const items = sent.data?.items ?? [];
  if (sent.isLoading) {
    return (
      <div className="grid flex-1 place-items-center p-6" data-testid="sent-loading">
        <Spinner />
      </div>
    );
  }
  if (sent.isError) {
    return <p className="p-4 text-[12.5px] text-danger" data-testid="sent-error">Could not read what was sent.</p>;
  }
  if (items.length === 0) {
    return (
      <div className="grid flex-1 place-items-center p-6 text-center" data-testid="sent-empty">
        <div>
          <div className="flex items-center justify-center gap-2">
            <span className="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-brand-500/15 text-brand-500">
              <UIcon name="solar:plain-2-linear" size={16} aria-hidden />
            </span>
            <p className="text-[13.5px] font-medium text-fg">Nothing sent yet</p>
          </div>
          <p className="mt-1 text-[12.5px] text-fg-muted">When you approve a message the pet drafted for an agent, it shows here with where it stands.</p>
        </div>
      </div>
    );
  }
  return (
    <ul className="min-h-0 flex-1 divide-y divide-border/50 overflow-y-auto" data-testid="sent-list">
      {items.map((i) => {
        const st = sentStatus(i);
        const ic = ICON[st.key];
        return (
          <li key={i.id}>
            <button
              type="button"
              disabled={!!i.gone}
              onClick={() => onOpen(i.sessionId)}
              className="flex w-full items-start gap-2.5 px-3 py-2.5 text-left hover:bg-bg-muted/60 disabled:cursor-default disabled:hover:bg-transparent"
              data-testid="sent-item"
              data-status={st.key}
            >
              <span className={`mt-0.5 shrink-0 ${ic.tone} ${st.key === 'working' ? 'animate-spin' : ''}`}>
                <UIcon name={ic.name} size={16} aria-hidden />
              </span>
              <span className="min-w-0 flex-1">
                <span className="flex items-baseline justify-between gap-2">
                  <span className="truncate text-[12.5px] font-medium text-fg">{i.title || 'An agent'}</span>
                  <span className="shrink-0 text-[11px] text-fg-subtle">{ago(i.sentAt)}</span>
                </span>
                <span className="mt-0.5 block text-[11.5px] font-medium text-fg-muted" data-testid="sent-status">{st.label}</span>
                <span className="mt-0.5 line-clamp-2 block text-[12px] text-fg-subtle">You asked: {i.text}</span>
                {i.replied && i.reply && <span className="mt-1 line-clamp-4 block whitespace-pre-line text-[12px] text-fg" data-testid="sent-reply">{i.reply}</span>}
              </span>
            </button>
          </li>
        );
      })}
    </ul>
  );
}
