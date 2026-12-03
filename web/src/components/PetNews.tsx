import { useContext, useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api, type InboxItem } from '../lib/api';
import { useNewestWaiting } from '../lib/useInboxPage';
import { NEWS_ACTION_LABEL, newNewsState, newsActions, pickNews, PET_NEWS_EVENT, petNewsOn, setPetNews, type NewsAction, type PetNews } from '../lib/petNews';
import { SourceIcon } from './SourceIcon';
import { useInterrupt } from '../lib/interrupts';
import { PetCardShell, PetInChatContext } from './PetCardShell';

/**
 * The pet's news card (lib/petNews.ts): who wrote, the one-line read, and
 * what to do, the suggested action first. Done, Task and Snooze happen here
 * (with Undo); Reply, Hand to agent and Open go to the message in the Inbox.
 *
 * Shared by the in-window pet (web, phone) and the floating Mac pet, which
 * pass where the Inbox opens (`onOpen`): the same window, or the main one.
 */

/** Watches the Inbox and returns the card to show, if any. */
export function usePetNews(active = true) {
  // The person's switch for "a new message arrives": off, the pet never looks and no card is made.
  const wanted = useInterrupt('news');
  active = active && wanted;
  // The newest waiting messages (a new arrival always lands at the top), not the whole list.
  const inbox = useNewestWaiting();
  const newest = inbox.data?.available ? (inbox.data.items ?? []) : null;
  const state = useRef(newNewsState());
  const [news, setNews] = useState<PetNews | null>(null);
  const [on, setOn] = useState(petNewsOn());
  useEffect(() => {
    const changed = () => setOn(petNewsOn());
    window.addEventListener(PET_NEWS_EVENT, changed);
    window.addEventListener('storage', changed);
    return () => (window.removeEventListener(PET_NEWS_EVENT, changed), window.removeEventListener('storage', changed));
  }, []);
  // Each refresh (and every 15 s, so a message waiting for its read is not
  // held until the next arrival).
  const items = newest;
  useEffect(() => {
    // Off for a chat that only holds the conversation (the floating pet's
    // chat window): the pet itself watches the Inbox, once.
    if (!items || !active) return;
    const look = () => {
      if (news) return;
      const n = pickNews(items, state.current, Date.now(), undefined, on);
      if (n) setNews(n);
    };
    look();
    const t = window.setInterval(look, 15_000);
    return () => window.clearInterval(t);
  }, [items, on, news, active]);
  // Handled elsewhere (done in the Inbox, read): the card goes.
  useEffect(() => {
    if (!news || !items) return;
    const now = items.find((i) => i.id === news.item.id);
    if (!now || now.status !== 'pending') setNews(null);
  }, [items, news]);
  // Switched off while a card was up: it goes at once, and no new one is made.
  return { news: wanted ? news : null, clear: () => setNews(null) };
}

