import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { MarkdownView, UIcon } from '@equal-work/ui';
import { api, type PetAsk } from '../lib/api';
import { PetCardShell } from './PetCardShell';
import { useInterrupt } from '../lib/interrupts';

/**
 * The pet's card for an agent that is asking you something (api/petasks.go finds them).
 * It names the agent, shows what it asked, and offers the quick answers: the agent's own options
 * ("1", "2", "A"...) when it gave some, otherwise Yes / No, plus a box for your own words. The
 * answer is sent to that agent as your next message, the same as typing it in the session.
 *
 * It goes when the agent starts another turn (you answered), when you dismiss it, or when you open
 * the session. A card you have closed does not come back for the same question.
 */

/** How often the pet looks. */
const LOOK_MS = 6_000;

export function usePetAsk(active = true) {
  const queryClient = useQueryClient();
  // The person's switch for "an agent asks you something": off, the pet does not look, and nothing shows.
  const wanted = useInterrupt('asks');
  active = active && wanted;
  const q = useQuery({
    queryKey: ['pet-asks'],
    queryFn: () => api.petAsks().then((r) => (Array.isArray(r?.items) ? r.items : [])),
    refetchInterval: LOOK_MS,
    enabled: active,
    retry: 0,
  });
  // Closed cards stay closed for that question (its time), not for the session for good.
  const [closed, setClosed] = useState<string[]>([]);
  const key = (a: PetAsk) => `${a.sessionId}:${a.at}`;
  const rows = wanted ? (q.data ?? []) : [];
  const live = rows.find((a) => !closed.includes(key(a))) ?? null;
  // An answered card stays for its "Sent" line, though the list no longer has it (answering clears it).
  const [held, setHeld] = useState<PetAsk | null>(null);
  const ask = wanted ? (held ?? live) : null;
  const dismiss = (a: PetAsk) => {
    setClosed((c) => [...c, key(a)]);
    void api.petAskDismiss(a.sessionId).finally(() => void queryClient.invalidateQueries({ queryKey: ['pet-asks'] }));
  };
  const answered = (a: PetAsk) => setHeld(a);
  const release = () => setHeld(null);
  // Every question that is up, put away at once ("Close all"): each is only hidden, as "Not now" does, and the agent still has it.
  const dismissAll = () => rows.filter((a) => !closed.includes(key(a))).forEach(dismiss);
  return { ask, dismiss, dismissAll, answered, release, more: Math.max(0, rows.filter((a) => !closed.includes(key(a))).length - 1) };
}

/** The words sent for a quick answer. */
export function quickAnswer(option: string): string {
  return /^\d+$|^[A-Z]$/.test(option) ? `Option ${option}.` : option;
}