export function PetNewsCard({
  news,
  onClose,
  onOpen,
  onReply,
  onHandover,
  onCloseAll,
  closeAllCount,
  className = '',
}: {
  news: PetNews;
  onClose: () => void;
  /** Close every notification the pet has waiting (not only this one). */
  onCloseAll?: () => void;
  closeAllCount?: number;
  /** Show the message in the Inbox. */
  onOpen: (id: string) => void;
  /** Open it with the reply box ready. Falls back to onOpen. */
  onReply?: (id: string) => void;
  /** Open it with the hand-over dialog. Falls back to onOpen. */
  onHandover?: (id: string) => void;
  className?: string;
}) {
  const queryClient = useQueryClient();
  const { item, count, line, read } = news;
  const [done, setDone] = useState<{ text: string; undo?: () => Promise<unknown> } | null>(null);
  const [busy, setBusy] = useState<NewsAction | null>(null);
  const [error, setError] = useState<string | null>(null);
  const urgent = item.triage?.urgency === 'high' && !item.triage.stale;
  // A card left alone goes after a minute (after 6 s once acted on).
  // In the chat it stays until you act on it (it is one of the messages there, not a popup).
  const inChat = useContext(PetInChatContext);
  useEffect(() => {
    if (inChat && !done) return;
    const t = window.setTimeout(onClose, done ? 6_000 : 60_000);
    return () => window.clearTimeout(t);
  }, [done, onClose, inChat]);

  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['inbox'] });
  const run = async (a: NewsAction) => {
    setError(null);
    if (a === 'reply') return (onReply ?? onOpen)(item.id), onClose();
    if (a === 'handover') return (onHandover ?? onOpen)(item.id), onClose();
    if (a === 'open') return onOpen(item.id), onClose();
    setBusy(a);
    try {
      if (a === 'done') {
        await api.inboxPatch(item.id, { status: 'done' });
        void api.inboxActivity({ itemId: item.id, action: 'done', via: 'pet' });
        setDone({ text: 'Marked done', undo: () => api.inboxPatch(item.id, { status: 'pending' }) });
      } else if (a === 'snooze') {
        const until = new Date(Date.now() + 60 * 60_000).toISOString();
        await api.inboxPatch(item.id, { status: 'snoozed', snoozeUntil: until });
        void api.inboxActivity({ itemId: item.id, action: 'snooze', via: 'pet' });
        setDone({ text: 'Back in an hour', undo: () => api.inboxPatch(item.id, { status: 'pending' }) });
      } else if (a === 'task') {
        await api.inboxToTask(item.id);
        void api.inboxActivity({ itemId: item.id, action: 'task', via: 'pet' });
        setDone({ text: 'Task made' });
      }
      refresh();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(null);
    }
  };

  const actions = newsActions(item);
  return (
    <PetCardShell
      className={`pet-news ${className}`}
      border={urgent ? 'border-danger/40' : 'border-border/80'}
      onClose={onClose}
      closeTestId="pet-news-close"
      onCloseAll={onCloseAll}
      closeAllCount={closeAllCount}
      role="dialog"
      aria-label="New message"
      data-testid="pet-news"
      data-item={item.id}
    >
      <button type="button" onClick={() => run('open')} className="flex w-full min-w-0 items-center gap-1.5 pr-5 text-left" title="Open in the Inbox" data-testid="pet-news-open">
        <SourceIcon source={item.source} size={13} />
        <span className="min-w-0 truncate font-medium">{item.sender || 'New message'}</span>
        {urgent && <span className="shrink-0 rounded bg-danger/12 px-1 text-[10.5px] font-semibold uppercase tracking-wide text-danger">Urgent</span>}
        {count > 1 && <span className="shrink-0 text-[11px] text-fg-subtle">+{count - 1} more</span>}
      </button>
      {done ? (
        <p className="mt-2 flex items-center gap-2 text-[12.5px]" data-testid="pet-news-done">
          <UIcon name="solar:check-circle-bold" size={15} className="text-success" aria-hidden />
          {done.text}
          {done.undo && (
            <button
              type="button"
              onClick={() => void done.undo!().then(() => (refresh(), onClose()))}
              className="ml-auto rounded-md px-1.5 py-0.5 text-[12px] font-medium text-brand-500 hover:bg-brand-500/10"
              data-testid="pet-news-undo"
            >
              Undo
            </button>
          )}
        </p>
      ) : (
        <>
          {/* The words are the way in too: a click on what it says opens that message. */}
          <button type="button" onClick={() => run('open')} className="mt-1 block w-full pr-1 text-left" title="Open in the Inbox" data-testid="pet-news-line-open">
            <span className="block whitespace-pre-wrap break-words leading-snug" title={line} data-testid="pet-news-line">
              {line}
            </span>
          </button>
          {!read && <p className="mt-0.5 text-[10.5px] text-fg-subtle">Not read by the AI yet: their own words.</p>}
          <div className="mt-2 flex flex-wrap gap-1" data-testid="pet-news-actions">
            {actions.map((a, i) => (
              <button
                key={a}
                type="button"
                disabled={!!busy}
                onClick={() => void run(a)}
                className={`rounded-lg px-2 py-1 text-[12px] font-medium disabled:opacity-50 ${i === 0 ? 'bg-brand-500 text-white' : 'bg-bg-muted/70 text-fg-muted hover:text-fg'}`}
                title={i === 0 && read ? 'Suggested' : undefined}
                data-testid={`pet-news-${a}`}
              >
                {busy === a ? '…' : NEWS_ACTION_LABEL[a]}
              </button>
            ))}
          </div>
          {error && <p className="mt-1 text-[11.5px] text-danger">{error}</p>}
          <button type="button" onClick={() => (setPetNews(false), onClose())} className="mt-1.5 text-[11px] text-fg-subtle hover:text-fg" data-testid="pet-news-off">
            Don't show new messages here
          </button>
        </>
      )}
    </PetCardShell>
  );
}

/** The pet's animation for news: a hop on arrival, then holding it out. */
export function useNewsAnim(news: PetNews | null): 'alert' | 'deliver' | null {
  const [phase, setPhase] = useState<'alert' | 'deliver' | null>(null);
  const id = news?.item.id;
  useEffect(() => {
    if (!id) return setPhase(null);
    setPhase('alert');
    // Two hops (8 frames × 150 ms each), then it holds the letter out.
    const t = window.setTimeout(() => setPhase('deliver'), 2_400);
    return () => window.clearTimeout(t);
  }, [id]);
  return phase;
}

export type { InboxItem };