export function PetAskCard({
  ask,
  more = 0,
  onClose,
  onOpen,
  onAnswered,
  onCloseAll,
  closeAllCount,
  className = '',
}: {
  ask: PetAsk;
  /** Close every notification the pet has waiting (not only this one). */
  onCloseAll?: () => void;
  closeAllCount?: number;
  more?: number;
  onClose: () => void;
  /** Show the session in the main window. */
  onOpen: (sessionId: string) => void;
  onAnswered?: (a: PetAsk, text: string) => void;
  className?: string;
}) {
  const queryClient = useQueryClient();
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    if (!sent) return;
    const t = window.setTimeout(onClose, 4_000);
    return () => window.clearTimeout(t);
  }, [sent, onClose]);

  const answer = async (words: string) => {
    const w = words.trim();
    if (!w || busy) return;
    setBusy(true);
    setError(null);
    try {
      await api.sendMessage(ask.sessionId, w);
      void api.petAskDismiss(ask.sessionId).catch(() => undefined);
      void queryClient.invalidateQueries({ queryKey: ['pet-asks'] });
      void queryClient.invalidateQueries({ queryKey: ['pet-sent'] });
      setSent(w);
      onAnswered?.(ask, w);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const options = ask.options?.length ? ask.options : null;
  // The question is the last thing the agent said, so a long message is shown from its end:
  // the card scrolls as a whole (question, answers and box), and starts at the bottom.
  const body = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = body.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [ask.question, sent]);

  return (
    <PetCardShell
      className={className}
      border="border-warning/50"
      onClose={onClose}
      closeTestId="pet-ask-close"
      scrollRef={body}
      onCloseAll={onCloseAll}
      closeAllCount={closeAllCount}
      role="dialog"
      aria-label="An agent is asking you something"
      data-testid="pet-ask"
      data-session={ask.sessionId}
    >
      <button type="button" onClick={() => onOpen(ask.sessionId)} className="flex w-full min-w-0 items-center gap-1.5 pr-5 text-left" title="Open this session" data-testid="pet-ask-open">
        <UIcon name="solar:chat-round-dots-bold-duotone" size={14} className="shrink-0 text-warning" aria-hidden />
        <span className="min-w-0 truncate font-medium">{ask.title || 'An agent'}</span>
        <span className="shrink-0 text-[11px] text-fg-subtle">is asking you{more > 0 ? ` · +${more} more` : ''}</span>
      </button>
      {sent ? (
        <p className="mt-2 flex items-center gap-2" data-testid="pet-ask-sent">
          <UIcon name="solar:check-circle-bold" size={15} className="text-success" aria-hidden />
          Sent: {sent}
        </p>
      ) : (
        <>
          <div className="assistant-md mt-1.5 pr-1 leading-snug" data-testid="pet-ask-question">
            <MarkdownView source={ask.question} className="md-compact" />
          </div>
          <div className="mt-2 flex flex-wrap gap-1" data-testid="pet-ask-actions">
            {(options ?? ['Yes', 'No']).map((o, i) => (
              <button
                key={o}
                type="button"
                disabled={busy}
                onClick={() => void answer(options ? quickAnswer(o) : o)}
                className={`rounded-lg px-2.5 py-1 text-[12px] font-medium disabled:opacity-50 ${i === 0 ? 'bg-brand-500 text-white' : 'bg-bg-muted/70 text-fg-muted hover:text-fg'}`}
                data-testid={`pet-ask-option-${o}`}
              >
                {options ? `Option ${o}` : o}
              </button>
            ))}
            {/* Next to the quick answers, not below the box: going to the session is one of the answers. */}
            <button
              type="button"
              onClick={() => onOpen(ask.sessionId)}
              className="ml-auto inline-flex items-center gap-1 rounded-lg border border-border/70 px-2.5 py-1 text-[12px] font-medium text-fg-muted hover:text-fg"
              title="Open this session in the main window"
              data-testid="pet-ask-session"
            >
              <UIcon name="solar:arrow-right-up-linear" size={13} aria-hidden />
              Session
            </button>
          </div>
          <form
            className="mt-1.5 flex gap-1"
            onSubmit={(e) => {
              e.preventDefault();
              void answer(text);
            }}
          >
            <input
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder="Or say something else…"
              aria-label="Your answer to the agent"
              className="min-w-0 flex-1 rounded-lg border border-border/70 bg-bg px-2 py-1 text-[12px] placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
              data-testid="pet-ask-input"
            />
            <button type="submit" disabled={busy || !text.trim()} className="rounded-lg bg-bg-muted/70 px-2 py-1 text-[12px] font-medium text-fg-muted hover:text-fg disabled:opacity-50" data-testid="pet-ask-send">
              Send
            </button>
          </form>
          {error && <p className="mt-1 text-[11.5px] text-danger" data-testid="pet-ask-error">{error}</p>}
          <div className="mt-1.5 flex items-center gap-3 text-[11px] text-fg-subtle">
            <button type="button" onClick={onClose} className="hover:text-fg" data-testid="pet-ask-dismiss">Not now</button>
          </div>
        </>
      )}
    </PetCardShell>
  );
}
